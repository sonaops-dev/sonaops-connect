package server

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestDeploymentAcknowledgementAcrossInstances(t *testing.T) {
	serverURL, fixtureURL := os.Getenv("SONAOPS_TEST_DEPLOYMENT_DB"), os.Getenv("SONAOPS_TEST_DEPLOYMENT_FIXTURE_DB")
	if serverURL == "" || fixtureURL == "" {
		t.Skip("requires separate fresh deployment database and fixture writer")
	}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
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
	one, two := platform.UUID(), platform.UUID()
	for _, id := range []string{one, two} {
		if _, err = fixture.Exec(ctx, `INSERT INTO gateway.instances(instance_id,desired_generation,loaded_generation,snapshot_digest,ready)
 VALUES($1,0,0,'',true)`, id); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var published releaseResult
	if err = persistRelease(ctx, tx, contract.Snapshot{Policy: contract.DefaultRuntimePolicy()}, "deployment test", "fixture.publish", "", &published); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	view, err := s.releaseDeployment(ctx, published.VersionID)
	if err != nil || view.Status != "deploying" || len(view.Instances) != 2 {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err = fixture.Exec(ctx, "UPDATE gateway.instances SET desired_generation=$2,loaded_generation=$2,ready=true,snapshot_digest=(SELECT 'sha256:'||(snapshot->>'payload_hash') FROM gateway.versions WHERE id=$3),last_seen_at=now() WHERE instance_id=$1", one, published.Generation, published.VersionID); err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.Exec(ctx, "UPDATE gateway.instances SET desired_generation=$2,ready=false,load_error='rejected contract',last_seen_at=now() WHERE instance_id=$1", two, published.Generation); err != nil {
		t.Fatal(err)
	}
	view, err = s.releaseDeployment(ctx, published.VersionID)
	if err != nil || view.Status != "partially_failed" {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err = fixture.Exec(ctx, "UPDATE gateway.instances SET loaded_generation=$2,ready=true,load_error='',snapshot_digest=(SELECT 'sha256:'||(snapshot->>'payload_hash') FROM gateway.versions WHERE id=$3),last_seen_at=now() WHERE instance_id=$1", two, published.Generation, published.VersionID); err != nil {
		t.Fatal(err)
	}
	view, err = s.releaseDeployment(ctx, published.VersionID)
	if err != nil || view.Status != "effective" {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err = fixture.Exec(ctx, "UPDATE gateway.instances SET last_seen_at=now()-interval '1 minute' WHERE instance_id=$1", two); err != nil {
		t.Fatal(err)
	}
	view, err = s.releaseDeployment(ctx, published.VersionID)
	if err != nil || view.Status == "effective" {
		t.Fatalf("stale instance reported effective: %+v %v", view, err)
	}
}
