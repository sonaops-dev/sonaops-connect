package statistics

import (
	"context"

	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Rankings struct {
	Volume   []RankedAPI `json:"volume"`
	Rejected []RankedAPI `json:"rejected"`
	Errors   []RankedAPI `json:"errors"`
	Latency  []RankedAPI `json:"latency"`
}

type WorkspaceTraffic struct {
	Traffic
	Reasons []Reason `json:"reasons"`
	TopAPIs Rankings `json:"top_apis"`
}

func EmptyWorkspaceTraffic(window Window) WorkspaceTraffic {
	return WorkspaceTraffic{
		Traffic: window.EmptyTraffic(),
		Reasons: []Reason{},
		TopAPIs: Rankings{Volume: []RankedAPI{}, Rejected: []RankedAPI{}, Errors: []RankedAPI{}, Latency: []RankedAPI{}},
	}
}

func ReadWorkspaceTraffic(ctx context.Context, db store.DBTX, window Window, admin bool, actorType, actorID string) (WorkspaceTraffic, error) {
	out := EmptyWorkspaceTraffic(window)
	retainedFrom, err := RetainedSince(ctx, db, window.To)
	if err != nil {
		return out, err
	}
	err = db.QueryRow(ctx, workspaceSQL, window.From, window.To, window.Step, admin, actorType, actorID, out.activityStart(window, retainedFrom)).
		Scan(&out.Counts, &out.Previous, &out.Buckets, &out.TopAPIs.Volume, &out.TopAPIs.Rejected, &out.TopAPIs.Errors, &out.TopAPIs.Latency, &out.Reasons)
	return out, err
}

// Only rank explicitly visible APIs. Application-scoped visibility of traffic
// alone must not disclose another resource's method, path, name or identity.
const workspaceSQL = `WITH permitted AS (
 SELECT resource_kind,resource_id FROM management.resource_permissions
 WHERE actor_type=$5 AND actor_key=$6 AND scope='overview:read'
), visible_apis AS (
 SELECT catalog.api_id::text AS id,catalog.public_definition->>'name' AS name,
        catalog.public_definition->>'method' AS method,catalog.public_definition->>'path' AS path
 FROM gateway.active active
 JOIN management.release_api_catalog catalog ON catalog.version_id=active.version_id
 WHERE $4 OR EXISTS (
   SELECT 1 FROM permitted p WHERE p.resource_kind='api' AND p.resource_id=catalog.api_id
 )
), activity AS (
 SELECT c.occurred_at,c.api_id,c.protocol,c.latency_ms,c.event_count,c.first_event_ms,c.termination_reason,
        audit.call_category(c.outcome,c.termination_reason) AS category
 FROM audit.calls c
 WHERE c.occurred_at >= $7 AND c.occurred_at < $2
 AND ($4 OR EXISTS (
   SELECT 1 FROM permitted p WHERE
     (p.resource_kind='api' AND p.resource_id::text=c.api_id)
     OR (p.resource_kind='application' AND p.resource_id::text=c.app_id)
 ))
)` + trafficSQL + metricsSQL + `,
 coalesce((SELECT jsonb_agg(v ORDER BY v.rejected DESC,v.id) FROM (
   SELECT * FROM ranked WHERE rejected>0 ORDER BY rejected DESC,id LIMIT 5
 ) v),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(v ORDER BY v.errors DESC,v.id) FROM (
   SELECT * FROM ranked WHERE errors>0 ORDER BY errors DESC,id LIMIT 5
 ) v),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(v ORDER BY v.p95_ms DESC,v.id) FROM (
   SELECT * FROM ranked WHERE p95_ms IS NOT NULL ORDER BY p95_ms DESC,id LIMIT 5
 ) v),'[]'::jsonb),
 coalesce((SELECT jsonb_agg(v ORDER BY v.count DESC,v.reason,v.category) FROM (
   SELECT termination_reason AS reason,category,count(*) AS count FROM activity
   WHERE occurred_at >= $1 AND category<>'success' GROUP BY termination_reason,category
 ) v),'[]'::jsonb)`
