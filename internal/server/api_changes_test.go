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
	plan, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: plan.Revision, Note: "publish A"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: plan.Revision})
	if err != nil || second != first {
		t.Fatalf("submit not idempotent: %+v %v", second, err)
	}
	active, err := s.activeRoutes(ctx)
	if err != nil || len(active) != 1 || active[0].ID != a.ID {
		t.Fatalf("unselected B %s escaped: %+v %v", b.ID, active, err)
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
	if _, err = pool.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, newer.ID, bundlePublishInput{Revision: newer.Revision}); err == nil {
		t.Fatal("disabled API published")
	}
}
