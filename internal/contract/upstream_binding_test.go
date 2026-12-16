package contract

import "testing"

func TestBackendAuthenticationOwnsItsHeaderAndIdentityBindings(t *testing.T) {
	backend := Upstream{Authentication: UpstreamAuthentication{Type: "api_key", Header: "X-Backend-Key"}, CallerIdentity: CallerIdentity{Type: "none"}}
	route := Route{Bindings: []Binding{{Target: "header.X-Public", Source: Source{Kind: "credential", Ref: "upstream_identity"}}}}
	if ValidateRouteUpstream(route, backend) == nil {
		t.Fatal("unsigned caller identity was available to API binding")
	}
	backend.CallerIdentity.Type = "signed_jwt"
	if err := ValidateRouteUpstream(route, backend); err != nil {
		t.Fatal(err)
	}
	route.Bindings = []Binding{{Target: "header.x-backend-key", Source: Source{Kind: "fixed"}}}
	if ValidateRouteUpstream(route, backend) == nil {
		t.Fatal("API binding could override backend authentication")
	}
	route.Bindings = nil
	route.UpstreamRequest.Headers = map[string]Parameter{"X-BACKEND-KEY": {}}
	if ValidateRouteUpstream(route, backend) == nil {
		t.Fatal("public request could declare protected authentication field")
	}
}
