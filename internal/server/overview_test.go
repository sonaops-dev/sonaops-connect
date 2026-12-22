package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/statistics"
)

func TestOverviewWindows(t *testing.T) {
	now := time.Date(2026, time.June, 1, 17, 12, 37, 356123456, time.FixedZone("local", 8*60*60))
	for _, tc := range []struct {
		query   string
		buckets int
		step    time.Duration
	}{
		{"", 24, time.Hour}, {"range=1h", 12, 5 * time.Minute}, {"range=24h", 24, time.Hour}, {"range=7d", 28, 6 * time.Hour},
		{"range=1h&range=7d", 0, 0}, {"range=30d", 0, 0},
	} {
		r := httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil)
		window, ok := statistics.ParseWindow(r.URL.Query(), now)
		if ok != (tc.buckets != 0) || ok && (window.Step != tc.step || !window.To.Equal(now.Truncate(time.Millisecond)) || window.To.Sub(window.From) != time.Duration(tc.buckets)*tc.step) {
			t.Fatalf("wrong window for %s: %+v", tc.query, window)
		}
	}
}

// Invoked after TestRestrictedOperationalViews publishes two APIs in the
// disposable deployment database. Only the first is visible to this owner.
func verifyOverviewWindows(t *testing.T, admin, limited context.Context, s *service, writer *pgxpool.Pool, one, two api) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := writer.Exec(admin, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, first, second := platform.UUID(), platform.UUID(), platform.UUID()
	exec("INSERT INTO management.developers(id,name,kind) VALUES($1,'Overview owner','organization')", owner)
	exec("INSERT INTO management.applications(id,developer_id,name) VALUES($1,$2,'First'),($3,$2,'Second')", first, owner, second)
	exec("INSERT INTO auth.credentials(application_id,digest) VALUES($1,'private-credential-value')", first)
	exec("INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by) VALUES($1,$2,$3)", owner, one.ID, actor(admin).ID)
	exec("INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES($1,$2,$3),($4,$2,$3)", first, owner, one.ID, second)
	exec("UPDATE audit.call_retention SET oldest_intact_at=now()-interval '90 minutes'")
	// HTTP 200 is independent of the business outcome. Percentiles below
	// are exact discrete observations from the fourteen 1..14 ms samples.
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,
 outcome,service_observation,termination_reason,write_outcome_unknown)
 SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$3::jsonb,now()-n*interval '1 minute',gen_random_uuid()::text,$1,$2,'GET',200,'OUT_OF_STOCK','json',n,
 'rejected','ignored','business_rejected',false FROM generate_series(1,14) n`, first, one.ID, fixtureTiming)
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,
 outcome,service_observation,termination_reason,write_outcome_unknown,event_count,first_event_ms) VALUES
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '80 minutes',gen_random_uuid()::text,$1,$3,'GET',429,'RATE_LIMIT','json',110,'resource_limit','ignored','rate_limit',false,0,0),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '10 minutes',gen_random_uuid()::text,$2,$3,'GET',200,'OK','sse',99000,'success','success','stream_closed',false,10,9),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '5 minutes',gen_random_uuid()::text,$2,$3,'GET',502,'TIMEOUT','ndjson',40000,'service_failure','failure','first_event_timeout',false,0,0),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '4 minutes',gen_random_uuid()::text,$2,$3,'GET',101,'OK','websocket',90000,'success','success','stream_closed',false,8,99),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '3 minutes',gen_random_uuid()::text,$2,$3,'GET',499,'CANCELED','unmatched',2000,'cancelled','ignored','client_cancelled',false,0,0),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$5,now()-interval '1 minute','forbidden-request',$1,$4,'GET',403,'FORBIDDEN','json',1,'rejected','ignored','authorization',false,0,0)`, first, second, one.ID, two.ID, fixtureTiming)

	portal := context.WithValue(context.Background(), identityKey{}, identity{Role: "developer", ID: platform.UUID(), DeveloperID: owner})
	invoke := func(ctx context.Context, handler http.HandlerFunc, query string, status int, target any) string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/?"+query, nil).WithContext(ctx))
		if rec.Code != status {
			t.Fatalf("GET %s returned %d: %s", query, rec.Code, rec.Body.String())
		}
		if target != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Body.String()
	}
	var app portalOverview
	payload := invoke(portal, s.portalOverview, "range=1h&application_id="+first, 200, &app)
	if len(app.Unavailable) != 0 || app.Total != 14 || app.Success != 0 || app.Rejected != 14 || app.Errors != 0 || app.Canceled != 0 ||
		app.Previous.Total != 1 || app.Previous.Rejected != 1 || app.ComparisonComplete || app.RetainedFrom.After(app.From) ||
		app.FirstSuccessAt != nil || len(app.Applications) != 2 ||
		app.APIs != 1 || !app.Applications[0].HasCredentials || app.Applications[1].HasCredentials || app.Applications[1].Total != 4 ||
		len(app.Applications[0].APIIDs) != 1 || app.Applications[0].APIIDs[0] != one.ID || len(app.RecentFailures) != 5 ||
		app.RecentFailures[0].Status != 200 || app.RecentFailures[0].Category != "rejected" || app.RecentFailures[0].ApplicationID != first {
		t.Fatalf("incorrect application overview: %s", payload)
	}
	for _, hidden := range []string{two.ID, "forbidden-request", "private-credential-value", "service_observation", "actor_name", "policy_digest"} {
		if strings.Contains(payload, hidden) {
			t.Fatalf("portal exposed %q", hidden)
		}
	}
	exec("SELECT gateway.record_application_successes(ARRAY[$1::uuid], ARRAY[now()-interval '10 minutes'])", second)
	var all portalOverview
	invoke(portal, s.portalOverview, "range=1h", 200, &all)
	if all.Total != 18 || all.Success != 2 || all.Rejected != 14 || all.Errors != 1 || all.Canceled != 1 ||
		all.HTTP.Count != 14 || all.HTTP.P50 == nil || *all.HTTP.P50 != 7 || all.HTTP.P95 == nil || *all.HTTP.P95 != 14 || all.HTTP.P99 == nil || *all.HTTP.P99 != 14 ||
		all.StreamTotal != 2 || all.Stream.Count != 1 || all.Stream.P95 == nil || *all.Stream.P95 != 9 || all.WebSocket.Count != 1 ||
		all.FirstSuccessAt == nil || len(all.TopAPIs) != 1 || all.TopAPIs[0].ID != one.ID || all.TopAPIs[0].Total != 18 ||
		len(all.Buckets) != 12 || all.Applications[0].LastCallAt == nil {
		t.Fatalf("incorrect protocol or visibility aggregate: %+v", all)
	}
	var calls int64
	for _, bucket := range all.Buckets {
		if bucket.Total != bucket.Success+bucket.Rejected+bucket.Canceled+bucket.Errors ||
			bucket.To.Sub(bucket.From) != 5*time.Minute || bucket.HTTP.Count == 0 && bucket.HTTP.P95 != nil {
			t.Fatalf("invalid bucket: %+v", bucket)
		}
		calls += bucket.Total
	}
	if calls != all.Total {
		t.Fatalf("bucket sum %d does not match %d", calls, all.Total)
	}
	var other string
	if err := writer.QueryRow(admin, "SELECT id::text FROM management.applications WHERE developer_id<>$1 LIMIT 1", owner).Scan(&other); err != nil {
		t.Fatal(err)
	}
	invoke(portal, s.portalOverview, "application_id="+other, 404, nil)
	invoke(portal, s.portalOverview, "application_id=invalid", 400, nil)
	invoke(portal, s.portalOverview, "range=90d", 400, nil)
	invoke(portal, s.portalOverview, "application_id="+first+"&application_id="+second, 400, nil)
	invoke(admin, s.portalOverview, "", 403, nil)
	invoke(admin, s.events, "service_id=invalid", 400, nil)
	id := platform.UUID()
	exec("INSERT INTO audit.events(actor,action,subject) VALUES('admin','service.tested',$1),('admin','api.updated',$1)", id)
	var auditRows []event
	invoke(admin, s.events, "service_id="+id, 200, &auditRows)
	if len(auditRows) != 1 || auditRows[0].Action != "service.tested" {
		t.Fatalf("unexpected service audit: %+v", auditRows)
	}
	exec("UPDATE audit.calls SET version_id=(SELECT version_id FROM gateway.active) WHERE app_id=$1", second)
	exec("UPDATE management.apis SET path='/api/v1/overview-draft-only' WHERE id=$1", one.ID)
	defer exec("UPDATE management.apis SET path=$2 WHERE id=$1", one.ID, one.Path)
	var control overviewWorkspace
	invoke(admin, s.overviewWorkspace, "range=1h", 200, &control)
	if control.Signals == nil || len(control.Signals.Services) != 1 || control.Signals.Services[0].Failures != 1 || control.Signals.Services[0].Success != 2 || control.Signals.Services[0].Reason != "first_event_timeout" {
		t.Fatalf("invalid service signals %+v", control.Signals)
	}
	if len(control.Unavailable) != 0 || control.Deployment == nil || control.Confirmation == nil ||
		control.PublishedAt == nil || control.ActiveVersion == nil || control.PublishedAPIs != 2 ||
		control.DraftAPIs < 1 || control.DraftAPIs+control.PublishedAPIs != control.APIs ||
		len(control.Changes) == 0 || len(control.TopAPIs.Errors) == 0 || control.TopAPIs.Errors[0].ID != one.ID || control.TopAPIs.Errors[0].Path != one.Path ||
		len(control.TopAPIs.Rejected) == 0 || control.TopAPIs.Rejected[0].Rejected != 15 || control.TopAPIs.Rejected[0].HTTPCount != 15 ||
		len(control.TopAPIs.Latency) == 0 || control.TopAPIs.Latency[0].ID != one.ID {
		t.Fatalf("invalid administrator release context: %+v", control)
	}
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"overview:read", "audit:read"}})
	keys := map[string]string{"traffic": "top_apis", "resources": "published_apis", "deployment": "active_version", "changes": "changes"}
	for module := range keys {
		var response map[string]any
		invoke(admin, s.overviewWorkspace, "range=1h&module="+module, 200, &response)
		for section, key := range keys {
			if _, ok := response[key]; ok != (section == module) {
				t.Fatalf("module %s returned unexpected fields for %s", module, key)
			}
		}
	}
	invoke(admin, s.overviewWorkspace, "module=unknown", 400, nil)
	invoke(admin, s.overviewWorkspace, "module=traffic&module=resources", 400, nil)
	invoke(limited, s.overviewWorkspace, "module=deployment", 403, nil)
	var scoped overviewWorkspace
	invoke(limited, s.overviewWorkspace, "range=1h", 200, &scoped)
	if len(scoped.Unavailable) > 0 || len(scoped.Changes) == 0 || scoped.ActiveVersion != nil || scoped.PublishedAPIs != 1 || scoped.DraftAPIs != 0 ||
		len(scoped.Reasons) == 0 || scoped.Reasons[0] != (statistics.Reason{Reason: "business_rejected", Category: "rejected", Count: 14}) {
		t.Fatalf("restricted overview leaked data or misclassified failures: %+v", scoped)
	}
	for _, change := range scoped.Changes {
		if change.Subject != one.Name || change.Actor != "" || strings.HasPrefix(change.Action, "release.") {
			t.Fatalf("unauthorized change details: %+v", change)
		}
	}
	// Application visibility cannot confer API or release metadata rights.
	viewer := platform.UUID()
	appOnly := context.WithValue(context.Background(), identityKey{}, identity{ID: viewer, Role: "management"})
	appOnly = context.WithValue(appOnly, managementIdentityKey{}, contract.ManagementAccess{
		CredentialID: platform.UUID(), Scopes: []string{"overview:read", "audit:read"},
	})
	exec(`INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
	 VALUES('management_client',$1,'overview:read','application',$2,$3)`, viewer, second, actor(admin).ID)
	var byApplication overviewWorkspace
	body := invoke(appOnly, s.overviewWorkspace, "range=1h", 200, &byApplication)
	if byApplication.Total != 4 || byApplication.Applications != 1 || byApplication.APIs != 0 || byApplication.PublishedAPIs != 0 ||
		len(byApplication.TopAPIs.Rejected)+len(byApplication.TopAPIs.Volume)+len(byApplication.TopAPIs.Errors)+len(byApplication.TopAPIs.Latency) != 0 ||
		byApplication.Signals != nil || len(byApplication.Changes) != 0 || byApplication.PublishedAt != nil || strings.Contains(body, one.ID) {
		t.Fatalf("application grant exposed API metadata: %s", body)
	}
	verifyPortalCallFilters(t, s, portal, first, second, one.ID, two.ID)
	var history []call
	for _, enabled := range []bool{true, false} {
		exec("UPDATE management.applications SET enabled=$2 WHERE id=$1", second, enabled)
		for protocol, count := range map[string]int{"stream": 2, "websocket": 1} {
			invoke(portal, s.calls, "application_id="+second+"&protocol="+protocol, 200, &history)
			if len(history) != count || history[0].CanDebug != enabled {
				t.Fatalf("incorrect %s log debug availability for enabled=%t", protocol, enabled)
			}
		}
	}
	exec("UPDATE management.applications SET enabled=true WHERE id=$1", second)
	exec("DELETE FROM audit.calls WHERE app_id=$1", second)
	var retained portalOverview
	invoke(portal, s.portalOverview, "range=1h&application_id="+second, 200, &retained)
	if retained.Total != 0 || retained.FirstSuccessAt == nil || !retained.FirstSuccessAt.Equal(*all.FirstSuccessAt) || retained.HTTP.P95 != nil || retained.Stream.P95 != nil {
		t.Fatalf("first success was lost after log retention: %+v", retained)
	}
	// Grant removal takes effect even while application audit records remain.
	exec("DELETE FROM management.developer_api_permissions WHERE developer_id=$1 AND api_id=$2", owner, one.ID)
	var revoked portalOverview
	invoke(portal, s.portalOverview, "range=1h", 200, &revoked)
	if revoked.APIs != 0 || revoked.Total != 0 || len(revoked.Applications) != 2 || len(revoked.Applications[0].APIIDs) != 0 ||
		len(revoked.RecentFailures) != 0 || len(revoked.TopAPIs) != 0 || len(revoked.Buckets) != 12 || len(revoked.Unavailable) > 0 {
		t.Fatalf("revoked API still appears in portal: %+v", revoked)
	}
}
