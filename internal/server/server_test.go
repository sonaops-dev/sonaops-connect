package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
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
		ID: "example", Name: "Lookup", Group: "Protocol fixture", Method: http.MethodPost,
		Path: "/api/v1/lookup/{id}", ServiceID: "private-service", ServicePath: "/private",
		ServiceRequest: contract.RequestSpec{Format: "none"},
		RequestMode:    "transform", ResponseMode: "transform",
		PublicRequest: contract.RequestSpec{Format: "json",
			Path:         map[string]contract.Parameter{"id": {Schema: contract.Schema{Type: "string"}, Required: true}},
			Query:        map[string]contract.Parameter{"limit": {Schema: contract.Schema{Type: "integer"}, Default: json.RawMessage("3")}},
			Headers:      map[string]contract.Parameter{"X-Api-Param-Foo": {Schema: contract.Schema{Type: "boolean"}}},
			BodyRequired: true,
			Body:         &contract.Schema{Type: "object", Properties: map[string]contract.Schema{"input": {Type: "string"}}, Required: []string{"input"}},
		},
		PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 201,
			Schema:  &contract.Schema{Type: "object", Properties: map[string]contract.Schema{"value": {Type: "string", Nullable: true}}},
			Mapping: &contract.Projection{From: "private-selector"},
		},
		Outcome: contract.Outcome{Errors: []contract.ErrorRule{{ServiceStatus: 503, Status: 422, Code: "PUBLIC_ERROR", Message: "Public message"}}},
	}
	public, err := route.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(publicDocument([]contract.PublicAPI{public}, "https://api.example.test"))
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private-service", "/private", "private-selector", "service_status", "service_request", "bindings"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("documentation disclosed %q", private)
		}
	}
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	operation := doc.Paths.Value("/api/v1/lookup/{id}").Post
	if len(operation.Parameters) != 3 || operation.RequestBody == nil || !operation.RequestBody.Value.Required ||
		operation.Responses.Value("201") == nil || operation.Responses.Value("422") == nil {
		t.Fatal("published parameters, schemas or statuses are absent from generated documentation")
	}
	flow := doc.Components.SecuritySchemes["clientCredentials"].Value.Flows.ClientCredentials
	if flow.TokenURL != "https://api.example.test/oauth/token" {
		t.Fatalf("wrong token URL: %s", flow.TokenURL)
	}
}

func TestGeneratedOpenAPIDescribesSSEDataAsJSONString(t *testing.T) {
	object := contract.Schema{
		Type:       "object",
		Properties: map[string]contract.Schema{"text": {Type: "string"}},
		Required:   []string{"text"},
	}
	route := contract.Route{
		ID: "stream", Name: "Stream", Method: http.MethodGet, Path: "/api/v1/stream",
		PublicResponse: contract.ResponseSpec{
			Mode: "events", Format: "sse", Status: 200,
			Events: map[string]contract.EventSpec{"delta": {Schema: object}, "done": {Schema: object}},
		},
		StreamPolicy: &contract.StreamPolicy{
			Kind: "finite", Resume: "none", CompletionEvent: "done", ErrorEvent: "stream_error",
		},
	}
	public, err := route.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(publicDocument([]contract.PublicAPI{public}, "https://api.example.test"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	operation := doc.Paths.Value("/api/v1/stream").Get
	media := operation.Responses.Value("200").Value.Content["text/event-stream"]
	if media.ItemSchema == nil || len(media.ItemSchema.Value.OneOf) != 3 {
		t.Fatal("expected business, completion, and gateway error event schemas")
	}
	var lifecycle contract.PublicStreamPolicy
	extension, err := json.Marshal(operation.Extensions["x-sonaops-stream"])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(extension, &lifecycle); err != nil || lifecycle != *public.StreamPolicy {
		t.Fatalf("unexpected lifecycle: %+v (%v)", lifecycle, err)
	}
	validation := openapi3.EnableJSONSchema2020()
	for _, variant := range media.ItemSchema.Value.OneOf {
		schema := variant.Value
		data := schema.Properties["data"].Value
		if schema.Properties["id"] != nil || data.ContentMediaType != "application/json" || data.ContentSchema == nil {
			t.Fatalf("unexpected no-resume SSE schema for %v", schema.Properties["event"].Value.Const)
		}
		name := schema.Properties["event"].Value.Const.(string)
		payload := json.RawMessage(`{"text":"escaped\nline"}`)
		if name == "stream_error" {
			payload = json.RawMessage(`{"code":"STREAM_TOKEN_EXPIRED","request_id":"example"}`)
		}
		event := map[string]any{"event": name, "data": string(payload)}
		if err := media.ItemSchema.Value.VisitJSON(event, validation); err != nil {
			t.Fatalf("%s is not described as a string: %v", name, err)
		}
		var decoded any
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatal(err)
		}
		if err := data.ContentSchema.Value.VisitJSON(decoded, validation); err != nil {
			t.Fatalf("%s embedded JSON schema: %v", name, err)
		}
		event["data"] = decoded
		if err := media.ItemSchema.Value.VisitJSON(event, validation); err == nil {
			t.Fatalf("%s incorrectly accepts an object as the event data field", name)
		}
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
	input := importInput{GroupID: platform.UUID(), ServiceID: platform.UUID(), Document: spec}
	routes, err := convertOpenAPI(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0].Route.Path != "/api/v1/fixture/{id}" || routes[0].Route.ServicePath != "/fixture/{id}" {
		t.Fatalf("unexpected imported paths: %+v", routes)
	}
	route := routes[0].Route
	if route.PublicResponse.Mapping.Properties["output"].From != "output" ||
		len(route.PublicResponse.Mapping.Properties) != 1 {
		t.Fatalf("unexpected included response properties: %#v", route.PublicResponse.Mapping)
	}
	if len(route.Bindings) != 2 || route.Bindings[1].Target != "body.input" ||
		route.Bindings[1].Source.Ref != "body.input" {
		t.Fatalf("unexpected imported request: %#v", route.Bindings)
	}
	if err := contract.Validate(route); err != nil {
		t.Fatal(err)
	}
	input.Document = strings.Replace(spec, "/fixture/{id}:", "/api/v9/fixture/{id}:", 1)
	routes, err = convertOpenAPI(input)
	if err != nil || len(routes) != 1 || routes[0].Route.Path != "/api/v1/fixture/{id}" ||
		routes[0].Route.ServicePath != "/api/v9/fixture/{id}" {
		t.Fatalf("imported source version must not become the new API's public version: %+v, %v", routes, err)
	}
}

func TestReleaseRejectsEquivalentRouteShapes(t *testing.T) {
	serviceID := platform.UUID()
	services := []contract.Service{{ID: serviceID}}
	route := contract.Route{
		Name: "Lookup", GroupID: platform.UUID(), ServiceID: serviceID, Method: http.MethodGet,
		Path: "/api/v1/fixture/{id}", ServiceMethod: http.MethodGet, ServicePath: "/fixture",
		RatePerMinute: 10, TimeoutMS: 1000,
		ServiceRequest: contract.RequestSpec{Format: "none"},
		RequestMode:    "transform", ResponseMode: "transform",
		PublicRequest:  contract.RequestSpec{Format: "none", Path: map[string]contract.Parameter{"id": {Schema: contract.Schema{Type: "string"}, Required: true}}},
		PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 200},
		Outcome:        contract.Outcome{SuccessStatuses: []int{200}},
	}
	if err := validateReleaseRoutes([]contract.Route{route}, services); err != nil {
		t.Fatal(err)
	}
	if err := validateReleaseRoutes([]contract.Route{route}, nil); err == nil {
		t.Fatal("a route must not publish until its service has an active configuration")
	}
	conflict := route
	conflict.Name, conflict.Path = "Lookup fixed", "/api/v1/fixture/fixed"
	conflict.PublicRequest.Path = nil
	if err := validateReleaseRoutes([]contract.Route{route, conflict}, services); err == nil {
		t.Fatal("overlapping runtime routes must fail validation before release")
	}
}

func TestGatewayProbeReportsOnlySanitizedDenial(t *testing.T) {
	target := contract.Service{ID: platform.UUID()}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/services/probe" {
			t.Errorf("unexpected control operation: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer control-test" {
			t.Error("control request lacks the service credential")
		}
		var body contract.Service
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID != target.ID {
			t.Errorf("unexpected service control payload: %v", err)
		}
		http.Error(w, "transport diagnostics with private address", http.StatusUnprocessableEntity)
	}))
	defer gateway.Close()
	s := service{serviceControl: serviceControl{controlClient: controlClient{
		origin: gateway.URL, controlKey: "control-test", http: gateway.Client(),
	}}}
	_, err := s.probeServiceConfiguration(context.Background(), target)
	if err == nil || err.Error() != "gateway connection check is unavailable" {
		t.Fatalf("expected a sanitized control error, got %v", err)
	}
}

func TestDeveloperProvisioningUsesAuthenticatedActorAndNoStore(t *testing.T) {
	admin, developer := platform.UUID(), platform.UUID()
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/internal/developers" || r.Header.Get("Authorization") != "Bearer internal-test" {
			t.Error("provisioning request must use the private identity operation")
		}
		var input contract.DeveloperProvisionRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input.ActorID != admin || len(input.APIIDs) != 0 {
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
	create := makeRequest(`{"name":"开发者","kind":"individual","email":"fixture@example.invalid","api_ids":[]}`)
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
	for _, field := range []string{"contact", "phone"} {
		if response := makeRequest(`{"` + field + `":"not a creation field"}`); response.Code != 400 {
			t.Errorf("creation must reject %q, got %d", field, response.Code)
		}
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
