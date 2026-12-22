package server

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) planRollback(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		platform.Problem(w, 400, "Select a published release")
		return
	}
	out, err := s.planHistoricalRelease(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusCreated, err)
}
func (s *service) planHistoricalRelease(ctx context.Context, id int64) (apiChangePreview, error) {
	var out apiChangePreview
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var base int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&base); err != nil {
		return out, err
	}
	current, err := loadRelease(ctx, tx, base)
	if err != nil {
		return out, err
	}
	desired, err := loadHistoricalAPIState(ctx, tx, id, current)
	if err != nil {
		return out, err
	}
	comparison, err := diffRoutes(current.Routes, desired.Routes)
	if err != nil {
		return out, err
	}
	if len(comparison.Added)+len(comparison.Changed)+len(comparison.Removed) == 0 {
		return out, releaseFault{"The release has no API changes to restore"}
	}
	selections := []apiSelection{}
	changed := make(map[string]bool, len(comparison.Added)+len(comparison.Changed))
	for _, item := range comparison.Added {
		changed[item.ID] = true
	}
	for _, item := range comparison.Changed {
		changed[item.ID] = true
	}
	for _, route := range desired.Routes {
		if !changed[route.ID] {
			continue
		}
		if err = requireResourceWith(ctx, tx.QueryRow, "releases:rollback", "api", route.ID); err != nil {
			return out, err
		}
		digest, err := draftRevision(route)
		if err != nil {
			return out, err
		}
		var revisionID string
		if err = tx.QueryRow(ctx, "SELECT id::text FROM management.api_revisions WHERE api_id=$1 AND digest=$2 ORDER BY created_at DESC LIMIT 1", route.ID, digest).Scan(&revisionID); err != nil {
			return out, err
		}
		selections = append(selections, apiSelection{APIID: route.ID, RevisionID: revisionID, Route: route})
	}
	removed := make(map[string]bool, len(comparison.Removed))
	for _, item := range comparison.Removed {
		removed[item.ID] = true
	}
	for _, route := range current.Routes {
		if !removed[route.ID] {
			continue
		}
		if err = requireResourceWith(ctx, tx.QueryRow, "releases:rollback", "api", route.ID); err != nil {
			return out, err
		}
		selections = append(selections, apiSelection{APIID: route.ID, Route: route})
	}
	out, err = s.createAPIChangeSet(ctx, tx, platform.UUID(), base, desired, selections, "rollback", nil, id, nil)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func loadHistoricalAPIState(ctx context.Context, tx pgx.Tx, id int64, current contract.Snapshot) (contract.Snapshot, error) {
	historical, err := loadRelease(ctx, tx, id)
	if err != nil {
		return historical, err
	}
	indices := make(map[string]int, len(historical.Routes))
	for i, route := range historical.Routes {
		indices[route.ID] = i
	}
	for _, route := range current.Routes {
		i, exists := indices[route.ID]
		if !exists {
			historical.Routes = append(historical.Routes, route)
			continue
		}
		if route.ConsumerVersion.State == contract.ConsumerRetired {
			historical.Routes[i] = route
		} else {
			historical.Routes[i].ConsumerVersion = route.ConsumerVersion
		}
	}
	historical.Schemas = appendCatalog(historical.Schemas, current.Schemas)
	historical.Inbound = current.Inbound
	historical.Services = current.Services
	historical.Policy = current.Policy
	return historical, nil
}

func (s *service) validateHistoricalAPIState(ctx context.Context, tx pgx.Tx, current, desired contract.Snapshot, comparison releaseComparison) error {
	if len(comparison.Added)+len(comparison.Changed)+len(comparison.Removed) == 0 {
		return releaseFault{"The release has no API changes to restore"}
	}
	if err := validateReleaseRoutes(desired.Routes, desired.Services); err != nil {
		return err
	}
	if err := validateConsumerVersionChanges(ctx, tx, current.Routes, desired.Routes); err != nil {
		return err
	}
	if err := validateChangedTaskGrants(ctx, tx, current.Routes, desired.Routes); err != nil {
		return err
	}
	return checkPublicChanges(comparison)
}
