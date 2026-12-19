package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type dependencyQuery struct {
	Kind     string `json:"kind"`
	ID       string `json:"id,omitempty"`
	Revision string `json:"revision,omitempty"`
	Search   string `json:"search,omitempty"`
	After    string `json:"after,omitempty"`
	Base     int64  `json:"base_version,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}
type dependencyNode struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Revision string `json:"revision"`
}
type dependentAPI struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Method   string           `json:"method"`
	Path     string           `json:"path"`
	Upstream *dependencyNode  `json:"upstream,omitempty"`
	Schemas  []dependencyNode `json:"schemas"`
}
type dependentApp struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Granted  bool       `json:"granted"`
	LastCall *time.Time `json:"last_call,omitempty"`
	Outcome  string     `json:"outcome,omitempty"`
}
type dependencyReport struct {
	Base         int64          `json:"base_version"`
	APIs         []dependentAPI `json:"apis"`
	Applications []dependentApp `json:"applications"`
	ActivityFrom *time.Time     `json:"activity_from,omitempty"`
	Next         string         `json:"next,omitempty"`
}

func (s *service) dependenciesHTTP(w http.ResponseWriter, r *http.Request) {
	p, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		platform.Problem(w, 400, "Invalid filters")
		return
	}
	for k, v := range p {
		switch k {
		case "kind", "id", "revision", "search", "after", "base_version", "limit":
		default:
			platform.Problem(w, 400, "Unknown filter")
			return
		}
		if len(v) != 1 || v[0] == "" {
			platform.Problem(w, 400, "Invalid filters")
			return
		}
	}
	q := dependencyQuery{Kind: p.Get("kind"), ID: p.Get("id"), Revision: p.Get("revision"), Search: p.Get("search"), After: p.Get("after")}
	q.Limit, err = positiveFilter(p.Get("limit"), 50, 10)
	if err == nil && p.Has("base_version") {
		q.Base, err = strconv.ParseInt(p.Get("base_version"), 10, 64)
	}
	if err != nil {
		platform.Problem(w, 400, "Invalid page")
		return
	}
	out, err := s.readDependencies(r.Context(), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, out)
}

// Filter before graph traversal and before calculating continuations. A restricted
// reader never sees the identity or count of omitted neighbours.
func (s *service) readDependencies(ctx context.Context, q dependencyQuery) (dependencyReport, error) {
	out := dependencyReport{APIs: []dependentAPI{}, Applications: []dependentApp{}}
	if q.Limit == 0 {
		q.Limit = 10
	}
	scope := map[string]string{"global": "apis:read", "api": "apis:read", "upstream": "upstreams:read", "schema": "schemas:read"}[q.Kind]
	if scope == "" || (q.Kind == "global" && q.ID != "") || (q.Kind != "global" && !platform.IsUUID(q.ID)) || len(q.Search) > 200 || q.Limit < 1 || q.Limit > 50 || q.Base < 0 ||
		(q.After != "" && (!platform.IsUUID(q.After) || q.Base == 0)) || (q.Kind == "schema") != (q.Revision != "") {
		return out, bundleInputError("Invalid dependency query")
	}
	admin := actor(ctx).Role == "admin"
	if !admin && !hasManagementScopes(ctx, "apis:read", scope) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if q.Kind != "global" {
		if err = requireResourceWith(ctx, tx.QueryRow, scope, q.Kind, q.ID); err != nil {
			return out, err
		}
	}
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&out.Base); err != nil {
		return out, err
	}
	if q.Base != 0 && q.Base != out.Base {
		return out, releaseFault{"Published version changed. Refresh dependencies."}
	}
	snap, err := loadRelease(ctx, tx, out.Base)
	if err != nil {
		return out, err
	}
	permissions := map[resourcePermission]bool{}
	if !admin {
		rows, e := tx.Query(ctx, `SELECT scope,resource_kind,resource_id::text FROM management.resource_permissions
 WHERE actor_type=$1 AND actor_key=$2 AND scope IN ('apis:read','logs:read','upstreams:read','schemas:read')`, managementAccess(ctx).ActorType(), actor(ctx).ID)
		if e != nil {
			return out, e
		}
		var perm resourcePermission
		_, e = pgx.ForEachRow(rows, []any{&perm.Scope, &perm.Kind, &perm.ID}, func() error { permissions[perm] = true; return nil })
		if e != nil {
			return out, e
		}
	}
	can := func(scope, kind, id string) bool {
		return admin || hasManagementScopes(ctx, scope) && permissions[resourcePermission{scope, kind, id}]
	}
	schemaIDs := map[string]string{}
	if admin || hasManagementScopes(ctx, "schemas:read") {
		rows, e := tx.Query(ctx, "SELECT key,id::text FROM management.schemas")
		if e != nil {
			return out, e
		}
		var key, id string
		_, e = pgx.ForEachRow(rows, []any{&key, &id}, func() error {
			if can("schemas:read", "schema", id) {
				schemaIDs[key] = id
			}
			return nil
		})
		if e != nil {
			return out, e
		}
	}
	upstreams := map[string]*dependencyNode{}
	for _, u := range snap.Upstreams {
		if can("upstreams:read", "upstream", u.ID) {
			upstreams[u.ID] = &dependencyNode{u.ID, u.Identifier, u.Revision}
		}
	}
	if q.Kind == "schema" {
		if err = (contract.SchemaReference{Key: "schema", Revision: q.Revision}).Validate(); err != nil {
			return out, bundleInputError("Invalid revision")
		}
	}
	term := strings.ToLower(strings.TrimSpace(q.Search))
	appMatches := map[string]bool{}
	if q.Kind == "global" && term != "" && (admin || hasManagementScopes(ctx, "applications:read")) {
		rows, e := tx.Query(ctx, `SELECT DISTINCT g.api_id::text FROM management.application_apis g
 JOIN management.applications a ON a.id=g.application_id
 WHERE strpos(lower(a.name||' '||a.id::text),$1)>0 AND ($2 OR EXISTS (
 SELECT FROM management.resource_permissions p WHERE p.actor_type=$3 AND p.actor_key=$4
 AND p.scope='applications:read' AND p.resource_kind='application' AND p.resource_id=a.id))`,
			term, admin, managementAccess(ctx).ActorType(), actor(ctx).ID)
		if e != nil {
			return out, e
		}
		var id string
		if _, e = pgx.ForEachRow(rows, []any{&id}, func() error { appMatches[id] = true; return nil }); e != nil {
			return out, e
		}
	}
	for _, r := range snap.Routes {
		if !can("apis:read", "api", r.ID) {
			continue
		}
		if q.Kind == "api" {
			if r.ID != q.ID {
				continue
			}
		} else if r.ID <= q.After || q.Kind == "upstream" && r.UpstreamID != q.ID {
			continue
		}
		schemas, match, e := dependencySchemas(r, snap.Schemas, schemaIDs, q)
		if e != nil {
			return out, e
		}
		if !match {
			continue
		}
		if q.Kind != "api" && !strings.Contains(strings.ToLower(r.ID+" "+r.Name+" "+r.Method+" "+r.Path), term) {
			if q.Kind != "global" || !(appMatches[r.ID] || nodeMatch(upstreams[r.UpstreamID], schemas, term)) {
				continue
			}
		}
		if len(out.APIs) == q.Limit {
			out.Next = out.APIs[q.Limit-1].ID
			break
		}
		out.APIs = append(out.APIs, dependentAPI{r.ID, r.Name, r.Method, r.Path, upstreams[r.UpstreamID], schemas})
	}
	if q.Kind == "api" {
		if len(out.APIs) == 0 {
			return out, pgx.ErrNoRows
		}
		if admin || hasManagementScopes(ctx, "applications:read") {
			if err = out.readApps(ctx, tx, q, can("logs:read", "api", q.ID)); err != nil {
				return out, err
			}
		}
	}
	return out, tx.Commit(ctx)
}

func nodeMatch(upstream *dependencyNode, schemas []dependencyNode, term string) bool {
	matches := func(n dependencyNode) bool {
		return strings.Contains(strings.ToLower(n.ID+" "+n.Key+" "+n.Revision), term)
	}
	if upstream != nil && matches(*upstream) {
		return true
	}
	for _, node := range schemas {
		if matches(node) {
			return true
		}
	}
	return false
}

func dependencySchemas(r contract.Route, catalog []contract.SchemaRevision, ids map[string]string, q dependencyQuery) ([]dependencyNode, bool, error) {
	closure, err := contract.SchemaClosure([]contract.Route{r}, catalog)
	if err != nil {
		return nil, false, err
	}
	nodes := []dependencyNode{}
	match := q.Kind != "schema"
	for _, ref := range closure {
		if id := ids[ref.Key]; id != "" {
			nodes = append(nodes, dependencyNode{id, ref.Key, ref.Revision})
			if q.ID == id && q.Revision == ref.Revision {
				match = true
			}
		}
	}
	return nodes, match, nil
}

func (out *dependencyReport) readApps(ctx context.Context, tx pgx.Tx, q dependencyQuery, logs bool) error {
	if logs {
		from := time.Now().UTC().Add(-7 * 24 * time.Hour)
		out.ActivityFrom = &from
	}
	rows, err := tx.Query(ctx, `
 WITH visible AS MATERIALIZED (
 SELECT a.id,a.name FROM management.applications a
 WHERE a.id::text > $1 AND strpos(lower(a.name),lower($2))>0 AND
 ($3 OR EXISTS (SELECT FROM management.resource_permissions p
 WHERE p.actor_type=$4 AND p.actor_key=$5 AND p.scope='applications:read'
 AND p.resource_kind='application' AND p.resource_id=a.id))
 )
 SELECT a.id::text,a.name,g.api_id IS NOT NULL,c.occurred_at,coalesce(c.outcome,'')
 FROM visible a LEFT JOIN management.application_apis g
 ON g.application_id=a.id AND g.api_id=$6::uuid
 LEFT JOIN LATERAL (
 SELECT occurred_at,outcome FROM audit.calls WHERE api_id=$6::uuid::text
 AND app_id=a.id::text AND occurred_at >= $7 AND occurred_at < now()
 ORDER BY occurred_at DESC,id DESC LIMIT 1
 ) c ON true
 WHERE g.api_id IS NOT NULL OR c.occurred_at IS NOT NULL
 ORDER BY a.id LIMIT $8`, q.After, strings.TrimSpace(q.Search), actor(ctx).Role == "admin", managementAccess(ctx).ActorType(), actor(ctx).ID, q.ID, out.ActivityFrom, q.Limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Applications) == q.Limit {
			out.Next = out.Applications[q.Limit-1].ID
			break
		}
		var app dependentApp
		if err = rows.Scan(&app.ID, &app.Name, &app.Granted, &app.LastCall, &app.Outcome); err != nil {
			return err
		}
		out.Applications = append(out.Applications, app)
	}
	return rows.Err()
}
