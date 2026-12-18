package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type call struct {
	Outcome             string    `json:"outcome"`
	UpstreamObservation string    `json:"upstream_observation"`
	TerminationReason   string    `json:"termination_reason"`
	WriteOutcomeUnknown bool      `json:"write_outcome_unknown"`
	EventCount          int64     `json:"event_count"`
	ResponseBytes       int64     `json:"response_bytes"`
	FirstEventMS        int64     `json:"first_event_ms"`
	OccurredAt          time.Time `json:"occurred_at"`
	RequestID           string    `json:"request_id"`
	AppName             string    `json:"app_name"`
	APIName             string    `json:"api_name"`
	APIPath             string    `json:"api_path"`
	Cursor              string    `json:"cursor"`
	AppID               string    `json:"app_id"`
	APIID               string    `json:"api_id"`
	Method              string    `json:"method"`
	Status              int       `json:"status"`
	Code                string    `json:"code"`
	LatencyMS           int       `json:"latency_ms"`
}

func (s *service) calls(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, err := positiveFilter(query.Get("limit"), 200, 50)
	status, statusErr := positiveFilter(query.Get("status"), 599, 0)
	appID, apiID := query.Get("application_id"), query.Get("api_id")
	appSearch, apiSearch, requestID := strings.TrimSpace(query.Get("application")), strings.TrimSpace(query.Get("api")), strings.TrimSpace(query.Get("request_id"))
	before, beforeID, cursorErr := logCursor(query.Get("before"))
	from, fromErr := logTimeFilter(query.Get("from"))
	to, toErr := logTimeFilter(query.Get("to"))
	if err != nil || cursorErr != nil || len(appSearch) > 256 || len(apiSearch) > 256 || len(requestID) > 256 || statusErr != nil || fromErr != nil || toErr != nil ||
		(from != nil && to != nil && !from.Before(*to)) || (status > 0 && status < 100) ||
		(appID != "" && !platform.IsUUID(appID)) || (apiID != "" && !platform.IsUUID(apiID)) {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	ctx := r.Context()
	identity := actor(ctx)
	// Use the same published, authorized routes as the portal catalog.
	type logResource struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	resources := []logResource{}
	if identity.DeveloperID != "" {
		routes, err := s.publicRoutes(ctx, identity.DeveloperID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, route := range routes {
			resources = append(resources, logResource{route.ID, route.Name, route.Path})
		}
	}
	list[call](w, r, s, `SELECT c.outcome,c.upstream_observation,c.termination_reason,c.write_outcome_unknown,
c.event_count,c.response_bytes,c.first_event_ms,c.occurred_at,c.request_id,
coalesce(app.name,''),coalesce(exposed.name,api.name,''),coalesce(exposed.path,api.path,''),
to_char(c.occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') || '/' || c.id::text,
c.app_id,c.api_id,c.method,c.status,c.code,c.latency_ms
FROM audit.calls c
LEFT JOIN management.applications app ON app.id::text=c.app_id AND (
  $11 OR app.developer_id::text=$1 OR ($12 AND EXISTS (
    SELECT 1 FROM management.resource_permissions p WHERE p.actor_type=$7 AND p.actor_key=$8
    AND p.scope='applications:read' AND p.resource_kind='application' AND p.resource_id=app.id)))
LEFT JOIN management.apis api ON api.id::text=c.api_id AND $1='' AND (
  $11 OR ($13 AND EXISTS (
    SELECT 1 FROM management.resource_permissions p WHERE p.actor_type=$7 AND p.actor_key=$8
    AND p.scope='apis:read' AND p.resource_kind='api' AND p.resource_id=api.id)))
LEFT JOIN jsonb_to_recordset($14::jsonb) AS exposed(id text,name text,path text) ON exposed.id=c.api_id
WHERE ($1='' OR app.id IS NOT NULL)
AND ($2='' OR c.app_id=$2) AND ($3='' OR c.api_id=$3) AND ($4=0 OR c.status=$4)
AND ($9::timestamptz IS NULL OR c.occurred_at >= $9) AND ($10::timestamptz IS NULL OR c.occurred_at < $10)
AND ($6::boolean OR EXISTS(SELECT 1 FROM management.resource_permissions p
 WHERE p.actor_type=$7 AND p.actor_key=$8 AND p.scope='logs:read'
 AND ((p.resource_kind='api' AND p.resource_id::text=c.api_id)
 OR (p.resource_kind='application' AND p.resource_id::text=c.app_id))))
AND ($15='' OR lower(c.app_id)=lower($15) OR strpos(lower(app.name),lower($15)) > 0)
AND ($16='' OR lower(c.api_id)=lower($16) OR strpos(lower(coalesce(exposed.name,api.name)),lower($16)) > 0
 OR strpos(lower(coalesce(exposed.path,api.path)),lower($16)) > 0)
AND ($17='' OR c.request_id=$17)
AND ($18::timestamptz IS NULL OR (c.occurred_at,c.id) < ($18,$19::bigint))
ORDER BY c.occurred_at DESC,c.id DESC LIMIT $5`, identity.DeveloperID, appID, apiID, status, limit,
		identity.Role == "admin" || identity.Role == "developer", managementAccess(ctx).ActorType(), identity.ID, from, to,
		identity.Role == "admin", hasManagementScopes(ctx, "applications:read"), hasManagementScopes(ctx, "apis:read"),
		resources, appSearch, apiSearch, requestID, before, beforeID)
}

func logCursor(value string) (*time.Time, int64, error) {
	if value == "" {
		return nil, 0, nil
	}
	stamp, suffix, ok := strings.Cut(value, "/")
	id, err := strconv.ParseInt(suffix, 10, 64)
	if !ok || stamp == "" || err != nil || id <= 0 {
		return nil, 0, errors.New("invalid log cursor")
	}
	instant, err := logTimeFilter(stamp)
	return instant, id, err
}

func logTimeFilter(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	return &parsed, err
}

func positiveFilter(value string, max, fallback int) (int, error) {
	if value == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(value)
	if err != nil || v < 1 || v > max {
		return 0, errors.New("invalid numeric filter")
	}
	return v, nil
}

type event struct {
	OccurredAt      time.Time `json:"occurred_at"`
	Actor           string    `json:"actor"`
	Action          string    `json:"action"`
	Subject         string    `json:"subject"`
	SubjectName     string    `json:"subject_name"`
	ActorType       string    `json:"actor_type"`
	CredentialID    *string   `json:"credential_id,omitempty"`
	RequestID       *string   `json:"request_id,omitempty"`
	OperatorIssuer  *string   `json:"operator_issuer,omitempty"`
	OperatorSubject *string   `json:"operator_subject,omitempty"`
	OAuthClientID   *string   `json:"oauth_client_id,omitempty"`
}

func (s *service) events(w http.ResponseWriter, r *http.Request) {
	limit, err := positiveFilter(r.URL.Query().Get("limit"), 200, 50)
	if err != nil {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	list[event](w, r, s, `SELECT e.occurred_at,e.actor,e.action,e.subject,coalesce(target.name,''),
e.actor_type,e.credential_id::text,e.request_id::text,e.operator_issuer,e.operator_subject,e.oauth_client_id
FROM audit.events e
LEFT JOIN LATERAL (
 SELECT name FROM management.apis WHERE $2 AND e.action LIKE 'api.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.applications WHERE $2 AND e.action LIKE 'application.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.developers WHERE $2 AND e.action LIKE 'developer.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.upstreams WHERE $2 AND e.action LIKE 'upstream.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.schemas WHERE $2 AND e.action LIKE 'schema.%' AND id::text=split_part(e.subject,'/',1)
) target ON true
WHERE ($2::boolean OR EXISTS(SELECT 1 FROM management.resource_permissions p
 WHERE p.actor_type=$3 AND p.actor_key=$4 AND p.scope='audit:read' AND (
 (p.resource_kind='api' AND (e.action LIKE 'api.%' AND p.resource_id::text=split_part(e.subject,'/',1)
 OR e.action IN ('developer.api_granted','developer.api_revoked') AND p.resource_id::text=split_part(e.subject,'/',2)))
 OR (p.resource_kind='developer' AND e.action LIKE 'developer.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='application' AND e.action LIKE 'application.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='upstream' AND e.action LIKE 'upstream.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='api_group' AND e.action LIKE 'group.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='change_set' AND e.action LIKE 'change-set.%' AND p.resource_id::text=split_part(e.subject,'/',1)))))
ORDER BY e.occurred_at DESC,e.id DESC LIMIT $1`, limit, actor(r.Context()).Role == "admin", managementAccess(r.Context()).ActorType(), actor(r.Context()).ID)
}

type dashboard struct {
	Developers    int64  `json:"developers"`
	Applications  int64  `json:"applications"`
	APIs          int64  `json:"apis"`
	Calls         int64  `json:"calls"`
	Errors        int64  `json:"errors"`
	ActiveVersion *int64 `json:"active_version"`
}

func (s *service) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := actor(ctx)
	var out dashboard
	err := s.DB.QueryRow(ctx, `WITH permitted AS (
 SELECT scope,resource_kind,resource_id FROM management.resource_permissions
 WHERE actor_type=$3 AND actor_key=$4 AND scope='overview:read'
), own_apps AS (
 SELECT app.id FROM management.applications app WHERE $2::boolean
 OR ($1<>'' AND app.developer_id::text=$1)
 OR ($1='' AND EXISTS(SELECT 1 FROM permitted p WHERE p.resource_kind='application' AND p.resource_id=app.id))
), calls AS (
 SELECT count(*) AS total,count(*) FILTER(WHERE outcome<>'success') AS failures FROM audit.calls c
 WHERE occurred_at>now()-interval '24 hours' AND ($2::boolean
 OR ($1<>'' AND c.app_id IN(SELECT id::text FROM own_apps))
 OR ($1='' AND EXISTS(SELECT 1 FROM permitted p WHERE
 (p.resource_kind='api' AND p.resource_id::text=c.api_id) OR
 (p.resource_kind='application' AND p.resource_id::text=c.app_id))))
)
SELECT
 (SELECT count(*) FROM management.developers d WHERE $2::boolean OR
 ($1='' AND EXISTS(SELECT 1 FROM permitted p WHERE p.resource_kind='developer' AND p.resource_id=d.id))),
 (SELECT count(*) FROM own_apps),total,failures,
 CASE WHEN $2::boolean THEN (SELECT version_id FROM gateway.active) ELSE NULL END
FROM calls`, a.DeveloperID, a.Role == "admin", managementAccess(ctx).ActorType(), a.ID).Scan(&out.Developers, &out.Applications, &out.Calls, &out.Errors, &out.ActiveVersion)
	if err == nil {
		if a.Role != "developer" {
			err = s.DB.QueryRow(ctx, `SELECT count(*) FROM management.apis a WHERE $1::boolean OR EXISTS(
 SELECT 1 FROM management.resource_permissions p WHERE p.actor_type=$2 AND p.actor_key=$3
 AND p.scope='overview:read' AND p.resource_kind='api' AND p.resource_id=a.id)`, a.Role == "admin", managementAccess(ctx).ActorType(), a.ID).Scan(&out.APIs)
		} else {
			var routes int
			catalog, readErr := s.publicRoutes(ctx, a.DeveloperID)
			if readErr == nil {
				routes = len(catalog)
			}
			out.APIs, err = int64(routes), readErr
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, out)
}

func (s *service) platformInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.browsers[r.Host]; !ok {
		http.NotFound(w, r)
		return
	}
	policy, ok := s.policy.Current()
	if !ok {
		platform.Problem(w, 503, "Platform settings unavailable")
		return
	}
	platform.JSON(w, 200, map[string]string{"title": policy.Title, "support_email": policy.SupportEmail})
}

func (s *service) settings(w http.ResponseWriter, r *http.Request) {
	policy, ok := s.policy.Current()
	if !ok {
		platform.Problem(w, 503, "Platform settings unavailable")
		return
	}
	platform.JSON(w, 200, policy)
}

func (s *service) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in contract.RuntimePolicy
	if !decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.SupportEmail = strings.TrimSpace(in.SupportEmail)
	if err := in.Validate(); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	ctx := r.Context()
	var result releaseResult
	if !s.change(w, r, func(tx pgx.Tx) error {
		var activeID int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&activeID); err != nil {
			return err
		}
		snapshot, err := loadRelease(ctx, tx, activeID)
		if err != nil {
			return err
		}
		snapshot.Policy = in
		return persistReleaseKind(ctx, tx, snapshot, "Operating settings updated", "policy", "settings.updated", "", &result)
	}) {
		return
	}
	s.policy.Refresh(ctx)
	s.notifyRelease(ctx, result)
	platform.JSON(w, 200, in)
}
