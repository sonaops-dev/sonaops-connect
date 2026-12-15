package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
	"github.com/sonaops/sonaops-openapi/internal/platform/store"
)

type api struct {
	contract.Route
	Enabled   bool `json:"enabled"`
	Published bool `json:"published"`
}

const draftRows = `SELECT a.id::text,a.draft,g.name,a.enabled
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id
JOIN management.upstreams u ON u.id=a.upstream_id`

func collectDrafts(rows pgx.Rows) ([]api, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api, error) {
		var item api
		var id, groupName string
		var draft []byte
		if err := row.Scan(&id, &draft, &groupName, &item.Enabled); err != nil {
			return item, err
		}
		err := json.Unmarshal(draft, &item.Route)
		item.ID, item.Group = id, groupName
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
	route.ID, route.Group = "", ""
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
	if !row.VersionID.Valid {
		return nil, nil
	}
	snapshot, err := contract.DecodeSnapshot(row.Snapshot)
	return snapshot.Routes, err
}

func (s *service) publicRoutes(ctx context.Context, developerID string) ([]contract.Route, error) {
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
JOIN management.upstreams u ON u.id=route.upstream_id::uuid AND u.enabled
JOIN management.developer_api_permissions p ON p.developer_id=$3 AND p.api_id=a.id
JOIN management.developers d ON d.id=p.developer_id AND d.enabled`, apiIDs, upstreamIDs, developerID)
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
			route.UpstreamID, route.UpstreamMethod, route.UpstreamPath = "", "", ""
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
	routes, err := s.publicRoutes(r.Context(), actor(r.Context()).DeveloperID)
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
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	Actor         string    `json:"actor"`
	Note          string    `json:"note"`
	Active        bool      `json:"active"`
	Count         int       `json:"route_count"`
	UpstreamCount int       `json:"upstream_count"`
}

func (s *service) versions(w http.ResponseWriter, r *http.Request) {
	list[version](w, r, s, `SELECT v.id,v.created_at,v.actor::text,v.note,coalesce(v.id=a.version_id,false),
CASE WHEN jsonb_typeof(v.snapshot->'payload'->'routes')='array' THEN jsonb_array_length(v.snapshot->'payload'->'routes') ELSE 0 END,
CASE WHEN jsonb_typeof(v.snapshot->'payload'->'upstreams')='array' THEN jsonb_array_length(v.snapshot->'payload'->'upstreams') ELSE 0 END
FROM gateway.versions v CROSS JOIN gateway.active a ORDER BY v.id DESC LIMIT 100`)
}

type releaseInput struct {
	Note      string `json:"note"`
	VersionID int64  `json:"version_id,omitempty"`
}

type releaseResult struct {
	VersionID  int64 `json:"version_id"`
	Generation int64 `json:"generation"`
}

type releaseFault struct{ string }

func (f releaseFault) Error() string { return f.string }

func (s *service) publish(w http.ResponseWriter, r *http.Request) { s.release(w, r, "", false, 0) }
func (s *service) publishUpstream(w http.ResponseWriter, r *http.Request) {
	s.upstreamRelease(w, r, false)
}
func (s *service) rollbackUpstream(w http.ResponseWriter, r *http.Request) {
	s.upstreamRelease(w, r, true)
}

func (s *service) upstreamRelease(w http.ResponseWriter, r *http.Request, rollback bool) {
	if id := entityID(w, r); id != "" {
		s.release(w, r, id, rollback, 0)
	}
}

func (s *service) rollback(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		platform.Problem(w, 404, "Release not found")
		return
	}
	s.release(w, r, "", true, id)
}

func (s *service) release(w http.ResponseWriter, r *http.Request, upstreamID string, rollback bool, versionID int64) {
	var in releaseInput
	if !decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		platform.Problem(w, 400, "Release notes are too long")
		return
	}
	if upstreamID != "" && rollback {
		versionID = in.VersionID
	}
	if rollback && versionID < 1 {
		platform.Problem(w, 400, "Select a release to restore")
		return
	}
	ctx := r.Context()
	result, err := s.setRelease(ctx, upstreamID, versionID, in.Note)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.notifyRelease(ctx, result)
	platform.JSON(w, 200, result)
}

func (s *service) notifyRelease(ctx context.Context, result releaseResult) {
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.Redis.Publish(notifyCtx, contract.VersionChannel, result.Generation).Err(); err != nil {
		slog.Warn("release notification failed and will be reconciled by polling", "generation", result.Generation, "error", err)
	}
}

func loadRelease(ctx context.Context, tx pgx.Tx, id int64) (contract.Snapshot, error) {
	if id == 0 {
		return contract.Snapshot{Policy: contract.DefaultRuntimePolicy()}, nil
	}
	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT snapshot FROM gateway.versions WHERE id=$1", id).Scan(&raw); err != nil {
		return contract.Snapshot{}, err
	}
	return contract.DecodeSnapshot(raw)
}

func (s *service) setRelease(ctx context.Context, upstreamID string, rollbackID int64, note string) (releaseResult, error) {
	var out releaseResult
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var currentID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&currentID); err != nil {
		return out, err
	}
	var snapshot contract.Snapshot
	action, subject := "release.published", ""
	if upstreamID == "" && rollbackID > 0 {
		// Restore routes and upstreams while keeping the current operating policy.
		// A bad payload can still be repaired when its policy projection is valid.
		snapshot, err = loadRelease(ctx, tx, rollbackID)
		if err == nil {
			_, snapshot.Policy, err = platform.ReadOperatingPolicy(ctx, store.New(tx))
			if err != nil {
				// After policy corruption, reuse the service's last verified policy so
				// the rollback can repair the active release as well as the routes.
				if policy, ok := s.policy.Current(); ok {
					snapshot.Policy, err = policy, nil
				}
			}
		}
		action = "release.rolled_back"
	} else {
		snapshot, err = loadRelease(ctx, tx, currentID)
		if err != nil {
			return out, err
		}
		if upstreamID == "" {
			snapshot.Routes, err = publishableRoutes(ctx, tx)
		} else {
			err = s.replaceUpstream(ctx, tx, &snapshot, upstreamID, rollbackID)
			action, subject = "upstream.published", upstreamID
			if rollbackID > 0 {
				action = "upstream.rolled_back"
			}
		}
	}
	if err != nil {
		return out, err
	}
	if err := validateReleaseRoutes(snapshot.Routes, snapshot.Upstreams); err != nil {
		return out, err
	}
	if err := persistRelease(ctx, tx, snapshot, note, action, subject, &out); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func persistRelease(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, note, action, subject string, out *releaseResult) error {
	raw, err := contract.EncodeSnapshot(snapshot)
	if err != nil {
		return releaseFault{err.Error()}
	}
	if err := tx.QueryRow(ctx, "INSERT INTO gateway.versions(snapshot,actor,note) VALUES($1,$2,$3) RETURNING id", raw, actor(ctx).ID, note).
		Scan(&out.VersionID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "UPDATE gateway.active SET version_id=$1,generation=generation+1 RETURNING generation", out.VersionID).
		Scan(&out.Generation); err != nil {
		return err
	}
	if subject == "" {
		subject = strconv.FormatInt(out.VersionID, 10)
	} else {
		subject += "/" + strconv.FormatInt(out.VersionID, 10)
	}
	if err := audit(ctx, tx, action, subject); err != nil {
		return err
	}
	return nil
}

func publishableRoutes(ctx context.Context, tx pgx.Tx) ([]contract.Route, error) {
	// Release API drafts against published upstreams only. Using the live API
	// and upstream switches here preserves the existing behavior of the batch
	// publish operation: disabled API drafts are omitted.
	rows, err := tx.Query(ctx, draftRows+" WHERE a.enabled AND u.enabled ORDER BY a.path,a.method LIMIT 2001")
	if err != nil {
		return nil, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return nil, err
	}
	routes := make([]contract.Route, 0, len(drafts))
	for _, draft := range drafts {
		routes = append(routes, draft.Route)
	}
	return routes, nil
}

func validateReleaseRoutes(routes []contract.Route, upstreams []contract.Upstream) error {
	if len(routes) > 2000 {
		return releaseFault{"A release can contain up to 2,000 APIs"}
	}
	published := make(map[string]bool, len(upstreams))
	for _, upstream := range upstreams {
		published[upstream.ID] = true
	}
	shapes := make(map[string]string, len(routes))
	for _, route := range routes {
		if err := validateDraft(route); err != nil {
			return releaseFault{fmt.Sprintf("API %s uses an invalid route", route.Name)}
		}
		if !published[route.UpstreamID] {
			return releaseFault{fmt.Sprintf("Publish the upstream for API %s first", route.Name)}
		}
		shape := contract.Shape(route)
		if conflicting := shapes[shape]; conflicting != "" {
			return releaseFault{fmt.Sprintf("APIs %s and %s use the same route template", route.Name, conflicting)}
		}
		shapes[shape] = route.Name
	}
	return nil
}

func (s *service) replaceUpstream(ctx context.Context, tx pgx.Tx, snapshot *contract.Snapshot, id string, rollbackID int64) error {
	upstream, err := loadUpstreamDraft(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if rollbackID > 0 {
		previous, err := loadRelease(ctx, tx, rollbackID)
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(previous.Upstreams, func(item contract.Upstream) bool { return item.ID == id })
		if idx < 0 {
			return releaseFault{"This release has no configuration for the upstream"}
		}
		upstream = previous.Upstreams[idx]
	}
	var hasKey bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM management.upstream_credentials WHERE upstream_id=$1 AND state='active')", id).
		Scan(&hasKey); err != nil {
		return err
	}
	if !hasKey {
		return releaseFault{"Activate an upstream identity key before publishing"}
	}
	if err := s.validateUpstreamPolicy(ctx, upstream); err != nil {
		return err
	}
	idx := slices.IndexFunc(snapshot.Upstreams, func(item contract.Upstream) bool { return item.ID == id })
	if idx >= 0 {
		snapshot.Upstreams[idx] = upstream
	} else {
		snapshot.Upstreams = append(snapshot.Upstreams, upstream)
		slices.SortFunc(snapshot.Upstreams, func(a, b contract.Upstream) int { return strings.Compare(a.ID, b.ID) })
	}
	return nil
}
