package auth

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestLoginFormPreservesFlowsAndEscapesContent(t *testing.T) {
	for _, tc := range []struct {
		name, email, message string
		setup                bool
		want                 []string
		absent               []string
	}{
		{"sign in", "user@example.com", "Incorrect <email>", false, []string{`name="flow" value="flow-token"`, `name="email" value="user@example.com"`, `name="password"`, `Incorrect &lt;email&gt;`, `>Sign in</button>`}, []string{`name="new_password"`}},
		{"initial password", "user@example.com", "", true, []string{`autocomplete="username" value="user@example.com"`, `name="new_password"`, `Use at least 8 characters.`, `>Save and sign in</button>`}, []string{`name="password"`, `name="confirm_password"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			(&service{policy: &platform.PolicyWatcher{}}).showLogin(w, 200, loginPage{Client: client{ID: portal, Origin: "https://example.test"}, Flow: "flow-token", Message: tc.message, Email: tc.email, Setup: tc.setup})
			body := w.Body.String()
			for _, value := range tc.want {
				if !strings.Contains(body, value) {
					t.Errorf("login form missing %q", value)
				}
			}
			for _, value := range tc.absent {
				if strings.Contains(body, value) {
					t.Errorf("login form unexpectedly contains %q", value)
				}
			}
			if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self' https://example.test") {
				t.Error("login response lost its cache or form security policy")
			}
		})
	}
}
