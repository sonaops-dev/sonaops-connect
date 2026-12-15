package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestSigningReloadPreservesRetainedTokens(t *testing.T) {
	firstPub, first, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secondPub, second, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "signing.json")
	writeKeys := func(kid string, private ed25519.PrivateKey, public map[string]string) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"active": kid, "seed": base64.RawURLEncoding.EncodeToString(private.Seed()), "public": public,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeKeys("first", first, map[string]string{"second": base64.RawURLEncoding.EncodeToString(secondPub)})
	const issuer = "https://public.test"
	s := service{issuer: issuer, keys: keySource{path: file}}
	raw, err := s.keys.sign(s.registered("test-app", contract.ApplicationAudience, oidcTokenDuration), contract.ApplicationType)
	if err != nil {
		t.Fatal(err)
	}
	writeKeys("second", second, map[string]string{"first": base64.RawURLEncoding.EncodeToString(firstPub)})
	s.keys.last = time.Time{}
	var parsed jwt.RegisteredClaims
	if err := s.keys.verify(raw, issuer, contract.ApplicationAudience, contract.ApplicationType, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Subject != "test-app" {
		t.Fatalf("incorrect subject %q", parsed.Subject)
	}
	if err := s.keys.verify(raw, "https://separate.test", contract.ApplicationAudience, contract.ApplicationType, &parsed); err == nil {
		t.Fatal("accepted token from an unrelated issuer")
	}
	if err := s.keys.verify(raw, issuer, "another-audience", contract.ApplicationType, &parsed); err == nil {
		t.Fatal("accepted unrelated token audience")
	}
	if err = os.WriteFile(file, []byte("invalid deployment keyset"), 0600); err != nil {
		t.Fatal(err)
	}
	s.keys.last = time.Time{}
	if err := s.keys.verify(raw, issuer, contract.ApplicationAudience, contract.ApplicationType, &parsed); err != nil {
		t.Fatalf("verification must retain valid keys on failed reload: %v", err)
	}
	if _, err := s.keys.sign(parsed, contract.ApplicationType); err == nil {
		t.Fatal("signed with an invalid deployment keyset")
	}
	writeKeys("second", second, nil)
	s.keys.last = time.Time{}
	if err := s.keys.verify(raw, issuer, contract.ApplicationAudience, contract.ApplicationType, &parsed); err == nil {
		t.Fatal("accepted retired signing key")
	}
}
