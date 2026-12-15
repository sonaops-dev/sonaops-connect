package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type managementOperatorProvider struct {
	issuer   string
	clients  []string
	scopes   []string
	verifier *platform.JWTVerifier
}

type managementOperatorClaims struct {
	ClientID string           `json:"client_id"`
	Scope    string           `json:"scope"`
	AuthTime *jwt.NumericDate `json:"auth_time"`
	jwt.RegisteredClaims
}

func loadManagementOperatorProvider(ctx context.Context, managementOrigin string) *managementOperatorProvider {
	issuer := os.Getenv("MANAGEMENT_IDP_ISSUER")
	jwksURL := os.Getenv("MANAGEMENT_IDP_JWKS_URL")
	clients := strings.Fields(os.Getenv("MANAGEMENT_IDP_CLIENT_IDS"))
	scopes := strings.Fields(os.Getenv("MANAGEMENT_IDP_SCOPES"))
	if issuer == "" && jwksURL == "" && len(clients) == 0 && len(scopes) == 0 {
		return nil
	}
	parsed, err := url.Parse(issuer)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || len(issuer) > 1024 ||
		managementOrigin == "" || strings.TrimRight(issuer, "/") == managementOrigin ||
		len(clients) == 0 || !contract.ValidManagementScopes(scopes) {
		slog.Error("Invalid enterprise management OAuth configuration")
		os.Exit(1)
	}
	verifier, err := platform.NewAccessTokenVerifier(issuer, jwksURL)
	if err != nil {
		slog.Error("Invalid enterprise management JWKS configuration", "error", err)
		os.Exit(1)
	}
	go verifier.Watch(ctx)
	return &managementOperatorProvider{issuer: issuer, clients: clients, scopes: scopes, verifier: verifier}
}

func (s *service) managementAuthorizationServers() []string {
	if s.managementOperatorProvider != nil {
		return []string{s.managementOperatorProvider.issuer, s.managementOrigin}
	}
	return []string{s.managementOrigin}
}

func (p *managementOperatorProvider) verify(ctx context.Context, token, audience string) (contract.ManagementAccess, error) {
	var claims managementOperatorClaims
	if err := p.verifier.VerifyAccessToken(ctx, token, audience, &claims); err != nil {
		return contract.ManagementAccess{}, err
	}
	return p.accessFromClaims(claims)
}

func (p *managementOperatorProvider) accessFromClaims(claims managementOperatorClaims) (contract.ManagementAccess, error) {
	if len(claims.Audience) != 1 || claims.IssuedAt == nil || claims.ExpiresAt == nil ||
		claims.AuthTime == nil || claims.AuthTime.Time.IsZero() || claims.AuthTime.After(claims.IssuedAt.Time) ||
		!claims.ExpiresAt.After(claims.IssuedAt.Time) || claims.ExpiresAt.Sub(claims.IssuedAt.Time) > 15*time.Minute ||
		!validOperatorIdentifier(claims.Subject) || !validOperatorIdentifier(claims.ID) ||
		!validOperatorIdentifier(claims.ClientID) || !slices.Contains(p.clients, claims.ClientID) || claims.Subject == claims.ClientID {
		return contract.ManagementAccess{}, errors.New("invalid enterprise operator token")
	}
	granted := strings.Fields(claims.Scope)
	scopes := make([]string, 0, len(p.scopes))
	for _, scope := range p.scopes {
		if slices.Contains(granted, scope) {
			scopes = append(scopes, scope)
		}
	}
	return contract.ManagementAccess{
		OperatorIssuer: p.issuer, OperatorSubject: claims.Subject, OAuthClientID: claims.ClientID, Scopes: scopes,
	}, nil
}

func validOperatorIdentifier(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsFunc(value, unicode.IsControl)
}

func managementOperatorID(issuer, subject string) string {
	digest := sha256.Sum256([]byte("sonaops-management-operator\x00" + issuer + "\x00" + subject))
	// RFC 9562 custom UUID (v8) keeps the stable internal foreign-reference format.
	digest[6] = (digest[6] & 0x0f) | 0x80
	digest[8] = (digest[8] & 0x3f) | 0x80
	return pgtype.UUID{Bytes: [16]byte(digest[:16]), Valid: true}.String()
}
