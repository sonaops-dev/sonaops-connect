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
	if op := doc.Paths.Find("/change-sets/{id}/publish").Post; op == nil || op.RequestBody == nil {
		t.Fatal("missing scoped publish contract")
	}
}
