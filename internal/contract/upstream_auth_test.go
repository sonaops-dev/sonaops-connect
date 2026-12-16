package contract

import (
	"testing"
)

func TestUpstreamAuthStrictModesAndTransport(t *testing.T) {
	u := Upstream{Scheme: "https", Authentication: UpstreamAuthentication{Type: "signed_identity"}, CallerIdentity: CallerIdentity{Type: "signed_jwt"}}
	if e := u.ValidateAuthentication(); e != nil {
		t.Fatal(e)
	}
	u.CallerIdentity.Type = "none"
	if u.ValidateAuthentication() == nil {
		t.Fatal("signed auth without identity accepted")
	}
	u.Authentication = UpstreamAuthentication{Type: "none"}
	if e := u.ValidateAuthentication(); e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"basic", "bearer", "api_key", "oauth2_client_credentials"} {
		u.Authentication = UpstreamAuthentication{Type: kind, ProfileID: "00000000-0000-4000-8000-000000000001"}
		if kind == "api_key" {
			u.Authentication.Header = "X-Api-Key"
		}
		if kind == "oauth2_client_credentials" {
			u.Authentication.TokenEndpoint = "https://tokens.example.invalid/token"
			u.Authentication.ClientAuthentication = "client_secret_basic"
		}
		if e := u.ValidateAuthentication(); e != nil {
			t.Fatal(kind, e)
		}
		u.Scheme = "http"
		if u.ValidateAuthentication() == nil {
			t.Fatal("plaintext credential transport accepted", kind)
		}
		u.Scheme = "https"
	}
	for _, header := range []string{"Host", "Accept", "Authorization", "X-Sonaops-Identity", "Content-Encoding", "Proxy-Authorization", "X-Key\r\nInjected"} {
		u.Authentication = UpstreamAuthentication{Type: "api_key", ProfileID: "00000000-0000-4000-8000-000000000001", Header: header}
		if u.ValidateAuthentication() == nil {
			t.Fatal("unsafe key header accepted", header)
		}
	}
	u.Authentication = UpstreamAuthentication{}
	if u.ValidateAuthentication() == nil {
		t.Fatal("missing discriminator accepted")
	}
}

func TestAuthSecretDiscriminatedFieldsAndInjection(t *testing.T) {
	if e := (AuthSecret{Username: "username", Password: "password"}).Validate("basic"); e != nil {
		t.Fatal(e)
	}
	for _, s := range []AuthSecret{{Token: "bad\r\nheader"}, {Token: "bad\x01"}, {Token: "", Password: "mixed"}} {
		if s.Validate("bearer") == nil {
			t.Fatal("unsafe/mixed secret accepted")
		}
	}
	if (AuthSecret{Username: "user:colon", Password: "p"}).Validate("basic") == nil {
		t.Fatal("ambiguous username")
	}
}
