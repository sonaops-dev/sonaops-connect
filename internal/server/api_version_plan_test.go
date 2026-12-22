package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestReviewRequiredPublicChangesUseSuccessor(t *testing.T) {
	prior := fixtureDraftRoute(platform.UUID(), platform.UUID())
	prior.ID = platform.UUID()
	prior.ConsumerVersion = initialAPIVersion("orders")
	desired := prior
	desired.RequestMode = "validate"
	comparison, err := diffRoutes([]contract.Route{prior}, []contract.Route{desired})
	if err != nil || len(comparison.Changed) != 1 || comparison.Changed[0].Compatibility.Classification != contract.PublicReviewRequired {
		t.Fatalf("expected a review-required public change: %+v, %v", comparison, err)
	}
	if err := checkPublicChanges(comparison); err == nil {
		t.Fatal("review-required changes passed the same-version release check")
	}
	planner := newAPIVersionPlanner([]contract.Route{prior})
	draft := api{Route: desired, Key: "orders", Generation: 2}
	selection, decision, err := planner.selectDraft(draft, desired)
	if err != nil || selection.SourceID != prior.ID || selection.APIID == prior.ID ||
		decision.Version != "v2" || decision.Path != "/api/v2/orders" || decision.Compatibility == nil || decision.Compatibility.Classification != contract.PublicReviewRequired {
		t.Fatalf("review-required change did not create an independent successor: %+v, %v", decision, err)
	}
}

func TestValueChangesAllocateIndependentAPIVersions(t *testing.T) {
	prior := fixtureDraftRoute(platform.UUID(), platform.UUID())
	prior.ID = platform.UUID()
	prior.ConsumerVersion = initialAPIVersion("orders")
	prior.PublicRequest.Query = map[string]contract.Parameter{
		"sort": {Schema: contract.Schema{Type: "string"}, Default: json.RawMessage(`"date"`)},
	}
	prior.PublicResponse.Schema = &contract.Schema{Type: "string", Enum: []json.RawMessage{json.RawMessage(`"active"`)}}
	for _, test := range []struct {
		name string
		edit func(*contract.Route)
		want contract.CompatibilityLevel
	}{
		{"response enum expansion", func(route *contract.Route) {
			route.PublicResponse.Schema = &contract.Schema{Type: "string", Enum: []json.RawMessage{
				json.RawMessage(`"active"`), json.RawMessage(`"paused"`),
			}}
		}, contract.PublicBreaking},
		{"request default changes", func(route *contract.Route) {
			route.PublicRequest.Query = map[string]contract.Parameter{
				"sort": {Schema: contract.Schema{Type: "string"}, Default: json.RawMessage(`"name"`)},
			}
		}, contract.PublicReviewRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			desired := prior
			test.edit(&desired)
			planner := newAPIVersionPlanner([]contract.Route{prior})
			selection, decision, err := planner.selectDraft(api{Route: desired, Key: "orders", Generation: 2}, desired)
			if err != nil || decision.Compatibility == nil || decision.Compatibility.Classification != test.want ||
				decision.Version != "v2" || selection.SourceID != prior.ID || selection.APIID == prior.ID {
				t.Fatalf("unexpected version decision: %+v, %v", decision, err)
			}
			live := mergeSelectedAPIs([]contract.Route{prior}, []apiSelection{selection})
			old := slices.IndexFunc(live, func(route contract.Route) bool { return route.ID == prior.ID })
			if len(live) != 2 || old < 0 || live[old].Path != prior.Path ||
				live[old].ConsumerVersion.State != contract.ConsumerActive || selection.Route.Path != "/api/v2/orders" {
				t.Fatalf("successor changed the active v1 route: %+v", live)
			}
		})
	}
}

func verifyStaleSelectedDraftPublication(t *testing.T, ctx context.Context, s *service, serviceID, groupID string) {
	t.Helper()
	route := fixtureDraftRoute(groupID, serviceID)
	route.Path = "/api/v1/stale-draft-publication"
	saved, err := s.persistAPIDraft(ctx, route, "", "stale.draft.publication", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Post("/change-sets/{id}/publish", s.publishAPIChanges)
	for _, phase := range []string{"first publication", "compatible update"} {
		route.Description = "Reviewed " + phase
		saved, err = s.persistAPIDraft(ctx, route, saved.ID, saved.Key, saved.Revision, saved.Generation)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := s.planSelectedAPIs(ctx, []string{saved.ID})
		if err != nil {
			t.Fatal(err)
		}
		if decision := plan.APIVersions[0]; decision.Version != "v1" || decision.APIID != saved.ID {
			t.Fatalf("%s unexpectedly allocated a different version: %+v", phase, decision)
		}
		reviewed := reviewLifecyclePlan(t, s, ctx, plan)
		route.Description = "Newer " + phase
		saved, err = s.persistAPIDraft(ctx, route, saved.ID, saved.Key, saved.Revision, saved.Generation)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(bundlePublishInput{Revision: reviewed})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/change-sets/"+plan.ID+"/publish", strings.NewReader(string(body))).WithContext(ctx)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "Selected API draft changed") {
			t.Fatalf("%s accepted stale draft publication: HTTP %d %s", phase, response.Code, response.Body.String())
		}
		var active int64
		if err := s.DB.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&active); err != nil || active != plan.BaseVersionID {
			t.Fatalf("%s advanced live release from %d to %d: %v", phase, plan.BaseVersionID, active, err)
		}
		current, err := s.readAPIDraft(ctx, saved.ID)
		if err != nil || current.Generation != saved.Generation || current.Revision != saved.Revision {
			t.Fatalf("%s changed the working draft while rejecting publication: %+v, %v", phase, current, err)
		}
		fresh, err := s.planSelectedAPIs(ctx, []string{saved.ID})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.commitAPIChanges(ctx, fresh.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, fresh)}); err != nil {
			t.Fatalf("%s could not publish the refreshed draft: %v", phase, err)
		}
	}
}
