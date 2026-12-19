package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type callCohort struct {
	Version  *int64 `json:"version_id"`
	Protocol string `json:"protocol"`
	Reason   string `json:"termination_reason"`
	Code     string `json:"code"`
	Count    int64  `json:"count"`
	P95      *int64 `json:"p95_ms"`
	Auth     *int64 `json:"authorization_p95_us"`
	Mapping  *int64 `json:"mapping_p95_us"`
	Upstream *int64 `json:"upstream_p95_us"`
	Write    *int64 `json:"write_p95_us"`
	Trace    string `json:"trace_id"`
}
type callAnalysis struct {
	From   time.Time    `json:"from"`
	To     time.Time    `json:"to"`
	Groups []callCohort `json:"groups"`
}

func (s *service) callAnalysisHTTP(w http.ResponseWriter, r *http.Request) {
	s.readCalls(w, r, true)
}

func (s *service) analyzeCalls(w http.ResponseWriter, r *http.Request, db store.DBTX, args []any, from, to time.Time) {
	// Use the log list's joins, visibility and filters without a page limit.
	// Only the final groups are limited. Keep stream setup separate from session lifetime.
	rows, err := db.Query(r.Context(), `WITH matching AS (
 SELECT c.version_id,c.protocol,c.termination_reason,c.code,c.trace_id,c.id,c.timing,
 CASE WHEN c.protocol<>'stream' THEN c.latency_ms WHEN c.event_count>0 THEN c.first_event_ms END AS elapsed
 `+callVisibilitySQL+`
 ), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY version_id,protocol,termination_reason,code ORDER BY elapsed DESC NULLS LAST,id DESC) AS position,
 (SELECT sum((attempt->>'duration_us')::bigint) FROM jsonb_array_elements(timing->'attempts') AS attempt) AS upstream_us
 FROM matching
 )
 SELECT version_id,protocol,termination_reason,code,count(*),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY elapsed),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'authorization_us')::bigint),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'request_mapping_us')::bigint),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY upstream_us),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY (timing->>'downstream_write_us')::bigint),
 max(trace_id) FILTER(WHERE position=1)
 FROM ranked GROUP BY version_id,protocol,termination_reason,code
 ORDER BY count(*) DESC,version_id DESC,protocol,termination_reason,code LIMIT $5`, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	groups, err := pgx.CollectRows(rows, pgx.RowToStructByPos[callCohort])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, callAnalysis{from, to, groups})
}
