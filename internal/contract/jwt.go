package contract

import "github.com/golang-jwt/jwt/v5"

const (
	ApplicationAudience = "sonaops-gateway"
	ApplicationType     = "at+jwt"
)

type ApplicationClaims struct {
	DeveloperID string `json:"developer_id"`
	Credential  string `json:"credential_id"`
	jwt.RegisteredClaims
}

type JWK struct {
	KeyID string `json:"kid"`
	Kty   string `json:"kty"`
	Use   string `json:"use"`
	Alg   string `json:"alg"`
	Curve string `json:"crv"`
	X     string `json:"x"`
}

type JWKS struct {
	Keys []JWK `json:"keys"`
}
