package auth

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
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
	Locale, Preference                              string
	Setup, Updated                                  bool
}

func localizedLoginPage(r *http.Request, c client, requested string) loginPage {
	preference := preferredUILocale(r, c, requested)
	locale := preference
	if locale == "" {
		locale = browserUILocale(r)
	}
	return loginPage{Client: c, Locale: locale, Preference: preference}
}

func (page loginPage) Text(key string) string {
	message := loginMessages[key]
	if page.Locale == "zh-CN" {
		return message.ZhCN
	}
	return message.En
}

func (s *service) showLogin(w http.ResponseWriter, status int, page loginPage) {
	if !validUILocale(page.Locale) {
		page.Locale = "en"
	}
	restart := page.Client.Origin + "/auth/login"
	query := url.Values{}
	if workspacePage.MatchString(page.ReturnPage) {
		query.Set("page", page.ReturnPage)
	}
	if page.Preference != "" {
		query.Set("ui_locales", page.Preference)
	}
	if len(query) != 0 {
		restart += "?" + query.Encode()
	}
	title := "adminConsole"
	isPortal := page.Client.ID == portal
	if isPortal {
		title = "developerPortal"
	}
	heading, action := title, "signIn"
	if page.Flow != "" && page.Setup {
		heading, action = "createPassword", "createPassword"
	}
	name, support := "Sonaops Connect", ""
	if policy, ok := s.policy.Current(); ok {
		name, support = policy.Title, policy.SupportEmail
	}
	nonce := platform.Secret()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", page.Locale)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; form-action 'self' "+page.Client.Origin+"; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = loginForm.Execute(w, struct {
		loginPage
		Title, Heading, Action, Brand, Support, Restart, Nonce string
		Portal                                                 bool
		CookieName                                             string
		Messages                                               map[string]loginTranslation
	}{page, title, heading, action, name, support, restart, nonce, isPortal, localeCookieName(page.Client), loginMessages})
}

type authorizationResult struct {
	Page   loginPage
	Status int
	Proof  string
}

func (s *service) authorizationResultCookiePrefix() string {
	return platform.BrowserCookieName(s.issuer, "sonaops_login_result") + "_"
}

func (s *service) redirectAuthorizationResult(w http.ResponseWriter, r *http.Request, status int, page loginPage) {
	const ttl = 5 * time.Minute
	id, proof := platform.Secret(), platform.Secret()
	data, _ := json.Marshal(authorizationResult{Page: page, Status: status, Proof: proof})
	query := url.Values{"client_id": {page.Client.ID}, "result": {""}}
	if page.Preference != "" {
		query.Set("ui_locales", page.Preference)
	}
	if workspacePage.MatchString(page.ReturnPage) {
		query.Set("workspace_page", page.ReturnPage)
	}
	if err := s.Redis.Set(r.Context(), "sonaops:login_result:"+id, data, ttl).Err(); err == nil {
		prefix := s.authorizationResultCookiePrefix()
		limitTransactionCookies(w, r, prefix, s.issuer)
		writeCookie(w, prefix+id, proof, s.issuer, int(ttl.Seconds()))
		query.Set("result", id)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/oauth/authorize?"+query.Encode(), http.StatusSeeOther)
}

func (s *service) showAuthorizationResult(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	c, ok := s.clientByID(query.Get("client_id"))
	if !ok {
		platform.Problem(w, http.StatusBadRequest, "Invalid authorization request")
		return
	}
	page := localizedLoginPage(r, c, requestedUILocale(query.Get("ui_locales")))
	page.ReturnPage = query.Get("workspace_page")
	id := query.Get("result")
	if id == "" {
		page.Message = signInUnavailable
		s.showLogin(w, http.StatusServiceUnavailable, page)
		return
	}
	if browserToken.MatchString(id) {
		proof := cookieValue(r, s.authorizationResultCookiePrefix()+id)
		if browserToken.MatchString(proof) {
			var result authorizationResult
			raw, err := s.Redis.Get(r.Context(), "sonaops:login_result:"+id).Bytes()
			if err == nil && json.Unmarshal(raw, &result) == nil && result.Page.Client.ID == c.ID &&
				subtle.ConstantTimeCompare([]byte(result.Proof), []byte(proof)) == 1 {
				result.Page.Client = c
				result.Page.Locale = page.Locale
				result.Page.Preference = page.Preference
				if result.Status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "60")
				}
				s.showLogin(w, result.Status, result.Page)
				return
			}
		}
	}
	page.Message = signInExpired
	s.showLogin(w, http.StatusBadRequest, page)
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
			page.Message = signInUnavailable
			s.redirectAuthorizationResult(w, r, 503, page)
			return false
		}
		if !allowed {
			w.Header().Set("Retry-After", "60")
			page.Message = signInRateLimited
			s.redirectAuthorizationResult(w, r, 429, page)
			return false
		}
	}
	return true
}
