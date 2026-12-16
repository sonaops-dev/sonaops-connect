package server

import (
	"context"
	"os"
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
	sourceUpstream, sourceGroup := seedBundleDeployment(t, ctx, source, "order-test.internal", fixture.UpstreamKey, fixture.GroupKey)
	targetUpstream, targetGroup := seedBundleDeployment(t, ctx, target, "order-prod.internal", "target-order-service", fixture.GroupKey)
	route := fixture.Definition.Route(sourceGroup, sourceUpstream.ID)
	route.UpstreamRevision = sourceUpstream.Revision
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

	pendingRoute := fixture.Definition.Route(targetGroup, targetUpstream.ID)
	pendingRoute.UpstreamRevision = targetUpstream.Revision
	pendingRoute.Path = "/api/unrelated"
	pending, err := target.persistAPIDraft(ctx, pendingRoute, "", "unrelated.draft", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.planBundleImport(ctx, bundlePlanInput{Bundle: exported}); err == nil {
		t.Fatal("import without target upstream binding succeeded")
	}
	in := bundlePlanInput{Bundle: exported, UpstreamBindings: map[string]string{fixture.UpstreamKey: targetUpstream.Identifier}}
	plan, err := target.planBundleImport(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != "create" || plan.Changes[0].TargetUpstream != targetUpstream.Identifier {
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
		snapshot.Routes[0].UpstreamID != targetUpstream.ID || snapshot.Routes[0].GroupID != targetGroup ||
		len(snapshot.Upstreams) != 1 || snapshot.Upstreams[0].Host != targetUpstream.Host {
		t.Fatalf("unexpected target publication: %+v", snapshot)
	}

	apply := func(bundle contract.APIBundle) (bundleImportPlan, releaseResult) {
		t.Helper()
		plan, err := target.planBundleImport(ctx, bundlePlanInput{Bundle: bundle, UpstreamBindings: in.UpstreamBindings})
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

	// Selected publication and Bundle import must use the same identity order.
	// Force public-path ordering to be opposite ID ordering, so this regression
	// always exercises the multi-route case rather than depending on random IDs.
	if pending.ID < snapshot.Routes[0].ID {
		pendingRoute.Path = "/api/zz-canonical"
	} else {
		pendingRoute.Path = "/api/aa-canonical"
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
	multiUnchanged, multiRepeat := apply(exported)
	if multiUnchanged.Changes[0].Action != "unchanged" || multiRepeat != multiRelease {
		t.Fatalf("unchanged Bundle reordered multi-route snapshot: expected%+v got%+v", multiRelease, multiRepeat)
	}
	result = multiRelease
	targetID := snapshot.Routes[0].ID
	if _, err := target.DB.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", targetID); err != nil {
		t.Fatal(err)
	}
	updated := fixtureBundle()
	updated.APIs[0].Definition.Name = "Orders v2"
	disabled, _ := apply(updated)
	if disabled.Changes[0].Action != "update" || len(disabled.Changes[0].Warnings) == 0 {
		t.Fatalf("expected warning for disabled API: %+v", disabled)
	}
	rollback, err := target.planHistoricalRelease(ctx, result.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.commitAPIChanges(ctx, rollback.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, target, ctx, rollback), Note: "rollback orders"}); err != nil {
		t.Fatal(err)
	}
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

func seedBundleDeployment(t *testing.T, ctx context.Context, s *service, host, upstreamKey, groupKey string) (contract.Upstream, string) {
	t.Helper()
	upstream := contract.Upstream{
		Authentication: contract.UpstreamAuthentication{Type: "signed_identity"},
		CallerIdentity: contract.CallerIdentity{Type: "signed_jwt"},
		ID:             platform.UUID(), Revision: platform.UUID(), Name: "Order Service",
		Identifier: upstreamKey, Scheme: "https", Host: host, Port: 443,
	}
	var groupID string
	if err := s.DB.QueryRow(ctx, "INSERT INTO management.api_groups(key,name) VALUES ($1,'Orders') RETURNING id::text", groupKey).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.upstreams(id,name,identifier,draft) VALUES ($1,$2,$3,$4)`, upstream.ID, upstream.Name, upstream.Identifier, upstream); err != nil {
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
	ciphertext, sealErr := platform.SealUpstreamKey(s.masterKey, upstream.ID, keyID, make([]byte, 32))
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO management.upstream_credentials(id,upstream_id,ciphertext,state) VALUES($1,$2,$3,'active')", keyID, upstream.ID, ciphertext); err != nil {
		t.Fatal(err)
	}
	stored := upstream
	stored.Revision = ""
	digest, _ := configDigest(stored)
	if _, err := tx.Exec(ctx, `INSERT INTO management.upstream_revisions(id,upstream_id,draft_generation,digest,definition,actor_id) VALUES($1,$2,1,$3,$4,$5)`, upstream.Revision, upstream.ID, digest, stored, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE management.upstreams SET published_revision_id=$2 WHERE id=$1", upstream.ID, upstream.Revision); err != nil {
		t.Fatal(err)
	}
	snapshot := contract.Snapshot{Upstreams: []contract.Upstream{upstream}, Policy: contract.DefaultRuntimePolicy()}
	if err := persistRelease(ctx, tx, snapshot, "publish fixture upstream", "fixture.seed", "", &releaseResult{}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return upstream, groupID
}
