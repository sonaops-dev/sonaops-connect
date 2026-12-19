package server

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

var inventoryScopes = []string{"apis:read", "logs:read", "developers:read", "applications:read"}
var inventoryReasons = []string{"unassigned", "unobserved", "no_success", "idle", "failing", "developer_disabled", "application_disabled", "api_disabled", "deprecated", "retired", "unpublished"}

type inventoryQuery struct {
	Days      int    `json:"days,omitempty"`
	Search    string `json:"search,omitempty"`
	Reason    string `json:"reason,omitempty"`
	After     string `json:"after,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	ProductID string `json:"product_id,omitempty" jsonschema:"Restrict the inventory to this product UUID; requires products:read for the product"`
}
type inventoryRow struct {
	Key           string     `json:"key"`
	APIID         string     `json:"api_id"`
	APIName       string     `json:"api_name"`
	DeveloperID   string     `json:"developer_id"`
	Developer     string     `json:"developer"`
	ApplicationID string     `json:"application_id"`
	Application   string     `json:"application"`
	Since         time.Time  `json:"since"`
	Last          *time.Time `json:"last_call"`
	Success       *time.Time `json:"last_success"`
	Recent        int64      `json:"recent_calls"`
	Reasons       []string   `json:"reasons"`
}
type inventoryReport struct {
	To   time.Time      `json:"to"`
	From time.Time      `json:"from"`
	Rows []inventoryRow `json:"rows"`
	Next string         `json:"next,omitempty"`
}

func (s *service) inventoryHTTP(w http.ResponseWriter, r *http.Request) {
	p, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		platform.Problem(w, 400, "Invalid inventory query")
		return
	}
	for k, v := range p {
		if len(v) != 1 || v[0] == "" || !slices.Contains([]string{"days", "search", "reason", "after", "limit", "product_id"}, k) {
			platform.Problem(w, 400, "Invalid inventory query")
			return
		}
	}
	days, de := positiveFilter(p.Get("days"), 90, 30)
	limit, le := positiveFilter(p.Get("limit"), 100, 25)
	if de != nil || le != nil {
		platform.Problem(w, 400, "Invalid inventory window or page size")
		return
	}
	report, err := s.readInventory(r.Context(), inventoryQuery{
		Days: days, Search: p.Get("search"), Reason: p.Get("reason"), After: p.Get("after"), Limit: limit, ProductID: p.Get("product_id"),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, report)
}

func (s *service) readInventory(ctx context.Context, q inventoryQuery) (inventoryReport, error) {
	out := inventoryReport{Rows: []inventoryRow{}}
	admin := actor(ctx).Role == "admin"
	if !admin && !hasManagementScopes(ctx, inventoryScopes...) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	if q.ProductID != "" {
		if !platform.IsUUID(q.ProductID) {
			return out, bundleInputError("Invalid product ID")
		}
		if !admin && !hasManagementScopes(ctx, "products:read") {
			return out, &pgconn.PgError{Code: "42501"}
		}
	}
	if q.Days == 0 {
		q.Days = 30
	}
	if q.Limit == 0 {
		q.Limit = 25
	}
	if !slices.Contains([]int{7, 30, 60, 90}, q.Days) || len(q.Search) > 200 || q.Limit < 1 || q.Limit > 100 || q.Reason != "" && !slices.Contains(inventoryReasons, q.Reason) {
		return out, bundleInputError("Invalid inventory filters")
	}
	if q.After != "" {
		parts := strings.Split(q.After, "/")
		if len(parts) != 3 || !platform.IsUUID(parts[0]) || !platform.IsUUID(parts[1]) || parts[2] != "" && !platform.IsUUID(parts[2]) {
			return out, bundleInputError("Invalid inventory cursor")
		}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if q.ProductID != "" {
		if err = requireResourceWith(ctx, tx.QueryRow, "products:read", "product", q.ProductID); err != nil {
			return out, err
		}
	}
	var base int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0),now() FROM gateway.active").Scan(&base, &out.To); err != nil {
		return out, err
	}
	out.From = out.To.Add(-time.Duration(q.Days) * 24 * time.Hour)
	snap, err := loadRelease(ctx, tx, base)
	if err != nil {
		return out, err
	}
	type published struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		State     string `json:"state"`
		ProductID string `json:"product_id"`
	}
	routes := make([]published, 0, len(snap.Routes))
	for _, route := range snap.Routes {
		p := published{ID: route.ID, Name: route.Name, ProductID: route.ProductID}
		if route.ConsumerVersion != nil {
			p.State = route.ConsumerVersion.State
		}
		routes = append(routes, p)
	}
	rows, err := tx.Query(ctx, inventorySQL, managementAccess(ctx).ActorType(), actor(ctx).ID, admin, routes,
		q.After, strings.TrimSpace(q.Search), out.From, q.Reason, q.Limit+1, q.ProductID)
	if err != nil {
		return out, err
	}
	out.Rows, err = pgx.CollectRows(rows, pgx.RowToStructByPos[inventoryRow])
	if err != nil {
		return out, err
	}
	if len(out.Rows) > q.Limit {
		out.Rows = out.Rows[:q.Limit]
		out.Next = out.Rows[q.Limit-1].Key
	}
	return out, nil
}

// Join only visible assignments. A developer grant without a matching row
// means no visible assignment and cannot disclose the existence of hidden apps.
const inventorySQL = `
WITH permissions AS MATERIALIZED (
 SELECT scope,resource_kind,resource_id FROM management.resource_permissions
 WHERE actor_type=$1 AND actor_key=$2
), assignments AS (
 SELECT link.api_id,link.developer_id,a.id,a.name,a.enabled,link.assigned_at
 FROM management.application_apis link JOIN management.applications a ON a.id=link.application_id
 WHERE $3 OR EXISTS(SELECT FROM permissions p WHERE p.scope='applications:read' AND p.resource_kind='application' AND p.resource_id=a.id)
), visible AS (
 SELECT concat(api.id,'/',d.id,'/',a.id) AS key,api.id::text api_id,coalesce(r.name,api.name) api_name,
 d.id::text developer_id,d.name developer,a.id::text app_id,a.name app,
 greatest(g.granted_at,a.assigned_at) AS since,d.enabled dev_enabled,a.enabled app_enabled,
 api.enabled api_enabled,r.id IS NULL unpublished,r.state,
 (api.consumer_retired_at IS NOT NULL OR api.consumer_sunset_at<=now()) retired
 FROM management.developer_api_permissions g
 JOIN management.apis api ON api.id=g.api_id
 JOIN management.api_groups draft_group ON draft_group.id=api.group_id
 JOIN management.developers d ON d.id=g.developer_id
 LEFT JOIN assignments a ON a.api_id=g.api_id AND a.developer_id=g.developer_id
 LEFT JOIN jsonb_to_recordset($4::jsonb) r(id uuid,name text,state text,product_id uuid) ON r.id=api.id
 WHERE ($10='' OR coalesce(r.product_id,draft_group.product_id)=nullif($10,'')::uuid)
 AND ($3 OR (
 EXISTS(SELECT FROM permissions p WHERE p.scope='apis:read' AND p.resource_kind='api' AND p.resource_id=api.id)
 AND EXISTS(SELECT FROM permissions p WHERE p.scope='logs:read' AND p.resource_kind='api' AND p.resource_id=api.id)
 AND EXISTS(SELECT FROM permissions p WHERE p.scope='developers:read' AND p.resource_kind='developer' AND p.resource_id=d.id)))
), assessed AS (
 SELECT v.*,c.last_call,c.last_success,c.recent,
 array_remove(ARRAY[
 CASE WHEN app_id IS NULL THEN 'unassigned' END,
 CASE WHEN app_id IS NOT NULL AND last_call IS NULL THEN 'unobserved' END,
 CASE WHEN last_call IS NOT NULL AND last_success IS NULL THEN 'no_success' END,
 CASE WHEN app_id IS NOT NULL AND since<=$7 AND last_call<$7 THEN 'idle' END,
 CASE WHEN c.last_three_failed THEN 'failing' END,
 CASE WHEN NOT dev_enabled THEN 'developer_disabled' END,
 CASE WHEN NOT app_enabled THEN 'application_disabled' END,
 CASE WHEN NOT api_enabled THEN 'api_disabled' END,
 CASE WHEN state='deprecated' THEN 'deprecated' END,
 CASE WHEN state='retired' OR retired THEN 'retired' END,
 CASE WHEN unpublished THEN 'unpublished' END
 ],NULL) reasons
 FROM visible v CROSS JOIN LATERAL (
 SELECT max(occurred_at) last_call,max(occurred_at) FILTER(WHERE category='success') last_success,
 count(*) FILTER(WHERE occurred_at>=$7) recent,
 count(*) FILTER(WHERE n<=3 AND occurred_at>=$7 AND category IN ('errors','rejected'))=3 last_three_failed
 FROM (SELECT occurred_at,audit.call_category(outcome,termination_reason) category,
 row_number() OVER(ORDER BY occurred_at DESC,id DESC) n
 FROM audit.calls c WHERE c.app_id=v.app_id AND c.api_id=v.api_id AND occurred_at>=v.since AND occurred_at<now()) samples
 ) c
 WHERE v.key>$5 AND ($6='' OR strpos(lower(concat_ws(' ',key,api_name,developer,app)),lower($6))>0)
)
SELECT key,api_id,api_name,developer_id,developer,coalesce(app_id,''),coalesce(app,''),since,last_call,last_success,recent,reasons
FROM assessed WHERE $8='' OR $8=ANY(reasons)
ORDER BY key LIMIT $9`
