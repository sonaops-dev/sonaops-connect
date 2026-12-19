package server

import (
	"context"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifySharedSchemaLifecycle(t *testing.T, ctx context.Context, s *service) {
	t.Helper()
	first := contract.Schema{Type: "object", Properties: map[string]contract.Schema{"label": {Type: "string"}}, Required: []string{"label"}}
	a, err := s.createSharedSchema(ctx, sharedSchemaInput{Key: "lifecycle-shared-order", Name: "Shared order", Definition: first})
	if err != nil {
		t.Fatal(err)
	}
	r1, err := s.publishSharedSchema(ctx, a.ID, a.Generation)
	if err != nil {
		t.Fatal(err)
	}
	alias, err := s.createSharedSchema(ctx, sharedSchemaInput{Key: "lifecycle-shared-alias", Name: "Alias", Definition: contract.Schema{Reference: &contract.SchemaReference{Key: r1.Key, Revision: r1.Revision}}})
	if err != nil {
		t.Fatal(err)
	}
	aliasRevision, err := s.publishSharedSchema(ctx, alias.ID, alias.Generation)
	if err != nil {
		t.Fatal(err)
	}
	second := contract.Schema{Type: "object", Properties: map[string]contract.Schema{"label": {Type: "string"}, "added": {Type: "string"}}, Required: []string{"label"}}
	next, err := s.updateSharedSchema(ctx, a.ID, sharedSchemaInput{Name: a.Name, Generation: a.Generation, Definition: second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.updateSharedSchema(ctx, a.ID, sharedSchemaInput{Name: a.Name, Generation: a.Generation, Definition: first}); err == nil {
		t.Fatal("stale schema save succeeded")
	}
	r2, err := s.publishSharedSchema(ctx, a.ID, next.Generation)
	if err != nil || r1.Revision == r2.Revision {
		t.Fatalf("schema revision did not freeze new content %v", err)
	}
	route, err := s.schemaRoute(ctx, contract.Route{PublicRequest: contract.RequestSpec{Body: &contract.Schema{Reference: &contract.SchemaReference{Key: aliasRevision.Key, Revision: aliasRevision.Revision}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(route.SchemaCatalog) != 2 {
		t.Fatalf("wanted exact transitive closure, got%v", route.SchemaCatalog)
	}
	resolved, err := contract.ResolveRouteSchemas(route, route.SchemaCatalog)
	if err != nil || len(resolved.PublicRequest.Body.Properties) != 1 {
		t.Fatal("publishing shared schema moved an existing pin", err)
	}
	if _, err = s.DB.Exec(ctx, "UPDATE management.schema_revisions SET definition=$3 WHERE schema_id=$1 AND revision=$2", a.ID, r1.Revision, second); err == nil {
		t.Fatal("immutable schema revision was overwritten")
	}
	impact, err := s.sharedSchemaImpact(ctx, a.ID)
	if err != nil || len(impact.SchemaKeys) != 1 || impact.SchemaKeys[0] != alias.Key {
		t.Fatalf("transitive schema impact %+v %v", impact, err)
	}
	operator := platform.UUID()
	limited := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"schemas:write", "schemas:read"}})
	if _, err = s.sharedSchemaImpact(limited, a.ID); err == nil {
		t.Fatal("ungranted schema impact read succeeded")
	}
	owned, err := s.createSharedSchema(limited, sharedSchemaInput{Key: "restricted-shared-order", Name: "Owned schema", Definition: contract.Schema{Type: "string"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.publishSharedSchema(limited, owned.ID, owned.Generation); err == nil {
		t.Fatal("schema draft creation escalated publication rights")
	}
	if _, err = s.sharedSchemaVersions(limited, a.ID); err == nil {
		t.Fatal("ungranted schema revision read succeeded")
	}
	if _, err = s.createSharedSchema(limited, sharedSchemaInput{Key: "forbidden-shared-alias", Name: "Forbidden", Definition: contract.Schema{Reference: &contract.SchemaReference{Key: r1.Key, Revision: r1.Revision}}}); err == nil {
		t.Fatal("ungranted schema reference was accepted")
	}
	visible, err := s.listSharedSchemas(limited)
	if err != nil || len(visible) != 1 || visible[0].ID != owned.ID {
		t.Fatalf("schema list leaked resources %+v %v", visible, err)
	}
	grantSchemaRead := func(id string) {
		t.Helper()
		if _, err = s.DB.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ($1,$2,'schemas:read','schema',$3,$4)`, managementAccess(limited).ActorType(), operator, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	grantSchemaRead(a.ID)
	if impact, err = s.sharedSchemaImpact(limited, a.ID); err != nil || len(impact.SchemaKeys) != 0 || len(impact.APIs) != 0 {
		t.Fatalf("schema impact leaked ungranted dependents %+v %v", impact, err)
	}
	grantSchemaRead(alias.ID)
	if impact, err = s.sharedSchemaImpact(limited, a.ID); err != nil || len(impact.SchemaKeys) != 1 || impact.SchemaKeys[0] != alias.Key {
		t.Fatalf("schema impact omitted granted dependents %+v %v", impact, err)
	}
	versions, err := s.sharedSchemaVersions(ctx, a.ID)
	if err != nil || len(versions) != 2 {
		t.Fatalf("schema history %v %v", versions, err)
	}
}
