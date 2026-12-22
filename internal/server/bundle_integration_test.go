package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

// Run against two freshly migrated databases, using the sona_server role.
func TestPortableBundleAcrossDatabases(t *testing.T) {
	sourceURL := os.Getenv("SONAOPS_TEST_BUNDLE_SOURCE_DB")
	targetURL := os.Getenv("SONAOPS_TEST_BUNDLE_TARGET_DB")
	if sourceURL == "" || targetURL == "" {
		t.Skip("requires two freshly migrated databases")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "admin"})

	db := func(url string) *service {
		pool, err := pgxpool.New(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		bus := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 50 * time.Millisecond, DisableIdentity: true})
		t.Cleanup(func() { _ = bus.Close() })
		return &service{Resources: &platform.Resources{DB: pool, Redis: bus}}
	}
	source := db(sourceURL)
	target := db(targetURL)

	fixture := fixtureBundle().APIs[0]
	sourceService, sourceGroup := seedBundleDeployment(t, ctx, source, "order-test.internal", fixture.ServiceKey, fixture.GroupKey)
	targetService, targetGroup := seedBundleDeployment(t, ctx, target, "order-prod.internal", "target-order-service", fixture.GroupKey)
	localName := strings.Repeat("资😀", 60)
	localDescription := strings.Repeat("说明😀", 1000)
	if _, err := source.DB.Exec(ctx, "UPDATE management.products SET name=$2,description=$3 WHERE key=$1", bundleFixtureProductKey, localName, localDescription); err != nil {
		t.Fatal(err)
	}
	if _, err := source.DB.Exec(ctx, "UPDATE management.api_groups SET name=$2,description=$3 WHERE id=$1", sourceGroup, localName, localDescription); err != nil {
		t.Fatal(err)
	}
	route := fixtureDraftRoute(sourceGroup, sourceService.ID)

	sourceAPI, err := source.persistAPIDraft(ctx, route, "", fixture.Key, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	sourcePlan, err := source.planSelectedAPIs(ctx, []string{sourceAPI.ID})
	if err != nil {
		t.Fatal(err)
	}
	sourceRelease, err := source.commitAPIChanges(ctx, sourcePlan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, source, ctx, sourcePlan), Note: "source validated"})
	if err != nil {
		t.Fatal(err)
	}
	exported, err := source.exportBundle(ctx, bundleExportInput{Name: "orders", VersionID: sourceRelease.VersionID, APIKeys: []string{sourceAPI.Key}})
	if err != nil {
		t.Fatal(err)
	}
	if exported.Products[0].Name != localName || exported.Products[0].Description != localDescription ||
		exported.Groups[0].Name != localName || exported.Groups[0].Description != localDescription {
		t.Fatal("export did not preserve localized product and group metadata")
	}
	renameBundleMetadata(t, ctx, source, sourceGroup)
	assertReleaseBundleDigest(t, ctx, source, sourceRelease.VersionID, exported)
	verifyScopedBundleExport(t, ctx, source, sourceAPI, sourceRelease.VersionID)

	pendingRoute := fixtureDraftRoute(targetGroup, targetService.ID)

	pendingRoute.Path = "/api/v1/unrelated"
	pending, err := target.persistAPIDraft(ctx, pendingRoute, "", "unrelated.draft", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.planBundleImport(ctx, bundlePlanInput{Bundle: exported}); err == nil {
		t.Fatal("import without target service binding succeeded")
	}
	in := bundlePlanInput{Bundle: exported, ServiceBindings: map[string]string{fixture.ServiceKey: targetService.Identifier}}
	// Independent diagnostics must survive ordering changes without leaving plans.
	checkReport := func(input bundlePlanInput, want ...string) {
		t.Helper()
		var before, after int
		if err := target.DB.QueryRow(ctx, "SELECT count(*) FROM management.change_sets").Scan(&before); err != nil {
			t.Fatal(err)
		}
		plan, err := target.planBundleImport(ctx, input)
		var report *bundleReport
		if !errors.As(err, &report) || plan.ID != "" || len(report.Diagnostics) != len(want) {
			t.Fatalf("expected diagnostics %v, got %+v %v", want, report, err)
		}
		for i, d := range report.Diagnostics {
			if d.Code != want[i] {
				t.Fatalf("unexpected diagnostics: %+v", report.Diagnostics)
			}
		}
		payload, _ := json.Marshal(report)
		if strings.Contains(string(payload), targetService.Nodes[0].Host) || strings.Contains(string(payload), pending.ID) {
			t.Fatal("diagnostics leaked target metadata")
		}
		if err := target.DB.QueryRow(ctx, "SELECT count(*) FROM management.change_sets").Scan(&after); err != nil || after != before {
			t.Fatal("invalid preview wrote a change set")
		}
	}
	broken := fixtureBundle()
	conflict := broken.APIs[0]
	conflict.Key = "collision"
	conflict.Definition.ConsumerVersion = &contract.APIVersionIdentity{FamilyID: conflict.Key, Version: "v1"}
	conflict.ServiceKey = targetService.Identifier
	conflict.Definition.Path = pendingRoute.Path
	broken.APIs = append(broken.APIs, conflict)
	checkReport(bundlePlanInput{Bundle: broken}, "ROUTE_CONFLICT", "SERVICE_UNAVAILABLE", "NOT_CHECKED")
	broken.APIs[0], broken.APIs[1] = broken.APIs[1], broken.APIs[0]
	checkReport(bundlePlanInput{Bundle: broken}, "ROUTE_CONFLICT", "SERVICE_UNAVAILABLE", "NOT_CHECKED")
	sameName := fixtureBundle()
	sameName.Groups[0].Key = "other.group"
	sameName.Groups[0].Name = "Orders"
	sameName.APIs[0].GroupKey = "other.group"
	checkReport(bundlePlanInput{Bundle: sameName, ServiceBindings: in.ServiceBindings}, "NOT_CHECKED", "GROUP_NAME_CONFLICT")
	unpublished := fixtureBundle()
	unpublished.APIs[0].Key = pending.Key
	unpublished.APIs[0].Definition.ConsumerVersion = &contract.APIVersionIdentity{FamilyID: pending.Key, Version: "v1"}
	unpublished.APIs[0].Definition.Path = pendingRoute.Path
	unpublished.APIs[0].Definition.Name = "Overwrite local draft"
	checkReport(bundlePlanInput{Bundle: unpublished, ServiceBindings: in.ServiceBindings}, "DRAFT_CONFLICT")
	testSignedImport(t, ctx, target, in)
	plan, err := target.planBundleImport(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != "create" || plan.Changes[0].TargetService != targetService.Identifier {
		t.Fatalf("unexpected preview: %+v", plan)
	}
	var apiCount int
	if err := target.DB.QueryRow(ctx, "SELECT count(*) FROM management.apis WHERE key=$1", fixture.Key).Scan(&apiCount); err != nil || apiCount != 0 {
		t.Fatalf("preview modified target API: count=%d error=%v", apiCount, err)
	}
	result, err := target.publishBundleChangeSet(ctx, plan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, target, ctx, plan), Note: "promote orders"})
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := target.DB.QueryRow(ctx, "SELECT snapshot FROM gateway.versions WHERE id=$1", result.VersionID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	snapshot, err := contract.DecodeSnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Routes) != 1 || snapshot.Routes[0].ID == sourceAPI.ID || snapshot.Routes[0].ID == pending.ID ||
		snapshot.Routes[0].ServiceID != targetService.ID || snapshot.Routes[0].GroupID != targetGroup ||
		len(snapshot.Services) != 1 || snapshot.Services[0].Nodes[0].Host != targetService.Nodes[0].Host {
		t.Fatalf("unexpected target publication: %+v", snapshot)
	}
	verifyBundleFamilyPermissions(t, ctx, target, in, result.VersionID, snapshot.Routes[0])

	apply := func(bundle contract.APIBundle) (bundleImportPlan, releaseResult) {
		t.Helper()
		plan, err := target.planBundleImport(ctx, bundlePlanInput{Bundle: bundle, ServiceBindings: in.ServiceBindings})
		if err != nil {
			t.Fatal(err)
		}
		released, err := target.publishBundleChangeSet(ctx, plan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, target, ctx, plan)})
		if err != nil {
			t.Fatal(err)
		}
		return plan, released
	}
	unchanged, repeat := apply(exported)
	if unchanged.Changes[0].Action != "unchanged" || repeat != result {
		t.Fatalf("identical import changed the active release: %+v", repeat)
	}

	breaking := fixtureBundle()
	breaking.APIs[0].Definition.Path = "/api/v1/changed-path"
	checkReport(bundlePlanInput{Bundle: breaking, ServiceBindings: in.ServiceBindings}, "PUBLIC_CONTRACT_CONFLICT")
	// Reverting the content still changes the draft generation.
	old, err := target.planBundleImport(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	oldRevision := reviewLifecyclePlan(t, target, ctx, old)
	local := storageRoute(snapshot.Routes[0])
	local.Name = "Unrelated local edit"
	var generation int64
	if err = target.DB.QueryRow(ctx, "SELECT draft_generation FROM management.apis WHERE id=$1", snapshot.Routes[0].ID).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	edited, err := target.persistAPIDraft(ctx, local, snapshot.Routes[0].ID, fixture.Key, "", generation)
	if err != nil {
		t.Fatal(err)
	}
	checkReport(in, "DRAFT_CONFLICT")
	if _, err = target.persistAPIDraft(ctx, storageRoute(snapshot.Routes[0]), edited.ID, fixture.Key, "", edited.Generation); err != nil {
		t.Fatal(err)
	}
	if _, err = target.publishBundleChangeSet(ctx, old.ID, bundlePublishInput{Revision: oldRevision}); err == nil {
		t.Fatal("stale preview accepted after reverting a draft")
	}
	// Selected publication and Bundle import must use the same identity order.
	// Force public-path ordering to be opposite ID ordering, so this regression
	// always exercises the multi-route case rather than depending on random IDs.
	if pending.ID < snapshot.Routes[0].ID {
		pendingRoute.Path = "/api/v1/zz-canonical"
	} else {
		pendingRoute.Path = "/api/v1/aa-canonical"
	}
	pending, err = target.persistAPIDraft(ctx, pendingRoute, pending.ID, pending.Key, "", pending.Generation)
	if err != nil {
		t.Fatal(err)
	}
	multiPlan, err := target.planSelectedAPIs(ctx, []string{pending.ID, snapshot.Routes[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	multiRelease, err := target.commitAPIChanges(ctx, multiPlan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, target, ctx, multiPlan), Note: "multiple routes with identity ordering"})
	if err != nil {
		t.Fatal(err)
	}
	verifyPortableManifests(t, ctx, target, exported, multiRelease.VersionID, pending.Key)
	multiUnchanged, multiRepeat := apply(exported)
	if multiUnchanged.Changes[0].Action != "unchanged" || multiRepeat != multiRelease {
		t.Fatalf("unchanged Bundle reordered multi-route snapshot: expected%+v got%+v", multiRelease, multiRepeat)
	}
	result = multiRelease
	previousBundle, err := target.exportBundle(ctx, bundleExportInput{
		Name: "orders", VersionID: result.VersionID, APIKeys: []string{fixture.Key},
	})
	if err != nil {
		t.Fatal(err)
	}
	renameBundleMetadata(t, ctx, target, targetGroup)
	assertReleaseBundleDigest(t, ctx, target, result.VersionID, previousBundle)
	targetID := snapshot.Routes[0].ID
	if _, err := target.DB.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", targetID); err != nil {
		t.Fatal(err)
	}
	updated := fixtureBundle()
	updated.APIs[0].Definition.Name = "Orders v2"
	disabled, newer := apply(updated)
	if disabled.Changes[0].Action != "update" || len(disabled.Changes[0].Warnings) == 0 {
		t.Fatalf("expected warning for disabled API: %+v", disabled)
	}
	newBundle, err := target.exportBundle(ctx, bundleExportInput{
		Name: "orders", VersionID: newer.VersionID, APIKeys: []string{fixture.Key},
	})
	if err != nil {
		t.Fatal(err)
	}
	if newBundle.Products[0].Name != "Renamed product" || newBundle.Products[0].Description != "New product description" ||
		newBundle.Groups[0].Name != "Renamed group" || newBundle.Groups[0].Description != "New group description" {
		t.Fatal("new publication did not record current catalog metadata")
	}
	rollback, err := target.planHistoricalRelease(ctx, result.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	rolledBack, err := target.commitAPIChanges(ctx, rollback.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, target, ctx, rollback), Note: "rollback orders"})
	if err != nil {
		t.Fatal(err)
	}
	assertReleaseBundleDigest(t, ctx, target, rolledBack.VersionID, previousBundle)
	restored, _ := apply(exported)
	if len(restored.Changes[0].OverwrittenDraftFields) != 1 || restored.Changes[0].OverwrittenDraftFields[0] != "name" {
		t.Fatalf("expected rollback to permit replacing the imported draft: %+v", restored)
	}
	var enabled bool
	var restoredName string
	if err := target.DB.QueryRow(ctx, "SELECT enabled,name FROM management.apis WHERE id=$1", targetID).Scan(&enabled, &restoredName); err != nil || enabled || restoredName != route.Name {
		t.Fatalf("restored API state enabled=%t name=%q error=%v", enabled, restoredName, err)
	}
}

func verifyBundleFamilyPermissions(t *testing.T, ctx context.Context, target *service, in bundlePlanInput, base int64, existing contract.Route) {
	t.Helper()
	tx, err := target.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	operator := platform.UUID()
	scopes := []string{"bundles:import", "releases:review", "releases:publish"}
	scoped := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "operator"})
	scoped = context.WithValue(scoped, managementIdentityKey{}, contract.ManagementAccess{
		OperatorAccountID: operator,
		Scopes:            append([]string{"products:read"}, scopes...),
	})
	grant := func(scope, kind, id string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES('operator_account',$1,$2,$3,$4,$5)`, operator, scope, kind, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	grant("products:read", "product", existing.ProductID)

	api := in.Bundle.APIs[0]
	api.Key = "orders.successor"
	api.Definition.Path = "/api/v2/orders"
	api.Definition.ConsumerVersion = &contract.APIVersionIdentity{FamilyID: existing.ConsumerVersion.FamilyID, Version: "v2"}
	in.Bundle.APIs = []contract.BundleAPI{api}
	bootstrap := in
	api.Definition.ConsumerVersion = &contract.APIVersionIdentity{FamilyID: "orders.independent", Version: "v1"}
	api.Definition.Path = "/api/v1/orders-independent"
	bootstrap.Bundle.APIs = []contract.BundleAPI{api}

	for _, scope := range scopes {
		grant(scope, "api_group", existing.GroupID)
		grant(scope, "service", existing.ServiceID)
		preview := func(input bundlePlanInput) error {
			_, err := resolveBundleTarget(scoped, tx, platform.UUID(), input, base, scope)
			return err
		}
		if err := preview(bootstrap); err != nil {
			t.Fatalf("%s could not bootstrap a family: %v", scope, err)
		}
		var report *bundleReport
		err := preview(in)
		if !errors.As(err, &report) || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "API_UNAVAILABLE" {
			t.Fatalf("%s without access to an established API: %+v, %v", scope, report, err)
		}
		raw, err := json.Marshal(report)
		if err != nil || strings.Contains(string(raw), existing.ID) {
			t.Fatalf("family diagnostic exposed an established API ID: %s, %v", raw, err)
		}
		grant(scope, "api", existing.ID)
		if err := preview(in); err != nil {
			t.Fatalf("%s with access to an established API: %v", scope, err)
		}
	}
}

func renameBundleMetadata(t *testing.T, ctx context.Context, s *service, groupID string) {
	t.Helper()
	if _, err := s.DB.Exec(ctx, "UPDATE management.products SET name='Renamed product',description='New product description' WHERE key=$1", bundleFixtureProductKey); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, "UPDATE management.api_groups SET name='Renamed group',description='New group description' WHERE id=$1", groupID); err != nil {
		t.Fatal(err)
	}
}

func assertReleaseBundleDigest(t *testing.T, ctx context.Context, s *service, version int64, expected contract.APIBundle) {
	t.Helper()
	keys := make([]string, 0, len(expected.APIs))
	for _, api := range expected.APIs {
		keys = append(keys, api.Key)
	}
	exported, err := s.exportBundle(ctx, bundleExportInput{Name: expected.Name, VersionID: version, APIKeys: keys})
	if err != nil {
		t.Fatal(err)
	}
	want, err := expected.ContentDigest()
	if err != nil {
		t.Fatal(err)
	}
	got, err := exported.ContentDigest()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("release %d changed portable bundle digest: got %s, want %s", version, got, want)
	}
}

func seedBundleDeployment(t *testing.T, ctx context.Context, s *service, host, serviceKey, groupKey string) (contract.Service, string) {
	t.Helper()
	service := contract.Service{
		Authentication: contract.ServiceAuthentication{Type: "signed_identity"},
		CallerIdentity: contract.CallerIdentity{Type: "signed_jwt"},
		ID:             platform.UUID(), Revision: platform.UUID(),
		Identifier: serviceKey, Scheme: "https", Nodes: []contract.ServiceNode{{Host: host, Port: 443, Weight: 1, Role: "primary"}},
		Balance: "weighted_round_robin", HealthIntervalMS: 10000, HealthTimeoutMS: 2000, UnhealthyThreshold: 3, HealthyThreshold: 2,
		AllowCIDRs: []string{},
	}
	var productID, groupID string
	if err := s.DB.QueryRow(ctx, "INSERT INTO management.products(key,name) VALUES ($1,'Commerce') RETURNING id::text", bundleFixtureProductKey).Scan(&productID); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(ctx, "INSERT INTO management.api_groups(key,name,product_id) VALUES ($1,'Orders',$2) RETURNING id::text",
		groupKey, productID).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	stored := service
	stored.Revision = ""
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.services(id,owner_product_id,name,identifier,draft) VALUES ($1,$2,$3,$4,$5)`,
		service.ID, productID, "Order Service", service.Identifier, stored); err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if len(s.masterKey) == 0 {
		s.masterKey = make([]byte, 32)
	}
	keyID := platform.UUID()
	ciphertext, sealErr := platform.SealServiceKey(s.masterKey, service.ID, keyID, make([]byte, 32))
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO management.service_credentials(id,service_id,ciphertext,state) VALUES($1,$2,$3,'active')", keyID, service.ID, ciphertext); err != nil {
		t.Fatal(err)
	}
	digest, _ := configDigest(stored)
	if _, err := tx.Exec(ctx, `INSERT INTO management.service_revisions(id,service_id,draft_generation,digest,definition,actor_id) VALUES($1,$2,1,$3,$4,$5)`, service.Revision, service.ID, digest, stored, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE management.services SET published_revision_id=$2 WHERE id=$1", service.ID, service.Revision); err != nil {
		t.Fatal(err)
	}
	snapshot := contract.Snapshot{Services: []contract.Service{service}, Policy: contract.DefaultRuntimePolicy()}
	if err := persistReleaseKind(ctx, tx, snapshot, "publish fixture service", "system", "fixture.seed", "", &releaseResult{}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return service, groupID
}
