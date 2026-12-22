package server

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type apiLifecycleInput struct {
	State            string     `json:"state"`
	SunsetAt         *time.Time `json:"sunset_at,omitempty"`
	ReplacementAPIID *string    `json:"replacement_api_id,omitempty"`
	MigrationGuide   string     `json:"migration_guide,omitempty"`
	DrainEvidence    string     `json:"drain_evidence,omitempty"`
}

type apiReplacement struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Method  string `json:"method"`
	Path    string `json:"path"`
}

type apiLifecycleView struct {
	Version           contract.ConsumerVersion `json:"version"`
	Replacements      []apiReplacement         `json:"replacements"`
	RetirementBlocked *bool                    `json:"retirement_blocked,omitempty"`
}

var (
	taskDependencyDeprecation = releaseFault{"Deprecate the task submission API before deprecating this required operation"}
	taskDependencyRetirement  = releaseFault{"Retire the task submission API before retiring this required operation"}
	unavailableAPIReplacement = bundleInputError("Select an active API version with an enabled API and service")
)

func (s *service) apiLifecycle(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	if r.Method == http.MethodGet {
		out, err := s.readAPILifecycle(r.Context(), id)
		s.writeBundleResult(w, r, out, http.StatusOK, err)
		return
	}
	var in apiLifecycleInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.changeAPILifecycle(r.Context(), id, in)
	switch {
	case errors.Is(err, taskDependencyDeprecation):
		platform.ProblemCode(w, http.StatusConflict, "API_TASK_DEPENDENCY_DEPRECATION", err.Error())
		return
	case errors.Is(err, taskDependencyRetirement):
		platform.ProblemCode(w, http.StatusConflict, "API_TASK_DEPENDENCY_RETIREMENT", err.Error())
		return
	case errors.Is(err, unavailableAPIReplacement):
		platform.ProblemCode(w, http.StatusBadRequest, "API_REPLACEMENT_UNAVAILABLE", err.Error())
		return
	}
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func availablePublishedAPIIDs(ctx context.Context, tx pgx.Tx, releaseID int64, apiIDs []string, lock bool) ([]string, error) {
	if len(apiIDs) == 0 {
		return nil, nil
	}
	if lock {
		return store.New(tx).ListGrantableAPIs(ctx, store.ListGrantableAPIsParams{VersionID: releaseID, ApiIds: apiIDs})
	}
	rows, err := tx.Query(ctx, `SELECT a.id::text
FROM management.release_api_catalog catalog
JOIN management.apis a ON a.id=catalog.api_id AND a.enabled AND a.consumer_retired_at IS NULL
JOIN management.services s ON s.id=catalog.service_id AND s.enabled
WHERE catalog.version_id=$1 AND catalog.api_id=ANY($2::text[]::uuid[])
  AND catalog.public_definition->'consumer_version'->>'state'=$3
ORDER BY a.id`, releaseID, apiIDs, contract.ConsumerActive)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *service) readAPILifecycle(ctx context.Context, id string) (apiLifecycleView, error) {
	out := apiLifecycleView{Replacements: []apiReplacement{}}
	if !platform.IsUUID(id) {
		return out, pgx.ErrNoRows
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := requireResourceWith(ctx, tx.QueryRow, "apis:read", "api", id); err != nil {
		return out, err
	}
	var release int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&release); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, release)
	if err != nil {
		return out, err
	}
	i := slices.IndexFunc(snapshot.Routes, func(route contract.Route) bool { return route.ID == id })
	if i < 0 {
		return out, pgx.ErrNoRows
	}
	out.Version = *snapshot.Routes[i].ConsumerVersion
	if out.Version.State == contract.ConsumerDeprecated && (actor(ctx).Role == "admin" || hasManagementScopes(ctx, "apis:status")) {
		err := requireResourceWith(ctx, tx.QueryRow, "apis:status", "api", id)
		var denied *pgconn.PgError
		switch {
		case err == nil:
			blocked, err := hasConsumerGrants(ctx, tx, id)
			if err != nil {
				return out, err
			}
			out.RetirementBlocked = &blocked
		case !errors.As(err, &denied) || denied.Code != "42501":
			return out, err
		}
	}
	var replacementIDs []string
	for _, route := range snapshot.Routes {
		v := route.ConsumerVersion
		if route.ID != id && v.FamilyID == out.Version.FamilyID && v.State == contract.ConsumerActive {
			replacementIDs = append(replacementIDs, route.ID)
		}
	}
	available, err := availablePublishedAPIIDs(ctx, tx, release, replacementIDs, false)
	if err != nil {
		return out, err
	}
	for _, route := range snapshot.Routes {
		if !slices.Contains(available, route.ID) {
			continue
		}
		if err := requireResourceWith(ctx, tx.QueryRow, "apis:read", "api", route.ID); err != nil {
			var denied *pgconn.PgError
			if errors.As(err, &denied) && denied.Code == "42501" {
				continue
			}
			return out, err
		}
		out.Replacements = append(out.Replacements, apiReplacement{route.ID, route.ConsumerVersion.Version, route.Method, route.Path})
	}
	return out, tx.Commit(ctx)
}

func (s *service) changeAPILifecycle(ctx context.Context, id string, in apiLifecycleInput) (releaseResult, error) {
	var out releaseResult
	if !platform.IsUUID(id) {
		return out, pgx.ErrNoRows
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0),generation FROM gateway.active FOR UPDATE").Scan(&out.VersionID, &out.Generation); err != nil {
		return out, err
	}
	if err := requireLockedResource(ctx, tx, "apis:status", "api", id); err != nil {
		return out, err
	}
	current, err := loadRelease(ctx, tx, out.VersionID)
	if err != nil {
		return out, err
	}
	i := slices.IndexFunc(current.Routes, func(route contract.Route) bool { return route.ID == id })
	if i < 0 {
		return out, pgx.ErrNoRows
	}
	previous := current.Routes[i].ConsumerVersion
	next := *previous
	switch in.State {
	case contract.ConsumerDeprecated:
		if previous.State == contract.ConsumerRetired || in.SunsetAt == nil || in.DrainEvidence != "" {
			return out, bundleInputError("Supply a planned sunset date and migration guide for a published API")
		}
		if next.DeprecatedAt == nil {
			started := time.Now().UTC().Truncate(time.Microsecond)
			next.DeprecatedAt = &started
		}
		planned := in.SunsetAt.UTC()
		next.State, next.SunsetAt, next.MigrationGuide = in.State, &planned, strings.TrimSpace(in.MigrationGuide)
		var replacementID string
		if in.ReplacementAPIID != nil {
			replacementID = *in.ReplacementAPIID
			next.ReplacementVersion = ""
			if replacementID != "" {
				if !platform.IsUUID(replacementID) {
					return out, bundleInputError("Invalid replacement API")
				}
				if err := requireLockedResource(ctx, tx, "apis:read", "api", replacementID); err != nil {
					return out, err
				}
			}
		}
		if replacementID != "" || next.ReplacementVersion != "" {
			j := slices.IndexFunc(current.Routes, func(route contract.Route) bool {
				if route.ID == id || route.ConsumerVersion.FamilyID != next.FamilyID {
					return false
				}
				if replacementID != "" {
					return route.ID == replacementID
				}
				return route.ConsumerVersion.Version == next.ReplacementVersion
			})
			if j < 0 {
				return out, bundleInputError("Select an active version of the same API")
			}
			replacement := current.Routes[j]
			available, err := availablePublishedAPIIDs(ctx, tx, out.VersionID, []string{replacement.ID}, true)
			if err != nil {
				return out, err
			}
			if len(available) == 0 {
				return out, unavailableAPIReplacement
			}
			next.ReplacementVersion = replacement.ConsumerVersion.Version
		}
	case contract.ConsumerRetired:
		if in.SunsetAt != nil || in.MigrationGuide != "" || in.ReplacementAPIID != nil || strings.TrimSpace(in.DrainEvidence) == "" {
			return out, bundleInputError("Supply the evidence reviewed before retiring this API")
		}
		if previous.State == contract.ConsumerRetired {
			return out, tx.Commit(ctx)
		}
		next.State, next.DrainEvidence = in.State, strings.TrimSpace(in.DrainEvidence)
	default:
		return out, bundleInputError("Select deprecated or retired")
	}
	if reflect.DeepEqual(previous, &next) {
		return out, tx.Commit(ctx)
	}
	desired := current
	desired.Routes = slices.Clone(current.Routes)
	desired.Routes[i].ConsumerVersion = &next
	if err := validateConsumerVersionChanges(ctx, tx, current.Routes, desired.Routes); err != nil {
		return out, err
	}
	if err := persistReleaseKind(ctx, tx, desired, "", contract.ReleaseAPI, "api."+next.State, id, &out); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	if next.State == contract.ConsumerRetired {
		platform.NotifyAccessChanged(ctx, s.Redis)
	}
	s.notifyRelease(ctx, out)
	return out, nil
}

func validateTaskConsumerLifecycle(routes []contract.Route) error {
	states := make(map[string]string, len(routes))
	for _, route := range routes {
		states[route.ID] = route.ConsumerVersion.State
	}
	for submit, required := range contract.TaskDependencies(routes) {
		if states[submit] == contract.ConsumerRetired {
			continue
		}
		for _, id := range required {
			switch states[id] {
			case contract.ConsumerRetired:
				return taskDependencyRetirement
			case contract.ConsumerDeprecated:
				if states[submit] == contract.ConsumerActive {
					return taskDependencyDeprecation
				}
			}
		}
	}
	return nil
}
