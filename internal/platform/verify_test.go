package platform

import (
	"crypto/rsa"
	"encoding/base64"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestExternalAccessTokenVerifierChecksJWTProfile(t *testing.T) {
	private, err := rsa.GenerateKey(nil, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	idp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/keys.json" {
			http.NotFound(w, r)
			return
		}
		JSON(w, 200, contract.JWKS{Keys: []contract.JWK{{
			KeyID: "rotation.1", Kty: "RSA", Alg: "RS256", Use: "sig",
			N: encode(private.N.Bytes()), E: encode(big.NewInt(int64(private.E)).Bytes()),
		}}})
	}))
	t.Cleanup(idp.Close)
	verifier, err := NewAccessTokenVerifier(idp.URL, idp.URL+"/keys.json")
	if err != nil {
		t.Fatal(err)
	}
	verifier.client = idp.Client()
	resource := "https://management.example.com/mcp"
	for _, test := range []struct {
		name, issuer, audience, kind string
		valid                        bool
	}{
		{"access token", idp.URL, resource, "at+jwt", true},
		{"media type", idp.URL, resource, "application/at+JWT", true},
		{"identity token", idp.URL, resource, "JWT", false},
		{"other resource", idp.URL, "https://management.example.com/v1", "at+jwt", false},
		{"other issuer", "https://untrusted.example.com", resource, "at+jwt", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
				Subject: "operator", Issuer: test.issuer, Audience: jwt.ClaimStrings{test.audience},
				IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			})
			token.Header["kid"], token.Header["typ"] = "rotation.1", test.kind
			raw, err := token.SignedString(private)
			if err != nil {
				t.Fatal(err)
			}
			if err := verifier.VerifyAccessToken(t.Context(), raw, resource, &jwt.RegisteredClaims{}); (err == nil) != test.valid {
				t.Fatalf("verification = %v, valid = %t", err, test.valid)
			}
		})
	}
}
