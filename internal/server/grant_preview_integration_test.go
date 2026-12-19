package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyProductGrantChanges(t *testing.T, ctx context.Context, s *service, writer *pgxpool.Pool, serviceID, firstGroup string) {
	t.Helper()
	bus := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 50 * time.Millisecond, DisableIdentity: true})
	t.Cleanup(func() { _ = bus.Close() })
	s = &service{Resources: &platform.Resources{DB: s.DB, Redis: bus}}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := writer.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	target, err := s.saveProduct(ctx, "", productInput{Key: "grant-target", Name: "Grant target"})
	if err != nil {
		t.Fatal(err)
	}
	secondGroup := platform.UUID()
	exec("INSERT INTO management.api_groups(id,product_id,key,name) VALUES($1,$2,'grant-target.read','Grant reads')", secondGroup, target.ID)
	route := fixtureBundle().APIs[0].Definition.Route(secondGroup, serviceID)
	route.Path = "/api/grant-target"
	if _, err := s.persistAPIDraft(ctx, route, "", "grant-target.api", "", 0); err == nil {
		t.Fatal("A product without a service reference can create an API")
	}
	if err := s.setProductService(ctx, target.ID, serviceID, true); err != nil {
		t.Fatal(err)
	}
	added, err := s.persistAPIDraft(ctx, route, "", "grant-target.api", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.setProductService(ctx, target.ID, serviceID, false); err == nil {
		t.Fatal("Removed a service reference used by a draft")
	}
	route.GroupID, route.Path = firstGroup, "/api/grant-existing"
	existing, err := s.persistAPIDraft(ctx, route, "", "grant-existing.api", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.planSelectedAPIs(ctx, []string{added.ID, existing.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, plan), Note: "publish grant fixtures"}); err != nil {
		t.Fatal(err)
	}

	developer, application, operator := platform.UUID(), platform.UUID(), platform.UUID()
	exec("INSERT INTO management.developers(id,name,kind) VALUES($1,'Grant test','organization')", developer)
	exec("INSERT INTO management.applications(id,developer_id,name) VALUES($1,$2,'Grant application')", application, developer)
	exec("INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by) VALUES($1,$2,$3)", developer, existing.ID, actor(ctx).ID)
	limited := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(),
		Scopes: []string{"grants:write", "products:read", "applications:read"}})
	for _, perm := range []struct{ scope, kind, id string }{
		{"grants:write", "developer", developer}, {"products:read", "product", target.ID},
		{"applications:read", "application", application},
	} {
		exec(`INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES('management_client',$1,$2,$3,$4,$5)`, operator, perm.scope, perm.kind, perm.id, actor(ctx).ID)
	}
	in := grantPreviewInput{Add: &grantSelector{ProductIDs: []string{target.ID}, APIIDs: []string{added.ID}}}
	_, err = s.planDeveloperGrants(limited, developer, in)
	var denied *pgconn.PgError
	if !errors.As(err, &denied) || denied.Code != "42501" {
		t.Fatalf("Product access alone permits an API grant: %v", err)
	}
	exec(`INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES('management_client',$1,'grants:write','api',$2,$3)`, operator, added.ID, actor(ctx).ID)
	preview, err := s.planDeveloperGrants(limited, developer, in)
	if err != nil || !slices.Equal(preview.Added, []string{added.ID}) || len(preview.Removed) != 0 {
		t.Fatalf("Unexpected product grant preview: %+v %v", preview, err)
	}
	if err := s.commitDeveloperGrants(limited, developer, developerGrantForm{preview.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := s.commitDeveloperGrants(limited, developer, developerGrantForm{preview.Revision}); err == nil {
		t.Fatal("Grant preview can be reused")
	}

	remove := grantPreviewInput{Remove: &grantSelector{APIIDs: []string{added.ID}}}
	stale, err := s.planDeveloperGrants(limited, developer, remove)
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES($1,$2,$3)", application, developer, added.ID)
	if err := s.commitDeveloperGrants(limited, developer, developerGrantForm{stale.Revision}); err == nil {
		t.Fatal("Changed application impact did not invalidate the preview")
	}
	revoke, err := s.planDeveloperGrants(limited, developer, remove)
	if err != nil || !slices.Equal(revoke.AffectedApplications, []string{application}) {
		t.Fatalf("Unexpected revocation impact: %+v %v", revoke, err)
	}
	if err := s.commitDeveloperGrants(limited, developer, developerGrantForm{revoke.Revision}); err != nil {
		t.Fatal(err)
	}
	var grants []string
	var appAssignments int
	if err := writer.QueryRow(ctx, `SELECT
  ARRAY(SELECT api_id::text FROM management.developer_api_permissions WHERE developer_id=$1),
  (SELECT count(*) FROM management.application_apis WHERE application_id=$2)`, developer, application).Scan(&grants, &appAssignments); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(grants, []string{existing.ID}) || appAssignments != 0 {
		t.Fatalf("Scoped grant revocation touched unrelated grants or retained application assignments: %v %d", grants, appAssignments)
	}
}
