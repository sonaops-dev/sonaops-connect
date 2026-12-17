package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func cookie(w http.ResponseWriter, name, value, origin string, age int) {
	writeCookie(w, platform.BrowserCookieName(origin, name), value, origin, age)
}

func writeCookie(w http.ResponseWriter, name, value, origin string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(origin, "https:"), MaxAge: age})
}

func cookieValue(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}

func (c client) redirect() string { return c.Origin + "/auth/return" }

var workspacePage = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)
var browserToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func workspaceFlowCookiePrefix(c client) string {
	return platform.BrowserCookieName(c.Origin, "sonaops_flow_"+c.ID) + "_"
}

func (s *service) authorizationCookiePrefix() string {
	return platform.BrowserCookieName(s.issuer, "sonaops_login") + "_"
}

// Leave room for a new transaction while keeping abandoned cookies from growing
// the request headers. Browsers normally send the oldest same-path cookies first.
func limitTransactionCookies(w http.ResponseWriter, r *http.Request, prefix, origin string) {
	const maxTransactions = 8
	var names []string
	for _, existing := range r.Cookies() {
		if suffix, ok := strings.CutPrefix(existing.Name, prefix); ok && browserToken.MatchString(suffix) {
			names = append(names, existing.Name)
		}
	}
	for _, name := range names[:max(0, len(names)-maxTransactions+1)] {
		writeCookie(w, name, "", origin, -1)
	}
}

type browserFlow struct {
	State    string
	Verifier string
	Nonce    string
	Page     string
}

func (s *service) start(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !s.consumeLimit(w, r, "login_start", platform.RemoteIP(r), 60, time.Minute) {
		return
	}
	flowID := platform.Secret()
	flow := browserFlow{State: platform.Secret(), Verifier: platform.Secret(), Nonce: platform.Secret()}
	if page := r.URL.Query().Get("page"); workspacePage.MatchString(page) {
		flow.Page = page
	}
	b, _ := json.Marshal(flow)
	if err := s.Redis.Set(r.Context(), "sonaops:flow:"+flowID, b, 10*time.Minute).Err(); err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	// Each attempt has its own cookie so another tab cannot replace it.
	prefix := workspaceFlowCookiePrefix(c)
	limitTransactionCookies(w, r, prefix, c.Origin)
	writeCookie(w, prefix+flow.State, flowID, c.Origin, 600)
	query := url.Values{
		"client_id": {c.ID}, "response_type": {"code"}, "redirect_uri": {c.redirect()},
		"scope": {"openid email"}, "nonce": {flow.Nonce}, "state": {flow.State},
		"workspace_page":        {flow.Page},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(platform.Digest(flow.Verifier))},
	}
	if preferred := preferredUILocale(r, c, r.URL.Query().Get("ui_locales")); preferred != "" {
		query.Set("ui_locales", preferred)
	}
	if r.URL.Query().Get("updated") == "1" {
		query.Set("account_updated", "1")
	}
	if r.URL.Query().Get("expired") == "1" {
		query.Set("signin_expired", "1")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.issuer+"/oauth/authorize?"+query.Encode(), 303)
}

type authorizationFlow struct {
	Query    string
	Deadline time.Time
	Setup    *account
}

func (s *service) saveAuthorization(w http.ResponseWriter, r *http.Request, flow authorizationFlow, ttl time.Duration) (string, bool) {
	id := platform.Secret()
	data, _ := json.Marshal(flow)
	if err := s.Redis.Set(r.Context(), "sonaops:login:"+id, data, ttl).Err(); err != nil {
		return "", false
	}
	writeCookie(w, s.authorizationCookiePrefix()+id, id, s.issuer, int(ttl.Seconds()))
	return id, true
}

func (s *service) authorize(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if r.URL.Query().Has("result") {
			s.showAuthorizationResult(w, r)
		} else {
			s.beginAuthorization(w, r)
		}
		return
	}
	if !platform.SameOrigin(r, s.issuer) || !readForm(w, r) {
		platform.Problem(w, 403, "Invalid sign-in request")
		return
	}
	c, ok := s.clientByID(r.PostForm.Get("client"))
	if !ok {
		platform.Problem(w, 400, "Invalid sign-in request")
		return
	}
	requestedLocale := r.PostForm.Get("ui_locales")
	page := localizedLoginPage(r, c, requestedLocale)
	page.ReturnPage = r.PostForm.Get("page")
	expired := func() {
		page.Flow = ""
		page.Message = signInExpired
		s.redirectAuthorizationResult(w, r, 400, page)
	}
	id := r.PostForm.Get("flow")
	if !browserToken.MatchString(id) {
		expired()
		return
	}
	cookieKey := s.authorizationCookiePrefix() + id
	if subtle.ConstantTimeCompare([]byte(id), []byte(cookieValue(r, cookieKey))) != 1 {
		expired()
		return
	}
	ctx := r.Context()
	key := "sonaops:login:" + id
	raw, err := s.Redis.Get(ctx, key).Bytes()
	var flow authorizationFlow
	if err != nil || json.Unmarshal(raw, &flow) != nil {
		expired()
		return
	}
	query, _ := url.ParseQuery(flow.Query)
	if c.ID != query.Get("client_id") {
		platform.Problem(w, 400, "Invalid sign-in request")
		return
	}
	if !validUILocale(requestedLocale) {
		page = localizedLoginPage(r, c, requestedUILocale(query.Get("ui_locales")))
	}
	page.Flow = id
	page.ReturnPage = query.Get("workspace_page")
	page.Email = strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	page.Setup = flow.Setup != nil
	if page.Setup {
		page.Email = flow.Setup.Email
	}
	if !s.allowSignIn(w, r, page) {
		return
	}
	a, hash, mustChange, err := s.accountByEmail(r, page.Email, c.Role)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		page.Message = signInUnavailable
		s.redirectAuthorizationResult(w, r, 503, page)
		return
	}
	var newHash []byte
	if page.Setup {
		if err != nil || a.ID != flow.Setup.ID || a.CredentialVersion != flow.Setup.CredentialVersion || !mustChange {
			expired()
			return
		}
		if a.TemporaryPasswordExpired {
			page.Flow = ""
			page.Message = temporaryPasswordExpired
			s.redirectAuthorizationResult(w, r, 401, page)
			return
		}
		password := r.PostForm.Get("new_password")
		validation := validatePassword(password)
		if validation != nil {
			page.PasswordError = passwordValidationMessage(validation)
		} else if checkPassword(hash, password) {
			page.PasswordError = passwordUnchanged
		}
		if page.PasswordError != "" {
			s.redirectAuthorizationResult(w, r, 400, page)
			return
		}
		newHash, err = passwordHash(password)
		if err != nil {
			page.Message = signInUnavailable
			s.redirectAuthorizationResult(w, r, 503, page)
			return
		}
	} else {
		if !checkPassword(hash, r.PostForm.Get("password")) || err != nil {
			page.Message = invalidSignIn
			s.redirectAuthorizationResult(w, r, 401, page)
			return
		}
		if a.TemporaryPasswordExpired {
			page.Message = temporaryPasswordExpired
			s.redirectAuthorizationResult(w, r, 401, page)
			return
		}
	}
	if err := s.Redis.GetDel(ctx, key).Err(); err != nil {
		expired()
		return
	}
	writeCookie(w, cookieKey, "", s.issuer, -1)
	if mustChange && !page.Setup {
		// Rotate the browser-bound flow once the temporary password has been verified.
		ttl := min(5*time.Minute, time.Until(flow.Deadline))
		if ttl < time.Second {
			expired()
			return
		}
		flow.Setup = &a
		page.Flow, ok = s.saveAuthorization(w, r, flow, ttl)
		page.Setup = true
		if !ok {
			page.Message = signInUnavailable
			s.redirectAuthorizationResult(w, r, 503, page)
			return
		}
		s.redirectAuthorizationResult(w, r, 200, page)
		return
	}
	code := platform.Secret()
	if err := s.issueCode(r, a, c, code, query, newHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			expired()
			return
		}
		page.Flow = ""
		page.Message = signInUnavailable
		s.redirectAuthorizationResult(w, r, 503, page)
		return
	}
	u, _ := url.Parse(c.redirect())
	result := url.Values{"state": {query.Get("state")}, "code": {code}, "iss": {s.issuer}}
	if page.Preference != "" {
		result.Set("locale", page.Preference)
	}
	u.RawQuery = result.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u.String(), 303)
}

func (s *service) beginAuthorization(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	c, ok := s.clientByID(query.Get("client_id"))
	challenge, err := base64.RawURLEncoding.DecodeString(query.Get("code_challenge"))
	if !ok || query.Get("redirect_uri") != c.redirect() || query.Get("response_type") != "code" ||
		query.Get("code_challenge_method") != "S256" || err != nil || len(challenge) != 32 ||
		!strings.Contains(" "+query.Get("scope")+" ", " openid ") ||
		len(query.Get("nonce")) < 16 || len(query.Get("nonce")) > 128 ||
		len(query.Get("state")) < 16 || len(query.Get("state")) > 128 || len(r.URL.RawQuery) > 2048 {
		platform.Problem(w, 400, "Invalid authorization request")
		return
	}
	if !s.consumeLimit(w, r, "authorize", platform.RemoteIP(r), 60, time.Minute) {
		return
	}
	const ttl = 10 * time.Minute
	id, ok := s.saveAuthorization(w, r, authorizationFlow{Query: query.Encode(), Deadline: time.Now().Add(ttl)}, ttl)
	page := localizedLoginPage(r, c, requestedUILocale(query.Get("ui_locales")))
	page.Flow = id
	page.ReturnPage = query.Get("workspace_page")
	page.Updated = query.Get("account_updated") == "1"
	if query.Get("signin_expired") == "1" {
		page.Message = signInExpired
	}
	if !ok {
		page.Message = signInUnavailable
		s.showLogin(w, 503, page)
		return
	}
	limitTransactionCookies(w, r, s.authorizationCookiePrefix(), s.issuer)
	s.showLogin(w, 200, page)
}

func (s *service) issueCode(r *http.Request, a account, c client, code string, query url.Values, newHash []byte) error {
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if newHash != nil {
		tag, err := tx.Exec(ctx, `UPDATE auth.accounts SET password_hash=$3,must_change_password=false,temporary_password_expires_at=NULL,credential_version=credential_version+1
WHERE id=$1 AND enabled AND credential_version=$2 AND must_change_password
AND temporary_password_expires_at > clock_timestamp()`, a.ID, a.CredentialVersion, string(newHash))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if err := revokeAccountSessions(ctx, tx, a.ID); err != nil {
			return err
		}
		if err := authAudit(ctx, tx, a.ID, "identity.password.changed", a.ID); err != nil {
			return err
		}
		a.CredentialVersion++
	}
	// Lock the account while inserting so a concurrent reset also revokes this code.
	tag, err := tx.Exec(ctx, `INSERT INTO auth.codes(digest,account_id,client_id,redirect_uri,challenge,nonce,expires_at,credential_version)
SELECT $1,id,$3,$4,$5,$6,now()+interval '90 seconds',credential_version FROM auth.accounts
WHERE id=$2 AND enabled AND credential_version=$7 AND NOT must_change_password FOR SHARE`,
		platform.Digest(code), a.ID, c.ID, c.redirect(), query.Get("code_challenge"), query.Get("nonce"), a.CredentialVersion)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return tx.Commit(ctx)
}

func (s *service) accountByEmail(r *http.Request, email, role string) (account, []byte, bool, error) {
	var a account
	var hash string
	var mustChangePassword bool
	err := s.DB.QueryRow(r.Context(), `SELECT a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),a.password_hash,a.must_change_password,a.credential_version,
COALESCE(a.temporary_password_expires_at <= now(), false)
FROM auth.accounts a LEFT JOIN management.developers d ON d.id=a.developer_id
WHERE a.email=$1 AND (a.role=$2 OR ($2='admin' AND a.role='operator')) AND a.enabled AND (a.role IN ('admin','operator') OR d.enabled)`, email, role).
		Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &hash, &mustChangePassword, &a.CredentialVersion, &a.TemporaryPasswordExpired)
	if err != nil {
		return a, s.dummy, false, err
	}
	return a, []byte(hash), mustChangePassword, nil
}

func readForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	return strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") && r.ParseForm() == nil
}

func (s *service) redeemCode(r *http.Request, c client, code, verifier string) (account, string, error) {
	var a account
	var nonce string
	if len(code) != 43 || len(verifier) < 43 || len(verifier) > 128 {
		return a, "", pgx.ErrNoRows
	}
	challenge := base64.RawURLEncoding.EncodeToString(platform.Digest(verifier))
	err := s.DB.QueryRow(r.Context(), `DELETE FROM auth.codes code USING auth.accounts a
WHERE code.digest=$1 AND code.client_id=$2 AND code.redirect_uri=$3 AND code.challenge=$4 AND code.expires_at>now()
AND (a.role=$5 OR ($5='admin' AND a.role='operator')) AND a.id=code.account_id AND a.enabled AND a.credential_version=code.credential_version AND NOT a.must_change_password
AND (a.role IN ('admin','operator') OR EXISTS(SELECT 1 FROM management.developers d WHERE d.id=a.developer_id AND d.enabled))
RETURNING a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),code.nonce,a.credential_version`,
		platform.Digest(code), c.ID, c.redirect(), challenge, c.Role).Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &nonce, &a.CredentialVersion)
	return a, nonce, err
}

func (s *service) complete(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	state := q.Get("state")
	expired := func() {
		http.Redirect(w, r, c.Origin+"/auth/login?expired=1", http.StatusSeeOther)
	}
	if !browserToken.MatchString(state) || q.Get("iss") != s.issuer {
		expired()
		return
	}
	cookieKey := workspaceFlowCookiePrefix(c) + state
	id := cookieValue(r, cookieKey)
	if !browserToken.MatchString(id) {
		expired()
		return
	}
	writeCookie(w, cookieKey, "", c.Origin, -1)
	raw, err := s.Redis.GetDel(r.Context(), "sonaops:flow:"+id).Bytes()
	var flow browserFlow
	if err != nil || json.Unmarshal(raw, &flow) != nil ||
		subtle.ConstantTimeCompare([]byte(state), []byte(flow.State)) != 1 {
		expired()
		return
	}
	a, nonce, err := s.redeemCode(r, c, q.Get("code"), flow.Verifier)
	if err != nil || nonce != flow.Nonce {
		platform.Problem(w, 401, "Invalid authorization code")
		return
	}
	policy, ok := s.policy.Current()
	if !ok {
		platform.Problem(w, 503, "Platform settings unavailable")
		return
	}
	sessionDuration := time.Duration(policy.SessionMinutes) * time.Minute
	session := platform.Secret()
	tag, err := s.DB.Exec(r.Context(), `INSERT INTO auth.sessions(digest,account_id,client_id,expires_at)
SELECT $1,id,$3,$4 FROM auth.accounts WHERE id=$2 AND enabled AND credential_version=$5 AND NOT must_change_password FOR SHARE`,
		platform.Digest(session), a.ID, c.ID, time.Now().Add(sessionDuration), a.CredentialVersion)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	if tag.RowsAffected() == 0 {
		platform.Problem(w, 401, "Account credentials changed. Sign in again.")
		return
	}
	cookie(w, sessionName+"_"+c.ID, session, c.Origin, int(sessionDuration.Seconds()))
	if locale := q.Get("locale"); validUILocale(locale) {
		saveWorkspaceLocale(w, c, locale)
	}
	target := c.Origin + "/"
	if workspacePage.MatchString(flow.Page) {
		target += "#" + flow.Page
	}
	http.Redirect(w, r, target, 303)
}

func (s *service) logout(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok || !platform.SameOrigin(r, c.Origin) {
		platform.Problem(w, 403, "Invalid request origin")
		return
	}
	name := sessionName + "_" + c.ID
	if session := cookieValue(r, platform.BrowserCookieName(c.Origin, name)); session != "" {
		if _, err := s.DB.Exec(r.Context(), "DELETE FROM auth.sessions WHERE digest=$1 AND client_id=$2", platform.Digest(session), c.ID); err != nil {
			platform.Problem(w, 503, "Authentication service temporarily unavailable")
			return
		}
	}
	cookie(w, name, "", c.Origin, -1)
	w.WriteHeader(204)
}

func (s *service) browserAccount(w http.ResponseWriter, r *http.Request) (account, bool) {
	var a account
	c, ok := s.browserClient(r)
	if !ok || (r.Method != "GET" && !platform.SameOrigin(r, c.Origin)) {
		platform.Problem(w, 403, "Invalid request origin")
		return a, false
	}
	raw := cookieValue(r, platform.BrowserCookieName(c.Origin, sessionName+"_"+c.ID))
	if len(raw) != 43 {
		platform.Problem(w, 401, "Sign in to continue")
		return a, false
	}
	err := s.DB.QueryRow(r.Context(), "SELECT account_id::text,email,role,coalesce(developer_id::text,''),credential_version FROM auth.browser_sessions WHERE digest=$1 AND client_id=$2 AND expires_at>now()",
		platform.Digest(raw), c.ID).Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &a.CredentialVersion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platform.Problem(w, 401, "Session expired")
		} else {
			platform.Problem(w, 503, "Authentication service temporarily unavailable")
		}
	}
	return a, err == nil
}
