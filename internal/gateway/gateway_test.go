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
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
	"github.com/sonaops/sonaops-openapi/internal/platform/store"
)

func TestEmptyReleaseReturnsEnvelope(t *testing.T) {
	release, err := compileSnapshot(0, 0, nil, egressPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	gateway := &Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	gateway.release.Store(release)
	request := httptest.NewRequest(http.MethodGet, "/openapi/missing", nil)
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

func TestMappingAndUpstreamIdentity(t *testing.T) {
	key := make([]byte, 32)
	application := platform.UUID()
	developer := platform.UUID()
	id := platform.UUID()
	keyID := platform.UUID()
	spec := contract.Route{
		ID: id, Name: "Protocol mapping", GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		Method: "POST", Path: "/openapi/fixture/{id}", UpstreamMethod: "PUT", UpstreamPath: "/target/{identifier}",
		TimeoutMS: 1000, RatePerMinute: 60,
		Request: []contract.Field{
			{From: "path.id", To: "path.identifier", Required: true},
			{From: "query.count", To: "body.options.count", Type: "integer", Required: true},
			{From: "body.ticket", To: "query.ticket", Type: "string"},
		},
		Response: []contract.Field{{From: "result.safe", To: "value"}},
		Errors:   []contract.ErrorRule{{UpstreamStatus: 409, Status: 422, Code: "CONFLICT", Message: "Request could not be applied"}},
	}
	requestID := platform.UUID()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/target/é" || r.URL.Query().Get("ticket") != "mapped" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("X-Applicant") != "" || r.Header.Get("X-Request-ID") != requestID {
			t.Error("unexpected upstream request metadata")
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		var claims upstreamIdentity
		_, err := jwt.ParseWithClaims(token, &claims, func(token *jwt.Token) (any, error) {
			if token.Header["kid"] != keyID || token.Header["typ"] != "sonaops-upstream+jwt" {
				t.Error("unexpected signed upstream identity metadata")
			}
			return key, nil
		},
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("sonaops-gateway"),
			jwt.WithAudience("fixture"), jwt.WithExpirationRequired())
		if err != nil || claims.Subject != application || claims.DeveloperID != developer || claims.APIID != id || claims.RequestID != requestID {
			t.Error("invalid signed upstream identity")
		}
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != `{"options":{"count":12}}` {
			t.Errorf("unexpected mapped body: %s", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"result":{"safe":"yes","internal":"hidden"},"private":"hidden"}`)
	}))
	defer upstream.Close()
	raw, err := contract.EncodeSnapshot(contract.Snapshot{
		Routes: []contract.Route{spec}, Upstreams: []contract.Upstream{fixtureUpstream(spec.UpstreamID)},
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
	transport := release.upstreams[spec.UpstreamID]
	origin, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport.origin = *origin
	transport.http.Transport = upstream.Client().Transport
	request := httptest.NewRequest(http.MethodPost, "/openapi/fixture/%C3%A9?count=12&arbitrary=never", strings.NewReader(`{"ticket":"mapped","arbitrary":"never"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer malicious")
	request.Header.Set("Cookie", "session=malicious")
	request.Header.Set("X-Applicant", "malicious")
	matched, fields := release.match(request)
	if matched == nil {
		t.Fatal("route did not match")
	}
	mapped, input := mapRequest(httptest.NewRecorder(), request, fields, matched.spec.Request)
	if input != nil {
		t.Fatalf("mapping rejected: %+v", input)
	}
	output := matched.send(context.Background(), mapped, contract.ApplicationClaims{
		DeveloperID: developer, RegisteredClaims: jwt.RegisteredClaims{Subject: application},
	}, requestID, signingKey{id: keyID, secret: key})
	data, _ := json.Marshal(output.data)
	if output.status != 200 || string(data) != `{"value":"yes"}` {
		t.Fatalf("unexpected upstream result: %+v", output)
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
	claims := contract.ApplicationClaims{
		DeveloperID: platform.UUID(), Credential: platform.UUID(),
		RegisteredClaims: jwt.RegisteredClaims{Issuer: auth.URL, Subject: platform.UUID(),
			Audience: jwt.ClaimStrings{contract.ApplicationAudience}, ID: platform.UUID(),
			IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute))},
	}
	for _, tc := range []struct {
		name     string
		kind     string
		audience string
		valid    bool
	}{
		{"application", contract.ApplicationType, contract.ApplicationAudience, true},
		{"identity", "JWT", contract.ApplicationAudience, false},
		{"audience", contract.ApplicationType, "other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims.Audience = jwt.ClaimStrings{tc.audience}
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
		c.record(epoch, at, true)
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
	c.record(epoch, later, false)
	if _, admitted := c.allow(later); !admitted {
		t.Fatal("successful probe did not close circuit")
	}
}

func fixtureUpstream(id string) contract.Upstream {
	return contract.Upstream{
		ID: id, Name: "Fixture", Identifier: "fixture", Scheme: "http", Host: "fixture", Port: 8080,
		AllowCIDRs: []string{"198.51.100.4/32"}, TimeoutMS: 1000, HealthPath: "/health",
		BreakerFailures: 5, BreakerCooldownMS: 15000,
	}
}

func fixturePolicy(t *testing.T) egressPolicy {
	t.Helper()
	policy, err := newEgressPolicy(EgressConfig{
		AllowedCIDRs: "198.51.100.0/24", DeniedCIDRs: "198.51.100.128/25", AllowedPorts: "8080", AllowHTTP: true,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestReleaseKeepsPreviousRoutesOnInvalidCandidate(t *testing.T) {
	s := &Service{egress: fixturePolicy(t), logger: &callLogger{queue: make(chan callRecord, 1)}}
	spec := contract.Route{ID: platform.UUID(), GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		Name: "Prior", Method: "GET", Path: "/openapi/fixture",
		UpstreamMethod: "GET", UpstreamPath: "/", TimeoutMS: 100, RatePerMinute: 60}
	current, err := contract.EncodeSnapshot(contract.Snapshot{
		Routes: []contract.Route{spec}, Upstreams: []contract.Upstream{fixtureUpstream(spec.UpstreamID)},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := func(generation, id int64, raw []byte) store.ActiveVersionRow {
		return store.ActiveVersionRow{Generation: generation, VersionID: pgtype.Int8{Int64: id, Valid: true}, Snapshot: raw}
	}
	if err := s.applyRelease(row(2, 8, current)); err != nil || s.release.Load().schema != contract.SnapshotSchemaVersion {
		t.Fatalf("could not load current release: %v", err)
	}
	loaded := s.release.Load()
	corrupt := []byte(strings.Replace(string(current), "Prior", "Corrupt", 1))
	if err := s.applyRelease(row(3, 9, corrupt)); err == nil || s.release.Load() != loaded {
		t.Fatalf("incorrect release after rejected candidate: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/openapi/fixture", nil)
	activeRoute, _ := s.release.Load().match(request)
	if activeRoute == nil || activeRoute.spec.Name != "Prior" {
		t.Fatal("previous release is no longer serving routes")
	}
	if s.status.Generation != 2 || s.status.AttemptedGeneration != 3 || s.status.Error == "" {
		t.Fatalf("unexpected load status: %+v", s.status)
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
