package platform

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type verificationKeys struct {
	loaded time.Time
	keys   map[string]verificationKey
}

type verificationKey struct {
	value     any
	algorithm string
}

type JWTVerifier struct {
	algorithms []string
	issuer     string
	endpoint   string
	client     *http.Client
	current    atomic.Pointer[verificationKeys]
	mu         sync.Mutex
	attempt    time.Time
}

func NewJWTVerifier(issuer, jwksURL string) (*JWTVerifier, error) {
	return newJWTVerifier(issuer, jwksURL, false, []string{"EdDSA"})
}

func NewAccessTokenVerifier(issuer, jwksURL string) (*JWTVerifier, error) {
	return newJWTVerifier(issuer, jwksURL, true, []string{"EdDSA", "ES256", "RS256"})
}

func newJWTVerifier(issuer, jwksURL string, external bool, algorithms []string) (*JWTVerifier, error) {
	endpoint, err := url.Parse(jwksURL)
	if err != nil || !external && endpoint.Path != "/.well-known/jwks.json" || external && endpoint.Scheme != "https" {
		return nil, errors.New("invalid JWKS URL")
	}
	if (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Hostname() == "" ||
		endpoint.User != nil || endpoint.Opaque != "" || endpoint.RawPath != "" ||
		endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("invalid JWKS origin")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &JWTVerifier{issuer: issuer, endpoint: jwksURL, client: client, algorithms: algorithms}, nil
}

func (v *JWTVerifier) Ready() bool {
	keys := v.current.Load()
	return keys != nil && time.Since(keys.loaded) < 10*time.Minute
}

func (v *JWTVerifier) Watch(ctx context.Context) {
	defer v.client.CloseIdleConnections()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		_ = v.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (v *JWTVerifier) refresh(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if time.Since(v.attempt) < time.Second {
		return nil
	}
	v.attempt = time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.endpoint, nil)
	if err != nil {
		return err
	}
	response, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("JWKS endpoint unavailable")
	}
	var body contract.JWKS
	dec := json.NewDecoder(io.LimitReader(response.Body, 64<<10))
	if err := dec.Decode(&body); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) ||
		len(body.Keys) == 0 || len(body.Keys) > 64 {
		return errors.New("invalid JWKS body")
	}
	set := &verificationKeys{loaded: time.Now(), keys: map[string]verificationKey{}}
	for _, jwk := range body.Keys {
		key, err := parseVerificationKey(jwk, v.algorithms)
		if err != nil || key.value != nil && set.keys[jwk.KeyID].value != nil {
			return errors.New("invalid or duplicate JWKS verification key")
		}
		if key.value != nil {
			set.keys[jwk.KeyID] = key
		}
	}
	if len(set.keys) == 0 {
		return errors.New("JWKS contains no supported verification keys")
	}
	v.current.Store(set)
	return nil
}

func (v *JWTVerifier) lookup(id string) verificationKey {
	state := v.current.Load()
	if state == nil || time.Since(state.loaded) >= 10*time.Minute {
		return verificationKey{}
	}
	return state.keys[id]
}

func parseVerificationKey(jwk contract.JWK, algorithms []string) (verificationKey, error) {
	var key verificationKey
	if (jwk.Use != "" && jwk.Use != "sig") ||
		(len(jwk.KeyOps) != 0 && !slices.Contains(jwk.KeyOps, "verify")) {
		return key, nil
	}
	switch {
	case jwk.Kty == "OKP" && jwk.Curve == "Ed25519":
		key.algorithm = "EdDSA"
	case jwk.Kty == "EC" && jwk.Curve == "P-256":
		key.algorithm = "ES256"
	case jwk.Kty == "RSA":
		key.algorithm = "RS256"
	default:
		return key, nil
	}
	if !slices.Contains(algorithms, key.algorithm) || jwk.Alg != "" && jwk.Alg != key.algorithm {
		return key, nil
	}
	if jwk.KeyID == "" || len(jwk.KeyID) > 128 {
		return key, errors.New("invalid JWKS key ID")
	}
	invalid := errors.New("invalid JWKS public key")
	decode := base64.RawURLEncoding.DecodeString
	switch key.algorithm {
	case "EdDSA":
		raw, err := decode(jwk.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return key, invalid
		}
		key.value = ed25519.PublicKey(raw)
	case "ES256":
		x, xErr := decode(jwk.X)
		y, yErr := decode(jwk.Y)
		if xErr != nil || yErr != nil || len(x) != 32 || len(y) != 32 {
			return key, invalid
		}
		point := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if !point.Curve.IsOnCurve(point.X, point.Y) {
			return key, invalid
		}
		key.value = point
	case "RS256":
		modulus, nErr := decode(jwk.N)
		exponent, eErr := decode(jwk.E)
		if nErr != nil || eErr != nil || len(modulus) < 256 || len(modulus) > 1024 || len(exponent) == 0 || len(exponent) > 4 {
			return key, invalid
		}
		n, e := new(big.Int).SetBytes(modulus), new(big.Int).SetBytes(exponent).Int64()
		if n.BitLen() < 2048 || n.Bit(0) != 1 || e < 3 || e > 1<<31-1 || e%2 == 0 {
			return key, invalid
		}
		key.value = &rsa.PublicKey{N: n, E: int(e)}
	}
	return key, nil
}

func (v *JWTVerifier) Verify(ctx context.Context, raw, audience, kind string, claims jwt.Claims) error {
	return v.verify(ctx, raw, audience, func(value string) bool { return value == kind }, claims)
}

func (v *JWTVerifier) VerifyAccessToken(ctx context.Context, raw, audience string, claims jwt.Claims) error {
	return v.verify(ctx, raw, audience, func(value string) bool {
		return strings.EqualFold(value, "at+jwt") || strings.EqualFold(value, "application/at+jwt")
	}, claims)
}

func (v *JWTVerifier) verify(ctx context.Context, raw, audience string, validType func(string) bool, claims jwt.Claims) error {
	if len(raw) > 4096 || strings.Count(raw, ".") != 2 {
		return errors.New("invalid token")
	}
	_, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		id, _ := token.Header["kid"].(string)
		kind, _ := token.Header["typ"].(string)
		if !validType(kind) || id == "" || len(id) > 128 {
			return nil, errors.New("invalid token headers")
		}
		key := v.lookup(id)
		if key.value == nil {
			_ = v.refresh(ctx)
			key = v.lookup(id)
		}
		if key.value == nil || key.algorithm != token.Method.Alg() {
			return nil, errors.New("verification key unavailable")
		}
		return key.value, nil
	}, jwt.WithValidMethods(v.algorithms), jwt.WithIssuer(v.issuer),
		jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	return err
}
