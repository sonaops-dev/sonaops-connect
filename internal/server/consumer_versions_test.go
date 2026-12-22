package server

import (
	"context"
	"slices"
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
	if err := validateConsumerVersionChanges(t.Context(), nil, []contract.Route{v2}, []contract.Route{modified, v2}); err == nil {
		t.Fatal("accepted retirement without prior deprecation")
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

func verifyManagedAPIVersions(t *testing.T, ctx context.Context, s *service, serviceID, groupID string) {
	t.Helper()
	route := fixtureDraftRoute(groupID, serviceID)
	route.Path = "/api/v1/version-lifecycle"
	original, err := s.persistAPIDraft(ctx, route, "", "managed.versions", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	planAPI := func() apiChangePreview {
		t.Helper()
		next, err := s.planSelectedAPIs(ctx, []string{original.ID})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	publish := func(plan apiChangePreview) releaseResult {
		t.Helper()
		in := bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, plan)}
		first, err := s.commitAPIChanges(ctx, plan.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		repeated, err := s.commitAPIChanges(ctx, plan.ID, in)
		if err != nil || repeated != first {
			t.Fatalf("repeated publish returned %+v, %v", repeated, err)
		}
		return first
	}
	v1 := planAPI()
	if first := v1.APIVersions[0]; first.Version != "v1" || first.APIID != original.ID {
		t.Fatal(first)
	}
	firstRelease := publish(v1)

	route.Description = "Compatible description change"
	saved, err := s.persistAPIDraft(ctx, route, original.ID, original.Key, original.Revision, original.Generation)
	if err != nil {
		t.Fatal(err)
	}
	compatible := planAPI()
	if current := compatible.APIVersions[0]; current.Version != "v1" || current.APIID != original.ID {
		t.Fatal(current)
	}
	publish(compatible)

	const laterProductName = "Successor product"
	const laterGroupName = "Successor APIs"
	laterProduct, err := s.saveProduct(ctx, "", productInput{Key: "successor-product", Name: laterProductName})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, "INSERT INTO management.product_service_references(product_id,service_id) VALUES($1,$2)", laterProduct.ID, serviceID); err != nil {
		t.Fatal(err)
	}
	var laterGroupID string
	if err := s.DB.QueryRow(ctx, "INSERT INTO management.api_groups(key,name,product_id) VALUES('successor-apis',$1,$2) RETURNING id::text", laterGroupName, laterProduct.ID).Scan(&laterGroupID); err != nil {
		t.Fatal(err)
	}
	route.GroupID = laterGroupID
	route.Path = "/api/v1/version-lifecycle-v2"
	if _, err = s.persistAPIDraft(ctx, route, original.ID, saved.Key, saved.Revision, saved.Generation); err != nil {
		t.Fatal(err)
	}
	v2 := planAPI()
	next := v2.APIVersions[0]
	if next.Version != "v2" || next.Previous != "v1" || next.APIID == original.ID || next.Compatibility.Classification != contract.PublicBreaking {
		t.Fatal(next)
	}
	var created bool
	if err := s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM management.apis WHERE id=$1)", next.APIID).Scan(&created); err != nil || created {
		t.Fatalf("preview created a draft: %v, %v", created, err)
	}
	publish(v2)
	old, err := s.readAPIDraft(ctx, original.ID)
	if err != nil || old.PublishedVersion == nil || old.PublishedVersion.Version != "v1" || old.Path != original.Path || old.PublicationStatus != contract.APIPublished {
		t.Fatalf("v1 draft was not restored: %+v, %v", old, err)
	}
	newAPI, err := s.readAPIDraft(ctx, next.APIID)
	if err != nil || newAPI.PublishedVersion == nil || newAPI.PublishedVersion.Version != "v2" || newAPI.Path != "/api/v2/version-lifecycle-v2" ||
		newAPI.PublishedVersion.FamilyID != old.PublishedVersion.FamilyID || newAPI.PublicationStatus != contract.APIPublished {
		t.Fatalf("v2 was not published as an independent version: %+v, %v", newAPI, err)
	}
	verifyAPICopy(t, ctx, s, newAPI, old)

	if _, err := s.saveProduct(ctx, laterProduct.ID, productInput{Generation: laterProduct.Generation, Name: "Renamed successor product"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, "UPDATE management.api_groups SET name='Renamed successor APIs' WHERE id=$1", laterGroupID); err != nil {
		t.Fatal(err)
	}
	restore, err := s.planHistoricalRelease(ctx, firstRelease.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	restored := publish(restore)
	var restoredProduct, restoredGroup string
	err = s.DB.QueryRow(ctx, `SELECT p.name,g.name FROM management.release_api_catalog a
JOIN management.release_groups g ON g.version_id=a.version_id AND g.group_id=a.group_id
JOIN management.release_products p ON p.version_id=a.version_id AND p.product_id=a.product_id
WHERE a.version_id=$1 AND a.api_id=$2`, restored.VersionID, next.APIID).Scan(&restoredProduct, &restoredGroup)
	if err != nil || restoredProduct != laterProductName || restoredGroup != laterGroupName {
		t.Fatalf("rollback did not preserve the successor's released product and group: %q, %q, %v", restoredProduct, restoredGroup, err)
	}

	verifyLifecycleReplacementAvailability(t, ctx, s, original.ID, newAPI)
	sunset := time.Now().UTC().Add(time.Hour)
	if _, err = s.changeAPILifecycle(ctx, original.ID, apiLifecycleInput{
		State: contract.ConsumerDeprecated, SunsetAt: &sunset, MigrationGuide: "Use v2", ReplacementAPIID: &next.APIID,
	}); err != nil {
		t.Fatal(err)
	}
	impact, err := s.readAPILifecycle(ctx, original.ID)
	if err != nil || impact.Version.State != contract.ConsumerDeprecated || impact.Version.ReplacementVersion != "v2" {
		t.Fatalf("deprecation not published: %+v, %v", impact, err)
	}
	if _, err = s.changeAPILifecycle(ctx, original.ID, apiLifecycleInput{State: contract.ConsumerRetired, DrainEvidence: "Checked grants and recent calls"}); err != nil {
		t.Fatal(err)
	}
	var retired bool
	err = s.DB.QueryRow(ctx, "SELECT consumer_retired_at IS NOT NULL FROM management.apis WHERE id=$1", original.ID).Scan(&retired)
	if err != nil || !retired {
		t.Fatalf("retirement was not enforced: %t, %v", retired, err)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var base int64
	if err = tx.QueryRow(ctx, "SELECT version_id FROM gateway.active").Scan(&base); err != nil {
		t.Fatal(err)
	}
	live, err := loadRelease(ctx, tx, base)
	if err != nil {
		t.Fatal(err)
	}
	historical, err := loadHistoricalAPIState(ctx, tx, firstRelease.VersionID, live)
	if err != nil {
		t.Fatal(err)
	}
	for id, state := range map[string]string{original.ID: contract.ConsumerRetired, next.APIID: contract.ConsumerActive} {
		if !slices.ContainsFunc(historical.Routes, func(route contract.Route) bool {
			return route.ID == id && route.ConsumerVersion != nil && route.ConsumerVersion.State == state
		}) {
			t.Fatalf("restoring the past release changed lifecycle or removed version %s", id)
		}
	}
}
