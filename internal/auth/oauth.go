package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) discovery(w http.ResponseWriter, r *http.Request) {
	platform.JSON(w, 200, map[string]any{
		"issuer": s.issuer, "authorization_endpoint": s.issuer + "/oauth/authorize",
		"token_endpoint": s.issuer + "/oauth/token", "revocation_endpoint": s.issuer + "/oauth/revoke",
		"userinfo_endpoint": s.issuer + "/oauth/userinfo", "jwks_uri": s.issuer + "/.well-known/jwks.json",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "client_credentials"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_basic"},
		"revocation_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		"scopes_supported":                           []string{"openid", "email"}, "subject_types_supported": []string{"public"},
		"id_token_signing_alg_values_supported": []string{"EdDSA"}, "authorization_response_iss_parameter_supported": true,
	})
}

func (s *service) jwks(w http.ResponseWriter, r *http.Request) {
	keys, err := s.keys.read()
	if err != nil && keys.private == nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	platform.JSON(w, 200, keys.jwks)
}

func oauthError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Pragma", "no-cache")
	if status == 401 {
		w.Header().Set("WWW-Authenticate", "Basic realm=\"sonaops\"")
	}
	platform.JSON(w, status, map[string]string{"error": code})
}

func (s *service) oauthLimit(w http.ResponseWriter, r *http.Request) bool {
	ok, err := platform.Allow(r.Context(), s.Redis, "sonaops:oauth:"+platform.RemoteIP(r), 120, time.Minute)
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return false
	}
	if !ok {
		w.Header().Set("Retry-After", "60")
		oauthError(w, 429, "temporarily_unavailable")
	}
	return ok
}

func (s *service) token(w http.ResponseWriter, r *http.Request) {
	if !s.oauthLimit(w, r) {
		return
	}
	if !readForm(w, r) {
		oauthError(w, 400, "invalid_request")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "client_credentials":
		s.appToken(w, r)
	case "authorization_code":
		s.oidcToken(w, r)
	default:
		oauthError(w, 400, "unsupported_grant_type")
	}
}

func (s *service) appClient(r *http.Request) (string, string, string, error) {
	id, secret, ok := r.BasicAuth()
	if !ok || !platform.IsUUID(id) || len(secret) != 43 || r.PostForm.Has("client_id") || r.PostForm.Has("client_secret") {
		return "", "", "", pgx.ErrNoRows
	}
	var developer, credential string
	err := s.DB.QueryRow(r.Context(), `SELECT a.developer_id::text,c.id::text
FROM management.applications a JOIN management.developers d ON d.id=a.developer_id
JOIN auth.credentials c ON c.application_id=a.id
WHERE a.id=$1 AND c.digest=$2 AND c.revoked_at IS NULL AND a.enabled AND d.enabled`,
		id, platform.Digest(secret)).Scan(&developer, &credential)
	return id, developer, credential, err
}

func (s *service) clientError(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		oauthError(w, 401, "invalid_client")
	} else {
		oauthError(w, 503, "temporarily_unavailable")
	}
}

func (s *service) registered(subject, audience string, duration time.Duration) jwt.RegisteredClaims {
	now := time.Now().UTC()
	return jwt.RegisteredClaims{
		Issuer: s.issuer, Subject: subject, Audience: jwt.ClaimStrings{audience},
		ID: platform.UUID(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
	}
}

func (s *service) appToken(w http.ResponseWriter, r *http.Request) {
	id, developer, credential, err := s.appClient(r)
	if err != nil {
		s.clientError(w, err)
		return
	}
	if r.PostForm.Get("scope") != "" {
		oauthError(w, 400, "invalid_scope")
		return
	}
	policy, ok := s.policy.Current()
	if !ok {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	duration := time.Duration(policy.TokenSeconds) * time.Second
	claims := contract.ApplicationClaims{
		RegisteredClaims: s.registered(id, contract.ApplicationAudience, duration),
		DeveloperID:      developer, Credential: credential,
	}
	token, err := s.keys.sign(claims, contract.ApplicationType)
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	// Record successful signing only, without storing the token or caller data.
	tag, err := s.DB.Exec(r.Context(), `UPDATE auth.credentials SET last_issued_at=greatest(last_issued_at,statement_timestamp()) WHERE id=$1 AND revoked_at IS NULL`, credential)
	if err != nil || tag.RowsAffected() != 1 {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	w.Header().Set("Pragma", "no-cache")
	platform.JSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": policy.TokenSeconds})
}

type identityClaims struct {
	Email string `json:"email"`
	Nonce string `json:"nonce,omitempty"`
	jwt.RegisteredClaims
}

type userinfoClaims struct {
	CredentialVersion int64 `json:"credential_version"`
	jwt.RegisteredClaims
}

func (s *service) oidcToken(w http.ResponseWriter, r *http.Request) {
	c, ok := s.clientByID(r.PostForm.Get("client_id"))
	if !ok || r.Header.Get("Authorization") != "" {
		oauthError(w, 400, "invalid_client")
		return
	}
	if r.PostForm.Get("redirect_uri") != c.redirect() {
		oauthError(w, 400, "invalid_grant")
		return
	}
	a, nonce, err := s.redeemCode(r, c, r.PostForm.Get("code"), r.PostForm.Get("code_verifier"))
	if errors.Is(err, pgx.ErrNoRows) {
		oauthError(w, 400, "invalid_grant")
		return
	}
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	id, idErr := s.keys.sign(identityClaims{Email: a.Email, Nonce: nonce, RegisteredClaims: s.registered(a.ID, c.ID, oidcTokenDuration)}, "JWT")
	access, accessErr := s.keys.sign(userinfoClaims{
		CredentialVersion: a.CredentialVersion, RegisteredClaims: s.registered(a.ID, "sonaops-userinfo", oidcTokenDuration),
	}, "userinfo+jwt")
	if idErr != nil || accessErr != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	w.Header().Set("Pragma", "no-cache")
	platform.JSON(w, 200, map[string]any{"id_token": id, "access_token": access, "token_type": "Bearer", "expires_in": int(oidcTokenDuration.Seconds())})
}

func (s *service) userinfo(w http.ResponseWriter, r *http.Request) {
	var claims userinfoClaims
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(token) > 4096 || s.keys.verify(token, s.issuer, "sonaops-userinfo", "userinfo+jwt", &claims) != nil {
		w.Header().Set("WWW-Authenticate", "Bearer error=\"invalid_token\"")
		platform.JSON(w, 401, map[string]string{"error": "invalid_token"})
		return
	}
	var email string
	err := s.DB.QueryRow(r.Context(), `SELECT a.email FROM auth.accounts a LEFT JOIN management.developers d ON d.id=a.developer_id
WHERE a.id=$1 AND a.credential_version=$2 AND a.enabled AND NOT a.must_change_password AND (a.role IN ('admin','operator') OR d.enabled)`,
		claims.Subject, claims.CredentialVersion).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		w.Header().Set("WWW-Authenticate", "Bearer error=\"invalid_token\"")
		platform.JSON(w, 401, map[string]string{"error": "invalid_token"})
		return
	}
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	platform.JSON(w, 200, map[string]any{"sub": claims.Subject, "email": email, "email_verified": false})
}

func (s *service) revoke(w http.ResponseWriter, r *http.Request) {
	if !s.oauthLimit(w, r) {
		return
	}
	if !readForm(w, r) || r.PostForm.Get("token") == "" {
		oauthError(w, 400, "invalid_request")
		return
	}
	id, _, _, err := s.appClient(r)
	if err != nil {
		s.clientError(w, err)
		return
	}
	var claims contract.ApplicationClaims
	if s.keys.verify(r.PostForm.Get("token"), s.issuer, contract.ApplicationAudience, contract.ApplicationType, &claims) == nil &&
		claims.Subject == id && platform.IsUUID(claims.ID) {
		if _, err := s.DB.Exec(r.Context(), "INSERT INTO auth.revocations(jti,expires_at) VALUES($1,$2) ON CONFLICT DO NOTHING", claims.ID, claims.ExpiresAt.Time); err != nil {
			oauthError(w, 503, "temporarily_unavailable")
			return
		}
	}
	platform.NotifyAccessChanged(r.Context(), s.Redis)
	w.WriteHeader(200)
}

func (s *service) accessCredential(w http.ResponseWriter, r *http.Request) (account, string, bool) {
	a, ok := s.browserAccount(w, r)
	if !ok {
		return a, "", false
	}
	id := chi.URLParam(r, "id")
	if !platform.IsUUID(id) {
		platform.Problem(w, 404, "Application not found")
		return a, "", false
	}
	var allowed bool
	err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM management.applications
WHERE id=$1 AND ($2='admin' OR developer_id::text=$3))`, id, a.Role, a.DeveloperID).Scan(&allowed)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return a, "", false
	}
	if !allowed {
		platform.Problem(w, 404, "Application not found")
	}
	return a, id, allowed
}

type credentialInfo struct {
	ID         string     `json:"id"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	LastIssued *time.Time `json:"last_issued_at"`
}

func (s *service) credentials(w http.ResponseWriter, r *http.Request) {
	_, id, ok := s.accessCredential(w, r)
	if !ok {
		return
	}
	rows, err := s.DB.Query(r.Context(), "SELECT id::text,created_at,revoked_at,last_issued_at FROM auth.credentials WHERE application_id=$1 ORDER BY created_at DESC LIMIT 50", id)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[credentialInfo])
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	if items == nil {
		items = []credentialInfo{}
	}
	platform.JSON(w, 200, items)
}

func (s *service) rotate(w http.ResponseWriter, r *http.Request) {
	a, id, ok := s.accessCredential(w, r)
	if !ok {
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	defer tx.Rollback(r.Context())
	secret := platform.Secret()
	var credential string
	_, err = tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1,85))", id)
	if err == nil {
		var count int
		err = tx.QueryRow(r.Context(), "SELECT count(*) FROM auth.credentials WHERE application_id=$1 AND revoked_at IS NULL", id).Scan(&count)
		if err == nil && count >= 2 {
			platform.Problem(w, 409, "Up to two credentials can be active. Revoke an existing credential first.")
			return
		}
	}
	if err == nil {
		err = tx.QueryRow(r.Context(), "INSERT INTO auth.credentials(application_id,digest) VALUES($1,$2) RETURNING id::text",
			id, platform.Digest(secret)).Scan(&credential)
	}
	if err != nil || authAudit(r.Context(), tx, a.ID, "credential.created", credential) != nil || tx.Commit(r.Context()) != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	platform.JSON(w, 201, map[string]string{"app_key": id, "app_secret": secret, "credential_id": credential})
}

func (s *service) revokeCredential(w http.ResponseWriter, r *http.Request) {
	a, id, ok := s.accessCredential(w, r)
	if !ok {
		return
	}
	credential := chi.URLParam(r, "credential")
	if !platform.IsUUID(credential) {
		platform.Problem(w, 404, "Credential not found")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), "UPDATE auth.credentials SET revoked_at=now() WHERE id=$1 AND application_id=$2 AND revoked_at IS NULL", credential, id)
	if err == nil && tag.RowsAffected() == 0 {
		platform.Problem(w, 404, "Active credential not found")
		return
	}
	if err != nil || authAudit(r.Context(), tx, a.ID, "credential.revoked", credential) != nil || tx.Commit(r.Context()) != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	platform.NotifyAccessChanged(r.Context(), s.Redis)
	w.WriteHeader(204)
}
