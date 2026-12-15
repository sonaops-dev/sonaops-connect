package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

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
	s := service{targets: map[string]bool{"fixture": true}}
	route := contract.Route{
		Name: "Lookup", GroupID: platform.UUID(), UpstreamID: platform.UUID(), Method: http.MethodGet,
		Path: "/openapi/fixture/{id}", UpstreamMethod: http.MethodGet, UpstreamPath: "/fixture",
		Target: "fixture", RatePerMinute: 10, TimeoutMS: 1000,
	}
	if err := s.validateRelease([]contract.Route{route}); err != nil {
		t.Fatal(err)
	}
	conflict := route
	conflict.Name, conflict.Path = "Lookup by key", "/openapi/fixture/{key}"
	if err := s.validateRelease([]contract.Route{route, conflict}); err == nil {
		t.Fatal("equivalent runtime routes must fail validation before release")
	}
}
