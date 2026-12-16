package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type verifier struct {
	*platform.JWTVerifier
}

func newVerifier(issuer, jwksURL string) (*verifier, error) {
	keys, err := platform.NewJWTVerifier(issuer, jwksURL)
	if err != nil {
		return nil, err
	}
	return &verifier{keys}, nil
}

func (v *verifier) verify(ctx context.Context, raw string) (contract.ApplicationClaims, error) {
	var claims contract.ApplicationClaims
	err := v.Verify(ctx, raw, contract.ApplicationAudience, contract.ApplicationType, &claims)
	if err != nil || claims.IssuedAt == nil || claims.ExpiresAt == nil ||
		!claims.ExpiresAt.After(claims.IssuedAt.Time) ||
		claims.ExpiresAt.Sub(claims.IssuedAt.Time) > contract.MaxApplicationTokenSeconds*time.Second ||
		!platform.IsUUID(claims.ID) || !platform.IsUUID(claims.Subject) ||
		!platform.IsUUID(claims.Credential) || !platform.IsUUID(claims.DeveloperID) {
		return claims, errors.New("invalid application token")
	}
	return claims, nil
}

var errStreamTokenExpired = errors.New("stream application token expired")
