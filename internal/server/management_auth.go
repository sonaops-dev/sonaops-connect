package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type managementIdentityKey struct{}

func managementAccess(ctx context.Context) contract.ManagementAccess {
	access, _ := ctx.Value(managementIdentityKey{}).(contract.ManagementAccess)
	return access
}

func managementScopes(ctx context.Context) []string {
	return managementAccess(ctx).Scopes
}

func hasManagementScopes(ctx context.Context, required ...string) bool {
	granted := managementScopes(ctx)
	for _, scope := range required {
		if !slices.Contains(granted, scope) {
			return false
		}
	}
	return true
}

func requireManagementScopes(scopes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if actor(r.Context()).Role != "admin" && !hasManagementScopes(r.Context(), scopes...) {
				w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+strings.Join(scopes, " ")+`"`)
				platform.Problem(w, http.StatusForbidden, "Insufficient management permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func loadManagementVerifier(ctx context.Context, origin, authControlOrigin string) *platform.JWTVerifier {
	if origin == "" {
		return nil
	}
	verifier, err := platform.NewJWTVerifier(origin, authControlOrigin+"/.well-known/jwks.json")
	if err != nil {
		slog.Error("Invalid management JWKS configuration", "error", err)
		os.Exit(1)
	}
	go verifier.Watch(ctx)
	return verifier
}

func (s *service) authenticateManagement(audience string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.managementVerifier == nil {
				http.NotFound(w, r)
				return
			}
			mcp := audience == s.managementOrigin+contract.ManagementMCPResourcePath
			unauthorized := func(invalid bool) {
				auth := "Bearer"
				if mcp {
					auth += ` resource_metadata="` + s.managementOrigin + contract.ManagementProtectedResourceMetadataPath + `"`
				}
				if invalid {
					if mcp {
						auth += ","
					}
					auth += ` error="invalid_token"`
				}
				w.Header().Set("WWW-Authenticate", auth)
				platform.Problem(w, http.StatusUnauthorized, "A valid management access token is required")
			}
			rawAuthorization := r.Header.Values("Authorization")
			if len(rawAuthorization) != 1 {
				unauthorized(len(rawAuthorization) != 0)
				return
			}
			scheme, token, ok := strings.Cut(rawAuthorization[0], " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") {
				unauthorized(true)
				return
			}
			var claims contract.ManagementClaims
			if err := s.managementVerifier.Verify(r.Context(), token, audience, contract.ManagementTokenType, &claims); err != nil {
				if provider := s.managementOperatorProvider; provider != nil {
					access, err := provider.verify(r.Context(), token, audience)
					if err == nil {
						id := managementOperatorID(access.OperatorIssuer, access.OperatorSubject)
						s.serveManagement(w, r, next, id, access, contract.ManagementDefaultRequestLimit)
						return
					}
				}
				unauthorized(true)
				return
			}
			scopes := strings.Split(claims.Scope, " ")
			if !validManagementClaims(claims, scopes) {
				unauthorized(true)
				return
			}
			ctx := r.Context()
			var allowedCIDRs []string
			var limit int
			err := s.DB.QueryRow(ctx, `SELECT m.allowed_cidrs,m.requests_per_minute
FROM management.clients m JOIN auth.management_credentials c ON c.client_id=m.id
WHERE m.id=$1 AND c.id=$2 AND m.enabled AND m.policy_version=$3 AND m.scopes @> $4::text[]
  AND c.revoked_at IS NULL AND c.expires_at>now()
  AND CASE WHEN $5::boolean THEN m.allow_mcp ELSE m.allow_rest END`,
				claims.Subject, claims.CredentialID, claims.PolicyVersion, scopes, mcp).Scan(&allowedCIDRs, &limit)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && !platform.ManagementSourceAllowed(allowedCIDRs, platform.RemoteIP(r)) {
				unauthorized(true)
				return
			}
			if err != nil {
				s.fail(w, r, err)
				return
			}
			access := contract.ManagementAccess{CredentialID: claims.CredentialID, PolicyVersion: claims.PolicyVersion, Scopes: scopes}
			s.serveManagement(w, r, next, claims.Subject, access, limit)
		})
	}
}

func (s *service) serveManagement(w http.ResponseWriter, r *http.Request, next http.Handler, id string, access contract.ManagementAccess, limit int) {
	ctx := r.Context()
	allowed, err := platform.Allow(ctx, s.Redis, "sonaops:management:client:"+id, limit, time.Minute)
	if err != nil {
		platform.Problem(w, 503, "Management authorization temporarily unavailable")
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		platform.Problem(w, 429, "Management request limit exceeded")
		return
	}
	access.RequestID = platform.RequestID(r)
	w.Header().Set("X-Request-ID", access.RequestID)
	ctx = context.WithValue(ctx, managementIdentityKey{}, access)
	a := identity{ID: id, Role: "management"}
	next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, identityKey{}, a)))
}

func validManagementClaims(claims contract.ManagementClaims, scopes []string) bool {
	return len(claims.Audience) == 1 && claims.IssuedAt != nil && claims.ExpiresAt != nil &&
		claims.ExpiresAt.After(claims.IssuedAt.Time) &&
		claims.ExpiresAt.Sub(claims.IssuedAt.Time) <= contract.ManagementTokenDuration &&
		platform.IsUUID(claims.ID) && platform.IsUUID(claims.Subject) &&
		platform.IsUUID(claims.CredentialID) && claims.PolicyVersion > 0 && contract.ValidManagementScopes(scopes)
}
