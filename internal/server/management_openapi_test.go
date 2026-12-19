package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestManagementOpenAPI(t *testing.T) {
	s := service{managementOrigin: "https://management.example.invalid"}
	record := httptest.NewRecorder()
	s.managementOpenAPI()(record, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if record.Code != http.StatusOK {
		t.Fatalf("OpenAPI response: %d", record.Code)
	}
	doc, err := openapi3.NewLoader().LoadFromData(record.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if doc.Paths.Find("/upstreams/{id}/webhook-profiles") != nil {
		t.Fatal("removed webhook profile API is still exposed")
	}
	api := doc.Paths.Find("/apis").Post.RequestBody.Value.Content.Get("application/json").Schema.Value
	if api.Properties["inbound_webhook"] != nil {
		t.Fatal("ordinary API still accepts webhook ingress")
	}
	inbound := doc.Paths.Find("/webhooks/inbound-endpoints")
	if inbound == nil || inbound.Post == nil || inbound.Get == nil {
		t.Fatal("missing independent webhook management")
	}
	fields := inbound.Post.RequestBody.Value.Content.Get("application/json").Schema.Value.Properties
	for _, key := range []string{"upstream_id", "request_mode", "public_request", "upstream_request", "bindings", "key", "path"} {
		if fields[key] == nil {
			t.Errorf("missing endpoint field %s", key)
		}
	}
	for _, key := range []string{"inbound_webhook", "profile_key", "secret", "enabled", "credentials", "generation", "response_mode"} {
		if fields[key] != nil {
			t.Errorf("invalid endpoint input %s", key)
		}
	}
	if op := doc.Paths.Find("/change-sets/{id}/publish").Post; op == nil || op.RequestBody == nil {
		t.Fatal("missing scoped publish contract")
	}
}
