package server

import (
	"bytes"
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

func TestJSONExampleImportProducesCandidatesWithoutWritingDrafts(t *testing.T) {
	example := `{"method":"POST","path":"/fixture/{id}","request":{"nested":{"value":3}},"response":{"items":[{"name":"a"},{"name":"b"}]}}`
	input, err := json.Marshal(importInput{GroupID: platform.UUID(), UpstreamID: platform.UUID(), Format: "json", Document: example})
	if err != nil {
		t.Fatal(err)
	}
	// The service carries no database. The import must succeed as a pure candidate preview.
	s := &service{}
	recorder := httptest.NewRecorder()
	s.importAPIs(recorder, httptest.NewRequest(http.MethodPost, "/manage/admin/import", bytes.NewReader(input)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("candidate response %d: %s", recorder.Code, recorder.Body)
	}
	var out struct {
		Candidates []importCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Candidates) != 1 {
		t.Fatalf("unexpected candidates: %#v", out.Candidates)
	}
	candidate := out.Candidates[0]
	route := candidate.Route
	if route.ID != "" || route.Path != "/api/fixture/{id}" || len(candidate.Warnings) == 0 {
		t.Fatalf("unexpected import candidate: %#v", candidate)
	}
	if items := route.PublicResponse.Mapping.Properties["items"].Items; items == nil || items.Properties["name"].From != "name" {
		t.Fatalf("response arrays need an explicit allowlisted item projection: %#v", route.PublicResponse.Mapping)
	}
	if err := contract.Validate(route); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAPIImportRejectsExternalReferences(t *testing.T) {
	spec := `openapi: 3.1.0
info: {title: Protocol, version: 1.0.0}
paths:
  /fixture:
    get:
      responses:
        "200":
          description: Good
          content:
            application/json:
              schema:
                $ref: "https://fixture.invalid/schema.json"
`
	if _, err := convertOpenAPI(importInput{Document: spec}); err == nil {
		t.Fatal("accepted an external reference")
	}
}

func TestReleaseDiffDetectsChangesInStructuredFields(t *testing.T) {
	before := contract.Route{ID: "before", Name: "Same name", Method: http.MethodGet, Path: "/api/before"}
	after := before
	after.PublicResponse = contract.ResponseSpec{Mode: "single", Format: "json", Status: 202, Schema: &contract.Schema{
		Type: "object", Properties: map[string]contract.Schema{
			"items": {Type: "array", Items: &contract.Schema{Type: "object", Properties: map[string]contract.Schema{"name": {Type: "string"}}}},
		},
	}}
	after.Outcome = contract.Outcome{SuccessStatuses: []int{204}}
	added := contract.Route{ID: "added", Name: "Added", Method: http.MethodGet, Path: "/api/added"}
	removed := contract.Route{ID: "removed", Name: "Removed", Method: http.MethodGet, Path: "/api/removed"}
	out, err := diffRoutes([]contract.Route{before, removed}, []contract.Route{added, after})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Added) != 1 || out.Added[0].ID != added.ID || len(out.Removed) != 1 || out.Removed[0].ID != removed.ID ||
		len(out.Changed) != 1 || !slices.Equal(out.Changed[0].Fields, []string{"outcome", "public_response"}) ||
		!slices.Equal(out.Changed[0].ExposedFields, []string{"data.items[].name"}) {
		t.Fatalf("unexpected release diff: %#v", out)
	}
}

func TestDraftTestRequiresExplicitLiveConfirmation(t *testing.T) {
	s := &service{}
	recorder := httptest.NewRecorder()
	router := chi.NewRouter()
	router.Post("/apis/{id}/test", s.testAPI)
	r := httptest.NewRequest(http.MethodPost, "/apis/"+platform.UUID()+"/test", strings.NewReader(`{"mode":"live"}`))
	// No database and no control client are available. The gate must reject before attempting either.
	router.ServeHTTP(recorder, r)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "Confirm the live test") {
		t.Fatalf("live test was not rejected before access: %d %s", recorder.Code, recorder.Body)
	}
}

func TestTestModeUsesItsOwnPermission(t *testing.T) {
	cases := []struct {
		mode, scope string
		want        int
	}{
		{"live", "apis:test", 400},
		{"live", "apis:simulate", 403},
		{"simulate", "apis:simulate", 400},
		{"simulate", "apis:test", 403},
	}
	for _, c := range cases {
		t.Run(c.mode+"/"+c.scope, func(t *testing.T) {
			s := &service{}
			router := chi.NewRouter()
			router.Post("/apis/{id}/test", s.testAPI)
			// Deliberately invalid fixture values stop execution after the scope
			// gate and before database access for an otherwise permitted mode.
			body := `{"mode":"` + c.mode + `","confirm_live":true,"upstream_status":199}`
			request := httptest.NewRequest("POST", "/apis/"+platform.UUID()+"/test", strings.NewReader(body))
			ctx := context.WithValue(request.Context(), identityKey{}, identity{ID: platform.UUID(), Role: "management"})
			ctx = context.WithValue(ctx, managementIdentityKey{}, contract.ManagementAccess{Scopes: []string{c.scope}})
			record := httptest.NewRecorder()
			router.ServeHTTP(record, request.WithContext(ctx))
			if record.Code != c.want {
				t.Fatalf("status=%d want=%d body=%s", record.Code, c.want, record.Body)
			}
		})
	}
}
