package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestTransactionCookieLimitKeepsRecentAttempts(t *testing.T) {
	c := client{ID: console, Origin: "https://console.example.test"}
	prefix := workspaceFlowCookiePrefix(c)
	r := httptest.NewRequest(http.MethodGet, c.Origin+"/auth/login", nil)
	r.AddCookie(&http.Cookie{Name: "unrelated", Value: "keep"})
	for _, suffix := range "abcdefghi" {
		r.AddCookie(&http.Cookie{Name: prefix + strings.Repeat(string(suffix), 43), Value: "pending"})
	}
	w := httptest.NewRecorder()
	limitTransactionCookies(w, r, prefix, c.Origin)
	cookies := w.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("expected two expired cookies, got %d", len(cookies))
	}
	for i, suffix := range "ab" {
		cookie := cookies[i]
		if cookie.Name != prefix+strings.Repeat(string(suffix), 43) || cookie.MaxAge >= 0 || !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" {
			t.Fatalf("incorrect transaction cookie expiration: %v", cookie)
		}
	}
}

func TestLoginFormPreservesFlowsAndEscapesContent(t *testing.T) {
	for _, tc := range []struct {
		name, email, message string
		setup                bool
		want                 []string
		absent               []string
	}{
		{"sign in", "<user>@example.com", invalidSignIn, false, []string{`name="flow" value="flow-token"`, `name="email" value="&lt;user&gt;@example.com"`, `name="password"`, `>Incorrect email or password.</p>`, `>Sign in</button>`}, []string{`name="new_password"`}},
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

func TestLoginLocaleNegotiationAndRender(t *testing.T) {
	c := client{ID: portal, Origin: "https://portal.example.test"}
	for _, tc := range []struct {
		name, requested, cookie, header string
		locale, preference              string
	}{
		{"request preference", "fr-FR zh-SG en-GB", "en", "en", "zh-CN", "zh-CN"},
		{"saved preference", "", "en", "zh-CN", "en", "en"},
		{"browser preference", "de-DE", "es", "en;q=0.4, zh-CN;q=0.8", "zh-CN", ""},
		{"application default", "", "", "fr-CA", "en", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "https://auth.example.test/oauth/authorize", nil)
			r.Header.Set("Accept-Language", tc.header)
			if tc.cookie != "" {
				r.AddCookie(&http.Cookie{Name: localeCookieName(c), Value: tc.cookie})
			}
			page := localizedLoginPage(r, c, requestedUILocale(tc.requested))
			if page.Locale != tc.locale || page.Preference != tc.preference {
				t.Fatalf("locale = %q, preference = %q; want %q, %q", page.Locale, page.Preference, tc.locale, tc.preference)
			}
			if page.Locale != "zh-CN" {
				return
			}
			page.Setup, page.Email = true, "user@example.com"
			page.Flow, page.ReturnPage = "flow-token", "applications"
			page.PasswordError = passwordValidationMessage(validatePassword("short"))
			w := httptest.NewRecorder()
			(&service{policy: &platform.PolicyWatcher{}}).showLogin(w, 400, page)
			if got := w.Header().Get("Content-Language"); got != page.Locale {
				t.Errorf("Content-Language = %q, want %q", got, page.Locale)
			}
			for _, value := range []string{
				`<html lang="zh-CN">`,
				`>设置密码</h1>`,
				`>请至少使用 8 个字符。</p>`,
				`>保存并登录</button>`,
				`name="ui_locales" value="` + tc.preference + `"`,
			} {
				if !strings.Contains(w.Body.String(), value) {
					t.Errorf("localized login form missing %q", value)
				}
			}
			if tc.preference != "" && !strings.Contains(w.Body.String(), `/auth/login?page=applications&amp;ui_locales=zh-CN`) {
				t.Error("retry link lost the explicit locale preference")
			}
		})
	}
}
