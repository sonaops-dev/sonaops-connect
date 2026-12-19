package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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
	exec("SELECT audit.create_call_partition((now() AT TIME ZONE 'UTC')::date-day) FROM generate_series(0,8) AS days(day)")
	exec("UPDATE audit.call_retention SET oldest_intact_at=now()-interval '10 days'")
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown)
 SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1,now(),gen_random_uuid()::text,$2,$3,'GET',200,'OK','json',1,'rejected','ignored','business_rejected',false FROM generate_series(1,3)
 UNION ALL SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1::jsonb,now()-interval '8 days',gen_random_uuid()::text,$4,$3,'GET',200,'OK','json',1,'success','success','completed',false`, fixtureTiming, apps["failed_only"], apiID, apps["parallel"])
	out = read(inventoryQuery{Reason: "failing"})
	if len(out.Rows) != 1 || out.Rows[0].Recent != 3 || !slices.Contains(out.Rows[0].Reasons, "no_success") {
		t.Fatalf("failure sequence: %+v", out)
	}
	out = read(inventoryQuery{Days: 7, Reason: "idle"})
	if len(out.Rows) != 1 || out.Rows[0].Success == nil || out.Rows[0].Recent != 0 {
		t.Fatalf("idle evidence: %+v", out)
	}
	out = read(inventoryQuery{Days: 90, Reason: "idle"})
	if len(out.Rows) != 0 || out.To.Sub(out.RequestedFrom) != 90*24*time.Hour || !out.From.Equal(out.RetainedFrom) || !out.From.After(out.RequestedFrom) {
		t.Fatalf("Unavailable history was presented as long-term inactivity: %+v", out)
	}
	out = read(inventoryQuery{Limit: 1})
	if out.Next == "" || len(read(inventoryQuery{Limit: 1, After: out.Next}).Rows) != 1 {
		t.Fatal("missing continuation")
	}
	var productID, groupID, serviceID string
	if err := s.DB.QueryRow(admin, `SELECT g.product_id::text,g.id::text,a.service_id::text
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id WHERE a.id=$1`, apiID).
		Scan(&productID, &groupID, &serviceID); err != nil {
		t.Fatal(err)
	}
	expectProductDenied := func() {
		t.Helper()
		_, err := s.readInventory(ctx, inventoryQuery{ProductID: productID})
		var denied *pgconn.PgError
		if !errors.As(err, &denied) || denied.Code != "42501" {
			t.Fatalf("product filter allowed without scope or exact product permission: %v", err)
		}
	}
	grant("products:read", "product", productID)
	expectProductDenied()
	access.Scopes = append(slices.Clone(inventoryScopes), "products:read")
	ctx = context.WithValue(ctx, managementIdentityKey{}, access)
	exec("DELETE FROM management.resource_permissions WHERE actor_key=$1 AND scope='products:read'", user)
	expectProductDenied()
	grant("products:read", "product", productID)
	otherProduct, otherGroup := platform.UUID(), platform.UUID()
	exec("INSERT INTO management.products(id,key,name) VALUES($1,'inventory.other','Other inventory product')", otherProduct)
	exec("INSERT INTO management.api_groups(id,product_id,key,name) VALUES($1,$2,'inventory.other','Inventory group')", otherGroup, otherProduct)
	exec("INSERT INTO management.product_service_references(product_id,service_id) VALUES($1,$2)", otherProduct, serviceID)
	exec("UPDATE management.apis SET group_id=$2 WHERE id=$1", apiID, otherGroup)
	grant("products:read", "product", otherProduct)
	out = read(inventoryQuery{ProductID: productID})
	if len(out.Rows) != 2 || out.Rows[0].APIID != apiID || len(read(inventoryQuery{ProductID: otherProduct}).Rows) != 0 {
		t.Fatalf("published API did not stay in its published product: %+v", out)
	}
	unpublished := platform.UUID()
	exec(`INSERT INTO management.apis(id,key,group_id,service_id,name,description,method,path,draft_definition)
SELECT $2,'inventory.unpublished',group_id,service_id,name,description,method,path,draft_definition FROM management.apis WHERE id=$1`, apiID, unpublished)
	exec("INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by) VALUES($1,$2,$3)", owner, unpublished, actor(admin).ID)
	grant("apis:read", "api", unpublished)
	grant("logs:read", "api", unpublished)
	out = read(inventoryQuery{ProductID: otherProduct})
	if len(out.Rows) != 1 || out.Rows[0].APIID != unpublished || !slices.Contains(out.Rows[0].Reasons, "unpublished") {
		t.Fatalf("unpublished API did not use its draft group product: %+v", out)
	}
	exec("UPDATE management.apis SET group_id=$2 WHERE id=$1", apiID, groupID)
	exec("DELETE FROM management.resource_permissions WHERE actor_key=$1 AND scope='logs:read'", user)
	if len(read(inventoryQuery{After: out.Next}).Rows) != 0 {
		t.Fatal("stale permissions")
	}
}
