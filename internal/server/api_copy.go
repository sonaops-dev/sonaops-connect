package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiCopySelection struct {
	APIID    string `json:"api_id"`
	Revision string `json:"revision"`
	Kind     string `json:"kind"`
}

type apiCopySource struct {
	apiCopySelection
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path"`
}

type apiCopyPreview struct {
	Source         apiCopySource  `json:"source"`
	Draft          contract.Route `json:"draft"`
	RequiresReview bool           `json:"requires_review"`
}

type apiCreateForm struct {
	apiDraftForm
	CopySource *apiCopySelection `json:"copy_source,omitempty"`
}

type apiCopyProblem struct {
	status  int
	code    string
	message string
}

func (problem apiCopyProblem) Error() string { return problem.message }

func (s *service) previewAPICopy(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		out, err := s.readAPICopy(r.Context(), id)
		s.writeBundleResult(w, r, out, http.StatusOK, err)
	}
}

func (s *service) readAPICopy(ctx context.Context, id string) (apiCopyPreview, error) {
	var out apiCopyPreview
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := requireResourceWith(ctx, tx.QueryRow, "apis:read", "api", id); err != nil {
		return out, err
	}
	var versionID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&versionID); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, versionID)
	if err != nil {
		return out, err
	}
	route, source, err := copySourceRoute(ctx, tx, snapshot.Routes, id, false)
	if err != nil {
		return out, err
	}
	out.Source = source
	out.Draft, out.RequiresReview = reusableAPIDefinition(route)
	return out, tx.Commit(ctx)
}

func copySourceRoute(ctx context.Context, tx pgx.Tx, released []contract.Route, id string, lock bool) (contract.Route, apiCopySource, error) {
	source := apiCopySource{apiCopySelection: apiCopySelection{APIID: id, Kind: "draft"}}
	var route contract.Route
	if index := slices.IndexFunc(released, func(route contract.Route) bool { return route.ID == id }); index >= 0 {
		route = released[index]
		source.Kind = "published"
		source.Version = route.ConsumerVersion.Version
	} else {
		query := "SELECT management.api_definition(a) FROM management.apis a WHERE id=$1"
		if lock {
			query += " FOR SHARE"
		}
		var raw []byte
		if err := tx.QueryRow(ctx, query, id).Scan(&raw); err != nil {
			return route, source, err
		}
		if err := json.Unmarshal(raw, &route); err != nil {
			return route, source, err
		}
	}
	source.Name, source.Path = route.Name, route.Path
	revision, err := draftRevision(route)
	source.Revision = revision
	return route, source, err
}

func (s *service) createAPICopy(ctx context.Context, form apiCreateForm) (api, error) {
	if form.CopySource == nil || form.ID != "" || form.Key != "" || form.Revision != "" || form.Generation != 0 || form.Task != nil ||
		!platform.IsUUID(form.CopySource.APIID) || form.CopySource.Revision == "" ||
		(form.CopySource.Kind != "draft" && form.CopySource.Kind != "published") {
		return api{}, bundleInputError("Invalid API copy source or new API identity")
	}
	route, err := routeAtVersion(form.Route, initialAPIMajor)
	if err != nil {
		return api{}, err
	}
	return s.persistAPIDraftWithSource(ctx, route, "", "", "", 0, form.CopySource)
}

func validateAPICopy(ctx context.Context, tx pgx.Tx, versionID int64, route *contract.Route, selection apiCopySelection) error {
	if err := requireLockedResource(ctx, tx, "apis:read", "api", selection.APIID); err != nil {
		return err
	}
	snapshot, err := loadRelease(ctx, tx, versionID)
	if err != nil {
		return err
	}
	original, source, err := copySourceRoute(ctx, tx, snapshot.Routes, selection.APIID, true)
	if err != nil {
		return err
	}
	if selection != source.apiCopySelection {
		return apiCopyProblem{http.StatusConflict, "API_COPY_SOURCE_CHANGED", "Source API revision changed; reopen Copy as New API"}
	}
	if policy := route.CallPolicy; policy != nil && policy.Idempotency != nil && policy.Idempotency.ResultPath != "" {
		if err := validateCopyRecovery(ctx, tx, versionID, snapshot.Routes, route.GroupID, policy.Idempotency.ResultPath); err != nil {
			return err
		}
	}
	// A client that drops an incomplete outcome from the preview still gets
	// an incomplete draft. The operator can revise the rules after saving.
	if original.Outcome.Success != nil && route.Outcome.Success == nil {
		route.Outcome.Success = &contract.Predicate{}
	}
	type outcomeStatus struct {
		status      int
		conditional bool
	}
	provided := map[outcomeStatus]int{}
	for _, rule := range route.Outcome.Errors {
		provided[outcomeStatus{rule.ServiceStatus, rule.Business != nil}]++
	}
	for _, rule := range original.Outcome.Errors {
		key := outcomeStatus{rule.ServiceStatus, rule.Business != nil}
		if provided[key] > 0 {
			provided[key]--
			continue
		}
		route.Outcome.Errors = append(route.Outcome.Errors, copyErrorPlaceholder(rule))
	}
	return nil
}

func validateCopyRecovery(ctx context.Context, tx pgx.Tx, versionID int64, routes []contract.Route, groupID, path string) error {
	var productID string
	if err := tx.QueryRow(ctx, "SELECT product_id::text FROM management.api_groups WHERE id=$1", groupID).Scan(&productID); err != nil {
		return err
	}
	for _, route := range routes {
		if route.Path == path && route.Method == http.MethodGet && route.ProductID == productID &&
			route.ConsumerVersion.State == contract.ConsumerActive {
			if err := requireLockedResource(ctx, tx, "apis:read", "api", route.ID); err != nil {
				return err
			}
			available, err := availablePublishedAPIIDs(ctx, tx, versionID, []string{route.ID}, true)
			if err != nil {
				return err
			}
			if len(available) != 0 {
				return nil
			}
		}
	}
	return apiCopyProblem{http.StatusBadRequest, "API_COPY_RECOVERY_UNAVAILABLE", "Choose an active recovery API in the destination product"}
}
