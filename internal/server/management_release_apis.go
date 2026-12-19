package server

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type releasedAPI struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

func (s *service) releaseAPIs(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		platform.Problem(w, http.StatusNotFound, "Release not found")
		return
	}
	out, err := s.listReleaseAPIs(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) listReleaseAPIs(ctx context.Context, id int64) ([]releasedAPI, error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	queries := store.New(tx)
	exists, err := queries.ReleaseExists(ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, pgx.ErrNoRows
	}
	a := actor(ctx)
	rows, err := queries.ListExportableReleaseAPIs(ctx, store.ListExportableReleaseAPIsParams{
		VersionID: id, CanExportAll: a.Role == "admin", ActorType: managementAccess(ctx).ActorType(), ActorKey: a.ID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]releasedAPI, 0, len(rows))
	for _, row := range rows {
		out = append(out, releasedAPI(row))
	}
	return out, tx.Commit(ctx)
}
