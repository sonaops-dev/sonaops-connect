package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func wireRoute(t *testing.T) contract.Route {
	t.Helper()
	spec := contract.Route{ID: platform.UUID(), ProductID: platform.UUID(), Product: "Fixture product", GroupID: platform.UUID(), ServiceID: platform.UUID()}
	err := json.Unmarshal([]byte(`{
		"name":"Protocol mapping","request_mode":"transform","response_mode":"transform",
		"method":"POST","path":"/api/v1/fixture/{id}",
		"consumer_version":{"family_id":"fixture","version":"v1","state":"active"},
		"service_method":"PUT","service_path":"/target/{identifier}",
		"timeout_ms":1000,"rate_per_minute":60,
		"public_request":{"format":"json",
			"path":{"id":{"schema":{"type":"string"},"required":true}},
			"query":{"count":{"schema":{"type":"integer"},"required":true}},
			"headers":{"X-Api-Param-Name":{"schema":{"type":"string"},"required":true}},
			"body":{"type":"object","properties":{"ticket":{"type":"string"}},"required":["ticket"]},
			"body_required":true
		},
		"service_request":{"format":"json",
			"path":{"identifier":{"schema":{"type":"string"},"required":true}},
			"query":{"ticket":{"schema":{"type":"string"},"required":true}},
			"headers":{"X-Api-Param-Client":{"schema":{"type":"string"},"required":true}},
			"body":{"type":"object","properties":{"options":{"type":"object","properties":{"count":{"type":"integer"}},"required":["count"]}},"required":["options"]},
			"body_required":true
		},
		"bindings":[
			{"target":"path.identifier","source":{"kind":"public","ref":"path.id"}},
			{"target":"body.options.count","source":{"kind":"public","ref":"query.count"}},
			{"target":"query.ticket","source":{"kind":"public","ref":"body.ticket"}},
			{"target":"header.X-Api-Param-Client","source":{"kind":"public","ref":"header.X-Api-Param-Name"}}
		],
		"public_response":{"mode":"single","format":"json","status":200,"schema":{"type":"object","properties":{"value":{"type":"string"}},"required":["value"]},
			"mapping":{"properties":{"value":{"from":"result.safe"}}}},
		"outcome":{"success_statuses":[200],"errors":[
			{"service_status":409,"status":422,"code":"CONFLICT","message":"Request could not be applied"}
		]}
	}`), &spec)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestAPIControlSimulationUsesPlanAndRedactsCredential(t *testing.T) {
	route := wireRoute(t)
	route.ServiceRequest.Headers["X-Api-Param-Identity"] = contract.Parameter{Schema: contract.Schema{Type: "string"}}
	route.Bindings = append(route.Bindings, contract.Binding{
		Target: "header.X-Api-Param-Identity", Source: contract.Source{Kind: "credential", Ref: "service_identity"},
	})
	s := &Service{controlCIDR: netip.MustParsePrefix("192.0.2.1/32"), controlToken: "internal-only"}
	request := apiTest{
		Mode: "simulate", Route: route, Service: fixtureService(route.ServiceID), ActorID: platform.UUID(),
		Input: testInput{
			Path: map[string]string{"id": "42"}, Query: map[string][]string{"count": {"12"}},
			Headers: map[string][]string{"X-Api-Param-Name": {"mapped-client"}}, Body: json.RawMessage(`{"ticket":"test"}`),
		},
		Fixture: &fixtureResponse{Status: 200, Body: json.RawMessage(`{"result":{"safe":"yes","private":"never"}}`)},
	}

	send := func(peer, token string) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/internal/apis/test", strings.NewReader(string(data)))
		req.RemoteAddr = peer
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		s.ServeHTTP(recorder, req)
		return recorder
	}

	if status := send("192.0.2.2:8888", s.controlToken).Code; status != http.StatusNotFound {
		t.Fatalf("untrusted peer got %d", status)
	}
	if status := send("192.0.2.1:8888", "bad").Code; status != http.StatusNotFound {
		t.Fatalf("invalid token got %d", status)
	}
	response := send("192.0.2.1:8888", s.controlToken)
	if response.Code != http.StatusOK {
		t.Fatalf("could not simulate: %d %s", response.Code, response.Body)
	}
	var actual apiTestResult
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	if actual.Validation != nil || actual.Service == nil || actual.Service.Path != "/target/42" ||
		actual.Service.Query.Get("ticket") != "test" || actual.Service.Headers.Get("X-Api-Param-Client") != "mapped-client" ||
		actual.Service.Headers.Get("X-Api-Param-Identity") != hiddenCredential || actual.Service.Headers.Get("Authorization") != "" ||
		actual.Response == nil || actual.Response.Status != 200 ||
		response.Header().Get("X-Request-ID") != actual.RequestID {
		t.Fatalf("unexpected test result: %s", response.Body)
	}
	projected, _ := json.Marshal(actual.Response.Data)
	if string(projected) != `{"value":"yes"}` || strings.Contains(response.Body.String(), testCredential) {
		t.Fatalf("test revealed unprojected or sensitive data: %s", response.Body)
	}

	request.Fixture = &fixtureResponse{Status: 409}
	response = send("192.0.2.1:8888", s.controlToken)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `{"status":422,"code":"CONFLICT"`) {
		t.Fatalf("could not simulate service error: %d %s", response.Code, response.Body)
	}

	request.Mode, request.Fixture = "live", nil
	if status := send("192.0.2.1:8888", s.controlToken).Code; status != http.StatusBadRequest {
		t.Fatalf("unconfirmed live test got %d", status)
	}
}

func TestLiveTestIdentityDoesNotClaimApplication(t *testing.T) {
	service := &service{spec: fixtureService(platform.UUID())}
	actor, route, requestID := platform.UUID(), platform.UUID(), platform.UUID()
	key := signingKey{id: platform.UUID(), secret: make([]byte, 32)}
	raw, err := service.signIdentity(actor, "", route, requestID, true, key)
	if err != nil {
		t.Fatal(err)
	}
	var claims serviceIdentity
	_, err = jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		if token.Header["typ"] != "sonaops-service-test+jwt" {
			t.Error("admin test signature is indistinguishable from an application signature")
		}
		return key.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("sonaops-gateway"),
		jwt.WithAudience("fixture"), jwt.WithExpirationRequired())
	if err != nil || !claims.Test || claims.Subject != actor || claims.DeveloperID != "" ||
		claims.APIID != route || claims.RequestID != requestID {
		t.Fatalf("unexpected test identity: %+v, %v", claims, err)
	}
}

func TestAPIControlRejectsAuthenticationOwnedBindings(t *testing.T) {
	for _, endpoint := range []string{"/internal/apis/test", "/internal/apis/test/stream"} {
		for _, kind := range []string{"unsigned_identity", "authentication_header"} {
			t.Run(endpoint+"/"+kind, func(t *testing.T) {
				spec := wireRoute(t)
				backend := fixtureService(spec.ServiceID)
				backend.Authentication.Type = "none"
				backend.CallerIdentity.Type = "none"
				header := "X-Api-Param-Identity"
				source := contract.Source{Kind: "credential", Ref: "service_identity"}
				if kind == "authentication_header" {
					backend.Scheme = "https"
					backend.Authentication = contract.ServiceAuthentication{
						Type: "api_key", Header: "X-Backend-Key", ProfileID: platform.UUID(),
					}
					header = "X-Backend-Key"
					source = contract.Source{Kind: "fixed", Value: json.RawMessage(`"forged"`)}
				}
				spec.ServiceRequest.Headers[header] = contract.Parameter{Schema: contract.Schema{Type: "string"}}
				spec.Bindings = append(spec.Bindings, contract.Binding{Target: "header." + header, Source: source})
				payload := apiTest{
					Mode: "live", ConfirmLive: true, Route: spec, Service: backend, ActorID: platform.UUID(),
				}
				raw, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				request := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(raw)))
				request.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				service := &Service{}
				if strings.HasSuffix(endpoint, "/stream") {
					service.testAPIStream(response, request)
				} else {
					service.testAPI(response, request)
				}
				if response.Code != http.StatusUnprocessableEntity ||
					!strings.Contains(response.Body.String(), "authentication binding") {
					t.Fatalf("unsafe binding accepted: %d %s", response.Code, response.Body)
				}
			})
		}
	}
}
