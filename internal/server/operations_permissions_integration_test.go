package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/statistics"
)

var fixtureTiming = contract.CallTiming{Authentication: new(int64), Attempts: []contract.CallAttempt{}}

func TestRestrictedOperationalViews(t *testing.T) {
	dbURL, writerURL := os.Getenv("SONAOPS_TEST_DEPLOYMENT_DB"), os.Getenv("SONAOPS_TEST_DEPLOYMENT_FIXTURE_DB")
	if dbURL == "" || writerURL == "" {
		t.Skip("requires dedicated operational-view database")
	}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	writer, err := pgxpool.New(ctx, writerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	s := &service{Resources: &platform.Resources{DB: pool}}
	up, group := seedBundleDeployment(t, ctx, s, "operations.test", "operations", "operations")
	route := fixtureDraftRoute(group, up.ID)

	one, err := s.persistAPIDraft(ctx, route, "", "operations.one", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	route.Path = "/api/v1/operations/two"
	two, err := s.persistAPIDraft(ctx, route, "", "operations.two", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var base int64
	if err = pool.QueryRow(ctx, "SELECT version_id FROM gateway.active").Scan(&base); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		api, method, code, outcome, reason, observation string
		status                                          int
		unknown                                         bool
	}{
		{one.ID, "POST", "OUTCOME_UNKNOWN", "expired", "token_expired", "ignored", 504, true},
		{two.ID, "GET", "OK", "success", "completed", "success", 200, false},
	} {
		developer, application := platform.UUID(), platform.UUID()
		if _, err = writer.Exec(ctx, "INSERT INTO management.developers(id,name,kind) VALUES($1,$2,'organization')", developer, developer); err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Exec(ctx, "INSERT INTO management.applications(id,developer_id,name) VALUES($1,$2,$3)", application, developer, "Operations "+sample.method); err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Exec(ctx, `INSERT INTO audit.calls(trace_id,span_id,
  request_id,app_id,api_id,method,status,code,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown,response_format,timing
) VALUES(md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1,$2,$3,$4,$5,$6,1,$7,$8,$9,$10,'json',$11)`, platform.UUID(), application, sample.api, sample.method, sample.status, sample.code,
			sample.outcome, sample.observation, sample.reason, sample.unknown, fixtureTiming); err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Exec(ctx, "INSERT INTO audit.events(actor,action,subject) VALUES($1,'api.updated',$2)", actor(ctx).ID, sample.api); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = writer.Exec(ctx, "INSERT INTO audit.events(actor,action,subject) VALUES($1,'settings.updated','global')", actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	operator := platform.UUID()
	limited := context.WithValue(context.Background(), identityKey{}, identity{ID: operator, Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID()})
	for _, scope := range []string{"overview:read", "logs:read", "audit:read", "releases:read"} {
		if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 VALUES('management_client',$1,$2,'api',$3,$4)`, operator, scope, one.ID, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the real restricted create path and inherited scope intersection,
	// including PostgreSQL UUID/text casts in grantCreatedAPI.
	writeCtx := context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"apis:write", "apis:read", "apis:simulate", "releases:publish", "bundles:import", "products:read"}})
	for _, scope := range []string{"apis:write", "apis:read", "apis:simulate", "releases:publish"} {
		for kind, id := range map[string]string{"api_group": group, "service": up.ID} {
			if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 VALUES('management_client',$1,$2,$3,$4,$5)`, operator, scope, kind, id, actor(ctx).ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	writable := route
	writable.Path = "/api/v1/operations/restricted"
	created, err := s.persistAPIDraft(writeCtx, writable, "", "operations.restricted", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.requireResource(writeCtx, "apis:read", "api", created.ID); err != nil {
		t.Fatal("creator cannot read its authorized API:", err)
	}
	if err = s.requireResource(writeCtx, "apis:status", "api", created.ID); err == nil {
		t.Fatal("creation escalated a scope absent from parents and token")
	}
	found, err := s.mcpDraft(writeCtx, created.Key)
	if err != nil || found.ID != created.ID {
		t.Fatalf("created API unavailable through MCP read: %+v %v", found, err)
	}
	verifyTaskTemplateDrafts(t, s, writeCtx, group, up.ID)
	forbidden := writable
	forbidden.GroupID = platform.UUID()
	forbidden.Path = "/api/v1/operations/forbidden"
	if _, err = s.persistAPIDraft(writeCtx, forbidden, "", "operations.forbidden", "", 0); err == nil {
		t.Fatal("cross-group create succeeded")
	}

	// A change-set owner and parent simulation grants do not grant simulation
	// of an existing API after its exact API permission is revoked.
	selected, err := s.planSelectedAPIs(writeCtx, []string{created.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Exec(ctx, "DELETE FROM management.resource_permissions WHERE actor_type='management_client' AND actor_key=$1 AND scope='apis:simulate' AND resource_kind='api' AND resource_id=$2", operator, created.ID); err != nil {
		t.Fatal(err)
	}
	sample := candidateSample{CaseKey: "success", APIID: created.ID, ExpectedService: &sampleService{}, Fixture: candidateFixture{Status: 200}, Expected: sampleResponse{Status: 200, Code: "OK", Data: json.RawMessage("null")}}
	if _, err = s.listCases(writeCtx, created.ID); err == nil {
		t.Fatal("revoked simulation scope allowed case listing")
	}
	if _, err = s.changeCase(writeCtx, created.ID, "blocked", 0, &caseDefinition{}); err == nil || !strings.Contains(err.Error(), "42501") {
		t.Fatalf("case update did not reject insufficient permissions: %v", err)
	}
	if _, err = s.runCandidateSample(writeCtx, selected.ID, sample); err == nil {
		t.Fatal("change-set owner bypassed revoked existing API simulation permission")
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM management.test_evidence WHERE change_set_id=$1", selected.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("denied simulation persisted evidence: %d %v", count, err)
	}
	// A portable CREATE candidate does not yet have an API resource. Its
	// explicitly granted target parents remain the authorization boundary.
	portable := fixtureBundle()
	portable.APIs[0].Key = "operations.candidate"
	portable.APIs[0].Definition.ConsumerVersion = &contract.APIVersionIdentity{FamilyID: "operations.candidate", Version: "v1"}
	portable.APIs[0].Definition.Path = "/api/v1/operations/candidate"
	portable.APIs[0].GroupKey = "operations"
	portable.APIs[0].ServiceKey = up.Identifier
	portable.Groups[0].Key = "operations"
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
SELECT 'management_client',$1,'products:read','product',product_id,$3 FROM management.api_groups WHERE id=$2`,
		operator, group, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	for kind, id := range map[string]string{"api_group": group, "service": up.ID} {
		if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'bundles:import',$2,$3,$4)`, operator, kind, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	candidatePlan, err := s.planBundleImport(writeCtx, bundlePlanInput{Bundle: portable})
	if err != nil {
		t.Fatal(err)
	}
	if len(candidatePlan.Candidates) != 1 {
		t.Fatalf("expected one CREATE candidate, got%+v", candidatePlan.Candidates)
	}
	sample.APIID = candidatePlan.Candidates[0].APIID
	result, err := s.runCandidateSample(writeCtx, candidatePlan.ID, sample)
	if err != nil || !result.Passed {
		t.Fatalf("authorized CREATE candidate failed: %+v %v", result, err)
	}
	// Global review scope and an unrelated API review grant must not review
	// an owned change set for another existing API.
	reviewCtx := context.WithValue(writeCtx, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"releases:review", "products:read"}})
	sample.APIID = created.ID
	if result, err = s.runCandidateSample(ctx, selected.ID, sample); err != nil || !result.Passed {
		t.Fatalf("admin evidence setup failed: %+v %v", result, err)
	}
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:review','api',$2,$3)`, operator, one.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.reviewCandidates(reviewCtx, selected.ID, selected.Revision); err == nil {
		t.Fatal("unrelated API review permission reviewed owned existing-API candidate")
	}
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM management.change_set_reviews WHERE change_set_id=$1", selected.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("denied review persisted approval: %d %v", count, err)
	}
	for kind, id := range map[string]string{"api_group": group, "service": up.ID} {
		if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:review',$2,$3,$4)`, operator, kind, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.reviewCandidates(reviewCtx, candidatePlan.ID, candidatePlan.Revision); err != nil {
		t.Fatal("authorized parent-based CREATE review failed:", err)
	}
	// Moving an existing API requires both source and target group authority.
	var targetGroup string
	if err = writer.QueryRow(ctx, `INSERT INTO management.api_groups(key,name,product_id)
VALUES('operations.target','Target',(SELECT product_id FROM management.api_groups WHERE id=$1)) RETURNING id::text`, group).Scan(&targetGroup); err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'apis:write','api_group',$2,$3)`, operator, targetGroup, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err = writer.Exec(ctx, "DELETE FROM management.resource_permissions WHERE actor_type='management_client' AND actor_key=$1 AND scope='apis:write' AND resource_kind='api_group' AND resource_id=$2", operator, group); err != nil {
		t.Fatal(err)
	}
	moved := created.Route
	moved.GroupID = targetGroup
	if _, err = s.persistAPIDraft(writeCtx, moved, created.ID, created.Key, "", created.Generation); err == nil {
		t.Fatal("API moved without source group permission")
	}
	var persistedGroup string
	if err = pool.QueryRow(ctx, "SELECT group_id::text FROM management.apis WHERE id=$1", created.ID).Scan(&persistedGroup); err != nil || persistedGroup != group {
		t.Fatalf("denied move changed original group: %s %v", persistedGroup, err)
	}
	initialCtx := context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"developers:write", "grants:write"}})
	initial, _ := json.Marshal(contract.DeveloperCreate{Name: "Restricted provision", Email: "restricted@example.invalid", Kind: "organization", APIIDs: []string{two.ID}})
	request := httptest.NewRequest(http.MethodPost, "/developers", bytes.NewReader(initial)).WithContext(initialCtx)
	response := httptest.NewRecorder()
	s.createDeveloper(response, request)
	if response.Code != 403 {
		t.Fatalf("initial authorization bypassed per-API grants: %d %s", response.Code, response.Body.String())
	}
	invoke := func(handler http.HandlerFunc, target any) {
		t.Helper()
		request := httptest.NewRequest("GET", "/", nil).WithContext(limited)
		response := httptest.NewRecorder()
		handler(response, request)
		if response.Code != 200 {
			t.Fatalf("operational query failed %d: %s", response.Code, response.Body.String())
		}
		if err = json.Unmarshal(response.Body.Bytes(), target); err != nil {
			t.Fatal(err)
		}
	}
	var overview dashboard
	invoke(s.overview, &overview)
	if overview.APIs != 1 || overview.Calls != 1 || overview.Errors != 1 || overview.Developers != 0 || overview.Applications != 0 || overview.ActiveVersion != nil {
		t.Fatalf("overview exposed ungranted aggregates: %+v", overview)
	}
	var calls []call
	invoke(s.calls, &calls)
	var analysis callAnalysis
	if _, err = writer.Exec(ctx, "UPDATE audit.calls SET service_id=$1 WHERE api_id=$2", up.ID, one.ID); err != nil {
		t.Fatal(err)
	}
	invoke(s.callAnalysisHTTP, &analysis)
	if !analysis.RequestedFrom.Before(analysis.RetainedFrom) || !analysis.From.Equal(analysis.RetainedFrom) {
		t.Fatalf("analysis did not report clipped call retention: %+v", analysis)
	}
	if len(analysis.Groups) != 1 || analysis.Groups[0].Count != 1 || analysis.Groups[0].Reason != "token_expired" || analysis.Groups[0].P95 == nil || *analysis.Groups[0].P95 != 1 || analysis.Groups[0].Trace == "" || analysis.Groups[0].ServiceID != "" || analysis.Groups[0].Distribution[5] != 1 || len(analysis.Groups[0].Signature) != 64 {
		t.Fatalf("unexpected grouped results: %+v", analysis)
	}
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = "version_id=42&protocol=http&min_latency_ms=1"
		s.callAnalysisHTTP(w, r)
	}, &analysis)
	if len(analysis.Groups) != 0 {
		t.Fatal("version filter ignored")
	}
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = "service_id=" + up.ID
		s.callAnalysisHTTP(w, r)
	}, &analysis)
	if len(analysis.Groups) != 0 {
		t.Fatal("invisible service revealed")
	}
	if _, err = writer.Exec(ctx, `UPDATE audit.calls SET deviation='request_query',termination_reason='request_rejected' WHERE api_id=$1`, one.ID); err != nil {
		t.Fatal(err)
	}
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = "deviations=true&service_id=" + up.ID
		s.callAnalysisHTTP(w, r.WithContext(ctx))
	}, &analysis)
	if len(analysis.Groups) != 1 || analysis.Groups[0].Deviation != "request_query" || analysis.Groups[0].ServiceID != up.ID {
		t.Fatalf("unexpected contract group %+v", analysis)
	}
	if _, err = writer.Exec(ctx, `UPDATE audit.calls SET deviation=NULL,termination_reason='token_expired' WHERE api_id=$1`, one.ID); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 1 || calls[0].APIID != one.ID || calls[0].Diagnostics != nil {
		t.Fatalf("logs exposed ungranted API: %+v", calls)
	}
	if got := calls[0]; got.AppName != "" || got.APIName != "" || got.APIPath != "" {
		t.Fatalf("log access alone exposed resource metadata: %+v", got)
	}
	var hiddenID string
	if err = writer.QueryRow(ctx, "SELECT request_id FROM audit.calls WHERE api_id=$1 LIMIT 1", two.ID).Scan(&hiddenID); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{hiddenID, calls[0].RequestID} {
		var detail []call
		invoke(func(w http.ResponseWriter, r *http.Request) {
			r.URL.RawQuery = "request_id=" + key
			s.calls(w, r)
		}, &detail)
		if key == hiddenID && len(detail) != 0 || key != hiddenID && (len(detail) != 1 || detail[0].Diagnostics == nil || detail[0].Diagnostics.VersionID != nil || detail[0].Diagnostics.Timing.Authentication == nil) {
			t.Fatalf("unexpected scoped timing %+v", detail)
		}
	}
	for _, key := range []string{hiddenID, calls[0].RequestID} {
		var id string
		if err = writer.QueryRow(ctx, "SELECT trace_id FROM audit.calls WHERE request_id=$1", key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		var detail []call
		invoke(func(w http.ResponseWriter, r *http.Request) {
			r.URL.RawQuery = "trace_id=" + id + "&request_id=" + key
			s.calls(w, r)
		}, &detail)
		if key == hiddenID && len(detail) != 0 || key != hiddenID && (len(detail) != 1 || detail[0].Diagnostics.TraceID != id || len(detail[0].Diagnostics.SpanID) != 16) {
			t.Fatalf("unexpected scoped trace %+v", detail)
		}
	}
	var namedCalls []call
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = url.Values{"application": {"Operations POST"}, "api_id": {one.ID}}.Encode()
		s.calls(w, r.WithContext(ctx))
	}, &namedCalls)
	if len(namedCalls) != 1 || namedCalls[0].AppName != "Operations POST" ||
		namedCalls[0].APIName != one.Route.Name || namedCalls[0].APIPath != one.Route.Path ||
		namedCalls[0].RequestID != calls[0].RequestID {
		t.Fatalf("admin logs did not resolve visible resources: %+v", namedCalls)
	}
	if got := calls[0]; got.ResultGroup != "rejected" || got.Protocol != "http" || got.ResponseFormat != "json" ||
		got.Outcome != "expired" || got.TerminationReason != "token_expired" || !got.WriteOutcomeUnknown || got.ServiceObservation != "ignored" {
		t.Fatalf("logs lost execution details: %+v", got)
	}
	for _, test := range []struct {
		query string
		count int
	}{
		{"result_group=rejected&outcome=expired&termination_reason=token_expired&protocol=http&min_latency_ms=1&status=504", 1},
		{"result_group=unsuccessful", 1},
		{"result_group=errors", 0},
		{"result_group=success", 0},
		{"protocol=websocket", 0},
		{"min_latency_ms=2", 0},
		{"termination_reason=business_rejected", 0},
		{"outcome=service_failure", 0},
	} {
		var filtered []call
		invoke(func(w http.ResponseWriter, r *http.Request) {
			r.URL.RawQuery = test.query
			s.calls(w, r)
		}, &filtered)
		if len(filtered) != test.count {
			t.Fatalf("log filter %q returned unexpected calls: %+v", test.query, filtered)
		}
	}
	var workspace overviewWorkspace
	invoke(s.overviewWorkspace, &workspace)
	if workspace.Total != 1 || workspace.Rejected != 1 || workspace.Errors != 0 || workspace.APIs != 1 ||
		workspace.Confirmation != nil || workspace.PublishedAt != nil || workspace.PublishedBy != nil || len(workspace.Changes) > 0 ||
		workspace.Groups != 0 || workspace.Services != 0 || workspace.Applications != 0 ||
		workspace.Developers != 0 || workspace.ActiveVersion != nil || workspace.Deployment != nil {
		t.Fatalf("workspace exposed ungranted aggregates: %+v", workspace)
	}
	if len(workspace.Reasons) != 1 || workspace.Reasons[0] != (statistics.Reason{Reason: "token_expired", Category: "rejected", Count: 1}) ||
		len(workspace.TopAPIs.Volume) != 0 || len(workspace.TopAPIs.Rejected) != 0 {
		t.Fatalf("unexpected workspace breakdown: %+v", workspace)
	}
	if workspace.To.Sub(workspace.From) != 24*time.Hour || len(workspace.Buckets) != 24 || len(workspace.Unavailable) > 0 ||
		workspace.ComparisonComplete || !workspace.RetainedFrom.After(workspace.From) {
		t.Fatalf("invalid hourly workspace: %+v", workspace)
	}
	from := workspace.From
	var total, failed int64
	for _, bucket := range workspace.Buckets {
		if !bucket.From.Equal(from) || !bucket.From.Before(bucket.To) || bucket.To.Sub(bucket.From) > time.Hour {
			t.Fatalf("invalid bucket boundary: %+v", bucket)
		}
		from = bucket.To
		total += bucket.Total
		failed += bucket.Rejected
	}
	if !from.Equal(workspace.To) || total != workspace.Total || failed != workspace.Rejected {
		t.Fatalf("bucket totals or boundaries do not match workspace: %+v", workspace)
	}

	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = "range=7d"
		s.overviewWorkspace(w, r)
	}, &workspace)
	if workspace.To.Sub(workspace.From) != 7*24*time.Hour || len(workspace.Buckets) != 28 || workspace.Total != 1 {
		t.Fatalf("invalid seven-day workspace: %+v", workspace)
	}

	occurredAt := calls[0].OccurredAt.Format(time.RFC3339Nano)
	retentionResponse := httptest.NewRecorder()
	s.calls(retentionResponse, httptest.NewRequest(http.MethodGet, "/?to="+url.QueryEscape(workspace.From.Format(time.RFC3339Nano)), nil).WithContext(limited))
	retainedFrom, parseErr := time.Parse(time.RFC3339Nano, retentionResponse.Header().Get(callRetentionHeader))
	if retentionResponse.Code != http.StatusOK || parseErr != nil || !retainedFrom.Equal(workspace.RetainedFrom) ||
		strings.TrimSpace(retentionResponse.Body.String()) != "[]" {
		t.Fatalf("unexpected call history outside retention: %s (%s)", retentionResponse.Body, retainedFrom)
	}
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = url.Values{"from": {occurredAt}, "api_id": {one.ID}}.Encode()
		s.calls(w, r)
	}, &calls)
	if len(calls) != 1 || calls[0].APIID != one.ID {
		t.Fatalf("log filter must include the start timestamp: %+v", calls)
	}
	invoke(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = url.Values{"to": {occurredAt}}.Encode()
		s.calls(w, r)
	}, &calls)
	if len(calls) != 0 {
		t.Fatalf("log filter must exclude the end timestamp: %+v", calls)
	}

	for _, test := range []struct {
		handler http.HandlerFunc
		query   string
	}{
		{s.overviewWorkspace, "range=30d"},
		{s.calls, "result_group=failed"},
		{s.calls, "result_group=rejected&result_group=success"},
		{s.calls, "outcome=unknown"},
		{s.calls, "termination_reason=other"},
		{s.calls, "protocol=unknown"},
		{s.calls, "min_latency_ms=-1"},
		{s.calls, "min_latency_ms=1.5"},
		{s.calls, "min_latency_ms=2147483648"},
		{s.calls, url.Values{"from": {"invalid"}}.Encode()},
		{s.calls, url.Values{"from": {occurredAt}, "to": {occurredAt}}.Encode()},
	} {
		response := httptest.NewRecorder()
		test.handler(response, httptest.NewRequest(http.MethodGet, "/?"+test.query, nil).WithContext(limited))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid filter %q returned %d: %s", test.query, response.Code, response.Body.String())
		}
	}

	var events []event
	invoke(s.events, &events)
	if len(events) == 0 {
		t.Fatal("explicitly authorized audit entries were omitted")
	}
	for _, event := range events {
		if event.Subject != one.ID {
			t.Fatalf("unscoped audit entry escaped: %+v", event)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadRelease(ctx, tx, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []api{one, two} {
		item.ConsumerVersion = initialAPIVersion(item.Key)
		if _, err := recordAPIRevision(ctx, tx, item.Route, item.Generation); err != nil {
			t.Fatal(err)
		}
		snapshot.Routes = append(snapshot.Routes, item.Route)
	}
	var restoreTarget releaseResult
	if err = persistReleaseKind(ctx, tx, snapshot, "operational rollback baseline", "system", "fixture.publish", "", &restoreTarget); err != nil {
		t.Fatal(err)
	}
	for i := range snapshot.Routes {
		snapshot.Routes[i].Description = "Compatible change before restore"
	}
	if err = persistReleaseKind(ctx, tx, snapshot, "operational diff", "system", "fixture.publish", "", &releaseResult{}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	beforeAPIs, err := s.compareReleases(limited, base)
	if err != nil || len(beforeAPIs.Removed) != 0 || len(beforeAPIs.Changed) != 0 {
		t.Fatalf("restoring a release before the first publications would change managed API versions: %+v, %v", beforeAPIs, err)
	}
	diff, err := s.compareReleases(limited, restoreTarget.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Changed) != 1 || diff.Changed[0].ID != one.ID {
		t.Fatalf("historical diff exposed ungranted API: %+v", diff)
	}

	// Historical restoration needs exact review rights for all changed APIs,
	// even when every candidate already passed its tests.
	restorePlan, err := s.planHistoricalRelease(ctx, restoreTarget.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restorePlan.Removed) != 0 || len(restorePlan.Changed) != 2 || len(restorePlan.Candidates) != 2 {
		t.Fatalf("expected a compatible change to each published API: %+v", restorePlan)
	}
	reviewLifecyclePlan(t, s, ctx, restorePlan)
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:review','change_set',$2,$3)`, operator, restorePlan.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.reviewCandidates(reviewCtx, restorePlan.ID, restorePlan.Revision); err == nil {
		t.Fatal("restore review bypassed an ungranted API")
	}
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:review','api',$2,$3)`, operator, two.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	approvedRestore, err := s.reviewCandidates(reviewCtx, restorePlan.ID, restorePlan.Revision)
	if err != nil {
		t.Fatal("fully granted restore review failed:", err)
	}
	// Ordinary publication rights cannot retain a rollback capability after its
	// global scope or any restored API's rollback permission has been revoked.
	for kind, ids := range map[string][]string{"api": {one.ID, two.ID}, "change_set": {restorePlan.ID}} {
		for _, id := range ids {
			if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:publish',$2,$3,$4)`, operator, kind, id, actor(ctx).ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = writer.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'releases:rollback','api',$2,$3)`, operator, one.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	var beforeRollback int64
	if err = pool.QueryRow(ctx, "SELECT version_id FROM gateway.active").Scan(&beforeRollback); err != nil {
		t.Fatal(err)
	}
	for _, scopes := range [][]string{{"releases:publish"}, {"releases:publish", "releases:rollback"}} {
		publishCtx := context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: scopes})
		_, err = s.commitAPIChanges(publishCtx, restorePlan.ID, bundlePublishInput{Revision: approvedRestore.Revision})
		var denied *pgconn.PgError
		if !errors.As(err, &denied) || denied.Code != "42501" {
			t.Fatalf("revoked rollback rights must deny42501 for%v: %v", scopes, err)
		}
		var afterRollback int64
		var state string
		if err = pool.QueryRow(ctx, "SELECT version_id FROM gateway.active").Scan(&afterRollback); err != nil {
			t.Fatal(err)
		}
		if err = pool.QueryRow(ctx, "SELECT status FROM management.change_sets WHERE id=$1", restorePlan.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if afterRollback != beforeRollback || state != "planned" {
			t.Fatalf("rejected rollback mutatedactive/status: %d %s", afterRollback, state)
		}
	}
	verifyOverviewWindows(t, ctx, limited, s, writer, one, two)
	verifyMigrationImpact(t, ctx, s, writer, one, two)
	verifyQuality(t, ctx, limited, s, writer, one.ID)
	verifyProductGrantChanges(t, ctx, s, writer, up.ID, group)
}

// Verify atomic family creation and permission inheritance through the same
// service used by HTTP and MCP, against the actual restricted database role.
func verifyTaskTemplateDrafts(t *testing.T, s *service, ctx context.Context, group, service string) {
	t.Helper()
	input := taskTemplateInput{Name: "Atomic jobs", Key: "atomic.jobs", GroupID: group, ServiceID: service, PublicBasePath: "atomic-jobs", ServiceBasePath: "/jobs", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", IncludeEvents: true, ResultFormat: "raw"}
	plan, err := s.planTaskTemplate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	last := plan.APIs[len(plan.APIs)-1]
	if _, err = s.persistAPIDraft(ctx, last.Route, "", last.Key, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err = s.createTaskTemplate(ctx, taskTemplateApply{Input: input, Revision: plan.Revision}); err == nil {
		t.Fatal("late family collision was accepted")
	}
	var count int
	if err = s.DB.QueryRow(ctx, "SELECT count(*) FROM management.apis WHERE key LIKE 'atomic.jobs.%'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial family persisted: %d %v", count, err)
	}
	input.Key = "allowed.jobs"
	input.PublicBasePath = "allowed-jobs"
	plan, err = s.planTaskTemplate(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.createTaskTemplate(ctx, taskTemplateApply{Input: input, Revision: plan.Revision})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err = s.requireResource(ctx, "apis:read", "api", row.ID); err != nil {
			t.Fatal("creator cannot read family", err)
		}
		if err = s.requireResource(ctx, "apis:status", "api", row.ID); err == nil {
			t.Fatal("template escalated absent scope")
		}
	}
	input.GroupID = platform.UUID()
	if _, err = s.planTaskTemplate(ctx, input); err == nil {
		t.Fatal("cross-group task template accepted")
	}
}

// Compare the portal's exact drill-downs with the same published-route and
// application grants as its overview. Streaming filters use time to first event.
func verifyPortalCallFilters(t *testing.T, s *service, portal context.Context, first, second, visible, hidden string) {
	t.Helper()
	denied := httptest.NewRecorder()
	s.calls(denied, httptest.NewRequest(http.MethodGet, "/?trace_id=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", nil).WithContext(portal))
	if denied.Code != http.StatusBadRequest {
		t.Fatal("portal accepted trace lookup")
	}
	for _, test := range []struct {
		query string
		count int
	}{
		{"application_id=" + first + "&api_id=" + visible + "&protocol=http&result_group=rejected&termination_reason=business_rejected&status=200", 14},
		{"application_id=" + first + "&result_group=errors", 0},
		{"application_id=" + second + "&protocol=stream", 2},
		{"protocol=stream&min_latency_ms=0", 1},
		{"protocol=stream&min_latency_ms=9", 1},
		{"protocol=stream&min_latency_ms=10", 0},
		{"protocol=websocket&result_group=success", 1},
		{"protocol=http&min_latency_ms=9000", 0},
		{"api_id=" + hidden, 0},
		{"request_id=forbidden-request", 0},
	} {
		rec := httptest.NewRecorder()
		s.calls(rec, httptest.NewRequest(http.MethodGet, "/?"+test.query, nil).WithContext(portal))
		var rows []call
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rows) != nil || rows == nil || len(rows) != test.count {
			t.Fatalf("portal logs for %s returned %d %s", test.query, rec.Code, rec.Body.String())
		}
		for _, row := range rows {
			if row.APIID != visible || (row.AppID != first && row.AppID != second) || row.ServiceObservation != "" || row.Diagnostics != nil {
				t.Fatalf("portal logs exposed private metadata: %+v", row)
			}
		}
	}
}
