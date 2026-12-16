package gateway

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestBackendAuthenticationNeverPassesCallerCredentials(t *testing.T) {
	for _, kind := range []string{"none", "signed_identity", "basic", "bearer", "api_key"} {
		t.Run(kind, func(t *testing.T) {
			item := &route{
				upstream: &upstream{
					spec: contract.Upstream{
						Authentication: contract.UpstreamAuthentication{Type: kind},
					},
				},
				auth: &outboundAuth{
					identity: "caller-identity",
					header:   "Authorization",
					value:    "Basic backend-secret",
					secrets:  []string{"backend-secret"},
				},
			}
			if kind == "none" {
				item.auth.header = ""
				item.auth.value = ""
			}
			if kind == "signed_identity" {
				item.auth.value = "Bearer caller-identity"
			}
			if kind == "api_key" {
				item.auth.header = "X-Api-Key"
				item.auth.value = "backend-secret"
			}
			req := httptest.NewRequest("GET", "https://provider.invalid", nil)
			req.Header.Set("Authorization", "Bearer untrusted-client")
			req.Header.Set("X-Sonaops-Identity", "forged")
			item.applyBackendAuth(req, "caller-identity")
			if strings.Contains(req.Header.Get("Authorization"), "untrusted") || req.Header.Get("X-Sonaops-Identity") == "forged" {
				t.Fatal("caller credentials forwarded")
			}
			if kind != "signed_identity" && req.Header.Get("X-Sonaops-Identity") != "caller-identity" {
				t.Fatal("trusted identity missing")
			}
			if kind == "api_key" && req.Header.Get("Authorization") != "" {
				t.Fatal("API key retained Authorization")
			}
			value := item.redactBackend(map[string]any{"value": "echo backend-secret"}, "caller-identity")
			if strings.Contains(value.(map[string]any)["value"].(string), "backend-secret") {
				t.Fatal("secret leaked")
			}
		})
	}
}

func TestOAuthCacheIsVersionScopedAndEndpointIsEgressControlled(t *testing.T) {
	s := &Service{}
	item := &route{upstream: &upstream{}}
	a := contract.UpstreamAuthentication{
		ProfileID:            "profile",
		TokenEndpoint:        "https://127.0.0.1/token",
		ClientAuthentication: "client_secret_basic",
	}
	s.backendAuth.oauth = map[string]oauthCacheEntry{
		"profile/version/https://127.0.0.1/token/client_secret_basic/": {
			token:   "cached",
			expires: time.Now().Add(time.Minute),
		},
	}
	token, err := s.backendAccessToken(context.Background(), item, a, "version", contract.AuthSecret{})
	if err != nil || token != "cached" {
		t.Fatal(token, err)
	}
	_, err = s.backendAccessToken(context.Background(), item, a, "different-version", contract.AuthSecret{})
	if err == nil {
		t.Fatal("different credential version reused cached token or loopback endpoint allowed")
	}
}
