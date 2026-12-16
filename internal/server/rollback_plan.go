package server

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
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
	desired, err := loadRelease(ctx, tx, id)
	if err != nil {
		return out, err
	}
	desired.Policy = current.Policy
	selections := []apiSelection{}
	selected := map[string]bool{}
	for _, route := range desired.Routes {
		if err = s.requireResource(ctx, "releases:rollback", "api", route.ID); err != nil {
			return out, err
		}
		selected[route.ID] = true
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
	for _, route := range current.Routes {
		if selected[route.ID] {
			continue
		}
		if err = s.requireResource(ctx, "releases:rollback", "api", route.ID); err != nil {
			return out, err
		}
		selections = append(selections, apiSelection{APIID: route.ID, Route: route})
	}
	out, err = s.createAPIChangeSet(ctx, tx, platform.UUID(), base, desired, selections, "rollback", nil)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}
