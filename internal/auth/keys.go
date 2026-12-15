package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
)

type keySource struct {
	path string
	mu   sync.Mutex
	last time.Time
	set  keySet
}

type keySet struct {
	active  string
	private ed25519.PrivateKey
	public  map[string]ed25519.PublicKey
	jwks    contract.JWKS
}

func (s *keySource) read() (keySet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.last) < 5*time.Second && s.set.private != nil {
		return s.set, nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return s.set, err
	}
	var config struct {
		Active string            `json:"active"`
		Seed   string            `json:"seed"`
		Public map[string]string `json:"public"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return s.set, err
	}
	seed, err := base64.RawURLEncoding.DecodeString(config.Seed)
	if !contract.Identifier(config.Active) || err != nil || len(seed) != ed25519.SeedSize || len(config.Public) > 10 {
		return s.set, errors.New("invalid signing key configuration")
	}
	result := keySet{
		active: config.Active, private: ed25519.NewKeyFromSeed(seed),
		public: map[string]ed25519.PublicKey{},
	}
	for id, encoded := range config.Public {
		key, err := base64.RawURLEncoding.DecodeString(encoded)
		if !contract.Identifier(id) || err != nil || len(key) != ed25519.PublicKeySize || config.Active == id {
			return s.set, errors.New("invalid retained verification key")
		}
		result.public[id] = ed25519.PublicKey(key)
	}
	result.public[config.Active] = result.private.Public().(ed25519.PublicKey)
	for id, key := range result.public {
		result.jwks.Keys = append(result.jwks.Keys, contract.JWK{
			KeyID: id, Kty: "OKP", Use: "sig", Alg: "EdDSA", Curve: "Ed25519",
			X: base64.RawURLEncoding.EncodeToString(key),
		})
	}
	s.set, s.last = result, time.Now()
	return result, nil
}

func (s *keySource) sign(claims jwt.Claims, kind string) (string, error) {
	keys, err := s.read()
	if err != nil {
		return "", err
	}
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	token.Header["kid"] = keys.active
	token.Header["typ"] = kind
	return token.SignedString(keys.private)
}

func (s *keySource) verify(raw, issuer, audience, kind string, claims jwt.Claims) error {
	keys, err := s.read()
	if err != nil && keys.private == nil {
		return err
	}
	_, err = jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		id, _ := token.Header["kid"].(string)
		key := keys.public[id]
		if token.Header["typ"] != kind || key == nil {
			return nil, errors.New("unrecognized token")
		}
		return key, nil
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(issuer),
		jwt.WithAudience(audience), jwt.WithExpirationRequired())
	return err
}
