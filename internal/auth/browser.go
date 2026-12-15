package auth

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func cookie(w http.ResponseWriter, name, value, origin string, age int) {
	http.SetCookie(w, &http.Cookie{Name: platform.BrowserCookieName(origin, name), Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(origin, "https:"), MaxAge: age})
}

func cookieValue(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}

func (c client) redirect() string { return c.Origin + "/auth/return" }

type browserFlow struct {
	State    string
	Verifier string
	Nonce    string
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
	flow := browserFlow{platform.Secret(), platform.Secret(), platform.Secret()}
	b, _ := json.Marshal(flow)
	if err := s.Redis.Set(r.Context(), "sonaops:flow:"+flowID, b, 10*time.Minute).Err(); err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	cookie(w, "sonaops_flow_"+c.ID, flowID, c.Origin, 600)
	query := url.Values{
		"client_id": {c.ID}, "response_type": {"code"}, "redirect_uri": {c.redirect()},
		"scope": {"openid email"}, "nonce": {flow.Nonce}, "state": {flow.State},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(platform.Digest(flow.Verifier))},
	}
	http.Redirect(w, r, s.issuer+"/oauth/authorize?"+query.Encode(), 303)
}

var loginForm = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in | Sonaops Connect</title><style>
:root{color-scheme:light dark;--page:#f2f3f5;--surface:#fff;--text:#1d2129;--secondary:#4e5969;--border:#e5e6eb;--field:#f2f3f5;--blue:#165dff;--blue-hover:#4080ff;--error-bg:#ffece8;--error-text:#cb2634}
@media(prefers-color-scheme:dark){:root{--page:#17171a;--surface:#232324;--text:#f6f6f6;--secondary:#c5c5c5;--border:#484849;--field:#313132;--blue:#3c7eff;--blue-hover:#659dff;--error-bg:#4d1d20;--error-text:#ffb3ad}}
*{box-sizing:border-box}
body{background:var(--page);color:var(--text);font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;min-height:100vh;margin:0;display:flex;flex-direction:column}
.site-header{height:60px;display:flex;align-items:center;padding:0 32px;background:var(--surface);border-bottom:1px solid var(--border)}
.brand{display:flex;align-items:center;gap:10px;color:var(--text);font-size:16px;font-weight:600;letter-spacing:-.02em}
.brand-icon{width:24px;height:24px;color:var(--blue);flex:none}
.page{flex:1;display:flex;justify-content:center;align-items:center;padding:40px 20px}
main{width:100%;max-width:440px;background:var(--surface);padding:32px;border:1px solid var(--border);border-radius:4px;box-shadow:0 4px 16px rgba(29,33,41,.04)}
h1{font-size:24px;line-height:1.3;font-weight:600;margin:0 0 8px}
.intro{color:var(--secondary);margin:0 0 24px}
label{display:block;font-weight:500;margin:0 0 18px}
input:not([type=hidden]){font:inherit;color:var(--text);width:100%;height:40px;display:block;margin-top:6px;padding:0 12px;background:var(--field);border:1px solid transparent;border-radius:2px;outline:none}
input:not([type=hidden]):hover{border-color:var(--border)}
input:not([type=hidden]):focus-visible{border-color:var(--blue);box-shadow:0 0 0 2px rgba(22,93,255,.22)}
button{font:inherit;font-weight:500;color:#fff;width:100%;height:40px;border:0;border-radius:2px;background:var(--blue);cursor:pointer}
button:hover{background:var(--blue-hover)}
button:focus-visible{outline:2px solid var(--blue);outline-offset:3px}
.error{background:var(--error-bg);color:var(--error-text);padding:10px 12px;border-radius:2px;margin:0 0 18px}
@media(max-width:480px){.site-header{padding:0 20px}.page{align-items:flex-start;padding:24px 16px}main{padding:24px}}
</style></head><body><header class="site-header"><div class="brand"><svg class="brand-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="M12 2 3 7l9 5 9-5-9-5Z"/><path d="m3 12 9 5 9-5M3 17l9 5 9-5"/></svg><span>Sonaops Connect</span></div></header><div class="page"><main><h1>{{if .Email}}Change initial password{{else}}Sign in{{end}}</h1><p class="intro">{{if .Email}}Set a new password to continue.{{else}}Sign in to your Sonaops account.{{end}}</p>{{if .Message}}<p class="error" role="alert">{{.Message}}</p>{{end}}
<form method="post" action="/oauth/authorize"><input type="hidden" name="flow" value="{{.Flow}}">
{{if .Email}}
<input type="hidden" name="email" value="{{.Email}}">
<label>Initial password<input type="password" name="password" autocomplete="current-password" required></label>
<label>New password (at least 15 characters)<input type="password" name="new_password" autocomplete="new-password" required></label>
<label>Confirm new password<input type="password" name="confirm_password" autocomplete="new-password" required></label>
<button>Change password and sign in</button>
{{else}}
<label>Email<input type="email" name="email" autocomplete="username" required></label>
<label>Password<input type="password" name="password" autocomplete="current-password" required></label>
<button>Sign in</button>
{{end}}</form></main></div></body></html>`))

func showLogin(w http.ResponseWriter, status int, flow, callbackOrigin, message, changePasswordEmail string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+callbackOrigin+"; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = loginForm.Execute(w, map[string]string{"Flow": flow, "Message": message, "Email": changePasswordEmail})
}

func (s *service) authorize(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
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
		id := platform.Secret()
		if err := s.Redis.Set(r.Context(), "sonaops:login:"+id, query.Encode(), 10*time.Minute).Err(); err != nil {
			platform.Problem(w, 503, "Authentication service temporarily unavailable")
			return
		}
		cookie(w, "sonaops_login", id, s.issuer, 600)
		showLogin(w, 200, id, c.Origin, "", "")
		return
	}
	if !platform.SameOrigin(r, s.issuer) || !readForm(w, r) {
		platform.Problem(w, 403, "Invalid request origin")
		return
	}
	id := r.PostForm.Get("flow")
	if len(id) != 43 || subtle.ConstantTimeCompare([]byte(id), []byte(cookieValue(r, platform.BrowserCookieName(s.issuer, "sonaops_login")))) != 1 {
		platform.Problem(w, 400, "Sign-in session expired")
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	if !s.consumeLimit(w, r, "login_ip", platform.RemoteIP(r), 30, time.Minute) ||
		!s.consumeLimit(w, r, "login_account", email, 10, time.Minute) {
		return
	}
	raw, err := s.Redis.Get(r.Context(), "sonaops:login:"+id).Result()
	if err != nil {
		platform.Problem(w, 400, "Sign-in session expired")
		return
	}
	query, _ := url.ParseQuery(raw)
	c, _ := s.clientByID(query.Get("client_id"))
	a, hash, mustChangePassword, err := s.accountByEmail(r, email, c.Role)
	password := r.PostForm.Get("password")
	if !checkPassword(hash, password) || err != nil {
		showLogin(w, 401, id, c.Origin, "Incorrect email or password", "")
		return
	}
	var newHash []byte
	if mustChangePassword {
		newPassword := r.PostForm.Get("new_password")
		switch {
		case !r.PostForm.Has("new_password"):
			showLogin(w, 200, id, c.Origin, "", a.Email)
			return
		case newPassword == password:
			showLogin(w, 400, id, c.Origin, "Use a password different from your initial password", a.Email)
			return
		case newPassword != r.PostForm.Get("confirm_password"):
			showLogin(w, 400, id, c.Origin, "New passwords do not match", a.Email)
			return
		}
		newHash, err = passwordHash(newPassword)
		if err != nil {
			showLogin(w, 400, id, c.Origin, err.Error(), a.Email)
			return
		}
	}
	if err = s.Redis.GetDel(r.Context(), "sonaops:login:"+id).Err(); err != nil {
		platform.Problem(w, 400, "Sign-in session expired")
		return
	}
	code := platform.Secret()
	if err := s.issueCode(r, a, c, code, query, newHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platform.Problem(w, 401, "Account credentials changed. Sign in again.")
			return
		}
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	cookie(w, "sonaops_login", "", s.issuer, -1)
	u, _ := url.Parse(c.redirect())
	u.RawQuery = url.Values{"state": {query.Get("state")}, "code": {code}, "iss": {s.issuer}}.Encode()
	http.Redirect(w, r, u.String(), 303)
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
	err := s.DB.QueryRow(r.Context(), `SELECT a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),a.password_hash,a.must_change_password,a.credential_version
FROM auth.accounts a LEFT JOIN management.developers d ON d.id=a.developer_id
WHERE a.email=$1 AND a.role=$2 AND a.enabled AND (a.role='admin' OR d.enabled)
AND (NOT a.must_change_password OR a.temporary_password_expires_at > now())`, email, role).
		Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &hash, &mustChangePassword, &a.CredentialVersion)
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
AND a.id=code.account_id AND a.enabled AND a.credential_version=code.credential_version AND NOT a.must_change_password
AND (a.role='admin' OR EXISTS(SELECT 1 FROM management.developers d WHERE d.id=a.developer_id AND d.enabled))
RETURNING a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),code.nonce,a.credential_version`,
		platform.Digest(code), c.ID, c.redirect(), challenge).Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &nonce, &a.CredentialVersion)
	return a, nonce, err
}

func (s *service) complete(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	cookieKey := "sonaops_flow_" + c.ID
	id := cookieValue(r, platform.BrowserCookieName(c.Origin, cookieKey))
	cookie(w, cookieKey, "", c.Origin, -1)
	if len(id) != 43 || q.Get("iss") != s.issuer {
		platform.Problem(w, 400, "Sign-in session expired")
		return
	}
	raw, err := s.Redis.GetDel(r.Context(), "sonaops:flow:"+id).Bytes()
	var flow browserFlow
	if err != nil || json.Unmarshal(raw, &flow) != nil ||
		subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.State)) != 1 {
		platform.Problem(w, 400, "Sign-in session expired")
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
	http.Redirect(w, r, c.Origin+"/", 303)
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
