package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type resolverResponses map[string][]netip.Addr

func (stub resolverResponses) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return stub[host], nil
}

func TestEgressAllowsBusinessAddressesWithoutCIDRs(t *testing.T) {
	policy := fixturePolicy(t)
	for _, address := range []string{"10.20.30.4", "172.20.10.4", "192.168.20.4", "198.51.100.4", "fd40:2625::2", "2001:db8:1::2"} {
		t.Run(address, func(t *testing.T) {
			spec := fixtureUpstream("")
			spec.Nodes[0].Host = address
			spec.Nodes[0].Port = 11383
			spec.AllowCIDRs = nil
			if _, err := newUpstream(spec, policy, contract.DefaultRuntimePolicy()); err != nil {
				t.Fatalf("business destination was restricted: %v", err)
			}
			spec.AllowCIDRs = []string{"192.0.2.0/24"}
			if _, err := newUpstream(spec, policy, contract.DefaultRuntimePolicy()); !errors.Is(err, errEgressDenied) {
				t.Fatalf("restricted destination was admitted: %v", err)
			}
		})
	}
}

func TestEgressRejectsProtectedAndMixedDNSAnswers(t *testing.T) {
	policy, err := newEgressPolicy([]string{"198.51.100.128/25"}, []string{"metadata"}, []string{"db.example"})
	if err != nil {
		t.Fatal(err)
	}
	var unrestricted []netip.Prefix
	approved := netip.MustParseAddr("198.51.100.4")
	infrastructure := netip.MustParseAddr("198.51.100.8")
	blocked := []string{"127.0.0.1", "::1", "0.0.0.0", "::ffff:127.0.0.1", "169.254.169.254", "fd00:ec2::254",
		"100.100.100.200", "168.63.129.16", "198.51.100.155", "198.51.100.8"}
	for _, invalid := range blocked {
		t.Run(invalid, func(t *testing.T) {
			resolver := resolverResponses{
				"fixture.example": {approved, netip.MustParseAddr(invalid)},
				"db.example":      {infrastructure},
			}
			if _, err := policy.resolve(context.Background(), resolver, "fixture.example", unrestricted); !errors.Is(err, errEgressDenied) {
				t.Fatalf("mixed DNS answer should be denied: %v", err)
			}
		})
	}
	resolver := resolverResponses{"fixture.example": {approved}, "db.example": {infrastructure}}
	addresses, err := policy.resolve(context.Background(), resolver, "fixture.example", unrestricted)
	if err != nil || len(addresses) != 1 || addresses[0] != approved {
		t.Fatalf("approved DNS answer was refused: %v", err)
	}
}

func TestControlAuthenticationAndProbeRedaction(t *testing.T) {
	policy := fixturePolicy(t)
	service := &Service{
		egress: policy, controlToken: strings.Repeat("a", 64), controlCIDR: netip.MustParsePrefix("127.0.0.1/32"), probes: make(chan struct{}, 1),
		status: controlStatus{InstanceID: "gateway-fixture"},
	}
	request := func(method, path, auth, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", auth)
		r.RemoteAddr = "127.0.0.1:54321"
		w := httptest.NewRecorder()
		service.ServeHTTP(w, r)
		return w
	}
	for _, auth := range []string{"", service.controlToken, "Bearer invalid"} {
		result := request(http.MethodGet, "/internal/upstreams/status", auth, "")
		if result.Code != http.StatusNotFound || strings.Contains(result.Body.String(), "gateway-fixture") {
			t.Fatalf("unauthenticated control request returned %d %q", result.Code, result.Body.String())
		}
	}
	token := "Bearer " + service.controlToken
	untrusted := httptest.NewRequest(http.MethodGet, "/internal/upstreams/status", nil)
	untrusted.RemoteAddr = "198.51.100.10:54321"
	untrusted.Header.Set("Authorization", token)
	untrusted.Header.Set("X-Real-IP", "127.0.0.1")
	w := httptest.NewRecorder()
	service.ServeHTTP(w, untrusted)
	if w.Code != http.StatusNotFound {
		t.Fatalf("untrusted control peer returned %d", w.Code)
	}
	result := request(http.MethodGet, "/internal/upstreams/status", token, "")
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "gateway-fixture") {
		t.Fatalf("authenticated control request returned %d %q", result.Code, result.Body.String())
	}
	spec := fixtureUpstream("")
	spec.Nodes[0].Host = "127.0.0.1"
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	result = request(http.MethodPost, "/internal/upstreams/probe", token, string(raw))
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "egress_denied") ||
		strings.Contains(result.Body.String(), spec.Nodes[0].Host) {
		t.Fatalf("unexpected probe result %d %q", result.Code, result.Body.String())
	}

}

func TestProbeUsesHeadAndRefusesRedirect(t *testing.T) {
	redirected := make(chan struct{}, 1)
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer moved.Close()
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.URL.Path != "/health" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("probe sent unexpected request data")
		}
		http.Redirect(w, r, moved.URL, http.StatusTemporaryRedirect)
	}))
	defer health.Close()

	u, err := newUpstream(anonymousProbeSpec(), fixturePolicy(t), contract.DefaultRuntimePolicy())
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(health.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Supply the fixture transport independently of the production network guard.
	u.pool.nodes[0].origin = *origin
	u.pools.short.Transport = health.Client().Transport
	result := (&Service{healthSlots: make(chan struct{}, 4)}).probeAll(context.Background(), u)
	if result.Status != http.StatusTemporaryRedirect || result.Code != "unexpected_status" {
		t.Fatalf("unexpected probe result: %+v", result)
	}
	select {
	case <-redirected:
		t.Fatal("probe followed the redirect")
	default:
	}
}

func TestProbeDefaultsToRootConnectivityCheck(t *testing.T) {
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.URL.Path != "/" {
			t.Error("default probe must send HEAD to /")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer health.Close()
	spec := fixtureUpstream("")
	spec.HealthPath = ""
	u, err := newUpstream(spec, fixturePolicy(t), contract.DefaultRuntimePolicy())
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(health.URL)
	if err != nil {
		t.Fatal(err)
	}
	u.pool.nodes[0].origin = *origin
	u.pools.short.Transport = health.Client().Transport
	result := (&Service{healthSlots: make(chan struct{}, 4)}).probeAll(context.Background(), u)
	if result.Status != http.StatusNotFound || result.Code != "ok" {
		t.Fatalf("unexpected probe result: %+v", result)
	}
}

func TestInternalServiceDNSOutageDoesNotBlockIndependentUpstream(t *testing.T) {
	policy, err := newEgressPolicy([]string{"10.240.0.0/16"}, []string{"auth", "postgres", "redis"}, []string{"auth", "postgres", "redis", "identity.example"})
	if err != nil {
		t.Fatal(err)
	}
	resolver := resolverResponses{"business.example": {netip.MustParseAddr("198.51.100.4")}, "identity.example": {netip.MustParseAddr("198.51.100.8")}}
	if _, err := policy.resolve(context.Background(), resolver, "business.example", nil); err != nil {
		t.Fatalf("independent business destination blocked by internal DNS outage: %v", err)
	}
	for _, name := range []string{"auth", "postgres", "redis"} {
		if _, err := policy.upstreamCIDRs(contract.Upstream{Nodes: []contract.UpstreamNode{{Host: name}}}); !errors.Is(err, errEgressDenied) {
			t.Fatalf("internal name allowed: %s", name)
		}
	}
	resolver["business.example"] = []netip.Addr{netip.MustParseAddr("10.240.1.5")}
	if _, err := policy.resolve(context.Background(), resolver, "business.example", nil); !errors.Is(err, errEgressDenied) {
		t.Fatal("internal address alias escaped protection")
	}
	resolver["business.example"] = []netip.Addr{netip.MustParseAddr("198.51.100.8")}
	if _, err := policy.resolve(context.Background(), resolver, "business.example", nil); !errors.Is(err, errEgressDenied) {
		t.Fatal("public identity endpoint alias escaped protection")
	}
	delete(resolver, "identity.example")
	if _, err := policy.resolve(context.Background(), resolver, "business.example", nil); !errors.Is(err, errResolve) {
		t.Fatal("unresolved external identity endpoint was not rejected")
	}
}

func TestContinuousPoolDoesNotStarveShortRequests(t *testing.T) {
	policy := contract.DefaultRuntimePolicy()
	policy.MaxStreamsPerUpstream = 3
	policy.MaxStreamsPerInstance = 1
	target, err := newUpstream(fixtureUpstream(""), fixturePolicy(t), policy)
	if err != nil {
		t.Fatal(err)
	}
	defer target.closeIdle()
	streams := target.pools.continuous.Transport.(*http.Transport)
	short := target.pools.short.Transport.(*http.Transport)
	if streams == short || streams.MaxConnsPerHost != 1 || short.MaxConnsPerHost != 64 {
		t.Fatal("expected independent per-host connection limits")
	}
	sse := streamFixture(t, "subscription", func(http.ResponseWriter, *http.Request) { t.Error("wrong target") })
	transfer := rawTarget(t, func(http.ResponseWriter, *http.Request) { t.Error("wrong target") }, true)
	if target.pools.client(sse.plan) != target.pools.continuous || target.pools.client(transfer.plan) != target.pools.continuous {
		t.Fatal("continuous traffic selected the short-request pool")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hold" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	// Use the local test server only after checking the production pool settings.
	streams.DialContext = nil
	short.DialContext = nil
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	get := func(client *http.Client, path string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	held := get(target.pools.client(sse.plan), "/hold")
	defer held.Body.Close()
	response := get(target.pools.client(nil), "/probe")
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatal(response.StatusCode)
	}
}
