package server

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
	"github.com/sonaops/sonaops-connect/internal/server/statistics"
)

var traceIDPattern = regexp.MustCompile("^[0-9a-f]{32}$")

const callRetentionHeader = "Sonaops-Log-Retained-From"

type callDiagnostics struct {
	TraceID   string              `json:"trace_id"`
	SpanID    string              `json:"span_id"`
	VersionID *int64              `json:"version_id"`
	Timing    contract.CallTiming `json:"timing"`
}

type call struct {
	Diagnostics         *callDiagnostics `json:"diagnostics,omitempty"`
	ResultGroup         string           `json:"result_group"`
	Protocol            string           `json:"protocol"`
	ResponseFormat      string           `json:"response_format"`
	Outcome             string           `json:"outcome"`
	ServiceObservation  string           `json:"service_observation,omitempty"`
	TerminationReason   string           `json:"termination_reason"`
	WriteOutcomeUnknown bool             `json:"write_outcome_unknown"`
	EventCount          int64            `json:"event_count"`
	ResponseBytes       int64            `json:"response_bytes"`
	FirstEventMS        int64            `json:"first_event_ms"`
	OccurredAt          time.Time        `json:"occurred_at"`
	RequestID           string           `json:"request_id"`
	AppName             string           `json:"app_name"`
	APIName             string           `json:"api_name"`
	APIPath             string           `json:"api_path"`
	Cursor              string           `json:"cursor"`
	AppID               string           `json:"app_id"`
	APIID               string           `json:"api_id"`
	Method              string           `json:"method"`
	Status              int              `json:"status"`
	Code                string           `json:"code"`
	LatencyMS           int              `json:"latency_ms"`
	CanDebug            bool             `json:"can_debug"`
}

var callLogFilters = []struct {
	name   string
	values []string
}{
	{"result_group", []string{"success", "rejected", "canceled", "errors", "unsuccessful"}},
	{"protocol", []string{"http", "stream", "websocket", "unmatched"}},
	{"outcome", contract.CallOutcomes[:]},
	{"termination_reason", contract.CallTerminationReasons[:]},
}

const callVisibilitySQL = `FROM audit.calls c` + callFiltersSQL

const callFiltersSQL = `
LEFT JOIN management.applications app ON app.id::text=c.app_id AND (
  $11 OR app.developer_id::text=$1 OR ($1='' AND $12 AND EXISTS (
    SELECT 1 FROM management.resource_permissions p WHERE p.actor_type=$7 AND p.actor_key=$8
    AND p.scope='applications:read' AND p.resource_kind='application' AND p.resource_id=app.id)))
LEFT JOIN management.apis api ON api.id::text=c.api_id AND $1='' AND (
  $11 OR ($13 AND EXISTS (
    SELECT 1 FROM management.resource_permissions p WHERE p.actor_type=$7 AND p.actor_key=$8
    AND p.scope='apis:read' AND p.resource_kind='api' AND p.resource_id=api.id)))
LEFT JOIN jsonb_to_recordset($14::jsonb) AS exposed(id text,name text,path text) ON exposed.id=c.api_id
WHERE ($1='' OR (app.id IS NOT NULL AND exposed.id IS NOT NULL))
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
AND ($25='' OR c.trace_id=$25)
AND ($18::timestamptz IS NULL OR (c.occurred_at,c.id) < ($18,$19::bigint))
AND ($20='' OR audit.call_category(c.outcome,c.termination_reason)=$20
  OR ($20='unsuccessful' AND audit.call_category(c.outcome,c.termination_reason)<>'success'))
AND ($21='' OR c.outcome=$21) AND ($22='' OR c.termination_reason=$22)
AND ($23='' OR c.protocol=$23)
AND ($24::bigint IS NULL OR CASE WHEN c.protocol='stream'
  THEN c.event_count>0 AND c.first_event_ms >= $24 ELSE c.latency_ms >= $24 END)
AND ($26::bigint IS NULL OR c.version_id=$26)
`

func (s *service) calls(w http.ResponseWriter, r *http.Request) {
	s.readCalls(w, r, false)
}
func (s *service) readCalls(w http.ResponseWriter, r *http.Request, analysis bool) {
	query := r.URL.Query()
	for _, values := range query {
		if len(values) > 1 {
			platform.Problem(w, http.StatusBadRequest, "Invalid log filters")
			return
		}
	}
	for _, filter := range callLogFilters {
		if value := query.Get(filter.name); value != "" && !slices.Contains(filter.values, value) {
			platform.Problem(w, http.StatusBadRequest, "Invalid log filters")
			return
		}
	}
	var minLatency *int64
	if value := query.Get("min_latency_ms"); value != "" {
		ms, err := strconv.ParseInt(value, 10, 32)
		if err != nil || ms < 0 {
			platform.Problem(w, http.StatusBadRequest, "Invalid log filters")
			return
		}
		minLatency = &ms
	}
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
	traceID := query.Get("trace_id")
	if traceID != "" && (identity.DeveloperID != "" || !traceIDPattern.MatchString(traceID) || traceID == strings.Repeat("0", 32)) {
		platform.Problem(w, http.StatusBadRequest, "Invalid log filters")
		return
	}
	if identity.Role == "developer" && identity.DeveloperID == "" {
		platform.Problem(w, http.StatusForbidden, "Developer identity required")
		return
	}
	var version *int64
	if query.Has("version_id") {
		id, e := strconv.ParseInt(query.Get("version_id"), 10, 64)
		if e != nil || id <= 0 || identity.DeveloperID != "" {
			platform.Problem(w, 400, "Invalid version")
			return
		}
		version = &id
	}
	if !analysis && (query.Has("deviations") || query.Has("service_id")) {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	if analysis {
		if (query.Has("deviations") && query.Get("deviations") != "true") || (query.Has("service_id") && !platform.IsUUID(query.Get("service_id"))) {
			platform.Problem(w, 400, "Invalid analysis filters")
			return
		}
		if identity.DeveloperID != "" || query.Has("before") {
			platform.Problem(w, 400, "Invalid analysis filters")
			return
		}
		if to == nil {
			end := time.Now().UTC()
			to = &end
		}
		if from == nil {
			start := to.Add(-24 * time.Hour)
			from = &start
		}
		if !from.Before(*to) || to.Sub(*from) > 30*24*time.Hour {
			platform.Problem(w, 400, "Select up to 30 days")
			return
		}
	}
	// Use the same published, authorized routes as the portal catalog.
	type logResource struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
	}
	resources := []logResource{}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if identity.DeveloperID != "" {
		// A revocation or new publication cannot race the log query.
		routes, err := catalog.PublicContracts(ctx, tx, identity.DeveloperID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, route := range routes {
			resources = append(resources, logResource{route.ID, route.Name, route.Path})
		}
	}
	retainedFrom, err := statistics.RetainedSince(ctx, tx, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	requestedFrom := from
	if from == nil || from.Before(retainedFrom) {
		from = &retainedFrom
	}
	if to != nil && !from.Before(*to) {
		from = to
	}
	args := []any{identity.DeveloperID, appID, apiID, status, limit,
		identity.Role == "admin" || identity.Role == "developer", managementAccess(ctx).ActorType(), identity.ID, from, to,
		identity.Role == "admin", hasManagementScopes(ctx, "applications:read"), hasManagementScopes(ctx, "apis:read"),
		resources, appSearch, apiSearch, requestID, before, beforeID,
		query.Get("result_group"), query.Get("outcome"), query.Get("termination_reason"), query.Get("protocol"), minLatency, traceID, version}
	if analysis {
		args = append(args, hasManagementScopes(ctx, "services:read"), query.Get("service_id"), query.Has("deviations"))
		report := callAnalysis{From: *from, To: *to, RequestedFrom: *requestedFrom, RetainedFrom: retainedFrom, Groups: []callCohort{}}
		s.analyzeCalls(w, r, tx, args, report)
		return
	}
	rows, err := tx.Query(ctx, `SELECT
CASE WHEN $1='' AND $17<>'' THEN jsonb_build_object('trace_id',c.trace_id,'span_id',c.span_id,'version_id',c.version_id,'timing',c.timing) END,
audit.call_category(c.outcome,c.termination_reason),c.protocol,c.response_format,
c.outcome,CASE WHEN $1='' THEN c.service_observation ELSE '' END,c.termination_reason,c.write_outcome_unknown,
c.event_count,c.response_bytes,c.first_event_ms,c.occurred_at,c.request_id,
coalesce(app.name,''),coalesce(exposed.name,api.name,''),coalesce(exposed.path,api.path,''),
to_char(c.occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') || '/' || c.id::text,
c.app_id,c.api_id,c.method,c.status,c.code,c.latency_ms,
($1<>'' AND app.enabled AND exposed.id IS NOT NULL AND EXISTS (
  SELECT 1 FROM management.application_apis g WHERE g.application_id=app.id AND g.api_id::text=c.api_id))
`+callVisibilitySQL+`
ORDER BY c.occurred_at DESC,c.id DESC LIMIT $5`, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[call])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(callRetentionHeader, retainedFrom.Format(time.RFC3339Nano))
	platform.JSON(w, http.StatusOK, items)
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
	service := r.URL.Query().Get("service_id")
	limit, err := positiveFilter(r.URL.Query().Get("limit"), 200, 50)
	if err != nil || (service != "" && !platform.IsUUID(service)) {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	list[event](w, r, s, nil, `SELECT e.occurred_at,e.actor,e.action,e.subject,coalesce(target.name,''),
e.actor_type,e.credential_id::text,e.request_id::text,e.operator_issuer,e.operator_subject,e.oauth_client_id
FROM audit.events e
LEFT JOIN LATERAL (
 SELECT name FROM management.apis WHERE $2 AND e.action LIKE 'api.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.applications WHERE $2 AND e.action LIKE 'application.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.developers WHERE $2 AND e.action LIKE 'developer.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.services WHERE $2 AND e.action LIKE 'service.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.products WHERE $2 AND e.action LIKE 'product.%' AND id::text=split_part(e.subject,'/',1)
 UNION ALL
 SELECT name FROM management.schemas WHERE $2 AND e.action LIKE 'schema.%' AND id::text=split_part(e.subject,'/',1)
) target ON true
WHERE ($5='' OR (e.action LIKE 'service.%' AND split_part(e.subject,'/',1)=$5))
AND ($2::boolean OR EXISTS(SELECT 1 FROM management.resource_permissions p
 WHERE p.actor_type=$3 AND p.actor_key=$4 AND p.scope='audit:read' AND (
 (p.resource_kind='api' AND (e.action LIKE 'api.%' AND p.resource_id::text=split_part(e.subject,'/',1)
 OR e.action IN ('developer.api_granted','developer.api_revoked') AND p.resource_id::text=split_part(e.subject,'/',2)))
 OR (p.resource_kind='developer' AND e.action LIKE 'developer.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='application' AND e.action LIKE 'application.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='service' AND e.action LIKE 'service.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='product' AND e.action LIKE 'product.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='api_group' AND e.action LIKE 'group.%' AND p.resource_id::text=split_part(e.subject,'/',1))
 OR (p.resource_kind='change_set' AND e.action LIKE 'change-set.%' AND p.resource_id::text=split_part(e.subject,'/',1)))))
ORDER BY e.occurred_at DESC,e.id DESC LIMIT $1`, limit, actor(r.Context()).Role == "admin", managementAccess(r.Context()).ActorType(), actor(r.Context()).ID, service)
}

type dashboard struct {
	Developers    int64  `json:"developers"`
	Applications  int64  `json:"applications"`
	APIs          int64  `json:"apis"`
	Calls         int64  `json:"calls"`
	Errors        int64  `json:"errors"`
	ActiveVersion *int64 `json:"active_version"`
}

// overview serves the compact management API. The two browser workspaces
// have dedicated handlers and never share developer or operator scope.
func (s *service) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := actor(ctx)
	var out dashboard
	err := s.DB.QueryRow(ctx, overviewPermissionsSQL+`
SELECT
 (SELECT count(*) FROM management.developers d WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='developer' AND p.resource_id=d.id)),
 (SELECT count(*) FROM management.applications a WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='application' AND p.resource_id=a.id)),
 (SELECT count(*) FROM management.apis a WHERE $1 OR EXISTS (
    SELECT 1 FROM permitted p WHERE p.resource_kind='api' AND p.resource_id=a.id)),
 count(*),count(*) FILTER(WHERE audit.call_category(c.outcome,c.termination_reason)<>'success'),
 CASE WHEN $1 THEN (SELECT version_id FROM gateway.active) END
FROM audit.calls c
WHERE occurred_at>=now()-interval '24 hours' AND occurred_at<now()
AND ($1 OR EXISTS (SELECT 1 FROM permitted p WHERE
 (p.resource_kind='api' AND p.resource_id::text=c.api_id) OR
 (p.resource_kind='application' AND p.resource_id::text=c.app_id)))`,
		a.Role == "admin", managementAccess(ctx).ActorType(), a.ID).
		Scan(&out.Developers, &out.Applications, &out.APIs, &out.Calls, &out.Errors, &out.ActiveVersion)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, http.StatusOK, out)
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
