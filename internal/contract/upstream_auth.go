package contract

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

type UpstreamAuthentication struct {
	Type                 string   `json:"type"`
	ProfileID            string   `json:"profile_id,omitempty"`
	Header               string   `json:"header,omitempty"`
	TokenEndpoint        string   `json:"token_endpoint,omitempty"`
	TokenAllowCIDRs      []string `json:"token_allow_cidrs,omitempty"`
	ClientAuthentication string   `json:"client_authentication,omitempty"`
	Scopes               []string `json:"scopes,omitempty"`
}

type CallerIdentity struct {
	Type string `json:"type"`
}

type ClientTLS struct {
	ProfileID string `json:"profile_id"`
}

func (u Upstream) ValidateAuthentication() error {
	a := u.Authentication
	if u.CallerIdentity.Type != "signed_jwt" && u.CallerIdentity.Type != "none" {
		return errors.New("declare caller_identity signed_jwt or none")
	}
	switch a.Type {
	case "none", "signed_identity":
		if a.ProfileID != "" {
			return errors.New("this authentication has no profile")
		}
		if a.Type == "signed_identity" && u.CallerIdentity.Type != "signed_jwt" {
			return errors.New("signed_identity requires signed_jwt caller identity")
		}
	case "basic", "bearer", "api_key", "oauth2_client_credentials":
		if !uuidPattern.MatchString(a.ProfileID) || u.Scheme != "https" {
			return errors.New("credential authentication requires HTTPS and an explicit profile")
		}
	default:
		return errors.New("unsupported upstream authentication")
	}
	if a.Type == "api_key" {
		if a.Header == "" ||
			a.Header != http.CanonicalHeaderKey(a.Header) ||
			http.CanonicalHeaderKey(a.Header) == "Authorization" ||
			!businessAuthenticationHeader(a.Header) {
			return errors.New("API key requires a safe dedicated header")
		}
	} else if a.Header != "" {
		return errors.New("header is only valid for API key authentication")
	}
	if a.Type == "oauth2_client_credentials" {
		endpoint, err := url.Parse(a.TokenEndpoint)
		if err != nil || endpoint.Scheme != "https" ||
			endpoint.Hostname() == "" || endpoint.User != nil ||
			endpoint.Fragment != "" || endpoint.RawQuery != "" ||
			!validUpstreamHost(endpoint.Hostname()) {
			return errors.New("OAuth token endpoint must be an explicit HTTPS URL")
		}
		if a.ClientAuthentication != "client_secret_basic" && a.ClientAuthentication != "client_secret_post" {
			return errors.New("declare OAuth client authentication")
		}
		if len(a.TokenAllowCIDRs) > 32 || len(a.Scopes) > 32 {
			return errors.New("OAuth configuration exceeds limits")
		}
		for _, c := range a.TokenAllowCIDRs {
			p, e := netip.ParsePrefix(c)
			if e != nil || p.Masked().String() != c {
				return errors.New("invalid token endpoint CIDR")
			}
		}
		seen := map[string]bool{}
		for _, s := range a.Scopes {
			if s == "" || len(s) > 256 || strings.ContainsAny(s, " \t\r\n\"") || seen[s] {
				return errors.New("invalid OAuth scope")
			}
			for _, b := range []byte(s) {
				if b < 0x21 || b > 0x7e || b == 0x22 || b == 0x5c {
					return errors.New("invalid OAuth scope token")
				}
			}
			seen[s] = true
		}
	} else if a.TokenEndpoint != "" || len(a.TokenAllowCIDRs) > 0 || a.ClientAuthentication != "" || len(a.Scopes) > 0 {
		return errors.New("OAuth fields require OAuth authentication")
	}
	if u.ClientTLS != nil && (u.Scheme != "https" || !uuidPattern.MatchString(u.ClientTLS.ProfileID)) {
		return errors.New("client TLS requires HTTPS and certificate profile")
	}
	return nil
}

func businessAuthenticationHeader(h string) bool {
	if len(h) > 128 || strings.ContainsAny(h, " \r\n:\t") {
		return false
	}
	for _, b := range []byte(h) {
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-') {
			return false
		}
	}
	h = strings.ToLower(h)
	for _, prefix := range []string{"content-", "proxy-", "sec-", "if-"} {
		if strings.HasPrefix(h, prefix) {
			return false
		}
	}
	for _, name := range []string{
		"accept", "accept-encoding", "accept-language", "origin", "referer",
		"user-agent", "expect", "range", "te", "trailer", "upgrade", "via",
		"cache-control", "pragma", "date", "keep-alive", "idempotency-key",
		"host", "cookie", "connection", "transfer-encoding", "x-request-id", "traceparent", "tracestate", "baggage", "forwarded",
	} {
		if h == name {
			return false
		}
	}
	return !strings.HasPrefix(h, "x-sonaops-") && !strings.HasPrefix(h, "x-forwarded-")
}
