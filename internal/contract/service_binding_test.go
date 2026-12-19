package contract

import "testing"

func TestBackendAuthenticationOwnsItsHeaderAndIdentityBindings(t *testing.T) {
	backend := Service{Authentication: ServiceAuthentication{Type: "api_key", Header: "X-Backend-Key"}, CallerIdentity: CallerIdentity{Type: "none"}}
	route := Route{Bindings: []Binding{{Target: "header.X-Public", Source: Source{Kind: "credential", Ref: "service_identity"}}}}
	if ValidateRouteService(route, backend) == nil {
		t.Fatal("unsigned caller identity was available to API binding")
	}
	backend.CallerIdentity.Type = "signed_jwt"
	if err := ValidateRouteService(route, backend); err != nil {
		t.Fatal(err)
	}
	route.Bindings = []Binding{{Target: "header.x-backend-key", Source: Source{Kind: "fixed"}}}
	if ValidateRouteService(route, backend) == nil {
		t.Fatal("API binding could override backend authentication")
	}
	route.Bindings = nil
	route.ServiceRequest.Headers = map[string]Parameter{"X-BACKEND-KEY": {}}
	if ValidateRouteService(route, backend) == nil {
		t.Fatal("public request could declare protected authentication field")
	}
}

func TestTaskOperationsRequireTrustedCallerIdentity(t *testing.T) {
	route := Route{Task: &TaskOperation{Family: "jobs", Role: "status"}}
	backend := Service{Authentication: ServiceAuthentication{Type: "bearer"}, CallerIdentity: CallerIdentity{Type: "none"}}
	if err := ValidateRouteService(route, backend); err == nil {
		t.Fatal("shared service authentication cannot identify the task owner")
	}
	backend.CallerIdentity.Type = "signed_jwt"
	if err := ValidateRouteService(route, backend); err != nil {
		t.Fatal(err)
	}
}
