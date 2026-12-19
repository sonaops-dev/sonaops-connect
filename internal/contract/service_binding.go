package contract

import (
	"errors"
	"net/http"
	"strings"
)

// ValidateRouteService checks the API contract against the selected service configuration.
// Credential material remains outside the authored request and expression data.
func ValidateRouteService(route Route, service Service) error {
	if route.WebSocketPolicy != nil && service.CallerIdentity.Type != "signed_jwt" {
		return errors.New("WebSocket requires signed_jwt caller identity for service message ownership checks")
	}
	if route.Task != nil && service.CallerIdentity.Type != "signed_jwt" {
		return errors.New("task APIs require signed_jwt caller identity for service ownership checks")
	}
	if route.StreamPolicy != nil && route.StreamPolicy.Resume == StreamResumeService && service.CallerIdentity.Type != "signed_jwt" {
		return errors.New("service cursor resume requires signed_jwt caller identity for cursor ownership checks")
	}
	var usesIdentity func(Source) bool
	usesIdentity = func(source Source) bool {
		if source.Kind == "credential" && source.Ref == "service_identity" {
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
		if service.CallerIdentity.Type == "none" && usesIdentity(binding.Source) {
			return errors.New("service_identity binding requires signed_jwt caller identity")
		}
	}
	if service.Authentication.Type == "api_key" {
		reserved := http.CanonicalHeaderKey(service.Authentication.Header)
		for name := range route.ServiceRequest.Headers {
			if http.CanonicalHeaderKey(name) == reserved {
				return errors.New("service authentication header cannot be declared as an API request field")
			}
		}
		for _, binding := range route.Bindings {
			if strings.HasPrefix(binding.Target, "header.") && http.CanonicalHeaderKey(strings.TrimPrefix(binding.Target, "header.")) == reserved {
				return errors.New("service authentication header cannot be supplied by API bindings")
			}
		}
	}
	return nil
}
