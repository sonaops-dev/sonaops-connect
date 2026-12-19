package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/statistics"
)

var performanceScopes = []string{"releases:read", "logs:read", "apis:read", "applications:read"}

type performanceQuery struct {
	Version int64  `json:"version_id"`
	Minutes int    `json:"minutes,omitempty"`
	API     string `json:"api_id,omitempty"`
	App     string `json:"application_id,omitempty"`
}

type sampleExclusions struct {
	MissingResource int64 `json:"missing_resource"`
	MissingVersion  int64 `json:"missing_version"`
	OtherVersion    int64 `json:"other_version"`
}

type releasePerformance struct {
	BeforeExcluded sampleExclusions  `json:"before_excluded"`
	AfterExcluded  sampleExclusions  `json:"after_excluded"`
	SampleStatus   string            `json:"sample_status"`
	Version        int64             `json:"version_id"`
	Previous       int64             `json:"previous_id"`
	Published      time.Time         `json:"published_at"`
	From           time.Time         `json:"from"`
	To             time.Time         `json:"to"`
	Shortened      bool              `json:"shortened"`
	Confirmed      bool              `json:"confirmed"`
	Summary        performancePair   `json:"summary"`
	APIs           []performancePair `json:"apis"`
	Applications   []performancePair `json:"applications"`
}

type performancePair struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Before performanceSample `json:"before"`
	After  performanceSample `json:"after"`
}

type performanceSample struct {
	Total    int64              `json:"total"`
	Success  int64              `json:"success"`
	Rejected int64              `json:"rejected"`
	Canceled int64              `json:"canceled"`
	Errors   int64              `json:"errors"`
	Timeouts int64              `json:"timeouts"`
	HTTP     statistics.Latency `json:"http"`
	Stream   statistics.Latency `json:"stream"`
}

func (s *service) releasePerformanceHTTP(w http.ResponseWriter, r *http.Request) {
	v, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		platform.Problem(w, 400, "Invalid performance filter")
		return
	}
	for k, values := range q {
		if len(values) != 1 || values[0] == "" || (k != "minutes" && k != "api_id" && k != "application_id") {
			platform.Problem(w, 400, "Invalid performance filter")
			return
		}
	}
	if err != nil || v <= 0 {
		platform.Problem(w, 404, "Release not found")
		return
	}
	minutes := 30
	if q.Has("minutes") {
		minutes, err = strconv.Atoi(q.Get("minutes"))
		if err != nil || minutes == 0 {
			platform.Problem(w, 400, "Invalid window")
			return
		}
	}
	out, err := s.readPerformance(r.Context(), performanceQuery{Version: v, Minutes: minutes, API: q.Get("api_id"), App: q.Get("application_id")})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, out)
}

func (s *service) readPerformance(ctx context.Context, q performanceQuery) (releasePerformance, error) {
	out := releasePerformance{SampleStatus: "empty", Version: q.Version, APIs: []performancePair{}, Applications: []performancePair{}}
	admin := actor(ctx).Role == "admin"
	if !admin && !hasManagementScopes(ctx, performanceScopes...) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	if q.Minutes == 0 {
		q.Minutes = 30
	}
	if q.Version <= 0 || (q.Minutes != 15 && q.Minutes != 30 && q.Minutes != 60) || (q.API != "" && !platform.IsUUID(q.API)) || (q.App != "" && !platform.IsUUID(q.App)) {
		return out, bundleInputError("Use a release ID, 15/30/60 minutes and valid resource IDs")
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var start, end time.Time
	err = tx.QueryRow(ctx, `
 SELECT v.created_at,coalesce(prev.id,0),coalesce(prev.created_at,v.created_at),
 least(now(),(SELECT created_at FROM gateway.versions WHERE id>v.id ORDER BY id LIMIT 1))
 FROM gateway.versions v
 LEFT JOIN LATERAL (SELECT id,created_at FROM gateway.versions WHERE id<v.id ORDER BY id DESC LIMIT 1) prev ON true
 WHERE v.id=$1`, q.Version).Scan(&out.Published, &out.Previous, &start, &end)
	if err != nil {
		return out, err
	}
	requested := time.Duration(q.Minutes) * time.Minute
	span := max(0, min(requested, out.Published.Sub(start), end.Sub(out.Published)))
	out.From, out.To = out.Published.Add(-span), out.Published.Add(span)
	out.Shortened = span < requested
	if span == 0 {
		return out, nil
	}
	views, err := readReleaseDeployments(ctx, tx, []int64{out.Previous, out.Version})
	if err != nil {
		return out, err
	}
	out.Confirmed = views[out.Previous].Status == "effective" && views[out.Version].Status == "effective"
	rows, err := tx.Query(ctx, performanceSQL, managementAccess(ctx).ActorType(), actor(ctx).ID, admin, out.From, out.Published, out.To, out.Previous, out.Version, q.API, q.App)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var last *performancePair
	for rows.Next() {
		var kind, id, name string
		var after bool
		var stats performanceSample
		if err := rows.Scan(&kind, &id, &name, &after, &stats.Total, &stats.Success, &stats.Rejected, &stats.Canceled, &stats.Errors, &stats.Timeouts,
			&stats.HTTP.Count, &stats.HTTP.P50, &stats.HTTP.P95, &stats.HTTP.P99,
			&stats.Stream.Count, &stats.Stream.P50, &stats.Stream.P95, &stats.Stream.P99); err != nil {
			return out, err
		}
		var group *[]performancePair
		switch kind {
		case "missing_resource", "missing_version", "other_version":
			excluded := &out.BeforeExcluded
			if after {
				excluded = &out.AfterExcluded
			}
			switch kind {
			case "missing_resource":
				excluded.MissingResource = stats.Total
			case "missing_version":
				excluded.MissingVersion = stats.Total
			case "other_version":
				excluded.OtherVersion = stats.Total
			}
			continue
		case "api":
			group = &out.APIs
		case "app":
			group = &out.Applications
		default:
			last = &out.Summary
		}
		if group != nil {
			if len(*group) == 0 || (*group)[len(*group)-1].ID != id {
				*group = append(*group, performancePair{ID: id, Name: name})
			}
			last = &(*group)[len(*group)-1]
		}
		if after {
			last.After = stats
		} else {
			last.Before = stats
		}
	}
	switch n := min(out.Summary.Before.Total, out.Summary.After.Total); {
	case n == 0:
		out.SampleStatus = "empty"
	case n < 100:
		out.SampleStatus = "small"
	default:
		out.SampleStatus = "sufficient"
	}
	return out, rows.Err()
}

// Membership is evaluated before aggregation and ranking. Compare only requests
// started inside the window AND served under its actual immutable snapshot.
const performanceSQL = `
WITH permissions AS MATERIALIZED (
  SELECT scope,resource_kind,resource_id::text rid FROM management.resource_permissions
  WHERE actor_type=$1 AND actor_key=$2
), visible AS (
  SELECT api_id,app_id,occurred_at >= $5 AS after_release,
    CASE WHEN api_id='' OR app_id='' THEN 'missing_resource'
         WHEN version_id IS NULL THEN 'missing_version'
         WHEN version_id<>CASE WHEN occurred_at<$5 THEN $7::bigint ELSE $8::bigint END THEN 'other_version'
    END AS exclusion,
    audit.call_category(outcome,termination_reason) AS category,
    termination_reason IN ('service_timeout','service_idle','first_event_timeout','upload_idle') AS timed_out,
    CASE WHEN protocol='http' THEN latency_ms END AS http_ms,
    CASE WHEN protocol='stream' AND event_count>0 THEN first_event_ms END AS stream_ms
  FROM audit.calls
  WHERE occurred_at >= $4 AND occurred_at < $6
    AND ($9='' OR api_id=$9) AND ($10='' OR app_id=$10)
    AND ($3 OR (
      EXISTS(SELECT FROM permissions WHERE scope='releases:read' AND resource_kind='api' AND rid=api_id)
      AND EXISTS(SELECT FROM permissions WHERE scope='apis:read' AND resource_kind='api' AND rid=api_id)
      AND EXISTS(SELECT FROM permissions WHERE scope='applications:read' AND resource_kind='application' AND rid=app_id)
      AND EXISTS(SELECT FROM permissions WHERE scope='logs:read'
        AND ((resource_kind='api' AND rid=api_id) OR (resource_kind='application' AND rid=app_id)))
    ))
), grouped AS (
  SELECT CASE WHEN api_id IS NOT NULL THEN 'api' WHEN app_id IS NOT NULL THEN 'app' ELSE 'total' END kind,
    coalesce(api_id,app_id,'') rid,after_release,count(*) total,
    count(*) FILTER(WHERE category='success') successes,count(*) FILTER(WHERE category='rejected') rejected,
    count(*) FILTER(WHERE category='canceled') canceled,count(*) FILTER(WHERE category='errors') errors,
    count(*) FILTER(WHERE timed_out) timeouts,
    count(http_ms) http_count,percentile_disc(ARRAY[0.50,0.95,0.99]) WITHIN GROUP(ORDER BY http_ms) h,
    count(stream_ms) stream_count,percentile_disc(ARRAY[0.50,0.95,0.99]) WITHIN GROUP(ORDER BY stream_ms) s
  FROM visible WHERE exclusion IS NULL GROUP BY GROUPING SETS ((after_release),(api_id,after_release),(app_id,after_release))
), volumes AS (
  SELECT *,sum(total) OVER (PARTITION BY kind,rid) volume FROM grouped
), ranked AS (
  SELECT *,dense_rank() OVER (PARTITION BY kind ORDER BY volume DESC,rid) position FROM volumes
)
SELECT kind,rid,name,after_release,total,successes,rejected,canceled,errors,timeouts,
  http_count,h[1],h[2],h[3],stream_count,s[1],s[2],s[3]
FROM (
SELECT kind,rid,coalesce(api.name,app.name,'') AS name,after_release,total,successes,rejected,canceled,errors,timeouts,
  http_count,h,stream_count,s,position
FROM ranked
LEFT JOIN management.apis api ON kind='api' AND api.id=nullif(rid,'')::uuid
LEFT JOIN management.applications app ON kind='app' AND app.id=nullif(rid,'')::uuid
WHERE position<=50
UNION ALL
SELECT exclusion,'','',after_release,count(*),0,0,0,0,0,0,NULL,0,NULL,0
FROM visible WHERE exclusion IS NOT NULL GROUP BY exclusion,after_release
) results ORDER BY kind,position,after_release
`
