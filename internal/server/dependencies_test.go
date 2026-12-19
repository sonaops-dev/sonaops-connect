package server

import (
	"context"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestDependencyPins(t *testing.T) {
	leaf := revisionForDependency(t, "leaf", contract.Schema{Type: "string"})
	alias := revisionForDependency(t, "alias", contract.Schema{Reference: &contract.SchemaReference{Key: leaf.Key, Revision: leaf.Revision}})
	other := revisionForDependency(t, "leaf", contract.Schema{Type: "integer"})
	route := contract.Route{PublicRequest: contract.RequestSpec{Body: &contract.Schema{Reference: &contract.SchemaReference{Key: alias.Key, Revision: alias.Revision}}}}
	for _, ref := range []contract.SchemaRevision{leaf, other} {
		nodes, match, err := dependencySchemas(route, []contract.SchemaRevision{leaf, alias, other}, map[string]string{"leaf": "visible"}, dependencyQuery{Kind: "schema", ID: "visible", Revision: ref.Revision})
		if err != nil || match != (ref.Revision == leaf.Revision) || len(nodes) != 1 || nodes[0].Revision != leaf.Revision {
			t.Fatalf("hidden alias or wrong pin: %v %v %v", nodes, match, err)
		}
	}
}
func revisionForDependency(t *testing.T, key string, s contract.Schema) contract.SchemaRevision {
	t.Helper()
	rev, err := contract.SchemaRevisionDigest(s)
	if err != nil {
		t.Fatal(err)
	}
	return contract.SchemaRevision{Key: key, Revision: rev, Definition: s}
}

func verifyDependencies(t *testing.T, admin context.Context, s *service, exec func(string, ...any), one api, apps map[string]string) {
	t.Helper()
	exec(`INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,response_format,latency_ms,outcome,upstream_observation,termination_reason,write_outcome_unknown)
 VALUES (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1,now()-interval '1 hour','dependencies',$2,$3,'GET',200,'OK','json',1,'success','success','completed',false)`, fixtureTiming, apps["source_only"], one.ID)
	q := dependencyQuery{Kind: "api", ID: one.ID, Limit: 1}
	read := func(ctx context.Context, q dependencyQuery) dependencyReport {
		r, err := s.readDependencies(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := read(admin, q)
	if first.Next == "" || first.APIs[0].Upstream.ID != one.UpstreamID {
		t.Fatalf("unexpected first page %+v", first)
	}
	next := q
	next.Base, next.After = first.Base, first.Next
	if read(admin, next).Applications[0].ID <= first.Next {
		t.Fatal("invalid continuation")
	}
	next.Base++
	if _, err := s.readDependencies(admin, next); err == nil {
		t.Fatal("stale continuation")
	}
	user := platform.UUID()
	access := contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"apis:read", "applications:read", "logs:read", "upstreams:read"}}
	ctx := context.WithValue(admin, identityKey{}, identity{ID: user, Role: "operator"})
	ctx = context.WithValue(ctx, managementIdentityKey{}, access)
	grant := func(scope, kind, id string) {
		exec("INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES($1,$2,$3,$4,$5,$6)", access.ActorType(), user, scope, kind, id, actor(admin).ID)
	}
	if _, err := s.readDependencies(ctx, q); err == nil {
		t.Fatal("missing API access")
	}
	grant("apis:read", "api", one.ID)
	grant("applications:read", "application", apps["source_only"])
	search := dependencyQuery{Kind: "global", Search: apps["parallel"], Limit: 1}
	if len(read(ctx, search).APIs) != 0 || len(read(admin, search).APIs) != 1 || read(admin, search).Next == "" {
		t.Fatal("global search crossed assignment visibility or dropped continuation")
	}
	search.Search = one.UpstreamID
	if len(read(ctx, search).APIs) != 0 {
		t.Fatal("hidden upstream matched")
	}
	hidden := read(ctx, q)
	if hidden.APIs[0].Upstream != nil || len(hidden.Applications) != 0 || hidden.Next != "" || hidden.ActivityFrom != nil {
		t.Fatalf("unauthorized activity %+v", hidden)
	}
	grant("logs:read", "api", one.ID)
	visible := read(ctx, q)
	if len(visible.Applications) != 1 || visible.Applications[0].Granted || visible.Applications[0].Outcome != "success" || visible.Next != "" {
		t.Fatalf("bad historical results %+v", visible)
	}
	grant("upstreams:read", "upstream", one.UpstreamID)
	if len(read(ctx, search).APIs) != 1 || read(ctx, search).Next != "" {
		t.Fatal("global search leaked route count")
	}
	reverse := read(ctx, dependencyQuery{Kind: "upstream", ID: one.UpstreamID, Limit: 1})
	if len(reverse.APIs) != 1 || reverse.APIs[0].ID != one.ID || reverse.Next != "" {
		t.Fatalf("unauthorized reverse dependencies %+v", reverse)
	}
}
