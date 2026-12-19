package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type callCohort struct {
	APIID        string    `json:"api_id"`
	APIName      string    `json:"api_name"`
	ServiceID    string    `json:"service_id"`
	Identifier   string    `json:"service"`
	Deviation    string    `json:"deviation"`
	Distribution []int64   `json:"distribution"`
	First        time.Time `json:"first"`
	Last         time.Time `json:"last"`
	Signature    string    `json:"signature"`
	Version      *int64    `json:"version_id"`
	Protocol     string    `json:"protocol"`
	Reason       string    `json:"termination_reason"`
	Code         string    `json:"code"`
	Count        int64     `json:"count"`
	P95          *int64    `json:"p95_ms"`
	Auth         *int64    `json:"authorization_p95_us"`
	Mapping      *int64    `json:"mapping_p95_us"`
	Service      *int64    `json:"service_p95_us"`
	Write        *int64    `json:"write_p95_us"`
	Trace        string    `json:"trace_id"`
}
type callAnalysis struct {
	From          time.Time    `json:"from"`
	To            time.Time    `json:"to"`
	RequestedFrom time.Time    `json:"requested_from"`
	RetainedFrom  time.Time    `json:"retained_from"`
	Groups        []callCohort `json:"groups"`
}

func (s *service) callAnalysisHTTP(w http.ResponseWriter, r *http.Request) {
	s.readCalls(w, r, true)
}

const analysisVisibilitySQL = `FROM audit.calls c LEFT JOIN management.services u ON u.id=c.service_id AND
 ($11 OR ($27 AND EXISTS(SELECT FROM management.resource_permissions p
 WHERE p.actor_type=$7 AND p.actor_key=$8 AND p.scope='services:read'
 AND p.resource_kind='service' AND p.resource_id=u.id)))` + callFiltersSQL

func (s *service) analyzeCalls(w http.ResponseWriter, r *http.Request, db store.DBTX, args []any, report callAnalysis) {
	if !report.From.Before(report.To) {
		w.Header().Set("Cache-Control", "no-store")
		platform.JSON(w, 200, report)
		return
	}
	// Use the log list's joins, visibility and filters without a page limit.
	// Only the final groups are limited. Keep stream setup separate from session lifetime.
	rows, err := db.Query(r.Context(), `WITH matching AS (
 SELECT c.api_id,coalesce(api.name,'') AS api_name,coalesce(u.id::text,'') AS service_id,
 coalesce(u.identifier,'') AS identifier,coalesce(c.deviation,'') AS deviation,c.occurred_at,
 floor(extract(epoch FROM c.occurred_at-$9::timestamptz)*6/extract(epoch FROM $10::timestamptz-$9::timestamptz)) AS bucket,
 c.version_id,c.protocol,c.termination_reason,c.code,c.trace_id,c.id,c.timing,
 CASE WHEN c.protocol<>'stream' THEN c.latency_ms WHEN c.event_count>0 THEN c.first_event_ms END AS elapsed
 `+analysisVisibilitySQL+`
 AND ($28='' OR u.id::text=$28) AND (NOT $29 OR c.deviation IS NOT NULL)
 ), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY api_id,service_id,deviation,version_id,protocol,termination_reason,code ORDER BY elapsed DESC NULLS LAST,id DESC) AS position,
 (SELECT sum((attempt->>'duration_us')::bigint) FROM jsonb_array_elements(timing->'attempts') AS attempt) AS service_us
 FROM matching
 )
 SELECT api_id,api_name,service_id,identifier,deviation,
 ARRAY[count(*) FILTER(WHERE bucket=0), count(*) FILTER(WHERE bucket=1), count(*) FILTER(WHERE bucket=2), count(*) FILTER(WHERE bucket=3), count(*) FILTER(WHERE bucket=4), count(*) FILTER(WHERE bucket=5)],
 min(occurred_at),max(occurred_at),
 encode(sha256(convert_to(jsonb_build_array(api_id,service_id,protocol,termination_reason,code,deviation)::text,'UTF8')),'hex'),
 version_id,protocol,termination_reason,code,count(*),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY elapsed),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'authorization_us')::bigint),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'request_mapping_us')::bigint),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY service_us),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'downstream_write_us')::bigint),
 max(trace_id) FILTER(WHERE position=1)
 FROM ranked GROUP BY api_id,api_name,service_id,identifier,deviation,version_id,protocol,termination_reason,code
 ORDER BY count(*) DESC,version_id DESC,api_id,service_id,deviation,protocol,termination_reason,code LIMIT $5`, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	report.Groups, err = pgx.CollectRows(rows, pgx.RowToStructByPos[callCohort])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, report)
}
