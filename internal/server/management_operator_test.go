package server

import (
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func TestManagementOperatorClaims(t *testing.T) {
	issued := time.Now().UTC().Truncate(time.Second)
	p := managementOperatorProvider{
		issuer: "https://identity.example.com", clients: []string{"ops-console"},
		scopes: []string{"apis:read", "apis:write"},
	}
	valid := managementOperatorClaims{
		ClientID: "ops-console", Scope: "apis:read releases:publish",
		AuthTime: jwt.NewNumericDate(issued.Add(-time.Hour)),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: p.issuer, Subject: "employee-42", ID: "token-001",
			Audience: jwt.ClaimStrings{"https://management.example.com/mcp"},
			IssuedAt: jwt.NewNumericDate(issued), ExpiresAt: jwt.NewNumericDate(issued.Add(5 * time.Minute)),
		},
	}
	access, err := p.accessFromClaims(valid)
	if err != nil || access.OperatorIssuer != p.issuer || access.OperatorSubject != valid.Subject ||
		access.OAuthClientID != valid.ClientID || !slices.Equal(access.Scopes, []string{"apis:read"}) {
		t.Fatalf("access = %+v, error = %v", access, err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*managementOperatorClaims)
	}{
		{"missing authentication time", func(c *managementOperatorClaims) { c.AuthTime = nil }},
		{"authentication after token issuance", func(c *managementOperatorClaims) { c.AuthTime = jwt.NewNumericDate(issued.Add(time.Second)) }},
		{"unknown OAuth client", func(c *managementOperatorClaims) { c.ClientID = "other" }},
		{"machine subject", func(c *managementOperatorClaims) { c.Subject = c.ClientID }},
		{"excessive token lifetime", func(c *managementOperatorClaims) { c.ExpiresAt = jwt.NewNumericDate(issued.Add(time.Hour)) }},
		{"multiple audiences", func(c *managementOperatorClaims) { c.Audience = append(c.Audience, "another-service") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			claims := valid
			test.mutate(&claims)
			if _, err := p.accessFromClaims(claims); err == nil {
				t.Fatal("accepted invalid operator claims")
			}
		})
	}
	id := managementOperatorID(p.issuer, valid.Subject)
	if !platform.IsUUID(id) || id != managementOperatorID(p.issuer, valid.Subject) ||
		id == managementOperatorID(p.issuer, "employee-43") || id == managementOperatorID("https://other.example.com", valid.Subject) {
		t.Fatalf("unstable or ambiguous actor identity %s", id)
	}
}
