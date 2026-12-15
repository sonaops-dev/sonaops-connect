package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func TestApplicationFormRestrictsEnableAndNormalizesNetworks(t *testing.T) {
	name := " Example "
	allow := []string{"192.0.2.20/24", "192.0.2.0/24", "2001:db8::5/64"}
	in := applicationInput{Name: &name, Allowlist: &allow}
	if !applicationForm(&in, true, true) || *in.Name != "Example" ||
		!slices.Equal(*in.Allowlist, []string{"192.0.2.0/24", "2001:db8::/64"}) {
		t.Fatalf("unexpected normalized form: %+v", in)
	}
	enabled := true
	in.Enabled = &enabled
	if applicationForm(&in, false, true) {
		t.Fatal("portal must not change an administrator's enabled state")
	}
}

func TestGeneratedOpenAPIHasValidSchemaAndClientCredentials(t *testing.T) {
	route := contract.Route{
		ID: "example", Name: "Lookup", Group: "Protocol fixture", Method: http.MethodPost, Path: "/openapi/lookup/{id}",
		Request: []contract.Field{
			{From: "body.input", To: "body.input", Type: "object"},
			{From: "path.id", To: "path.id", Type: "string", Required: true},
			{From: "body.input.value", To: "body.value", Type: "string", Required: true},
			{From: "query.limit", To: "query.limit", Type: "integer"},
		},
		Response: []contract.Field{{From: "value", To: "result.value"}},
	}
	raw, err := json.Marshal(publicDocument([]contract.Route{route}, "https://api.example.test"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	operation := doc.Paths.Value("/openapi/lookup/{id}").Post
	if len(operation.Parameters) != 2 || operation.RequestBody == nil || !operation.RequestBody.Value.Required {
		t.Fatal("published mapping fields are absent from generated documentation")
	}
	flow := doc.Components.SecuritySchemes["clientCredentials"].Value.Flows.ClientCredentials
	if flow.TokenURL != "https://api.example.test/oauth/token" {
		t.Fatalf("wrong token URL: %s", flow.TokenURL)
	}
}

func TestOpenAPIImportUsesInlineRefsAndAllowlistedResponseFields(t *testing.T) {
	spec := `openapi: 3.0.3
info: {title: Protocol, version: 1.0.0}
paths:
  /fixture/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    post:
      summary: Convert
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [input]
              properties:
                input: {type: string}
                generated: {type: string, readOnly: true}
      responses:
        "200":
          description: Good
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Response"
components:
  schemas:
    Response:
      type: object
      properties:
        output: {type: string}
        secret: {type: string, writeOnly: true}
        extras: {type: object, additionalProperties: true}
`
	input := importInput{GroupID: platform.UUID(), UpstreamID: platform.UUID(), Document: spec}
	routes, err := convertOpenAPI(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0].Path != "/openapi/fixture/{id}" || routes[0].UpstreamPath != "/fixture/{id}" {
		t.Fatalf("unexpected imported paths: %+v", routes)
	}
	if !slices.Equal(routes[0].Response, []contract.Field{{From: "output", To: "output"}}) {
		t.Fatalf("unexpected included response properties: %#v", routes[0].Response)
	}
	if len(routes[0].Request) != 2 || routes[0].Request[1] != (contract.Field{From: "body.input", To: "body.input", Type: "string", Required: true}) {
		t.Fatalf("unexpected imported request: %#v", routes[0].Request)
	}
}

func TestReleaseRejectsEquivalentRouteShapes(t *testing.T) {
	upstreamID := platform.UUID()
	upstreams := []contract.Upstream{{ID: upstreamID}}
	route := contract.Route{
		Name: "Lookup", GroupID: platform.UUID(), UpstreamID: upstreamID, Method: http.MethodGet,
		Path: "/openapi/fixture/{id}", UpstreamMethod: http.MethodGet, UpstreamPath: "/fixture",
		RatePerMinute: 10, TimeoutMS: 1000,
	}
	if err := validateReleaseRoutes([]contract.Route{route}, upstreams); err != nil {
		t.Fatal(err)
	}
	if err := validateReleaseRoutes([]contract.Route{route}, nil); err == nil {
		t.Fatal("a route must not publish until its upstream has an active configuration")
	}
	conflict := route
	conflict.Name, conflict.Path = "Lookup by key", "/openapi/fixture/{key}"
	if err := validateReleaseRoutes([]contract.Route{route, conflict}, upstreams); err == nil {
		t.Fatal("equivalent runtime routes must fail validation before release")
	}
}

func TestGatewayPolicyReportsOnlySanitizedDenial(t *testing.T) {
	upstream := contract.Upstream{ID: platform.UUID()}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/upstreams/validate" {
			t.Errorf("unexpected control operation: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer control-test" {
			t.Error("control request lacks the service credential")
		}
		var body contract.Upstream
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID != upstream.ID {
			t.Errorf("unexpected upstream control payload: %v", err)
		}
		http.Error(w, "transport diagnostics with private address", http.StatusUnprocessableEntity)
	}))
	defer gateway.Close()
	s := service{upstreamControl: upstreamControl{controlClient: controlClient{
		origin: gateway.URL, controlKey: "control-test", http: gateway.Client(),
	}}}
	err := s.validateUpstreamPolicy(context.Background(), upstream)
	var failed releaseFault
	if !errors.As(err, &failed) || err.Error() != "The upstream configuration is outside the deployment egress policy" {
		t.Fatalf("expected a sanitized release conflict, got %v", err)
	}
}

func TestDeveloperProvisioningUsesAuthenticatedActorAndNoStore(t *testing.T) {
	admin, developer, apiID := platform.UUID(), platform.UUID(), platform.UUID()
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/internal/developers" || r.Header.Get("Authorization") != "Bearer internal-test" {
			t.Error("provisioning request must use the private identity operation")
		}
		var input contract.DeveloperProvisionRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input.ActorID != admin || !slices.Equal(input.APIIDs, []string{apiID}) {
			t.Errorf("unexpected provisioning actor or API IDs: %s %+v", input.ActorID, input.APIIDs)
		}
		platform.JSON(w, 201, contract.DeveloperProvisionResult{
			ID: developer, Email: "fixture@example.invalid", InitialPassword: "fixture-result", ExpiresAt: time.Now().Add(time.Hour),
		})
	}))
	defer auth.Close()
	s := service{identityControl: controlClient{origin: auth.URL, controlKey: "internal-test", http: auth.Client()}}
	router := platform.Router()
	router.Post("/developers", s.createDeveloper)
	makeRequest := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/developers", strings.NewReader(body))
		ctx := context.WithValue(r.Context(), identityKey{}, identity{ID: admin, Role: "admin"})
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, r.WithContext(ctx))
		return recorder
	}
	create := makeRequest(`{"api_ids":["` + apiID + `"]}`)
	if create.Code != 201 || create.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("provisioning response must be created and non-cacheable, got %d", create.Code)
	}
	var result contract.DeveloperProvisionResult
	if err := json.NewDecoder(create.Body).Decode(&result); err != nil ||
		result.ID != developer || result.InitialPassword != "fixture-result" {
		t.Fatal("provisioning response must deliver the initial credential")
	}
	override := makeRequest(`{"actor_id":"` + developer + `"}`)
	if override.Code != 400 {
		t.Fatalf("caller-supplied actor must be rejected, got %d", override.Code)
	}
}

func TestApplicationScopeFormRejectsDuplicatesAndAdminOverride(t *testing.T) {
	name := "Fixture app"
	id := platform.UUID()
	ids := []string{id}
	input := applicationInput{Name: &name, APIIDs: &ids}
	if !applicationForm(&input, true, true) || applicationForm(&input, false, false) {
		t.Fatal("only portal developers may select application scope")
	}
	ids = []string{id, id}
	if applicationForm(&input, true, true) {
		t.Fatal("duplicate API IDs must be rejected")
	}
	ids = []string{}
	if !applicationForm(&input, true, true) {
		t.Fatal("empty scope is valid")
	}
}
