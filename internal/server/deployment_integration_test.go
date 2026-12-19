package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func TestDeploymentAcknowledgementAcrossInstances(t *testing.T) {
	serverURL, fixtureURL := os.Getenv("SONAOPS_TEST_DEPLOYMENT_DB"), os.Getenv("SONAOPS_TEST_DEPLOYMENT_FIXTURE_DB")
	if serverURL == "" || fixtureURL == "" {
		t.Skip("requires separate fresh deployment database and fixture writer")
	}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "admin", Email: "publisher@example.test"})
	pool, err := pgxpool.New(ctx, serverURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fixture, err := pgxpool.New(ctx, fixtureURL)
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	s := &service{Resources: &platform.Resources{DB: pool}}
	publish := func(service *contract.Service, applied bool) releaseResult {
		t.Helper()
		snapshot := contract.Snapshot{Policy: contract.DefaultRuntimePolicy()}
		if service != nil {
			snapshot.Services = []contract.Service{*service}
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var result releaseResult
		if err := persistReleaseKind(ctx, tx, snapshot, "deployment test", "system", "fixture.publish", "", &result); err != nil {
			t.Fatal(err)
		}
		if applied {
			if _, err := tx.Exec(ctx, "UPDATE management.services SET published_revision_id=$2 WHERE id=$1", service.ID, service.Revision); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO management.service_applications(release_id,service_id,config_id) VALUES($1,$2,$3)", result.VersionID, service.ID, service.Revision); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return result
	}

	gatewayConfig, err := pgxpool.ParseConfig(fixtureURL)
	if err != nil {
		t.Fatal(err)
	}
	gatewayConfig.ConnConfig.User = "sona_gateway"
	reportingPool, err := pgxpool.NewWithConfig(ctx, gatewayConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer reportingPool.Close()
	fixtureQueries := store.New(reportingPool)
	report := func(id string, loaded, attempted releaseResult, serving bool, loadError string) {
		t.Helper()
		var digest string
		if loaded.VersionID > 0 {
			if err := fixture.QueryRow(ctx, "SELECT 'sha256:'||(snapshot->>'payload_hash') FROM gateway.versions WHERE id=$1", loaded.VersionID).Scan(&digest); err != nil {
				t.Fatal(err)
			}
		}
		instanceID, _ := platform.ParseUUID(id)
		params := store.ReportGatewayInstanceParams{
			InstanceID: instanceID, InstanceName: "Warehouse gateway", DesiredGeneration: attempted.Generation, LoadedGeneration: loaded.Generation,
			LoadedVersionID:    pgtype.Int8{Int64: loaded.VersionID, Valid: loaded.VersionID > 0},
			AttemptedVersionID: pgtype.Int8{Int64: attempted.VersionID, Valid: attempted.VersionID > 0},
			SnapshotDigest:     digest, Ready: attempted == loaded && loadError == "", Serving: serving, LoadError: loadError,
		}
		if err := fixtureQueries.ReportGatewayInstance(ctx, params); err != nil {
			t.Fatal(err)
		}
	}
	current := publish(nil, false)
	for _, viewer := range []identity{actor(ctx), {ID: platform.UUID(), Role: "operator"}} {
		req := httptest.NewRequest("GET", "/manage/admin/versions", nil).WithContext(context.WithValue(ctx, identityKey{}, viewer))
		response := httptest.NewRecorder()
		s.versions(response, req)
		var versions []version
		if err := json.Unmarshal(response.Body.Bytes(), &versions); err != nil || len(versions) != 1 {
			t.Fatalf("invalid release list: %d %s (%v)", response.Code, response.Body.String(), err)
		}
		expected := ""
		if viewer.Role == "admin" {
			expected = actor(ctx).Email
		}
		if versions[0].ActorName != expected || versions[0].ActorType != "account" {
			t.Fatalf("incorrect publisher visibility for %s: %+v", viewer.Role, versions[0])
		}
	}

	one, two := platform.UUID(), platform.UUID()
	historical := func(release releaseResult, want string) {
		t.Helper()
		view, err := s.releaseDeployment(ctx, release.VersionID)
		for _, instance := range view.Instances {
			if instance.Name != "Warehouse gateway" {
				t.Fatalf("missing target name: %+v", instance)
			}
		}
		if err != nil || view.Status != want {
			t.Fatalf("expected historical status %s, got %+v %v", want, view, err)
		}
	}
	historical(current, "submitted")
	report(one, current, current, true, "")
	view, err := s.currentReleaseDeployment(ctx, current.VersionID)
	if err != nil || view.Status != "effective" || len(view.Instances) != 1 || view.Instances[0].Name != "Warehouse gateway" {
		t.Fatalf("late boot did not serve active release: %+v %v", view, err)
	}
	historical(current, "submitted")
	report(two, current, current, true, "")

	service := contract.Service{
		ID: platform.UUID(), Identifier: "test-target", Scheme: "https", Nodes: []contract.ServiceNode{{Host: "old.example.test", Port: 443, Weight: 1, Role: "primary"}},
		Balance: "weighted_round_robin", HealthIntervalMS: 10000, HealthTimeoutMS: 2000, UnhealthyThreshold: 3, HealthyThreshold: 2,
		Authentication: contract.ServiceAuthentication{Type: "none"}, CallerIdentity: contract.CallerIdentity{Type: "none"},
	}
	var productID string
	if err := fixture.QueryRow(ctx, "INSERT INTO management.products(key,name) VALUES('deployment','Deployment') RETURNING id::text").
		Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.Exec(ctx, "INSERT INTO management.services(id,owner_product_id,name,identifier,draft) VALUES($1,$2,$3,$4,$5)",
		service.ID, productID, "Test deployment", service.Identifier, service); err != nil {
		t.Fatal(err)
	}
	recordConfiguration := func(u contract.Service) contract.Service {
		t.Helper()
		digest, err := configDigest(u)
		if err != nil {
			t.Fatal(err)
		}
		var id string
		if err := fixture.QueryRow(ctx, "INSERT INTO management.service_revisions(service_id,draft_generation,digest,definition,actor_id) VALUES($1,1,$2,$3,$4) RETURNING id::text",
			u.ID, digest, u, actor(ctx).ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		u.Revision = id
		return u
	}
	prior := recordConfiguration(service)
	first := publish(&prior, true)
	report(one, first, first, true, "")
	report(two, first, first, true, "")
	historical(first, "effective")
	service.Nodes = []contract.ServiceNode{
		{Host: "new.example.test", Port: 443, Weight: 2, Role: "primary"},
		{Host: "reserve.example.test", Port: 8443, Weight: 1, Role: "backup"},
	}
	target := recordConfiguration(service)
	second := publish(&target, true)
	historical(second, "deploying")
	report(one, second, second, true, "")
	report(two, first, second, true, "rejected snapshot")
	historical(second, "partially_failed")
	serviceStatus := func(want string, total, ready, offline int) serviceDeploymentView {
		t.Helper()
		view, err := s.readServiceDeployment(ctx, service.ID)
		if err != nil || view.Status != want || view.Total != total || view.Ready != ready || view.Offline != offline {
			t.Fatalf("expected service %s %d/%d, offline %d; got %+v %v", want, ready, total, offline, view, err)
		}
		if view.TargetReleaseID != second.VersionID {
			t.Fatalf("service deployment target changed to unrelated release: %+v", view)
		}
		return view
	}
	limited := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "operator"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{Scopes: []string{"services:read"}})
	if denied, err := s.readServiceDeployment(limited, service.ID); err == nil || len(denied.Instances) > 0 {
		t.Fatal("scope without resource grant returned deployment")
	}
	state := serviceStatus("partially_failed", 2, 1, 0)
	for _, row := range state.Instances {
		if row.ID == one && (len(row.LoadedAddresses) != 2 || row.LoadedAddresses[0] != "https://new.example.test" || row.LoadedAddresses[1] != "https://reserve.example.test:8443") {
			t.Fatalf("active gateway omitted loaded pool: %+v", row)
		}
		if row.ID == two && (len(row.LoadedAddresses) != 1 || row.LoadedAddresses[0] != "https://old.example.test" || !row.Serving) {
			t.Fatalf("failed gateway lost actual running address: %+v", row)
		}
	}
	report(two, second, second, true, "")
	historical(second, "effective")
	newer := publish(&target, false)
	report(two, second, newer, true, "unrelated release failed")
	serviceStatus("effective", 2, 2, 0)
	report(two, second, newer, false, "unrelated release failed")
	serviceStatus("unavailable", 2, 1, 0)
	if _, err := fixture.Exec(ctx, "UPDATE gateway.instances SET last_seen_at=now()-interval '1 minute' WHERE instance_id=$1", two); err != nil {
		t.Fatal(err)
	}
	serviceStatus("effective", 1, 1, 1)
	three := platform.UUID()
	report(three, newer, newer, true, "")
	serviceStatus("effective", 2, 2, 1)
	oneID, _ := platform.ParseUUID(one)
	if err := fixtureQueries.StopGatewayInstance(ctx, oneID); err != nil {
		t.Fatal(err)
	}
	serviceStatus("effective", 1, 1, 1)
	historical(second, "effective")
	verifyReleasePerformance(t, ctx, s, fixture, first.VersionID, second.VersionID, newer.VersionID)
}
