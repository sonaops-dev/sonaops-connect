package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestAuthProfileInvalidChildIDsAndMissingStatusAreRejected(t *testing.T) {
	s := &service{}
	router := chi.NewRouter()
	router.Post("/upstreams/{id}/auth-profiles/{profileID}/credentials/{credentialID}/activate", s.activateAuthCredential)
	router.Patch("/upstreams/{id}/auth-profiles/{profileID}", s.updateAuthProfile)
	u, p, c := platform.UUID(), platform.UUID(), platform.UUID()
	tests := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/upstreams/" + u + "/auth-profiles/bad/credentials/" + c + "/activate"},
		{http.MethodPost, "/upstreams/" + u + "/auth-profiles/" + p + "/credentials/bad/activate"},
		{http.MethodPatch, "/upstreams/" + u + "/auth-profiles/" + p},
	}
	for _, test := range tests {
		r := httptest.NewRequest(test.method, test.path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("invalid auth control request got%d %s", w.Code, w.Body.String())
		}
	}
}
