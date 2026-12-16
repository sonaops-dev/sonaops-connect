package auth

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestPrivateDeveloperProvisionRoute(t *testing.T) {
	s := &service{controlCIDR: netip.MustParsePrefix("127.0.0.0/8"), controlToken: strings.Repeat("a", 64)}
	r := platform.Router()
	r.Route("/internal/developers", func(r chi.Router) {
		r.Use(s.identityControl)
		r.Post("/", s.provisionDeveloper)
	})
	for _, test := range []struct {
		name   string
		peer   string
		auth   string
		status int
	}{
		{"wrong peer", "198.51.100.4:10001", "Bearer " + s.controlToken, http.StatusNotFound},
		{"missing bearer", "127.0.0.1:10001", s.controlToken, http.StatusNotFound},
		{"wrong bearer", "127.0.0.1:10001", "Bearer invalid", http.StatusNotFound},
		{"authorized", "127.0.0.1:10001", "Bearer " + s.controlToken, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/internal/developers", strings.NewReader("{}"))
			req.Header.Set("Authorization", test.auth)
			req.Header.Set("X-Real-IP", "127.0.0.1")
			req.RemoteAddr = test.peer
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, req)
			if resp.Code != test.status {
				t.Fatalf("expected %d, got %d", test.status, resp.Code)
			}
		})
	}
}

func TestPrivateOperatorProvisionRoute(t *testing.T) {
	s := &service{controlCIDR: netip.MustParsePrefix("127.0.0.0/8"), controlToken: strings.Repeat("a", 64)}
	router := platform.Router()
	router.Route("/internal/operator-accounts", func(r chi.Router) { r.Use(s.identityControl); r.Post("/", s.provisionOperator) })
	for _, test := range []struct {
		peer, token string
		status      int
	}{{"198.51.100.2:1000", "Bearer " + s.controlToken, 404}, {"127.0.0.1:1000", "Bearer wrong", 404}, {"127.0.0.1:1000", "Bearer " + s.controlToken, 400}} {
		req := httptest.NewRequest("POST", "/internal/operator-accounts", strings.NewReader("{}"))
		req.RemoteAddr = test.peer
		req.Header.Set("Authorization", test.token)
		req.Header.Set("X-Real-IP", "127.0.0.1")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != test.status {
			t.Fatalf("expected%d got%d", test.status, out.Code)
		}
	}
}
