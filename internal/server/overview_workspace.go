package server

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type overviewDeployment struct {
	Status string `json:"status"`
	Ready  int    `json:"ready"`
	Total  int    `json:"total"`
}

type overviewRankings struct {
	Volume   []overviewAPI `json:"volume"`
	Rejected []overviewAPI `json:"rejected"`
	Errors   []overviewAPI `json:"errors"`
	Latency  []overviewAPI `json:"latency"`
}

type overviewChange struct {
	OccurredAt time.Time `json:"occurred_at"`
	Action     string    `json:"action"`
	Actor      string    `json:"actor"`
	Subject    string    `json:"subject"`
}

type overviewResources struct {
	APIs          int64 `json:"apis"`
	PublishedAPIs int64 `json:"published_apis"`
	DraftAPIs     int64 `json:"draft_apis"`
	Groups        int64 `json:"groups"`
	Services      int64 `json:"services"`
	Developers    int64 `json:"developers"`
	Applications  int64 `json:"applications"`
}

type overviewRelease struct {
	Signals       *releaseSignals     `json:"signals,omitempty"`
	ActiveVersion *int64              `json:"active_version"`
	PublishedAt   *time.Time          `json:"published_at"`
	PublishedBy   *string             `json:"published_by"`
	Deployment    *overviewDeployment `json:"deployment"`
	Confirmation  *overviewDeployment `json:"confirmation"`
}

type overviewAnalysis struct {
	overviewTraffic
	Reasons []overviewReason `json:"reasons"`
	TopAPIs overviewRankings `json:"top_apis"`
}
type overviewActivity struct {
	Changes []overviewChange `json:"changes"`
}

type overviewWorkspace struct {
	overviewAnalysis
	overviewResources
	overviewRelease
	overviewActivity
}

func (s *service) overviewWorkspace(w http.ResponseWriter, r *http.Request) {
	window, ok := parseOverviewWindow(r, time.Now())
	if !ok || r.URL.Query().Has("application_id") {
		platform.Problem(w, http.StatusBadRequest, "Invalid overview range")
		return
	}
	ctx := r.Context()
	a := actor(ctx)
	admin, actorType := a.Role == "admin", managementAccess(ctx).ActorType()
	query := r.URL.Query()
	module := query.Get("module")
	if len(query["module"]) > 1 || (query.Has("module") && module == "") {
		platform.Problem(w, http.StatusBadRequest, "Invalid overview module")
		return
	}
	var out overviewWorkspace
	out.overviewTraffic = window.traffic()
	out.Reasons = []overviewReason{}
	out.Changes = []overviewChange{}
	out.TopAPIs = overviewRankings{Volume: []overviewAPI{}, Rejected: []overviewAPI{}, Errors: []overviewAPI{}, Latency: []overviewAPI{}}
	modules := 0
	var part any
	if module == "" || module == "traffic" {
		modules++
		part = &out.overviewAnalysis
		err := s.DB.QueryRow(ctx, overviewWorkspaceSQL, window.from, window.to, window.step, admin, actorType, a.ID, window.previousFrom()).
			Scan(&out.overviewStats, &out.Previous, &out.Buckets, &out.TopAPIs.Volume, &out.TopAPIs.Rejected, &out.TopAPIs.Errors, &out.TopAPIs.Latency, &out.Reasons)
		if err != nil {
			out.unavailable(ctx, "traffic", err)
		}
	}
	if module == "" || module == "resources" {
		modules++
		part = &out.overviewResources
		err := s.DB.QueryRow(ctx, overviewResourcesSQL, admin, actorType, a.ID).
			Scan(&out.APIs, &out.PublishedAPIs, &out.Groups, &out.Services, &out.Developers, &out.Applications)
		if err != nil {
			out.unavailable(ctx, "resources", err)
		} else {
			out.DraftAPIs = out.APIs - out.PublishedAPIs
		}
	}
	if admin && (module == "" || module == "deployment") {
		part = &out.overviewRelease
		modules++
		release, err := s.overviewRelease(ctx, window)
		if err != nil {
			out.unavailable(ctx, "deployment", err)
		} else {
			out.overviewRelease = release
		}
	}
	if (admin || hasManagementScopes(ctx, "audit:read")) && (module == "" || module == "changes") {
		part = &out.overviewActivity
		modules++
		err := s.DB.QueryRow(ctx, overviewChangesSQL, admin, actorType, a.ID, a.Email).Scan(&out.Changes)
		if err != nil {
			out.unavailable(ctx, "changes", err)
		}
		for i, change := range out.Changes {
			if platform.IsUUID(change.Actor) {
				out.Changes[i].Actor = ""
			}
		}
	}
	if modules == 0 {
		if module == "deployment" || module == "changes" {
			platform.Problem(w, http.StatusForbidden, "Overview module forbidden")
		} else {
			platform.Problem(w, http.StatusBadRequest, "Invalid overview module")
		}
		return
	}
	if len(out.Unavailable) == modules {
		platform.Problem(w, http.StatusServiceUnavailable, "Overview temporarily unavailable")
		return
	}
	if module == "" {
		part = &out
	}
	platform.JSON(w, http.StatusOK, part)
}

func (s *service) overviewRelease(ctx context.Context, window overviewWindow) (overviewRelease, error) {
	var result overviewRelease
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT a.version_id,v.created_at,nullif(v.actor_name,'')
		FROM gateway.active a LEFT JOIN gateway.versions v ON v.id=a.version_id`).
		Scan(&result.ActiveVersion, &result.PublishedAt, &result.PublishedBy)
	if err != nil || result.ActiveVersion == nil {
		return result, err
	}
	if result.PublishedBy != nil && platform.IsUUID(*result.PublishedBy) {
		result.PublishedBy = nil
	}
	version := *result.ActiveVersion
	current, err := readCurrentReleaseDeployment(ctx, tx, version)
	if err != nil {
		return result, err
	}
	targets, err := readReleaseDeployments(ctx, tx, []int64{version})
	if err != nil {
		return result, err
	}
	summary := func(view deploymentView) *overviewDeployment {
		return &overviewDeployment{Status: view.Status, Ready: view.ReadyCount, Total: len(view.Instances)}
	}
	signals, err := readReleaseSignals(ctx, tx, version, window)
	if err != nil {
		return result, err
	}
	result.Signals = &signals
	result.Deployment = summary(current)
	result.Confirmation = summary(targets[version])
	return result, tx.Commit(ctx)
}

const overviewPermissionsSQL = `WITH permitted AS (
 SELECT resource_kind,resource_id FROM management.resource_permissions
 WHERE actor_type=$2 AND actor_key=$3 AND scope='overview:read'
)`

const overviewResourcesSQL = overviewPermissionsSQL + `
, published AS (
 SELECT catalog.api_id AS id FROM gateway.active g
 JOIN management.release_api_catalog catalog ON catalog.version_id=g.version_id
)
SELECT count(*),count(*) FILTER (WHERE a.id IN (SELECT id FROM published)),
  (SELECT count(*) FROM management.api_groups g WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='api_group' AND p.resource_id=g.id)),
  (SELECT count(*) FROM management.services u WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='service' AND p.resource_id=u.id)),
  (SELECT count(*) FROM management.developers d WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='developer' AND p.resource_id=d.id)),
  (SELECT count(*) FROM management.applications a WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='application' AND p.resource_id=a.id))
FROM management.apis a WHERE $1 OR EXISTS (
  SELECT 1 FROM permitted p WHERE p.resource_kind='api' AND p.resource_id=a.id)`

// Only rank explicitly visible APIs. Application-scoped visibility of traffic
// alone must not disclose another resource's method, path, name or identity.
const overviewWorkspaceSQL = `WITH permitted AS (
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
)` + overviewTrafficSQL + overviewMetricsSQL + `,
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

// Release history is platform-wide, while individual audit entries require
// both permissions on the same resource. Do not return raw audit subjects.
const overviewChangesSQL = overviewPermissionsSQL + `
, audited AS (
 SELECT p.resource_kind,p.resource_id::text AS id FROM permitted p
 JOIN management.resource_permissions q USING (resource_kind,resource_id)
 WHERE q.actor_type=$2 AND q.actor_key=$3 AND q.scope='audit:read'
), event_kinds(action,kind) AS (
 VALUES ('api.created','api'),('api.updated','api'),('service.configuration_updated','service'),
        ('application.created','application'),('application.updated','application'),('developer.updated','developer')
), recent_events AS MATERIALIZED (
 SELECT e.id,e.occurred_at,e.action,e.subject,e.actor,e.actor_type,k.kind
 FROM audit.events e JOIN event_kinds k ON k.action=e.action
 WHERE $1 OR EXISTS (
   SELECT 1 FROM audited p WHERE p.resource_kind=k.kind AND p.id=e.subject
 )
 ORDER BY e.occurred_at DESC,e.id DESC LIMIT 5
), releases AS (
 SELECT v.created_at AS occurred_at,'release.'||v.kind AS action,v.actor_name AS actor,
        v.id::text AS subject,v.id AS sequence
 FROM gateway.versions v WHERE $1 ORDER BY v.id DESC LIMIT 5
), changes AS (
 SELECT * FROM releases
 UNION ALL
 SELECT e.occurred_at,e.action,
        CASE WHEN e.actor=$3 AND e.actor_type=$2 THEN $4
             WHEN $1 THEN coalesce(c.name,o.email,'') ELSE '' END AS actor,
        coalesce(api.name,u.name,app.name,d.name,'') AS subject,e.id AS sequence
 FROM recent_events e
 LEFT JOIN management.apis api ON e.kind='api' AND api.id::text=e.subject
 LEFT JOIN management.services u ON e.kind='service' AND u.id::text=e.subject
 LEFT JOIN management.applications app ON e.kind='application' AND app.id::text=e.subject
 LEFT JOIN management.developers d ON e.kind='developer' AND d.id::text=e.subject
 LEFT JOIN management.clients c ON $1 AND e.actor_type='management_client' AND c.id::text=e.actor
 LEFT JOIN management.operator_accounts o ON $1 AND e.actor_type='operator_account' AND o.id::text=e.actor
), recent AS (
 SELECT occurred_at,action,actor,subject FROM changes ORDER BY occurred_at DESC,sequence DESC LIMIT 5
)
SELECT coalesce(jsonb_agg(recent ORDER BY occurred_at DESC),'[]'::jsonb) FROM recent`
