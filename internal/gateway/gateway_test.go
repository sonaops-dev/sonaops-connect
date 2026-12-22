package gateway

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func TestEmptyReleaseReturnsEnvelope(t *testing.T) {
	release, err := compileSnapshot(0, 0, nil, egressPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	gateway := &Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	gateway.release.Store(&releaseState{snapshot: release})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil)
	request.Header.Set("X-Request-ID", "untrusted")
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, request)
	var body contract.Envelope
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != 404 || body.Code != "API_NOT_FOUND" || body.RequestID != response.Header().Get("X-Request-ID") ||
		!platform.IsUUID(body.RequestID) || body.Data != nil || body.Timestamp.Location() != time.UTC {
		t.Fatalf("invalid response: %d %+v", response.Code, body)
	}
	if entry := <-gateway.logger.queue; entry.status != 404 || entry.requestID != body.RequestID || entry.appID != "" {
		t.Fatalf("unexpected audit record: %+v", entry)
	}
}

func TestMappingAndServiceIdentity(t *testing.T) {
	key := make([]byte, 32)
	application := platform.UUID()
	developer := platform.UUID()
	id := platform.UUID()
	keyID := platform.UUID()
	spec := wireRoute(t)
	spec.ID = id
	requestID := platform.UUID()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/target/é" || r.URL.Query().Get("ticket") != "mapped" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("X-Applicant") != "" || r.Header.Get("X-Request-ID") != requestID ||
			r.Header.Get("X-Api-Param-Client") != "mapped-client" {
			t.Error("unexpected service request metadata")
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		var claims serviceIdentity
		_, err := jwt.ParseWithClaims(token, &claims, func(token *jwt.Token) (any, error) {
			if token.Header["kid"] != keyID || token.Header["typ"] != "sonaops-service+jwt" {
				t.Error("unexpected signed service identity metadata")
			}
			return key, nil
		},
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("sonaops-gateway"),
			jwt.WithAudience("fixture"), jwt.WithExpirationRequired())
		if err != nil || claims.Subject != application || claims.DeveloperID != developer || claims.APIID != id || claims.RequestID != requestID {
			t.Error("invalid signed service identity")
		}
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != `{"options":{"count":12}}` {
			t.Errorf("unexpected mapped body: %s", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"result":{"safe":"service reflected %s","internal":"hidden"},"private":"hidden"}`, token)
	}))
	defer service.Close()
	raw, err := contract.EncodeSnapshot(contract.Snapshot{
		Policy: contract.DefaultRuntimePolicy(), Routes: []contract.Route{spec}, Services: []contract.Service{fixtureService(spec.ServiceID)},
	})
	if err != nil {
		t.Fatal(err)
	}
	release, err := compileSnapshot(5, 8, raw, fixturePolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	// The wire-mapping test supplies its own in-process transport. Production
	// policy is covered separately and permanently rejects loopback addresses.
	transport := release.services[spec.ServiceID]
	origin, err := url.Parse(service.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport.pool.nodes[0].origin = *origin
	transport.pools.short.Transport = service.Client().Transport
	request := httptest.NewRequest(http.MethodPost, "/api/v1/fixture/%C3%A9?count=12", strings.NewReader(`{"ticket":"mapped"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer malicious")
	request.Header.Set("Cookie", "session=malicious")
	request.Header.Set("X-Applicant", "malicious")
	request.Header.Set("X-Api-Param-Name", "mapped-client")
	matched, fields := release.match(request)
	if matched == nil {
		t.Fatal("route did not match")
	}
	input, inputErr := readRequest(httptest.NewRecorder(), request, fields, false)
	if inputErr != nil {
		t.Fatalf("could not parse request: %+v", inputErr)
	}
	mapped, err := matched.plan.Build(input, contract.Invocation{})
	if err != nil {
		t.Fatalf("mapping rejected: %v", err)
	}
	token, err := matched.service.signIdentity(application, developer, id, requestID, false, signingKey{id: keyID, secret: key})
	if err != nil {
		t.Fatal(err)
	}
	output := matched.send(context.Background(), mapped, requestID, token)
	data, _ := json.Marshal(output.Data)
	if output.Status != 200 || string(data) != `{"value":"service reflected [redacted]"}` || strings.Contains(string(data), token) {
		t.Fatalf("unexpected service result: %+v", output)
	}

}

func TestApplicationVerifierSeparatesTokenKinds(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		platform.JSON(w, 200, contract.JWKS{Keys: []contract.JWK{{
			KeyID: "active", Kty: "OKP", Use: "sig", Alg: "EdDSA", Curve: "Ed25519",
			X: base64.RawURLEncoding.EncodeToString(public),
		}}})
	}))
	defer auth.Close()
	v, err := newVerifier(auth.URL, auth.URL+"/.well-known/jwks.json")
	if err != nil {
		t.Fatal(err)
	}
	issued := time.Now().Truncate(time.Second)
	claims := contract.ApplicationClaims{
		DeveloperID: platform.UUID(), Credential: platform.UUID(),
		RegisteredClaims: jwt.RegisteredClaims{Issuer: auth.URL, Subject: platform.UUID(),
			Audience: jwt.ClaimStrings{contract.ApplicationAudience}, ID: platform.UUID(),
			IssuedAt: jwt.NewNumericDate(issued)},
	}
	for _, tc := range []struct {
		name     string
		kind     string
		audience string
		lifetime time.Duration
		valid    bool
	}{
		{"application", contract.ApplicationType, contract.ApplicationAudience, 5 * time.Minute, true},
		{"maximum application lifetime", contract.ApplicationType, contract.ApplicationAudience, 15 * time.Minute, true},
		{"excessive application lifetime", contract.ApplicationType, contract.ApplicationAudience, 15*time.Minute + time.Second, false},
		{"identity", "JWT", contract.ApplicationAudience, 5 * time.Minute, false},
		{"audience", contract.ApplicationType, "other", 5 * time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims.Audience = jwt.ClaimStrings{tc.audience}
			claims.ExpiresAt = jwt.NewNumericDate(issued.Add(tc.lifetime))
			token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
			token.Header["kid"], token.Header["typ"] = "active", tc.kind
			raw, err := token.SignedString(private)
			if err != nil {
				t.Fatal(err)
			}
			result, err := v.verify(context.Background(), raw)
			if (err == nil) != tc.valid || (tc.valid && result.Subject != claims.Subject) {
				t.Fatalf("unexpected verification result: %v", err)
			}
		})
	}
}

func TestCircuitRecoversAfterSuccessfulProbe(t *testing.T) {
	c := circuit{threshold: 5, cooldown: 15 * time.Second}
	at := time.Now()
	for i := 0; i < 5; i++ {
		epoch, admitted := c.allow(at)
		if !admitted {
			t.Fatal("circuit opened early")
		}
		c.record(epoch, at, circuitFailure)
	}
	if _, admitted := c.allow(at); admitted {
		t.Fatal("open circuit admitted a request")
	}
	later := at.Add(15 * time.Second)
	epoch, admitted := c.allow(later)
	if !admitted {
		t.Fatal("probe was refused")
	}
	if _, admitted := c.allow(later); admitted {
		t.Fatal("simultaneous probe was admitted")
	}
	c.record(epoch, later, circuitSuccess)
	if _, admitted := c.allow(later); !admitted {
		t.Fatal("successful probe did not close circuit")
	}
}

func fixtureService(id string) contract.Service {
	return contract.Service{Authentication: contract.ServiceAuthentication{Type: "signed_identity"}, CallerIdentity: contract.CallerIdentity{Type: "signed_jwt"}, Revision: "r1",
		ID: id, Identifier: "fixture", Scheme: "http", Nodes: []contract.ServiceNode{{Host: "fixture", Port: 8080, Weight: 1, Role: "primary"}}, Balance: "weighted_round_robin", HealthIntervalMS: 10000, HealthTimeoutMS: 2000, UnhealthyThreshold: 3, HealthyThreshold: 2,
		AllowCIDRs: []string{"198.51.100.4/32"}, Governance: &contract.GovernanceLimits{TimeoutMS: 1000}, HealthPath: "/health",
		BreakerFailures: 5, BreakerCooldownMS: 15000,
	}
}

func fixturePolicy(t *testing.T) egressPolicy {
	t.Helper()
	policy, err := newEgressPolicy([]string{"198.51.100.128/25"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestReleaseKeepsPreviousRoutesOnInvalidCandidate(t *testing.T) {
	s := &Service{lifecycle: t.Context(), egress: fixturePolicy(t), logger: &callLogger{queue: make(chan callRecord, 1)}}
	spec := contract.Route{RequestMode: "transform", ResponseMode: "transform", ID: platform.UUID(), ProductID: platform.UUID(), Product: "Fixture product", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		Name: "Prior", Method: "GET", Path: "/api/v1/fixture",
		ConsumerVersion: &contract.ConsumerVersion{FamilyID: "fixture", Version: "v1", State: contract.ConsumerActive},
		ServiceMethod:   "GET", ServicePath: "/", TimeoutMS: 100, RatePerMinute: 60,
		PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 200}, PublicRequest: contract.RequestSpec{Format: "none"}, ServiceRequest: contract.RequestSpec{Format: "none"}, Outcome: contract.Outcome{SuccessStatuses: []int{200}}}
	current, err := contract.EncodeSnapshot(contract.Snapshot{
		Policy: contract.DefaultRuntimePolicy(), Routes: []contract.Route{spec}, Services: []contract.Service{fixtureService(spec.ServiceID)},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := func(generation, id int64, raw []byte) store.ActiveVersionRow {
		return store.ActiveVersionRow{Generation: generation, VersionID: pgtype.Int8{Int64: id, Valid: true}, Snapshot: raw}
	}
	if err := applyTestRelease(s, row(2, 8, current)); err != nil || s.releaseState().snapshot.schema != contract.SnapshotSchemaVersion {
		t.Fatalf("could not load current release: %v", err)
	}
	loaded := s.releaseState().snapshot
	corrupt := []byte(strings.Replace(string(current), "Prior", "Corrupt", 1))
	if err := applyTestRelease(s, row(3, 9, corrupt)); err == nil || s.releaseState().snapshot != loaded {
		t.Fatalf("incorrect release after rejected candidate: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/fixture", nil)
	activeRoute, _ := s.releaseState().snapshot.match(request)
	if activeRoute == nil || activeRoute.spec.Name != "Prior" {
		t.Fatal("previous release is no longer serving routes")
	}
	if s.releaseState().generation() != 2 || s.releaseState().desiredGeneration != 3 || s.releaseState().loadError == "" {
		t.Fatalf("unexpected load status: %+v", s.releaseState().status(s.instanceID))
	}
	metrics := httptest.NewRecorder()
	s.writeMetrics(metrics)
	for _, line := range []string{
		"sonaops_gateway_release_version 8\n",
		"sonaops_gateway_release_generation 2\n",
		fmt.Sprintf("sonaops_gateway_release_schema_version %d\n", contract.SnapshotSchemaVersion),
		"sonaops_gateway_release_load_failures_total 1\n",
	} {
		if !strings.Contains(metrics.Body.String(), line) {
			t.Errorf("missing metric %q", line)
		}
	}
}

func TestReleaseAppliesPolicyDefaultsAndPreservesExplicitValues(t *testing.T) {
	service := &Service{lifecycle: t.Context(), egress: fixturePolicy(t)}
	target := fixtureService(platform.UUID())
	target.Governance, target.BreakerFailures, target.BreakerCooldownMS = nil, 0, 0
	inherited := contract.Route{RequestMode: "transform", ResponseMode: "transform", ID: platform.UUID(), ProductID: platform.UUID(), Product: "Fixture product", GroupID: platform.UUID(), ServiceID: target.ID,
		Name: "Inherited", Method: "GET", Path: "/api/v1/inherited", ServiceMethod: "GET", ServicePath: "/",
		ConsumerVersion: &contract.ConsumerVersion{FamilyID: "inherited", Version: "v1", State: contract.ConsumerActive},
		PublicResponse:  contract.ResponseSpec{Mode: "single", Format: "json", Status: 200}, PublicRequest: contract.RequestSpec{Format: "none"}, ServiceRequest: contract.RequestSpec{Format: "none"}, Outcome: contract.Outcome{SuccessStatuses: []int{200}}}
	custom := inherited
	custom.ID, custom.Name, custom.Path = platform.UUID(), "Custom", "/api/v1/custom"
	custom.ConsumerVersion = &contract.ConsumerVersion{FamilyID: "custom", Version: "v1", State: contract.ConsumerActive}
	custom.TimeoutMS, custom.RatePerMinute = 500, 12

	for generation, rate := range []int{3, 17} {
		defaults := contract.DefaultRuntimePolicy()
		defaults.DefaultTimeoutMS, defaults.DefaultRatePerMinute = 6000, rate
		defaults.DefaultBreakerFailures, defaults.DefaultBreakerCooldownMS = 7, 8000
		raw, err := contract.EncodeSnapshot(contract.Snapshot{
			Policy: defaults, Routes: []contract.Route{inherited, custom}, Services: []contract.Service{target},
		})
		if err != nil {
			t.Fatal(err)
		}
		id := int64(generation + 1)
		row := store.ActiveVersionRow{Generation: id, VersionID: pgtype.Int8{Int64: id, Valid: true}, Snapshot: raw}
		if err := applyTestRelease(service, row); err != nil {
			t.Fatal(err)
		}
		compiled := service.releaseState().snapshot
		for _, test := range []struct {
			path    string
			timeout int
			rate    int
		}{
			{inherited.Path, defaults.DefaultTimeoutMS, rate},
			{custom.Path, custom.TimeoutMS, custom.RatePerMinute},
		} {
			matched, _ := compiled.match(httptest.NewRequest(http.MethodGet, test.path, nil))
			if matched == nil || matched.spec.TimeoutMS != test.timeout || matched.spec.RatePerMinute != test.rate {
				t.Fatalf("effective route settings did not match %+v", test)
			}
			if u := matched.service; u.pool.nodes[0].breaker.threshold != defaults.DefaultBreakerFailures ||
				u.pool.nodes[0].breaker.cooldown != time.Duration(defaults.DefaultBreakerCooldownMS)*time.Millisecond {
				t.Fatalf("effective service settings did not follow policy %+v", defaults)
			}
		}
	}
}

func TestReleasePreservesCircuitForUnchangedService(t *testing.T) {
	s := &Service{lifecycle: t.Context(), egress: fixturePolicy(t)}
	target := fixtureService(platform.UUID())
	target.BreakerFailures = 1

	apply := func(config contract.Service, generation int64, defaults contract.RuntimePolicy) *snapshot {
		t.Helper()
		raw, err := contract.EncodeSnapshot(contract.Snapshot{Policy: defaults, Services: []contract.Service{config}})
		if err != nil {
			t.Fatal(err)
		}
		row := store.ActiveVersionRow{Generation: generation, VersionID: pgtype.Int8{Int64: generation, Valid: true}, Snapshot: raw}
		if err := applyTestRelease(s, row); err != nil {
			t.Fatal(err)
		}
		return s.releaseState().snapshot
	}
	policy := contract.DefaultRuntimePolicy()
	first := apply(target, 1, policy)
	defer func() { s.releaseState().snapshot.retire() }()
	if !first.acquire() {
		t.Fatal("could not acquire first snapshot")
	}
	prior := first.services[target.ID]
	now := time.Now()
	epoch, admitted := prior.pool.nodes[0].breaker.allow(now)
	if !admitted {
		t.Fatal("fresh circuit rejected request")
	}
	prior.pool.nodes[0].breaker.record(epoch, now, circuitFailure)
	policy.DefaultRatePerMinute++
	second := apply(target, 2, policy)
	next := second.services[target.ID]
	if next.pool.nodes[0].breaker != prior.pool.nodes[0].breaker || next.pools.short == prior.pools.short || next.pools.continuous == prior.pools.continuous {
		t.Fatal("unrelated publication replaced the circuit or reused the transport")
	}
	first.release()
	if _, admitted = next.pool.nodes[0].breaker.allow(now); admitted {
		t.Fatal("closing the retired snapshot cleared the open circuit")
	}
	target.Revision = "r2"
	target.Nodes[0].Host = "another-fixture"
	third := apply(target, 3, policy)
	if third.services[target.ID].pool.nodes[0].breaker == next.pool.nodes[0].breaker {
		t.Fatal("changed service inherited the prior circuit")
	}
}
