package statistics

import (
	"context"
	"time"

	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Application struct {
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

type Failure struct {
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

type ApplicationCounts struct {
	Total   int64 `json:"total"`
	Success int64 `json:"success"`
}

type PortalActivity struct {
	Traffic
	TopAPIs        []RankedAPI
	RecentFailures []Failure
	Applications   map[string]ApplicationCounts
}

func ReadPortalApplications(ctx context.Context, db store.DBTX, window Window, developer string) (int, []Application, error) {
	var apiCount int
	var applications []Application
	err := db.QueryRow(ctx, portalApplicationsSQL, developer, window.To).Scan(&apiCount, &applications)
	return apiCount, applications, err
}

func ReadPortalActivity(ctx context.Context, db store.DBTX, window Window, developer, selected string) (PortalActivity, error) {
	out := PortalActivity{Traffic: window.EmptyTraffic(), TopAPIs: []RankedAPI{}, RecentFailures: []Failure{}}
	retainedFrom, err := RetainedSince(ctx, db, window.To)
	if err != nil {
		return out, err
	}
	err = db.QueryRow(ctx, portalActivitySQL, window.From, window.To, window.Step, developer, selected, out.activityStart(window, retainedFrom)).
		Scan(&out.Counts, &out.Previous, &out.Buckets, &out.TopAPIs, &out.RecentFailures, &out.Applications)
	return out, err
}

const portalApplicationsSQL = `WITH visible AS MATERIALIZED (
 SELECT api_id FROM management.visible_public_catalog WHERE developer_id=$1
)
SELECT (SELECT count(*) FROM visible), coalesce(jsonb_agg(app ORDER BY app.name,app.id),'[]'::jsonb)
FROM (
 SELECT a.id,a.name,a.enabled,a.first_success_at,
        EXISTS(SELECT 1 FROM auth.credentialed_applications c WHERE c.application_id=a.id) AS has_credentials,
        ARRAY(SELECT g.api_id::text FROM management.application_apis g
              WHERE g.application_id=a.id AND g.api_id IN (SELECT api_id FROM visible) ORDER BY g.api_id) AS api_ids,
        (SELECT c.occurred_at FROM audit.calls c WHERE c.app_id=a.id::text AND c.api_id IN (SELECT api_id::text FROM visible)
           AND c.occurred_at<$2 ORDER BY c.occurred_at DESC LIMIT 1) AS last_call_at
 FROM management.applications a WHERE a.developer_id=$1
) app`

// The application table always shows every owned application. Its current
// counts come from the same visibility predicate as the selected-app chart.
const portalActivitySQL = `WITH visible_apis AS (
 SELECT api_id::text AS id,api_name AS name,method,path
 FROM management.visible_public_catalog WHERE developer_id=$4
), own_apps AS (
 SELECT id::text AS id,name FROM management.applications WHERE developer_id=$4
), owned AS (
 SELECT c.id,c.occurred_at,c.api_id,c.app_id,c.protocol,c.latency_ms,c.event_count,c.first_event_ms,
        c.request_id,c.status,c.code,c.outcome,c.termination_reason,
        audit.call_category(c.outcome,c.termination_reason) AS category
 FROM audit.calls c JOIN own_apps app ON c.app_id=app.id JOIN visible_apis api ON c.api_id=api.id
 WHERE c.occurred_at >= $6 AND c.occurred_at<$2
   AND (c.occurred_at >= $1 OR $5='' OR c.app_id=$5)
), activity AS (
 SELECT * FROM owned WHERE $5='' OR app_id=$5
)` + trafficSQL + metricsSQL + `,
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
