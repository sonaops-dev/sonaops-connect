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
	"github.com/sonaops/sonaops-openapi/internal/platform"
	"golang.org/x/crypto/bcrypt"
)

func cookieName(origin, name string) string {
	if strings.HasPrefix(origin, "https:") {
		return "__Host-" + name
	}
	return name
}

func cookie(w http.ResponseWriter, name, value, origin string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName(origin, name), Value: value, Path: "/", HttpOnly: true,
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
		platform.Problem(w, 503, "认证服务暂时不可用")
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
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>安全登录 | Sonaops</title><style>
body{background:#eef2f6;color:#15213b;font-family:system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0}
main{background:white;padding:38px;width:min(400px, calc(100vw - 100px));border-radius:20px;box-shadow:0 20px 54px #14243c16}
b{color:#145c50} h1{margin:14px 0 26px} label{display:block;margin:16px 0} input{box-sizing:border-box;width:100%;display:block;padding:11px;margin-top:6px;border:1px solid #aab8c8;border-radius:8px;font:inherit}
button{width:100%;border:0;border-radius:8px;background:#145c50;color:white;padding:12px;font:inherit;cursor:pointer} p{color:#9a2732}
</style></head><body><main><b>Sonaops Open API</b><h1>安全登录</h1>{{if .Message}}<p role="alert">{{.Message}}</p>{{end}}
<form method="post" action="/oauth/authorize"><input type="hidden" name="flow" value="{{.Flow}}">
<label>邮箱<input type="email" name="email" autocomplete="username" required></label>
<label>密码<input type="password" name="password" autocomplete="current-password" required></label>
<button>登录</button></form></main></body></html>`))

func showLogin(w http.ResponseWriter, status int, flow, callbackOrigin, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+callbackOrigin+"; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = loginForm.Execute(w, map[string]string{"Flow": flow, "Message": message})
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
			platform.Problem(w, 400, "授权请求无效")
			return
		}
		if !s.consumeLimit(w, r, "authorize", platform.RemoteIP(r), 60, time.Minute) {
			return
		}
		id := platform.Secret()
		if err := s.Redis.Set(r.Context(), "sonaops:login:"+id, query.Encode(), 10*time.Minute).Err(); err != nil {
			platform.Problem(w, 503, "认证服务暂时不可用")
			return
		}
		cookie(w, "sonaops_login", id, s.issuer, 600)
		showLogin(w, 200, id, c.Origin, "")
		return
	}
	if !platform.SameOrigin(r, s.issuer) || !readForm(w, r) {
		platform.Problem(w, 403, "请求来源无效")
		return
	}
	id := r.PostForm.Get("flow")
	if len(id) != 43 || subtle.ConstantTimeCompare([]byte(id), []byte(cookieValue(r, cookieName(s.issuer, "sonaops_login")))) != 1 {
		platform.Problem(w, 400, "登录会话已失效")
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
	if !s.consumeLimit(w, r, "login_ip", platform.RemoteIP(r), 30, time.Minute) ||
		!s.consumeLimit(w, r, "login_account", email, 10, time.Minute) {
		return
	}
	raw, err := s.Redis.Get(r.Context(), "sonaops:login:"+id).Result()
	if err != nil {
		platform.Problem(w, 400, "登录会话已失效")
		return
	}
	query, _ := url.ParseQuery(raw)
	c, _ := s.clientByID(query.Get("client_id"))
	a, hash, err := s.accountByEmail(r, email, c.Role)
	password := r.PostForm.Get("password")
	if len(password) > 72 {
		password = ""
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || err != nil {
		showLogin(w, 401, id, c.Origin, "邮箱或密码不匹配")
		return
	}
	if err = s.Redis.GetDel(r.Context(), "sonaops:login:"+id).Err(); err != nil {
		platform.Problem(w, 400, "登录会话已失效")
		return
	}
	code := platform.Secret()
	_, err = s.DB.Exec(r.Context(), "INSERT INTO auth.codes(digest,account_id,client_id,redirect_uri,challenge,nonce,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+interval '90 seconds')",
		platform.Digest(code), a.ID, c.ID, c.redirect(), query.Get("code_challenge"), query.Get("nonce"))
	if err != nil {
		platform.Problem(w, 503, "认证服务暂时不可用")
		return
	}
	cookie(w, "sonaops_login", "", s.issuer, -1)
	u, _ := url.Parse(c.redirect())
	u.RawQuery = url.Values{"state": {query.Get("state")}, "code": {code}, "iss": {s.issuer}}.Encode()
	http.Redirect(w, r, u.String(), 303)
}

func (s *service) accountByEmail(r *http.Request, email, role string) (account, []byte, error) {
	var a account
	var hash string
	err := s.DB.QueryRow(r.Context(), `SELECT a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),a.password_hash
FROM auth.accounts a LEFT JOIN management.developers d ON d.id=a.developer_id
WHERE a.email=$1 AND a.role=$2 AND (a.role='admin' OR d.enabled)`, email, role).
		Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &hash)
	if err != nil {
		return a, s.dummy, err
	}
	return a, []byte(hash), nil
}

func readForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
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
AND a.id=code.account_id AND (a.role='admin' OR EXISTS(SELECT 1 FROM management.developers d WHERE d.id=a.developer_id AND d.enabled))
RETURNING a.id::text,a.email,a.role,coalesce(a.developer_id::text,''),code.nonce`,
		platform.Digest(code), c.ID, c.redirect(), challenge).Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID, &nonce)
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
	id := cookieValue(r, cookieName(c.Origin, cookieKey))
	cookie(w, cookieKey, "", c.Origin, -1)
	if len(id) != 43 || q.Get("iss") != s.issuer {
		platform.Problem(w, 400, "登录会话已失效")
		return
	}
	raw, err := s.Redis.GetDel(r.Context(), "sonaops:flow:"+id).Bytes()
	var flow browserFlow
	if err != nil || json.Unmarshal(raw, &flow) != nil ||
		subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.State)) != 1 {
		platform.Problem(w, 400, "登录会话已失效")
		return
	}
	a, nonce, err := s.redeemCode(r, c, q.Get("code"), flow.Verifier)
	if err != nil || nonce != flow.Nonce {
		platform.Problem(w, 401, "授权码无效")
		return
	}
	session := platform.Secret()
	_, err = s.DB.Exec(r.Context(), "INSERT INTO auth.sessions(digest,account_id,client_id,expires_at) VALUES($1,$2,$3,$4)",
		platform.Digest(session), a.ID, c.ID, time.Now().Add(sessionDuration))
	if err != nil {
		platform.Problem(w, 503, "认证服务暂时不可用")
		return
	}
	cookie(w, sessionName+"_"+c.ID, session, c.Origin, int(sessionDuration.Seconds()))
	http.Redirect(w, r, c.Origin+"/", 303)
}

func (s *service) logout(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok || !platform.SameOrigin(r, c.Origin) {
		platform.Problem(w, 403, "请求来源无效")
		return
	}
	name := sessionName + "_" + c.ID
	if session := cookieValue(r, cookieName(c.Origin, name)); session != "" {
		if _, err := s.DB.Exec(r.Context(), "DELETE FROM auth.sessions WHERE digest=$1 AND client_id=$2", platform.Digest(session), c.ID); err != nil {
			platform.Problem(w, 503, "认证服务暂时不可用")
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
		platform.Problem(w, 403, "请求来源无效")
		return a, false
	}
	raw := cookieValue(r, cookieName(c.Origin, sessionName+"_"+c.ID))
	if len(raw) != 43 {
		platform.Problem(w, 401, "请登录")
		return a, false
	}
	err := s.DB.QueryRow(r.Context(), "SELECT account_id::text,email,role,coalesce(developer_id::text,'') FROM auth.browser_sessions WHERE digest=$1 AND client_id=$2 AND expires_at>now()",
		platform.Digest(raw), c.ID).Scan(&a.ID, &a.Email, &a.Role, &a.DeveloperID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platform.Problem(w, 401, "会话已过期")
		} else {
			platform.Problem(w, 503, "认证服务暂时不可用")
		}
	}
	return a, err == nil
}
