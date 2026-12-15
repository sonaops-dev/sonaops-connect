package gateway

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type verificationKeys struct {
	loaded time.Time
	keys   map[string]ed25519.PublicKey
}

type verifier struct {
	issuer   string
	endpoint string
	client   *http.Client
	current  atomic.Pointer[verificationKeys]
	mu       sync.Mutex
	attempt  time.Time
}

func newVerifier(issuer, jwksURL string) (*verifier, error) {
	endpoint, err := url.Parse(jwksURL)
	if err != nil || endpoint.Path != "/.well-known/jwks.json" {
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
	return &verifier{issuer: issuer, endpoint: jwksURL, client: client}, nil
}

func (v *verifier) ready() bool {
	keys := v.current.Load()
	return keys != nil && time.Since(keys.loaded) < 10*time.Minute
}

func (v *verifier) watch(ctx context.Context) {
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

func (v *verifier) refresh(ctx context.Context) error {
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
		len(body.Keys) == 0 || len(body.Keys) > 32 {
		return errors.New("invalid JWKS body")
	}
	set := &verificationKeys{loaded: time.Now(), keys: map[string]ed25519.PublicKey{}}
	for _, key := range body.Keys {
		if key.Kty != "OKP" || key.Alg != "EdDSA" || key.Use != "sig" || key.Curve != "Ed25519" {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil || len(raw) != ed25519.PublicKeySize || !contract.Identifier(key.KeyID) || set.keys[key.KeyID] != nil {
			return errors.New("invalid or duplicate JWKS verification key")
		}
		set.keys[key.KeyID] = ed25519.PublicKey(raw)
	}
	if len(set.keys) == 0 {
		return errors.New("JWKS contains no supported verification keys")
	}
	v.current.Store(set)
	return nil
}

func (v *verifier) lookup(id string) ed25519.PublicKey {
	state := v.current.Load()
	if state == nil || time.Since(state.loaded) >= 10*time.Minute {
		return nil
	}
	return state.keys[id]
}

func (v *verifier) verify(ctx context.Context, raw string) (contract.ApplicationClaims, error) {
	var claims contract.ApplicationClaims
	if len(raw) > 4096 || strings.Count(raw, ".") != 2 {
		return claims, errors.New("invalid application token")
	}
	_, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		id, _ := token.Header["kid"].(string)
		if token.Header["typ"] != contract.ApplicationType || !contract.Identifier(id) {
			return nil, errors.New("invalid application token headers")
		}
		if key := v.lookup(id); key != nil {
			return key, nil
		}
		_ = v.refresh(ctx)
		if key := v.lookup(id); key != nil {
			return key, nil
		}
		return nil, errors.New("application verification key unavailable")
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), jwt.WithIssuer(v.issuer),
		jwt.WithAudience(contract.ApplicationAudience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || claims.IssuedAt == nil || claims.ExpiresAt == nil ||
		!claims.ExpiresAt.After(claims.IssuedAt.Time) ||
		claims.ExpiresAt.Sub(claims.IssuedAt.Time) > contract.MaxApplicationTokenSeconds*time.Second ||
		!platform.IsUUID(claims.ID) || !platform.IsUUID(claims.Subject) ||
		!platform.IsUUID(claims.Credential) || !platform.IsUUID(claims.DeveloperID) {
		return claims, errors.New("invalid application token")
	}
	return claims, nil
}
