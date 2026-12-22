package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestMigrationWindow(t *testing.T) {
	ctx := context.WithValue(t.Context(), identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	m := migrationImpact{Base: 1}
	if _, _, err := m.window(ctx, "api", migrationQuery{}); err != nil || m.To.Sub(m.From) != 7*24*time.Hour {
		t.Fatal(err)
	}
	cursor, err := m.cursor(ctx, "api", "application", platform.UUID())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []migrationQuery{
		{Cursor: cursor + "x"},
		{Cursor: cursor, To: "2030-01-01T00:00:00Z"},
		{From: "2026-01-01T00:00:00Z", To: "2026-02-01T00:00:00Z"},
		{From: "bad"},
		{From: "2026-01-01T00:00:00Z", To: "2026-01-01T00:00:00Z"},
	} {
		if _, _, err = m.window(ctx, "api", q); err == nil {
			t.Fatalf("accepted %+v", q)
		}
	}
	if _, _, err = m.window(ctx, "other", migrationQuery{Cursor: cursor}); err == nil {
		t.Fatal("cross-api cursor")
	}
	other := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	if _, _, err = m.window(other, "api", migrationQuery{Cursor: cursor}); err == nil {
		t.Fatal("cross-actor cursor")
	}
	m.Base++
	var stale releaseFault
	if _, _, err = m.window(ctx, "api", migrationQuery{Cursor: cursor}); !errors.As(err, &stale) {
		t.Fatal(err)
	}
}

func verifyMigrationImpact(t *testing.T, admin context.Context, s *service, writer *pgxpool.Pool, one, two api) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := writer.Exec(admin, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := s.DB.Begin(admin)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(admin)
	var base int64
	if err = tx.QueryRow(admin, "SELECT version_id FROM gateway.active").Scan(&base); err != nil {
		t.Fatal(err)
	}
	snap, err := loadRelease(admin, tx, base)
	if err != nil {
		t.Fatal(err)
	}
	start, end := time.Now().UTC().Add(-2*time.Hour), time.Now().UTC().Add(-time.Hour)
	one.ConsumerVersion = &contract.ConsumerVersion{FamilyID: "orders", Version: "v1", State: contract.ConsumerDeprecated, DeprecatedAt: &start, SunsetAt: &end, MigrationGuide: "Use v2", ReplacementVersion: "v2"}
	two.ConsumerVersion = &contract.ConsumerVersion{FamilyID: "orders", Version: "v2", State: contract.ConsumerActive}
	_, business, err := contract.ParseBusinessAPIPath(two.Path)
	if err != nil {
		t.Fatal(err)
	}
	two.Path, err = contract.BuildBusinessAPIPath("v2", business)
	if err != nil {
		t.Fatal(err)
	}
	snap.Routes = []contract.Route{one.Route, two.Route}
	if err = persistReleaseKind(admin, tx, snap, "migration impact", "system", "fixture.publish", "", &releaseResult{}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(admin); err != nil {
		t.Fatal(err)
	}
	owner, empty := platform.UUID(), platform.UUID()
	exec("INSERT INTO management.developers(id,name,kind) VALUES($1,'Owner','organization'),($2,'Unused','organization')", owner, empty)
	exec("INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by) VALUES($1,$2,$3),($1,$4,$3),($5,$2,$3)", owner, one.ID, actor(admin).ID, two.ID, empty)
	apps := map[string]string{}
	for _, name := range []string{"failed_only", "parallel", "replacement_only", "unobserved", "source_only"} {
		id := platform.UUID()
		apps[name] = id
		exec("INSERT INTO management.applications(id,developer_id,name) VALUES($1,$2,$3)", id, owner, name)
		exec("INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES($1,$2,$3)", id, owner, one.ID)
	}
	exec("INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES($1,$2,$3)", apps["parallel"], owner, two.ID)
	exec("SELECT audit.create_call_partition(day) FROM (VALUES (DATE '2025-01-01'), (DATE '2025-01-02')) AS fixture(day)")
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown)
 VALUES (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','a',$1,$5,'GET',101,'OK','websocket',1,'revoked','ignored','authorization_revoked',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','b',$2,$5,'GET',200,'OK','json',1,'success','success','completed',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','c',$2,$6,'GET',200,'OK','json',1,'success','success','completed',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','d',$3,$6,'GET',200,'OK','json',1,'success','success','completed',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','e',$4,$5,'GET',200,'OK','json',1,'success','success','completed',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-01T00:00:00Z','f',$4,$5,'GET',200,'FAIL','json',1,'rejected','ignored','business_rejected',false),
 (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$7,'2025-01-02T00:00:00Z','g',$1,$5,'GET',200,'OK','json',1,'success','success','completed',false)`,
		apps["failed_only"], apps["parallel"], apps["replacement_only"], apps["source_only"], one.ID, two.ID, fixtureTiming)
	exec("DELETE FROM management.application_apis WHERE application_id=$1", apps["source_only"])
	verifyDependencies(t, admin, s, exec, one, apps)
	verifyInventory(t, admin, s, exec, one.ID, owner, apps)
	verifyAccessDiagnostic(t, admin, s, writer, one, owner, apps)
	q := migrationQuery{From: "2025-01-01T00:00:00Z", To: "2025-01-02T00:00:00Z", Limit: 1}
	read := func(ctx context.Context, id string, q migrationQuery) migrationImpact {
		t.Helper()
		result, err := s.readMigration(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if report := read(admin, two.ID, q); report.Replacement != "" || report.Applications[0].Replacement != nil {
		t.Fatal("inferred replacement")
	}
	for _, access := range []contract.ManagementAccess{{CredentialID: platform.UUID()}, {OperatorAccountID: platform.UUID()}, {OperatorIssuer: "issuer"}} {
		user := platform.UUID()
		ctx := context.WithValue(admin, identityKey{}, identity{ID: user, Role: "operator"})
		grant := func(scope, kind, id string) {
			exec("INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES($1,$2,$3,$4,$5,$6)", access.ActorType(), user, scope, kind, id, actor(admin).ID)
		}
		grant("apis:read", "api", one.ID)
		grant("applications:read", "application", apps["parallel"])
		access.Scopes = migrationScopes
		ctx = context.WithValue(ctx, managementIdentityKey{}, access)
		if _, err = s.readMigration(ctx, one.ID, q); err == nil {
			t.Fatal("missing logs permission")
		}
		grant("logs:read", "api", one.ID)
		grant("developers:read", "developer", empty)
		hidden := read(ctx, one.ID, q)
		if access.CredentialID != "" {
			verifyMigrationTransports(t, s, ctx, one, q)
		}
		if len(hidden.Trend) != 7 || hidden.Trend[0].Source != 1 || hidden.Trend[0].Replacement != 0 || hidden.Applications[0].Source.ActiveDays != 1 {
			t.Fatalf("trend leaked hidden activity %+v", hidden)
		}
		if hidden.Replacement != "" || len(hidden.Applications) != 1 || hidden.Applications[0].Replacement != nil || hidden.Next != "" || hidden.Applications[0].Observation != "source_only" {
			t.Fatalf("leak: %+v", hidden)
		}
		grant("apis:read", "api", two.ID)
		if read(ctx, one.ID, q).Replacement != "" {
			t.Fatal("replacement logs not authorized")
		}
		grant("logs:read", "api", two.ID)
		access.Scopes = append([]string{"developers:read"}, migrationScopes...)
		ctx = context.WithValue(ctx, managementIdentityKey{}, access)
		for _, id := range apps {
			if id != apps["parallel"] {
				grant("applications:read", "application", id)
			}
		}
		seen := map[string]bool{}
		page := read(ctx, one.ID, q)
		firstCursor := page.Next
		for len(page.Applications) > 0 {
			row := page.Applications[0]
			if row.Observation != row.Name || seen[row.ID] || row.Replacement == nil || row.Replacement.Granted != (row.Name == "parallel") || row.Source.Granted == (row.Name == "source_only") {
				t.Fatalf("bad observation %+v", row)
			}
			if row.Name == "source_only" && (row.Source.Outcome != "rejected" || row.Source.LastSuccess == nil) {
				t.Fatalf("lost terminal state %+v", row)
			}
			seen[row.ID] = true
			if page.Next == "" {
				t.Fatal("missing developer page")
			}
			page = read(ctx, one.ID, migrationQuery{Cursor: page.Next, Limit: 1})
		}
		if len(seen) != 5 || len(page.Unassigned) != 1 || page.Unassigned[0].ID != empty || page.Next != "" {
			t.Fatalf("bad pagination %+v", page)
		}
		exec("DELETE FROM management.resource_permissions WHERE actor_key=$1 AND scope IN ('applications:read','developers:read')", user)
		if page = read(ctx, one.ID, migrationQuery{Cursor: firstCursor}); len(page.Applications)+len(page.Unassigned) != 0 || page.Next != "" {
			t.Fatal("revoked permissions reused")
		}
	}
}

func verifyMigrationTransports(t *testing.T, s *service, ctx context.Context, one api, q migrationQuery) {
	t.Helper()
	router := chi.NewRouter()
	s.mountManagementRoutes(router)
	path := "/apis/" + one.ID + "/migration-impact?from=" + q.From + "&to=" + q.To + "&limit=1"
	for extra, want := range map[string]int{"": 200, "&limit=1": 400, "&export=true": 400, "&total=true": 400, "&cursor=bad": 400} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+extra, nil).WithContext(ctx))
		if rec.Code != want {
			t.Fatalf("migration REST %s: %d %s", extra, rec.Code, rec.Body)
		}
		if want == 200 {
			checkMigrationPayload(t, rec.Body.Bytes())
		}
	}
	handler := s.managementMCP("https://management.example.invalid/mcp")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "migration-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_api_migration_impact", Arguments: map[string]any{"key": one.Key, "from": q.From, "to": q.To, "limit": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("migration MCP: %+v", result.Content[0])
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	checkMigrationPayload(t, data)
}

func checkMigrationPayload(t *testing.T, data []byte) {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"total", "next_cursor", "replacement_version"} {
		if _, ok := fields[field]; ok {
			t.Fatalf("leaked %s: %s", field, data)
		}
	}
	var page migrationImpact
	if err := json.Unmarshal(data, &page); err != nil || len(page.Applications) != 1 || page.Applications[0].Observation != "source_only" || page.Applications[0].Replacement != nil || len(page.Unassigned) > 0 {
		t.Fatalf("invalid transport payload: %s", data)
	}
}
