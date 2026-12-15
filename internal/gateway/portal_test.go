package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func TestPortalDebugRequiresPortalCookie(t *testing.T) {
	s := &Service{portalCookie: platform.BrowserCookieName("http://127.0.0.1:28402", "sonaops_session_sonaops-portal")}
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:28402/openapi/example", nil)
	r.AddCookie(&http.Cookie{Name: "wrong_session", Value: platform.Secret()})
	response := httptest.NewRecorder()
	record := callRecord{}
	if s.authorizePortalCall(context.Background(), response, r, &record, platform.UUID()) {
		t.Fatal("portal debug accepted a request without a portal session")
	}
	var envelope contract.Envelope
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusUnauthorized || envelope.Code != "PORTAL_SESSION_REQUIRED" {
		t.Fatalf("unexpected response: %d %+v", response.Code, envelope)
	}
}
