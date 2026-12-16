package server

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func TestSelectionPreservesUnselectedRoutes(t *testing.T) {
	a := contract.Route{ID: "a", Name: "before"}
	b := contract.Route{ID: "b", Name: "keep"}
	changed := a
	changed.Name = "after"
	out := mergeSelectedAPIs([]contract.Route{a, b}, []apiSelection{{APIID: "a", Route: changed}})
	if len(out) != 2 || out[0].Name != "after" || out[1].Name != "keep" {
		t.Fatalf("selection changed unrelated route: %+v", out)
	}
	if a.Name != "before" {
		t.Fatal("selection mutated source")
	}
}

func TestWorkingDraftAllowsIncompleteContract(t *testing.T) {
	route := contract.Route{GroupID: platform.UUID(), UpstreamID: platform.UUID()}
	if err := validateWorkingDraft(route); err != nil {
		t.Fatal(err)
	}
	if err := validateDraft(route); err == nil {
		t.Fatal("incomplete draft became publishable")
	}
}

func TestSelectedReleaseLifecycle(t *testing.T) {
	url := os.Getenv("SONAOPS_TEST_LIFECYCLE_DB")
	if url == "" {
		t.Skip("requires dedicated freshly initialized database")
	}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	bus := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer bus.Close()
	s := &service{store: store.New(pool), Resources: &platform.Resources{DB: pool, Redis: bus}}
	up, group := seedBundleDeployment(t, ctx, s, "orders.test", "orders", "orders")
	verifyAPIImportLifecycle(t, ctx, s, up, group)
	route := fixtureBundle().APIs[0].Definition.Route(group, up.ID)
	route.UpstreamRevision = up.Revision
	a, err := s.persistAPIDraft(ctx, route, "", "orders.a", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	route.Path = "/api/orders/b"
	b, err := s.persistAPIDraft(ctx, route, "", "orders.b", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	partial := route
	partial.Path = "/api/orders/unfinished"
	partial.UpstreamPath = ""
	savedPartial, err := s.applyMCPDraft(ctx, mcpDraftInput{Key: "orders.partial", Route: partial})
	if err != nil {
		t.Fatalf("MCP could not save working draft: %v", err)
	}
	if err := validateDraft(savedPartial.Route); err == nil {
		t.Fatal("unfinished MCP draft became executable")
	}
	plan, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: plan.Revision}); err == nil {
		t.Fatal("untested configuration published")
	}
	if _, err = s.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("missing samples were reviewed")
	}
	failed, err := s.runCandidateSample(ctx, plan.ID, candidateSample{APIID: a.ID, ExpectedUpstream: &sampleUpstream{}, Fixture: candidateFixture{Status: 200}, Expected: sampleResponse{Status: 200, Code: "OK", Data: []byte(`"wrong"`)}})
	if err != nil || failed.Passed {
		t.Fatalf("incorrect assertion passed: %+v %v", failed, err)
	}
	if _, err = s.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("failed sample was reviewed")
	}
	reviewRevision := reviewLifecyclePlan(t, s, ctx, plan)
	staleReview := reviewRevision
	reviewRevision = reviewLifecyclePlan(t, s, ctx, plan)
	if _, err = s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: staleReview}); err == nil {
		t.Fatal("replaced evidence did not invalidate review")
	}

	first, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewRevision, Note: "publish A"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewRevision})
	if err != nil || second != first {
		t.Fatalf("submit not idempotent: %+v %v", second, err)
	}
	active, err := s.activeRoutes(ctx)
	if err != nil || len(active) != 1 || active[0].ID != a.ID {
		t.Fatalf("unselected B %s escaped: %+v %v", b.ID, active, err)
	}
	// Publish B at R1, then introduce R2 and explicitly move only A.
	publishB, err := s.planSelectedAPIs(ctx, []string{b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, publishB.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, publishB)}); err != nil {
		t.Fatal(err)
	}
	secondUpstream := up
	secondUpstream.Revision = platform.UUID()
	secondUpstream.Host = "orders-v2.test"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored := secondUpstream
	stored.Revision = ""
	digest, _ := configDigest(stored)
	if _, err = tx.Exec(ctx, `INSERT INTO management.upstream_revisions(id,upstream_id,draft_generation,digest,definition,actor_id)
 VALUES($1,$2,2,$3,$4,$5)`, secondUpstream.Revision, up.ID, digest, stored, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "UPDATE management.upstreams SET published_revision_id=$2 WHERE id=$1", up.ID, secondUpstream.Revision); err != nil {
		t.Fatal(err)
	}
	var current int64
	if err = tx.QueryRow(ctx, "SELECT version_id FROM gateway.active FOR UPDATE").Scan(&current); err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadRelease(ctx, tx, current)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Upstreams = append(snapshot.Upstreams, secondUpstream)
	if err = persistRelease(ctx, tx, snapshot, "second upstream revision", "fixture.seed", "", &releaseResult{}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	active, err = s.activeRoutes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range active {
		if item.UpstreamRevision != up.Revision {
			t.Fatal("upstream publication moved a pinned API")
		}
	}
	moved := a.Route
	moved.UpstreamRevision = secondUpstream.Revision
	a, err = s.persistAPIDraft(ctx, moved, a.ID, a.Key, a.Revision, a.Generation)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected.EffectiveGovernance) != 1 || selected.EffectiveGovernance[a.ID].Limits.TimeoutMS == 0 {
		t.Fatalf("selected preview exposed unrelated API policy metadata: %+v", selected.EffectiveGovernance)
	}
	if _, err = s.commitAPIChanges(ctx, selected.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, selected)}); err != nil {
		t.Fatal(err)
	}
	active, err = s.activeRoutes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range active {
		expected := up.Revision
		if item.ID == a.ID {
			expected = secondUpstream.Revision
		}
		if item.UpstreamRevision != expected {
			t.Fatalf("shared upstream target moved unexpectedly: %+v", item)
		}
	}
	updated := a.Route
	updated.Description = "changed"
	saved, err := s.persistAPIDraft(ctx, updated, a.ID, a.Key, a.Revision, a.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Generation != a.Generation+1 {
		t.Fatal("generation did not advance")
	}
	if _, err = s.persistAPIDraft(ctx, updated, a.ID, a.Key, a.Revision, a.Generation); err == nil {
		t.Fatal("stale draft write succeeded")
	}
	newer, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, newer.ID, bundlePublishInput{Revision: "wrong"}); err == nil {
		t.Fatal("unreviewed plan succeeded")
	}
	newerReview := reviewLifecyclePlan(t, s, ctx, newer)
	if _, err = pool.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, newer.ID, bundlePublishInput{Revision: newerReview}); err == nil {
		t.Fatal("disabled API published")
	}
	verifySharedSchemaLifecycle(t, ctx, s)
}
