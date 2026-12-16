package server

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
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
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	snapshot, err := loadRelease(ctx, tx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ids := make([]string, 0, len(snapshot.Routes))
	for _, route := range snapshot.Routes {
		ids = append(ids, route.ID)
	}
	rows, err := tx.Query(ctx, "SELECT id::text,key FROM management.apis WHERE id::text=ANY($1)", ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	keys, err := collectResourceKeys(rows)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var allowed map[string]bool
	if actor(ctx).Role != "admin" {
		allowed, err = s.allowedResourceIDs(ctx, "bundles:export", "api")
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	out := make([]releasedAPI, 0, len(keys))
	for _, route := range snapshot.Routes {
		if actor(ctx).Role != "admin" && !allowed[route.ID] {
			continue
		}
		if key := keys[route.ID]; key != "" {
			out = append(out, releasedAPI{Key: key, Name: route.Name, Method: route.Method, Path: route.Path})
		}
	}
	if err := tx.Commit(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, http.StatusOK, out)
}
