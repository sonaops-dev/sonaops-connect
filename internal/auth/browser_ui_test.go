package auth

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginFormPreservesFlowsAndEscapesContent(t *testing.T) {
	for _, tc := range []struct {
		name, email, message string
		want                 []string
		absent               []string
	}{
		{"sign in", "", "Incorrect <email>", []string{`name="flow" value="flow-token"`, `name="email"`, `name="password"`, `Incorrect &lt;email&gt;`, `>Sign in</button>`}, []string{`name="new_password"`}},
		{"initial password", "user@example.com", "", []string{`name="email" value="user@example.com"`, `name="password"`, `name="new_password"`, `name="confirm_password"`, `>Change password and sign in</button>`}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			showLogin(w, 200, "flow-token", "https://example.test", tc.message, tc.email)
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
