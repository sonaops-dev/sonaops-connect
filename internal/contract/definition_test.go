package contract

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

func parseFixture(t *testing.T, raw string) any {
	t.Helper()
	result, err := DecodeJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestProjectionRootArrayConversionsAndCondition(t *testing.T) {
	value := snapshotFixture().Routes[0]
	value.PublicResponse = ResponseSpec{Mode: "single", Format: "json",
		Status: 200,
		Schema: &Schema{Type: "array", Items: &Schema{
			Type: "object", Properties: map[string]Schema{
				"amount": {Type: "integer"}, "day": {Type: "string", Format: "date"},
				"label": {Type: "string"}, "redacted": {Type: "string"},
			}, Required: []string{"amount", "day", "redacted"},
		}},
		Mapping: &Projection{From: "$", Items: &Projection{Properties: map[string]Projection{
			"amount":   {From: "value", Conversion: &Conversion{Kind: "integer"}},
			"day":      {From: "created", Conversion: &Conversion{Kind: "date"}},
			"label":    {From: "state", Conversion: &Conversion{Kind: "enum", Values: map[string]json.RawMessage{"1": json.RawMessage(`"ready"`)}}, When: &Predicate{Path: "show", Equals: json.RawMessage("true")}},
			"redacted": {From: "identifier", Conversion: &Conversion{Kind: "mask"}},
		}}},
	}
	plan, err := Compile(value)
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Respond(200, parseFixture(t, `[
		{"value":"42","created":"2026-01-01T23:30:00-02:00","show":true,"state":1,"identifier":"secret","new":"private"},
		{"value":"43","created":"2026-01-03","show":false,"identifier":"secret"}
	]`), true, nil)
	want := parseFixture(t, `[{"amount":42,"day":"2026-01-02","label":"ready","redacted":"***"},{"amount":43,"day":"2026-01-03","redacted":"***"}]`)
	if got.Status != 200 || !reflect.DeepEqual(got.Data, want) {
		t.Fatalf("mapped response mismatch: %#v", got)
	}
	got = plan.Respond(200, parseFixture(t, `[{"value":"1.5","created":"2026-01-03","identifier":"secret"}]`), true, nil)
	if got.Status != 502 || got.Data != nil {
		t.Fatalf("type drift must fail safely: %#v", got)
	}
	value.PublicResponse.Mapping.Items = nil
	if _, err := Compile(value); err == nil {
		t.Fatal("accepted an unprojected output array")
	}
}

func TestPublicRouteBoundaryAndConflict(t *testing.T) {
	base := snapshotFixture().Routes[0]
	for _, bad := range []string{
		"/api", "/api/", "/api/fixture", "/api/api/fixture", "/api/v0/fixture", "/api/v01/fixture",
		"/api/v2/fixture", "/api/v1/v2/fixture", "/api/v1/api/fixture", "/apix/v1/fixture", "/openapi/v1/fixture",
	} {
		value := base
		value.Path = bad
		if _, err := Compile(value); err == nil {
			t.Fatalf("accepted route %s", bad)
		}
	}
	dynamic := base
	dynamic.Path = "/api/v1/{name}"
	dynamic.PublicRequest = RequestSpec{Format: "none", Path: map[string]Parameter{"name": {Schema: Schema{Type: "string"}, Required: true}}}
	if !Overlaps(base, dynamic) {
		t.Fatal("static and dynamic route templates overlap")
	}
	var routes RouteIndex[Route]
	if err := routes.Add(dynamic.Method, dynamic.Path, dynamic); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"/api/fixture", "/api/api/fixture", "/api/%761/fixture", "/%61pi/v1/fixture",
		"/api/v1/api", "/api/v1/%61pi", "/api/v1/v2", "/api/v1/%762", "/api/v1/V02",
	} {
		if _, _, ok := routes.Match(httptest.NewRequest("GET", forbidden, nil)); ok {
			t.Fatalf("matched a forbidden request path %q", forbidden)
		}
	}
}

func TestBuildDefaultsValidationAndBindings(t *testing.T) {
	route := snapshotFixture().Routes[0]
	query := Parameter{Schema: Schema{Type: "integer"}, Default: json.RawMessage("7")}
	route.PublicRequest.Query = map[string]Parameter{"count": query}
	route.PublicRequest.Format = "json"
	route.PublicRequest.Body = &Schema{Type: "object", Properties: map[string]Schema{
		"meta": {Type: "object", Properties: map[string]Schema{"enabled": {Type: "boolean", Default: json.RawMessage("true")}}},
	}}
	route.ServiceRequest.Format = "json"
	route.ServiceRequest.Body = &Schema{Type: "object", Properties: map[string]Schema{
		"count": {Type: "integer"}, "enabled": {Type: "boolean"}, "flag": {Type: "string"},
	}}
	route.ServiceRequest.Headers = map[string]Parameter{"X-Api-Param-Proof": {Schema: Schema{Type: "string"}}}
	route.Bindings = []Binding{
		{"body.count", Source{Kind: "public", Ref: "query.count"}},
		{"body.enabled", Source{Kind: "public", Ref: "body.meta.enabled"}},
		{"body.flag", Source{Kind: "concat", Parts: []Source{{Kind: "fixed", Value: json.RawMessage(`"app:"`)}, {Kind: "context", Ref: "application_id"}}}},
		{"header.X-Api-Param-Proof", Source{Kind: "credential", Ref: "service_identity"}},
	}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	invocation := Invocation{ApplicationID: "trusted", Credential: func(string) (string, error) { return "signed", nil }}
	for _, tc := range []struct{ body, expected string }{
		{`{"meta":{"enabled":false}}`, `{"count":0,"enabled":false,"flag":"app:trusted"}`},
		{`{"meta":{}}`, `{"count":0,"enabled":true,"flag":"app:trusted"}`},
		{`{}`, `{"count":0,"flag":"app:trusted"}`},
	} {
		got, err := plan.Build(RequestValues{Query: url.Values{"count": {"0"}}, HasBody: true, Body: parseFixture(t, tc.body), Headers: http.Header{"Authorization": {"spoof"}}}, invocation)
		if err != nil || got.Headers.Get("X-Api-Param-Proof") != "signed" || len(got.Headers) != 1 || !reflect.DeepEqual(got.Body, parseFixture(t, tc.expected)) {
			t.Fatalf("incorrect request: %#v, %v", got, err)
		}
	}
	got, err := plan.Build(RequestValues{}, invocation)
	if err != nil || !reflect.DeepEqual(got.Body, parseFixture(t, `{"count":7,"flag":"app:trusted"}`)) {
		t.Fatalf("incorrect missing parameter default: %#v %v", got, err)
	}
	_, err = plan.Build(RequestValues{HasBody: true, Body: parseFixture(t, `{"meta":{"forged":true}}`)}, invocation)
	if _, ok := err.(*ValidationError); !ok {
		t.Fatalf("unknown nested input did not fail validation: %v", err)
	}
	if _, err := DecodeJSON([]byte(`{"a":0,"a":1}`)); err == nil {
		t.Fatal("accepted duplicate request key")
	}
}

func TestSnapshotCanonicalizesNumericPrecision(t *testing.T) {
	value := snapshotFixture()
	value.Routes[0].PublicRequest.Query = map[string]Parameter{"someKey": {
		Schema: Schema{Type: "number"}, Default: json.RawMessage("123.00e-1"),
	}}
	encoded, err := EncodeSnapshot(value)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSnapshot(encoded)
	if err != nil || string(decoded.Routes[0].PublicRequest.Query["someKey"].Default) != "12.3" {
		t.Fatalf("decimal did not round trip: %#v %v", decoded.Routes, err)
	}
}

func TestExplicitRequestFormatsAreMandatoryAndExclusive(t *testing.T) {
	route := snapshotFixture().Routes[0]
	for _, spec := range []RequestSpec{{}, {Format: "xml"}, {Format: "json"}, {Format: "none", BodyRequired: true}, {Format: "none", Body: &Schema{Type: "string"}}} {
		candidate := route
		candidate.PublicRequest = spec
		if _, err := Compile(candidate); err == nil {
			t.Fatalf("invalid public request accepted %+v", spec)
		}
		candidate = route
		candidate.ServiceRequest = spec
		if _, err := Compile(candidate); err == nil {
			t.Fatalf("invalid service request accepted %+v", spec)
		}
	}
}
