package auth

import (
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

//go:embed login.html
var loginHTML string

var loginForm = template.Must(template.New("login").Parse(loginHTML))

type loginPage struct {
	Client                                          client
	Flow, Email, ReturnPage, Message, PasswordError string
	Setup, Updated                                  bool
}

func (s *service) showLogin(w http.ResponseWriter, status int, page loginPage) {
	restart := page.Client.Origin + "/auth/login"
	if workspacePage.MatchString(page.ReturnPage) {
		restart += "?" + url.Values{"page": {page.ReturnPage}}.Encode()
	}
	title := "Admin Console"
	isPortal := page.Client.ID == portal
	if isPortal {
		title = "Developer Portal"
	}
	name, support := "Sonaops Connect", ""
	if policy, ok := s.policy.Current(); ok {
		name, support = policy.Title, policy.SupportEmail
	}
	nonce := platform.Secret()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; form-action 'self' "+page.Client.Origin+"; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = loginForm.Execute(w, struct {
		loginPage
		Title, Brand, Support, Restart, Nonce string
		Portal                                bool
		Minimum                               int
	}{page, title, name, support, restart, nonce, isPortal, passwordMin})
}

func (s *service) allowSignIn(w http.ResponseWriter, r *http.Request, page loginPage) bool {
	limits := []struct {
		category, key string
		count         int
	}{
		{"login_ip", platform.RemoteIP(r), 30},
		{"login_account", page.Email, 10},
	}
	if page.Setup {
		// Password setup already requires a verified credential and a live flow.
		limits[0].category = "setup_ip"
		limits[1].category, limits[1].key = "setup_flow", page.Flow
	}
	for _, limit := range limits {
		allowed, err := s.allow(r.Context(), limit.category, limit.key, limit.count, time.Minute)
		if err != nil {
			page.Message = "Sign-in is temporarily unavailable. Try again."
			s.showLogin(w, 503, page)
			return false
		}
		if !allowed {
			w.Header().Set("Retry-After", "60")
			page.Message = "Too many attempts. Try again in a minute."
			s.showLogin(w, 429, page)
			return false
		}
	}
	return true
}
