package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestResourcePermissionRejectsInvalidTargetWithoutDatabase(t *testing.T) {
	s := &service{}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "management"})
	if err := s.requireResource(ctx, "apis:write", "api", "not-a-resource"); err == nil {
		t.Fatal("invalid resource target allowed")
	}
	admin := context.WithValue(context.Background(), identityKey{}, identity{Role: "admin"})
	if err := s.requireResource(admin, "apis:write", "api", platform.UUID()); err != nil {
		t.Fatal(err)
	}
}
func TestResourcePermissionAdministrationRequiresAdmin(t *testing.T) {
	s := &service{}
	req := httptest.NewRequest(http.MethodPut, "/resource-permissions", nil)
	req = req.WithContext(context.WithValue(req.Context(), identityKey{}, identity{Role: "management"}))
	response := httptest.NewRecorder()
	s.setResourcePermissions(response, req)
	if response.Code != 403 {
		t.Fatalf("management actor edited its own resource rights: %d", response.Code)
	}
}
func TestResourceKindsAreExplicit(t *testing.T) {
	for path, want := range map[string]string{"/apis/{id}": "api", "/api-groups": "api_group", "/developers/{id}/apis": "developer", "/services/{id}/credentials": "service", "/settings": ""} {
		if got := resourceKind(path); got != want {
			t.Fatalf("%s: %s", path, got)
		}
	}
}
