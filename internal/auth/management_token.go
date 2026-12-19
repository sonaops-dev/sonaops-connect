package auth

import (
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) onManagementHost(r *http.Request) bool {
	origin, err := url.Parse(s.managementOrigin)
	return err == nil && origin.Host != "" && strings.EqualFold(r.Host, origin.Host)
}

func (s *service) authorizationServer(w http.ResponseWriter, r *http.Request) {
	if !s.onManagementHost(r) {
		s.discovery(w, r)
		return
	}
	platform.JSON(w, http.StatusOK, map[string]any{
		"issuer": s.managementOrigin, "token_endpoint": s.managementOrigin + "/oauth/management/token",
		"jwks_uri":                              s.managementOrigin + "/.well-known/jwks.json",
		"grant_types_supported":                 []string{"client_credentials"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		"scopes_supported":                      contract.ManagementScopes(),
	})
}

func (s *service) managementToken(w http.ResponseWriter, r *http.Request) {
	if !s.onManagementHost(r) {
		http.NotFound(w, r)
		return
	}
	allowed, err := platform.Allow(r.Context(), s.Redis, "sonaops:management:oauth:"+platform.RemoteIP(r), 120, time.Minute)
	if err != nil || !allowed {
		if err == nil {
			w.Header().Set("Retry-After", "60")
			oauthError(w, 429, "temporarily_unavailable")
		} else {
			oauthError(w, 503, "temporarily_unavailable")
		}
		return
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" || !readForm(w, r) {
		oauthError(w, 400, "invalid_request")
		return
	}
	for name, values := range r.PostForm {
		if len(values) != 1 || name == "client_id" || name == "client_secret" {
			oauthError(w, 400, "invalid_request")
			return
		}
	}
	if r.PostForm.Get("grant_type") != "client_credentials" {
		oauthError(w, 400, "unsupported_grant_type")
		return
	}
	resource := r.PostForm.Get("resource")
	restAudience := s.managementOrigin + contract.ManagementAPIResourcePath
	mcpAudience := s.managementOrigin + contract.ManagementMCPResourcePath
	var audience string
	switch resource {
	case "", restAudience:
		audience = restAudience
	case mcpAudience:
		audience = mcpAudience
	default:
		oauthError(w, 400, "invalid_target")
		return
	}

	username, secret, basic := r.BasicAuth()
	id, prefixed := strings.CutPrefix(username, contract.ManagementClientPrefix)
	if !basic || !prefixed || !platform.IsUUID(id) || len(secret) != 43 || len(r.Header.Values("Authorization")) != 1 {
		oauthError(w, 401, "invalid_client")
		return
	}
	var credentialID string
	var expiresAt time.Time
	var policyVersion int64
	var scopes, allowedCIDRs []string
	err = s.DB.QueryRow(r.Context(), `SELECT c.id::text,c.expires_at,m.policy_version,m.scopes,m.allowed_cidrs
FROM management.clients m JOIN auth.management_credentials c ON c.client_id=m.id
WHERE m.id=$1 AND c.digest=$2 AND m.enabled AND c.revoked_at IS NULL AND c.expires_at>now()
  AND CASE WHEN $3::boolean THEN m.allow_mcp ELSE m.allow_rest END`,
		id, platform.Digest(secret), audience == mcpAudience).Scan(&credentialID, &expiresAt, &policyVersion, &scopes, &allowedCIDRs)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !platform.ManagementSourceAllowed(allowedCIDRs, platform.RemoteIP(r)) {
		oauthError(w, 401, "invalid_client")
		return
	}
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	if r.PostForm.Has("scope") {
		requested := strings.Split(r.PostForm.Get("scope"), " ")
		if !contract.ValidManagementScopes(requested) {
			oauthError(w, 400, "invalid_scope")
			return
		}
		for _, scope := range requested {
			if !slices.Contains(scopes, scope) {
				oauthError(w, 400, "invalid_scope")
				return
			}
		}
		scopes = requested
	}
	slices.Sort(scopes)
	duration := min(time.Until(expiresAt).Truncate(time.Second), contract.ManagementTokenDuration)
	if duration <= 0 {
		oauthError(w, 401, "invalid_client")
		return
	}
	claims := contract.ManagementClaims{
		RegisteredClaims: s.registered(id, audience, duration),
		CredentialID:     credentialID, PolicyVersion: policyVersion, Scope: strings.Join(scopes, " "),
	}
	claims.Issuer = s.managementOrigin
	token, err := s.keys.sign(claims, contract.ManagementTokenType)
	if err != nil {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	// Record successful signing only, without storing the token or caller data.
	tag, err := s.DB.Exec(r.Context(), `UPDATE auth.management_credentials SET last_issued_at=greatest(last_issued_at,statement_timestamp()) WHERE id=$1 AND revoked_at IS NULL AND expires_at>statement_timestamp()`, credentialID)
	if err != nil || tag.RowsAffected() != 1 {
		oauthError(w, 503, "temporarily_unavailable")
		return
	}
	w.Header().Set("Pragma", "no-cache")
	platform.JSON(w, 200, map[string]any{
		"access_token": token, "token_type": "Bearer", "expires_in": int(duration.Seconds()), "scope": claims.Scope,
	})
}
