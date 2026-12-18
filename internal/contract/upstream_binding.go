package contract

import (
	"errors"
	"net/http"
	"strings"
)

// ValidateRouteUpstream checks the API contract against the selected upstream configuration.
// Credential material remains outside the authored request and expression data.
func ValidateRouteUpstream(route Route, upstream Upstream) error {
	if route.InboundWebhook != nil && upstream.CallerIdentity.Type != "signed_jwt" {
		return errors.New("inbound webhook APIs require signed_jwt upstream caller identity")
	}
	if route.WebSocketPolicy != nil && upstream.CallerIdentity.Type != "signed_jwt" {
		return errors.New("WebSocket requires signed_jwt caller identity for upstream message ownership checks")
	}
	if route.Task != nil && upstream.CallerIdentity.Type != "signed_jwt" {
		return errors.New("task APIs require signed_jwt caller identity for upstream ownership checks")
	}
	if route.StreamPolicy != nil && route.StreamPolicy.Resume == StreamResumeUpstream && upstream.CallerIdentity.Type != "signed_jwt" {
		return errors.New("upstream cursor resume requires signed_jwt caller identity for cursor ownership checks")
	}
	var usesIdentity func(Source) bool
	usesIdentity = func(source Source) bool {
		if source.Kind == "credential" && source.Ref == "upstream_identity" {
			return true
		}
		for _, part := range source.Parts {
			if usesIdentity(part) {
				return true
			}
		}
		return false
	}
	for _, binding := range route.Bindings {
		if upstream.CallerIdentity.Type == "none" && usesIdentity(binding.Source) {
			return errors.New("upstream_identity binding requires signed_jwt caller identity")
		}
	}
	if upstream.Authentication.Type == "api_key" {
		reserved := http.CanonicalHeaderKey(upstream.Authentication.Header)
		for name := range route.UpstreamRequest.Headers {
			if http.CanonicalHeaderKey(name) == reserved {
				return errors.New("upstream authentication header cannot be declared as an API request field")
			}
		}
		for _, binding := range route.Bindings {
			if strings.HasPrefix(binding.Target, "header.") && http.CanonicalHeaderKey(strings.TrimPrefix(binding.Target, "header.")) == reserved {
				return errors.New("upstream authentication header cannot be supplied by API bindings")
			}
		}
	}
	return nil
}
