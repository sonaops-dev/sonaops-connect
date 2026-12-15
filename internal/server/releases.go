package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type api struct {
	contract.Route
	Enabled   bool `json:"enabled"`
	Published bool `json:"published"`
}

const draftRows = `SELECT a.id::text,a.draft,g.name,u.target,a.enabled
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id
JOIN management.upstreams u ON u.id=a.upstream_id`

func collectDrafts(rows pgx.Rows) ([]api, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api, error) {
		var item api
		var id, groupName, target string
		var draft []byte
		if err := row.Scan(&id, &draft, &groupName, &target, &item.Enabled); err != nil {
			return item, err
		}
		err := json.Unmarshal(draft, &item.Route)
		item.ID, item.Group, item.Target = id, groupName, target
		return item, err
	})
}

func (s *service) apis(w http.ResponseWriter, r *http.Request) {
	active, err := s.activeRoutes(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	activeIDs := make(map[string]bool, len(active))
	for _, route := range active {
		activeIDs[route.ID] = true
	}
	rows, err := s.DB.Query(r.Context(), draftRows+" ORDER BY a.path,a.method")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := collectDrafts(rows)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if items == nil {
		items = []api{}
	}
	for i := range items {
		items[i].Published = activeIDs[items[i].ID]
	}
	platform.JSON(w, 200, items)
}

func (s *service) createAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, true) }
func (s *service) updateAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, false) }
func (s *service) enableAPI(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.apis SET enabled=$2 WHERE id=$1", "api")
}

func (s *service) saveAPI(w http.ResponseWriter, r *http.Request, create bool) {
	id := ""
	if !create {
		if id = entityID(w, r); id == "" {
			return
		}
	}
	var route contract.Route
	if !decode(w, r, &route) {
		return
	}
	route.Name = strings.TrimSpace(route.Name)
	if err := validateDraft(route); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	action := "api.updated"
	status := 200
	if create {
		action = "api.created"
		status = 201
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := saveDraft(r.Context(), tx, &route, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, action, route.ID)
	}) {
		platform.JSON(w, status, route)
	}
}

func validateDraft(route contract.Route) error {
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.UpstreamID) {
		return errors.New("Invalid group or upstream")
	}
	return contract.Validate(route)
}

func saveDraft(ctx context.Context, tx pgx.Tx, route *contract.Route, id string) error {
	route.ID, route.Group, route.Target = "", "", ""
	draft, err := json.Marshal(route)
	if err != nil {
		return err
	}
	if id == "" {
		return tx.QueryRow(ctx, `INSERT INTO management.apis(group_id,upstream_id,name,method,path,draft)
VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft).Scan(&route.ID)
	}
	route.ID = id
	return changed(tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,upstream_id=$3,name=$4,method=$5,path=$6,draft=$7 WHERE id=$1`,
		id, route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft))
}

func (s *service) activeRoutes(ctx context.Context) ([]contract.Route, error) {
	row, err := s.store.ActiveVersion(ctx)
	if err != nil {
		return nil, err
	}
	return contract.DecodeSnapshot(row.Snapshot)
}

func (s *service) publicRoutes(ctx context.Context) ([]contract.Route, error) {
	routes, err := s.activeRoutes(ctx)
	if err != nil || len(routes) == 0 {
		return routes, err
	}
	apiIDs := make([]string, 0, len(routes))
	upstreamIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		apiIDs = append(apiIDs, route.ID)
		upstreamIDs = append(upstreamIDs, route.UpstreamID)
	}
	rows, err := s.DB.Query(ctx, `SELECT route.api_id FROM unnest($1::text[],$2::text[]) route(api_id,upstream_id)
JOIN management.apis a ON a.id=route.api_id::uuid AND a.enabled
JOIN management.upstreams u ON u.id=route.upstream_id::uuid AND u.enabled`, apiIDs, upstreamIDs)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	eligible := make(map[string]bool, len(ids))
	for _, id := range ids {
		eligible[id] = true
	}
	out := make([]contract.Route, 0, len(ids))
	for _, route := range routes {
		if eligible[route.ID] {
			route.UpstreamID, route.Target, route.UpstreamMethod, route.UpstreamPath = "", "", "", ""
			route.TimeoutMS, route.RatePerMinute = 0, 0
			for i := range route.Request {
				route.Request[i].To = ""
			}
			for i := range route.Response {
				route.Response[i].From = ""
			}
			for i := range route.Errors {
				route.Errors[i].UpstreamStatus = 0
			}
			out = append(out, route)
		}
	}
	return out, nil
}

func (s *service) catalog(w http.ResponseWriter, r *http.Request) {
	routes, err := s.publicRoutes(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if routes == nil {
		routes = []contract.Route{}
	}
	platform.JSON(w, 200, routes)
}

type version struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Actor     string    `json:"actor"`
	Note      string    `json:"note"`
	Active    bool      `json:"active"`
	Count     int       `json:"route_count"`
}

func (s *service) versions(w http.ResponseWriter, r *http.Request) {
	list[version](w, r, s, `SELECT v.id,v.created_at,v.actor::text,v.note,coalesce(v.id=a.version_id,false),jsonb_array_length(CASE jsonb_typeof(v.snapshot) WHEN 'array' THEN v.snapshot ELSE v.snapshot->'routes' END)
FROM gateway.versions v CROSS JOIN gateway.active a ORDER BY v.id DESC LIMIT 100`)
}

type releaseInput struct {
	Note string `json:"note"`
}

type releaseResult struct {
	VersionID  int64 `json:"version_id"`
	Generation int64 `json:"generation"`
}

type releaseFault struct{ string }

func (f releaseFault) Error() string { return f.string }

func (s *service) publish(w http.ResponseWriter, r *http.Request) { s.release(w, r, 0) }

func (s *service) rollback(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		platform.Problem(w, 404, "Release not found")
		return
	}
	s.release(w, r, id)
}

func (s *service) validateRelease(routes []contract.Route) error {
	if len(routes) > 2000 {
		return releaseFault{"A release can contain up to 2,000 APIs"}
	}
	shapes := make(map[string]string, len(routes))
	for _, route := range routes {
		if err := validateDraft(route); err != nil || !s.targets[route.Target] {
			return releaseFault{fmt.Sprintf("API %s uses an invalid route or an unregistered upstream", route.Name)}
		}
		shape := contract.Shape(route)
		if conflicting := shapes[shape]; conflicting != "" {
			return releaseFault{fmt.Sprintf("APIs %s and %s use the same route template", route.Name, conflicting)}
		}
		shapes[shape] = route.Name
	}
	return nil
}

func (s *service) release(w http.ResponseWriter, r *http.Request, rollbackID int64) {
	var in releaseInput
	if !decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		platform.Problem(w, 400, "Release notes are too long")
		return
	}
	ctx := r.Context()
	result, err := s.setRelease(ctx, rollbackID, in.Note)
	var validation releaseFault
	if errors.As(err, &validation) {
		platform.Problem(w, 409, validation.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Redis.Publish(ctx, contract.VersionChannel, result.Generation).Err(); err != nil {
		slog.Warn("release notification failed and will be reconciled by polling", "generation", result.Generation, "error", err)
	}
	platform.JSON(w, 200, result)
}

func (s *service) setRelease(ctx context.Context, rollbackID int64, note string) (releaseResult, error) {
	var out releaseResult
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, "SELECT generation FROM gateway.active FOR UPDATE").Scan(&out.Generation); err != nil {
		return out, err
	}
	out.VersionID = rollbackID
	a := actor(ctx)
	action := "release.published"
	if rollbackID > 0 {
		var raw []byte
		err := tx.QueryRow(ctx, "SELECT snapshot FROM gateway.versions WHERE id=$1", rollbackID).Scan(&raw)
		if err != nil {
			return out, err
		}
		routes, err := contract.DecodeSnapshot(raw)
		if err != nil {
			return out, err
		}
		if err := s.validateRelease(routes); err != nil {
			return out, err
		}
		action = "release.rolled_back"
	} else {
		rows, err := tx.Query(ctx, draftRows+" WHERE a.enabled AND u.enabled ORDER BY a.path,a.method LIMIT 2001")
		if err != nil {
			return out, err
		}
		drafts, err := collectDrafts(rows)
		if err != nil {
			return out, err
		}
		routes := make([]contract.Route, 0, len(drafts))
		for _, draft := range drafts {
			routes = append(routes, draft.Route)
		}
		if err := s.validateRelease(routes); err != nil {
			return out, err
		}
		raw, err := contract.EncodeSnapshot(routes)
		if err != nil {
			return out, err
		}
		if err := tx.QueryRow(ctx, "INSERT INTO gateway.versions(snapshot,actor,note) VALUES($1,$2,$3) RETURNING id", raw, a.ID, note).
			Scan(&out.VersionID); err != nil {
			return out, err
		}
	}
	if err := tx.QueryRow(ctx, "UPDATE gateway.active SET version_id=$1,generation=generation+1 RETURNING generation", out.VersionID).
		Scan(&out.Generation); err != nil {
		return out, err
	}
	subject := strconv.FormatInt(out.VersionID, 10)
	if rollbackID > 0 && note != "" {
		subject += " " + note
	}
	if err := audit(ctx, tx, action, subject); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}
