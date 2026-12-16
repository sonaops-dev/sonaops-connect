package server

import (
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestConsumerLifecycleDoesNotUndoSunsetOrRetirement(t *testing.T) {
	now := time.Now().UTC()
	start, sunset := now.Add(-time.Hour), now.Add(time.Hour)
	v1 := contract.Route{
		ID: "v1-api", Method: "GET", Path: "/api/v1/library",
		ConsumerVersion: &contract.ConsumerVersion{
			FamilyID: "library.read", Version: "v1", State: contract.ConsumerDeprecated,
			DeprecatedAt: &start, SunsetAt: &sunset, MigrationGuide: "Use the v2 route",
			ReplacementVersion: "v2",
		},
	}
	v2 := contract.Route{
		ID: "v2-api", Method: "GET", Path: "/api/v2/library",
		ConsumerVersion: &contract.ConsumerVersion{
			FamilyID: "library.read", Version: "v2", State: contract.ConsumerActive,
		},
	}
	live := []contract.Route{v1, v2}
	if err := validateConsumerVersionChanges(t.Context(), nil, live, live); err != nil {
		t.Fatal(err)
	}
	if err := validateConsumerVersionChanges(t.Context(), nil, live, []contract.Route{v2}); err == nil {
		t.Fatal("withdrawal of a versioned API bypassed lifecycle")
	}
	modified := v1
	version := *v1.ConsumerVersion
	modified.ConsumerVersion = &version
	version.State = contract.ConsumerRetired
	version.DrainEvidence = "drain approved"
	if err := validateConsumerVersionChanges(t.Context(), nil, live, []contract.Route{modified, v2}); err == nil {
		t.Fatal("accepted retirement before published sunset")
	}
	early := sunset.Add(-time.Minute)
	version.State, version.DrainEvidence, version.SunsetAt = contract.ConsumerDeprecated, "", &early
	if err := validateConsumerVersionChanges(t.Context(), nil, live, []contract.Route{modified, v2}); err == nil {
		t.Fatal("accepted shortened published sunset")
	}
	version.State, version.DrainEvidence, version.SunsetAt = contract.ConsumerRetired, "drain approved", &sunset
	if err := validateConsumerVersionChanges(t.Context(), nil, []contract.Route{modified, v2}, live); err == nil {
		t.Fatal("rollback restored retired API")
	}
}

func TestReleaseCheckBlocksOverwritingPublicPath(t *testing.T) {
	before := []contract.Route{{ID: "v1", Method: "GET", Path: "/api/v1/read"}}
	after := []contract.Route{{ID: "v1", Method: "GET", Path: "/api/v2/read"}}
	comparison, err := diffRoutes(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPublicChanges(comparison); err == nil {
		t.Fatal("a released API changed its existing public path")
	}
	after = append(before, contract.Route{ID: "v2", Method: "GET", Path: "/api/v2/read"})
	comparison, err = diffRoutes(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPublicChanges(comparison); err != nil {
		t.Fatalf("new independent API ID rejected: %v", err)
	}
}
