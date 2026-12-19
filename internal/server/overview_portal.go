package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
)

type overviewApp struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Enabled        bool       `json:"enabled"`
	HasCredentials bool       `json:"has_credentials"`
	APIs           int        `json:"apis"`
	APIIDs         []string   `json:"api_ids"`
	Total          int64      `json:"total"`
	Success        int64      `json:"success"`
	LastCallAt     *time.Time `json:"last_call_at"`
	FirstSuccessAt *time.Time `json:"first_success_at"`
}

type overviewFailure struct {
	OccurredAt        time.Time `json:"occurred_at"`
	ApplicationID     string    `json:"application_id"`
	ApplicationName   string    `json:"application_name"`
	APIID             string    `json:"api_id"`
	APIName           string    `json:"api_name"`
	Method            string    `json:"method"`
	Status            int       `json:"status"`
	Code              string    `json:"code"`
	TerminationReason string    `json:"termination_reason"`
	Outcome           string    `json:"outcome"`
	Category          string    `json:"category"`
	RequestID         string    `json:"request_id"`
}

type portalOverview struct {
	overviewTraffic
	APIs           int               `json:"apis"`
	Applications   []overviewApp     `json:"applications"`
	FirstSuccessAt *time.Time        `json:"first_success_at"`
	TopAPIs        []overviewAPI     `json:"top_apis"`
	RecentFailures []overviewFailure `json:"recent_failures"`
}

func (s *service) portalOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	owner := actor(ctx)
	if owner.Role != "developer" || owner.DeveloperID == "" {
		platform.Problem(w, http.StatusForbidden, "Access denied")
		return
	}
	window, ok := parseOverviewWindow(r, time.Now())
	query := r.URL.Query()
	selected := query.Get("application_id")
	if !ok || len(query["application_id"]) > 1 || (selected != "" && !platform.IsUUID(selected)) {
		platform.Problem(w, http.StatusBadRequest, "Invalid overview filters")
		return
	}

	// Resolve ownership, the published public contract, grants, and activity
	// against one snapshot. No management draft can supply a portal API name.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	publicAPIs, err := catalog.PublicContracts(ctx, tx, owner.DeveloperID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	visible := make([]overviewRoute, 0, len(publicAPIs))
	ids := make([]string, 0, len(publicAPIs))
	for _, route := range publicAPIs {
		visible = append(visible, overviewRoute{route.ID, route.Name, route.Method, route.Path})
		ids = append(ids, route.ID)
	}
	out := portalOverview{
		overviewTraffic: window.traffic(),
		APIs:            len(publicAPIs),
		TopAPIs:         []overviewAPI{},
		RecentFailures:  []overviewFailure{},
	}
	err = tx.QueryRow(ctx, overviewApplicationsSQL, owner.DeveloperID, ids, window.to).Scan(&out.Applications)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	found := selected == ""
	for i := range out.Applications {
		app := &out.Applications[i]
		app.APIs = len(app.APIIDs)
		if selected != "" && app.ID != selected {
			continue
		}
		if selected != "" {
			found = true
			out.APIs = app.APIs
		}
		if app.FirstSuccessAt != nil && (out.FirstSuccessAt == nil || app.FirstSuccessAt.Before(*out.FirstSuccessAt)) {
			out.FirstSuccessAt = app.FirstSuccessAt
		}
	}
	if !found {
		platform.Problem(w, http.StatusNotFound, "Application not found")
		return
	}
	type counts struct {
		Total   int64 `json:"total"`
		Success int64 `json:"success"`
	}
	var traffic map[string]counts
	err = tx.QueryRow(ctx, overviewPortalSQL, window.from, window.to, window.step, owner.DeveloperID, visible, selected, window.previousFrom()).
		Scan(&out.overviewStats, &out.Previous, &out.Buckets, &out.TopAPIs, &out.RecentFailures, &traffic)
	if err != nil {
		out.unavailable(ctx, "traffic", err)
	} else {
		for i := range out.Applications {
			app := &out.Applications[i]
			app.Total = traffic[app.ID].Total
			app.Success = traffic[app.ID].Success
		}
	}
	platform.JSON(w, http.StatusOK, out)
}

const overviewApplicationsSQL = `SELECT coalesce(jsonb_agg(app ORDER BY app.name,app.id),'[]'::jsonb)
FROM (
 SELECT a.id,a.name,a.enabled,a.first_success_at,
        EXISTS(SELECT 1 FROM auth.credentialed_applications c WHERE c.application_id=a.id) AS has_credentials,
        ARRAY(SELECT g.api_id::text FROM management.application_apis g
              WHERE g.application_id=a.id AND g.api_id::text=ANY($2::text[]) ORDER BY g.api_id) AS api_ids,
        (SELECT c.occurred_at FROM audit.calls c WHERE c.app_id=a.id::text AND c.api_id=ANY($2::text[])
           AND c.occurred_at<$3 ORDER BY c.occurred_at DESC LIMIT 1) AS last_call_at
 FROM management.applications a WHERE a.developer_id=$1
) app`

// The application table always shows every owned application. Its current
// counts come from the same visibility predicate as the selected-app chart.
const overviewPortalSQL = `WITH visible_apis AS (
 SELECT * FROM jsonb_to_recordset($5::jsonb) AS v(id text,name text,method text,path text)
), own_apps AS (
 SELECT id::text AS id,name FROM management.applications WHERE developer_id=$4
), owned AS (
 SELECT c.id,c.occurred_at,c.api_id,c.app_id,c.protocol,c.latency_ms,c.event_count,c.first_event_ms,
        c.request_id,c.status,c.code,c.outcome,c.termination_reason,
        audit.call_category(c.outcome,c.termination_reason) AS category
 FROM audit.calls c JOIN own_apps app ON c.app_id=app.id JOIN visible_apis api ON c.api_id=api.id
 WHERE c.occurred_at >= $7 AND c.occurred_at<$2
   AND (c.occurred_at >= $1 OR $6='' OR c.app_id=$6)
), activity AS (
 SELECT * FROM owned WHERE $6='' OR app_id=$6
)` + overviewTrafficSQL + overviewMetricsSQL + `,
 coalesce((SELECT jsonb_agg(v ORDER BY v.occurred_at DESC,v.request_id) FROM (
   SELECT c.occurred_at,c.app_id AS application_id,app.name AS application_name,
          c.api_id,api.name AS api_name,api.method,c.status,c.code,c.termination_reason,c.outcome,c.category,c.request_id
   FROM activity c JOIN own_apps app ON app.id=c.app_id JOIN visible_apis api ON api.id=c.api_id
   WHERE c.occurred_at >= $1 AND c.category<>'success'
   ORDER BY c.occurred_at DESC,c.id DESC LIMIT 5
 ) v),'[]'::jsonb),
 coalesce((SELECT jsonb_object_agg(app_id,v) FROM (
   SELECT app_id,count(*) AS total,count(*) FILTER (WHERE category='success') AS success
   FROM owned WHERE occurred_at >= $1 GROUP BY app_id
 ) v),'{}'::jsonb)`
