package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestOperatorAdminRoutesAndScopes(t *testing.T) {
	s := &service{}
	router := chi.NewRouter()
	router.Group(func(r chi.Router) {
		r.Use(requireConsoleOperator)
		r.Group(func(r chi.Router) { r.Use(require("admin")); s.mountOperatorAccounts(r); s.mountManagementClients(r) })
		r.With(requireManagementScopes("settings:read")).Get("/settings", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	})
	for _, item := range []struct{ path, method, body string }{{"/operator-accounts", "POST", `{"email":"other@example.invalid","scopes":[]}`}, {"/management-clients", "GET", ""}, {"/resource-permissions", "PUT", `{}`}, {"/settings", "GET", ""}} {
		req := httptest.NewRequest(item.method, item.path, strings.NewReader(item.body))
		ctx := context.WithValue(req.Context(), identityKey{}, identity{ID: platform.UUID(), Role: "operator"})
		ctx = context.WithValue(ctx, managementIdentityKey{}, contract.ManagementAccess{OperatorAccountID: actor(ctx).ID, Scopes: []string{"apis:read"}})
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req.WithContext(ctx))
		if recorder.Code != 403 {
			t.Fatalf("operator %s must be denied, got%d", item.path, recorder.Code)
		}
	}
}
func TestOperatorProvisionOverridesAndEmptyScopeBoundary(t *testing.T) {
	admin := platform.UUID()
	var received contract.OperatorAccountProvision
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/operator-accounts" || r.Header.Get("Authorization") != "Bearer testcontrol" {
			t.Error("private credential boundary missing")
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		platform.JSON(w, 201, contract.DeveloperProvisionResult{ID: platform.UUID(), Email: received.Email, InitialPassword: "one-time", ExpiresAt: time.Now().Add(time.Hour)})
	}))
	defer auth.Close()
	s := &service{Resources: &platform.Resources{}, identityControl: controlClient{origin: auth.URL, controlKey: "testcontrol", http: auth.Client()}}
	request := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/operator-accounts", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, identity{ID: admin, Role: "admin"}))
		out := httptest.NewRecorder()
		router := platform.Router()
		router.Post("/operator-accounts", s.createOperatorAccount)
		router.ServeHTTP(out, r)
		return out
	}
	out := request(`{"email":"operator@example.invalid","scopes":[]}`)
	if out.Code != 201 || received.ActorID != admin || received.Scopes == nil || len(received.Scopes) != 0 || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("explicit deny-all provisioning or secret headers failed: %d %+v", out.Code, received)
	}
	for _, body := range []string{`{"email":"a@example.invalid"}`, `{"email":"a@example.invalid","scopes":["unknown"]}`, `{"email":"a@example.invalid","scopes":[],"actor_id":"` + platform.UUID() + `"}`} {
		if got := request(body).Code; got != 400 {
			t.Fatalf("malformed or forged operator form got%d", got)
		}
	}
}
