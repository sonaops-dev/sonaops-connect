package server

import (
	"net/http"
	"time"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

type overviewBucket struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Total  int64     `json:"total"`
	Failed int64     `json:"failed"`
}

type overviewReason struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

type overviewAPI struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Total  int64  `json:"total"`
	Failed int64  `json:"failed"`
}

type overviewDeployment struct {
	Status string `json:"status"`
	Ready  int    `json:"ready"`
	Total  int    `json:"total"`
}

type overviewWorkspace struct {
	From          time.Time           `json:"from"`
	To            time.Time           `json:"to"`
	Total         int64               `json:"total"`
	Failed        int64               `json:"failed"`
	Buckets       []overviewBucket    `json:"buckets"`
	Reasons       []overviewReason    `json:"reasons"`
	TopAPIs       []overviewAPI       `json:"top_apis"`
	APIs          int64               `json:"apis"`
	Groups        int64               `json:"groups"`
	Upstreams     int64               `json:"upstreams"`
	Developers    int64               `json:"developers"`
	Applications  int64               `json:"applications"`
	ActiveVersion *int64              `json:"active_version"`
	Deployment    *overviewDeployment `json:"deployment"`
}

func (s *service) overviewWorkspace(w http.ResponseWriter, r *http.Request) {
	bucket, duration := "1 hour", 24*time.Hour
	switch r.URL.Query().Get("range") {
	case "", "24h":
	case "7d":
		bucket, duration = "1 day", 7*24*time.Hour
	default:
		platform.Problem(w, http.StatusBadRequest, "Invalid overview range")
		return
	}

	ctx := r.Context()
	a := actor(ctx)
	isAdmin := a.Role == "admin"
	end := time.Now().UTC().Truncate(time.Millisecond)
	out := overviewWorkspace{From: end.Add(-duration), To: end}
	err := s.DB.QueryRow(ctx, overviewWorkspaceSQL, out.From, out.To, bucket, isAdmin, managementAccess(ctx).ActorType(), a.ID).Scan(
		&out.Total, &out.Failed, &out.Buckets, &out.Reasons, &out.TopAPIs,
		&out.APIs, &out.Groups, &out.Upstreams, &out.Developers, &out.Applications, &out.ActiveVersion,
	)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if out.ActiveVersion != nil {
		deployment, err := s.currentReleaseDeployment(ctx, *out.ActiveVersion)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Deployment = &overviewDeployment{Status: deployment.Status, Ready: deployment.ReadyCount, Total: len(deployment.Instances)}
	}
	platform.JSON(w, http.StatusOK, out)
}

// Aggregate the full authorized time window once. Align buckets to UTC and clip
// the first and last buckets to the same bounds used by the log drill-down.
const overviewWorkspaceSQL = `WITH permitted AS (
  SELECT resource_kind, resource_id FROM management.resource_permissions
  WHERE actor_type=$5 AND actor_key=$6 AND scope='overview:read'
), activity AS (
  SELECT occurred_at, outcome, termination_reason, api_id
  FROM audit.calls c
  WHERE occurred_at >= $1 AND occurred_at < $2 AND ($4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE
      (p.resource_kind='api' AND p.resource_id::text=c.api_id)
      OR (p.resource_kind='application' AND p.resource_id::text=c.app_id)
  ))
), totals AS (
  SELECT count(*) AS total, count(*) FILTER (WHERE outcome<>'success') AS failed FROM activity
), bucket_counts AS (
  SELECT date_bin($3::interval, occurred_at, '2000-01-01T00:00:00Z'::timestamptz) AS bucket,
    count(*) AS total, count(*) FILTER (WHERE outcome<>'success') AS failed
  FROM activity GROUP BY 1
), buckets AS (
  SELECT greatest(b.bucket, $1) AS "from", least(b.bucket+$3::interval, $2) AS "to",
    coalesce(c.total, 0) AS total, coalesce(c.failed, 0) AS failed
  FROM generate_series(
    date_bin($3::interval, $1, '2000-01-01T00:00:00Z'::timestamptz),
    $2::timestamptz, $3::interval, 'UTC'
  ) b(bucket)
  LEFT JOIN bucket_counts c ON c.bucket=b.bucket
  WHERE b.bucket < $2
), reasons AS (
  SELECT termination_reason AS reason, count(*) AS count FROM activity
  WHERE outcome<>'success' GROUP BY 1
), api_counts AS (
  SELECT api_id, count(*) AS total, count(*) FILTER (WHERE outcome<>'success') AS failed
  FROM activity WHERE api_id<>'' GROUP BY 1
), ranking AS (
  SELECT a.id::text AS id, a.name, c.total, c.failed FROM api_counts c
  JOIN management.apis a ON a.id::text=c.api_id
  WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='api' AND p.resource_id=a.id
  )
  ORDER BY c.total DESC, a.id LIMIT 5
)
SELECT total, failed,
  coalesce((SELECT jsonb_agg(b ORDER BY b."from") FROM buckets b), '[]'::jsonb),
  coalesce((SELECT jsonb_agg(r ORDER BY r.count DESC, r.reason) FROM reasons r), '[]'::jsonb),
  coalesce((SELECT jsonb_agg(r ORDER BY r.total DESC, r.id) FROM ranking r), '[]'::jsonb),
  (SELECT count(*) FROM management.apis a WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='api' AND p.resource_id=a.id)),
  (SELECT count(*) FROM management.api_groups g WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='api_group' AND p.resource_id=g.id)),
  (SELECT count(*) FROM management.upstreams u WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='upstream' AND p.resource_id=u.id)),
  (SELECT count(*) FROM management.developers d WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='developer' AND p.resource_id=d.id)),
  (SELECT count(*) FROM management.applications a WHERE $4::boolean OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='application' AND p.resource_id=a.id)),
  CASE WHEN $4::boolean THEN (SELECT version_id FROM gateway.active) ELSE NULL END
FROM totals`
