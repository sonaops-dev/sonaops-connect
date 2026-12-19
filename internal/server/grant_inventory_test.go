package server

import (
	"context"
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyInventory(t *testing.T, admin context.Context, s *service, exec func(string, ...any), apiID, owner string, apps map[string]string) {
	t.Helper()
	user := platform.UUID()
	access := contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: inventoryScopes}
	ctx := context.WithValue(admin, identityKey{}, identity{ID: user, Role: "operator"})
	ctx = context.WithValue(ctx, managementIdentityKey{}, access)
	grant := func(scope, kind, id string) {
		exec("INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES($1,$2,$3,$4,$5,$6)", access.ActorType(), user, scope, kind, id, actor(admin).ID)
	}
	read := func(q inventoryQuery) inventoryReport {
		out, err := s.readInventory(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	grant("apis:read", "api", apiID)
	grant("logs:read", "api", apiID)
	grant("developers:read", "developer", owner)
	out := read(inventoryQuery{})
	if len(out.Rows) != 1 || out.Rows[0].ApplicationID != "" || !slices.Contains(out.Rows[0].Reasons, "unassigned") {
		t.Fatalf("hidden application disclosed: %+v", out)
	}
	grant("applications:read", "application", apps["parallel"])
	out = read(inventoryQuery{Limit: 1})
	if len(out.Rows) != 1 || out.Rows[0].ApplicationID != apps["parallel"] || out.Next != "" || out.Rows[0].Success != nil || !slices.Contains(out.Rows[0].Reasons, "deprecated") || !slices.Contains(out.Rows[0].Reasons, "unobserved") {
		t.Fatalf("pre-assignment activity or hidden grant leaked: %+v", out)
	}
	grant("applications:read", "application", apps["failed_only"])
	exec("UPDATE management.developer_api_permissions SET granted_at=now()-interval '90 days' WHERE developer_id=$1 AND api_id=$2", owner, apiID)
	exec("UPDATE management.application_apis SET assigned_at=now()-interval '90 days' WHERE application_id=$1 AND api_id=$2", apps["parallel"], apiID)
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,outcome,upstream_observation,termination_reason,write_outcome_unknown)
 SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1,now(),gen_random_uuid()::text,$2,$3,'GET',200,'OK','json',1,'rejected','ignored','business_rejected',false FROM generate_series(1,3)
 UNION ALL SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1::jsonb,now()-interval '31 days',gen_random_uuid()::text,$4,$3,'GET',200,'OK','json',1,'success','success','completed',false`, fixtureTiming, apps["failed_only"], apiID, apps["parallel"])
	out = read(inventoryQuery{Reason: "failing"})
	if len(out.Rows) != 1 || out.Rows[0].Recent != 3 || !slices.Contains(out.Rows[0].Reasons, "no_success") {
		t.Fatalf("failure sequence: %+v", out)
	}
	out = read(inventoryQuery{Reason: "idle"})
	if len(out.Rows) != 1 || out.Rows[0].Success == nil || out.Rows[0].Recent != 0 {
		t.Fatalf("idle evidence: %+v", out)
	}
	out = read(inventoryQuery{Limit: 1})
	if out.Next == "" || len(read(inventoryQuery{Limit: 1, After: out.Next}).Rows) != 1 {
		t.Fatal("missing continuation")
	}
	exec("DELETE FROM management.resource_permissions WHERE actor_key=$1 AND scope='logs:read'", user)
	if len(read(inventoryQuery{After: out.Next}).Rows) != 0 {
		t.Fatal("stale permissions")
	}
}
