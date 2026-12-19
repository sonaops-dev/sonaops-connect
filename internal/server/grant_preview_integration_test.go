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
		Scopes: []string{"grants:write", "products:read", "applications:read", "developers:read", "apis:read"}})
	for _, perm := range []struct{ scope, kind, id string }{
		{"grants:write", "developer", developer}, {"products:read", "product", target.ID},
		{"developers:read", "developer", developer}, {"apis:read", "api", added.ID},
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
	page, err := s.readGrantChoices(limited, developerGrantChoices, developer, grantChoiceQuery{ProductID: target.ID})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("Browse exposed a candidate without per-API grant permission: %+v %v", page, err)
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
	page, err = s.readGrantChoices(limited, developerGrantChoices, developer, grantChoiceQuery{Search: added.Path, GroupID: secondGroup})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != added.ID || page.Items[0].ProductID != target.ID || !page.Items[0].Selectable {
		t.Fatalf("Expected the published and authorized choice: %+v %v", page, err)
	}
	firstPage, err := s.readGrantChoices(ctx, initialDeveloperGrantChoices, "", grantChoiceQuery{Limit: 1})
	if err != nil || len(firstPage.Items) != 1 || firstPage.NextCursor == "" {
		t.Fatalf("Expected initial-grant pagination: %+v %v", firstPage, err)
	}
	secondPage, err := s.readGrantChoices(ctx, initialDeveloperGrantChoices, "", grantChoiceQuery{Limit: 1, Cursor: firstPage.NextCursor})
	if err != nil || len(secondPage.Items) != 1 || secondPage.Items[0].ID <= firstPage.Items[0].ID {
		t.Fatalf("Expected stable and duplicate-free continuation: %+v %v", secondPage, err)
	}
	selected := grantChoiceQuery{SelectedIDs: []string{added.ID, existing.ID}}
	appChoices, err := s.readGrantChoices(limited, applicationGrantChoices, application, selected)
	if err != nil || len(appChoices.Items) != 1 || appChoices.Items[0].ID != added.ID {
		t.Fatalf("Application lookup bypassed API read permission: %+v %v", appChoices, err)
	}
	portalContext := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "developer", DeveloperID: developer})
	portalChoices, err := s.readGrantChoices(portalContext, portalGrantChoices, "", selected)
	if err != nil || len(portalChoices.Items) != 2 || portalChoices.Items[0].Key != "" || portalChoices.Items[1].Key != "" {
		t.Fatalf("Expected two public-only labels: %+v %v", portalChoices, err)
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
	portalChoices, err = s.readGrantChoices(portalContext, portalGrantChoices, "", selected)
	if err != nil || len(portalChoices.Items) != 1 || portalChoices.Items[0].ID != existing.ID {
		t.Fatalf("Lookup exposed a choice after live grant revocation: %+v %v", portalChoices, err)
	}
}
