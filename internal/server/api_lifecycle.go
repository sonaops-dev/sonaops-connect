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
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readAPILifecycle(ctx context.Context, id string) (apiLifecycleView, error) {
	out := apiLifecycleView{Replacements: []apiReplacement{}}
	if !platform.IsUUID(id) {
		return out, pgx.ErrNoRows
	}
	if err := s.requireResource(ctx, "apis:read", "api", id); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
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
	for _, route := range snapshot.Routes {
		v := route.ConsumerVersion
		if route.ID != id && v.FamilyID == out.Version.FamilyID && v.State == contract.ConsumerActive {
			out.Replacements = append(out.Replacements, apiReplacement{route.ID, v.Version, route.Method, route.Path})
		}
	}
	out.Replacements, err = filterResourceRows(ctx, s, "apis:read", "api", out.Replacements, func(item apiReplacement) string { return item.ID })
	if err != nil {
		return out, err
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
		if in.ReplacementAPIID != nil && *in.ReplacementAPIID == "" {
			next.ReplacementVersion = ""
		}
		if in.ReplacementAPIID != nil && *in.ReplacementAPIID != "" {
			id := *in.ReplacementAPIID
			if !platform.IsUUID(id) {
				return out, bundleInputError("Invalid replacement API")
			}
			if err := requireLockedResource(ctx, tx, "apis:read", "api", id); err != nil {
				return out, err
			}
			j := slices.IndexFunc(current.Routes, func(route contract.Route) bool { return route.ID == id })
			if j < 0 || j == i {
				return out, bundleInputError("Select an active version of the same API")
			}
			v := current.Routes[j].ConsumerVersion
			if v.FamilyID != next.FamilyID || v.State != contract.ConsumerActive {
				return out, bundleInputError("Select an active version of the same API")
			}
			next.ReplacementVersion = v.Version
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
