package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func fixtureNodes(origin url.URL) *nodePool {
	return &nodePool{fail: 3, recover: 2, nodes: []*backendNode{{origin: origin, weight: 1, breaker: &circuit{threshold: 3}}}}
}

func anonymousProbeSpec() contract.Service {
	spec := fixtureService("")
	spec.Authentication.Type = "none"
	spec.CallerIdentity.Type = "none"
	return spec
}

func multiNodeSpec() contract.Service {
	spec := anonymousProbeSpec()
	spec.Nodes = []contract.ServiceNode{
		{Host: "a.test", Port: 8080, Weight: 3, Role: "primary"},
		{Host: "b.test", Port: 8080, Weight: 1, Role: "primary"},
		{Host: "disabled.test", Port: 8080, Weight: 1, Role: "disabled"},
		{Host: "backup.test", Port: 8080, Weight: 1, Role: "backup"},
	}
	spec.UnhealthyThreshold = 2
	return spec
}

func TestNodeSelection(t *testing.T) {
	spec := multiNodeSpec()
	for _, algo := range []string{"weighted_round_robin", "least_connections"} {
		spec.Balance = algo
		p := newNodePool(spec)
		counts := map[string]int{}
		for range 400 {
			sample := p.take(nil)
			counts[sample.node.origin.Hostname()]++
			sample.finish(circuitSuccess)
		}
		if counts["a.test"] != 300 || counts["b.test"] != 100 {
			t.Fatal(algo, counts)
		}
		if p.least {
			held := p.take(nil)
			defer held.finish(circuitIgnore)
			for range 50 {
				next := p.take(nil)
				if next.node == held.node {
					t.Fatal("busy node chosen over idle node")
				}
				next.finish(circuitSuccess)
			}
		}
	}
}

func TestNodeFailoverDrainsAndRecovers(t *testing.T) {
	p := newNodePool(multiNodeSpec())
	a, b, backup := p.nodes[0], p.nodes[1], p.nodes[2]
	held := p.take(nil)
	if held.node != a {
		t.Fatal("unexpected initial choice")
	}
	p.take(b).finish(circuitFailure)
	p.take(b).finish(circuitIgnore)
	p.recordProbe(a, 0, probeStatus{Code: "ok"})
	p.take(b).finish(circuitFailure)
	if !a.down || a.active != 1 {
		t.Fatal("passive ejection disturbed in-flight request")
	}
	p.recordProbe(b, 0, probeStatus{Code: "timeout"})
	p.take(nil).finish(circuitSuccess)
	p.recordProbe(b, 0, probeStatus{Code: "timeout"})
	sample := p.take(nil)
	if sample.node != backup {
		t.Fatal("backup not selected")
	}
	sample.finish(circuitSuccess)
	gateway := &Service{}
	gateway.release.Store(&releaseState{snapshot: &snapshot{services: map[string]*service{"test": {pool: p}}}})
	var output strings.Builder
	gateway.writeNodeMetrics(&output)
	if !strings.Contains(output.String(), "sonaops_gateway_services_on_backup 1") || strings.Contains(output.String(), "a.test") {
		t.Fatal(output.String())
	}
	p.recordProbe(backup, 0, probeStatus{Code: "timeout"})
	p.recordProbe(backup, 0, probeStatus{Code: "timeout"})
	if p.take(nil) != nil {
		t.Fatal("unavailable node admitted")
	}
	p.recordProbe(a, 0, probeStatus{Code: "ok"})
	p.recordProbe(a, 1, probeStatus{Code: "ok"})
	if !a.down {
		t.Fatal("stale probe counted toward recovery")
	}
	p.recordProbe(a, 1, probeStatus{Code: "timeout"})
	p.recordProbe(a, 1, probeStatus{Code: "ok"})
	if !a.down {
		t.Fatal("recovery requires consecutive successes")
	}
	p.recordProbe(a, 1, probeStatus{Code: "ok"})
	held.finish(circuitFailure)
	if a.active != 0 || a.passiveFailures != 0 || p.take(nil).node != a {
		t.Fatal("late completion changed recovered health")
	}
}

func TestPreviewChecksEveryEnabledNode(t *testing.T) {
	u, err := newService(multiNodeSpec(), fixturePolicy(t), contract.DefaultRuntimePolicy())
	if err != nil {
		t.Fatal(err)
	}
	defer u.closeIdle()
	u.pools.short.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Request-ID") == "" || r.Method != "HEAD" || r.URL.Path != "/health" {
			t.Error("invalid health probe")
		}
		code := 204
		if r.URL.Hostname() == "b.test" {
			code = 503
		}
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})
	result := (&Service{healthSlots: make(chan struct{}, 4)}).probeAll(t.Context(), u)
	if len(result.Results) != 3 || result.Code != "unexpected_status" || result.Status != 503 || result.Results[1].Host != "b.test" || result.Results[2].Host != "backup.test" {
		t.Fatal(result)
	}
}

func TestScheduledHealthRetiresWithSnapshot(t *testing.T) {
	spec := fixtureService("")
	spec.HealthPath = ""
	u, err := newService(spec, fixturePolicy(t), contract.DefaultRuntimePolicy())
	if err != nil {
		t.Fatal(err)
	}
	u.spec.HealthIntervalMS = 10
	u.spec.UnhealthyThreshold = 1
	u.pool.fail = 1
	started := make(chan struct{})
	stopped := make(chan struct{})
	count := 0
	u.pools.short.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		count++
		if count == 1 {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		close(started)
		<-r.Context().Done()
		close(stopped)
		return nil, context.Canceled
	})
	gateway := &Service{lifecycle: t.Context(), healthSlots: make(chan struct{}, 1)}
	release := &snapshot{services: map[string]*service{"test": u}}
	gateway.startHealthChecks(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("health check not scheduled")
	}
	if u.pool.take(nil) != nil {
		t.Fatal("503 at root did not eject node")
	}
	release.retire()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("check not cancelled")
	}
}

type probeCredentials struct {
	store.DBTX
	key        pgtype.UUID
	ciphertext []byte
}

func (p probeCredentials) QueryRow(context.Context, string, ...any) pgx.Row { return p }

func (p probeCredentials) Scan(dest ...any) error {
	*dest[0].(*pgtype.UUID) = p.key
	*dest[1].(*[]byte) = p.ciphertext
	return nil
}

func TestPreviewSignsEveryNodeIndependently(t *testing.T) {
	spec := multiNodeSpec()
	spec.ID = platform.UUID()
	spec.Authentication.Type = "signed_identity"
	spec.CallerIdentity.Type = "signed_jwt"
	u, err := newService(spec, fixturePolicy(t), contract.DefaultRuntimePolicy())
	if err != nil {
		t.Fatal(err)
	}
	defer u.closeIdle()
	key, _ := platform.ParseUUID(platform.UUID())
	master, secret := make([]byte, 32), make([]byte, 32)
	ciphertext, err := platform.SealServiceKey(master, spec.ID, key.String(), secret)
	if err != nil {
		t.Fatal(err)
	}
	gateway := &Service{healthSlots: make(chan struct{}, 2), masterKey: master, queries: store.New(probeCredentials{key: key, ciphertext: ciphertext})}
	seen := make(chan serviceIdentity, 3)
	u.pools.short.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		claims := serviceIdentity{}
		_, err := jwt.ParseWithClaims(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), &claims, func(*jwt.Token) (any, error) { return secret, nil }, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil || !claims.Test || claims.RequestID != r.Header.Get("X-Request-ID") {
			t.Error("unexpected probe identity")
		}
		seen <- claims
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	if result := gateway.probeAll(t.Context(), u); result.Code != "ok" || len(seen) != 3 {
		t.Fatal(result)
	}
	close(seen)
	ids := map[string]bool{"": true}
	for identity := range seen {
		if ids[identity.RequestID] || ids[identity.ID] {
			t.Fatal("probe reused a request or token identifier")
		}
		ids[identity.RequestID], ids[identity.ID] = true, true
	}
}

func TestUnrelatedReleasePreservesProbeDeadline(t *testing.T) {
	spec := anonymousProbeSpec()
	spec.HealthIntervalMS = 300000
	build := func() *snapshot {
		u, err := newService(spec, fixturePolicy(t), contract.DefaultRuntimePolicy())
		if err != nil {
			t.Fatal(err)
		}
		return &snapshot{services: map[string]*service{"fixture": u}}
	}
	old, candidate := build(), build()
	old.services["fixture"].pool.nodes[0].nextProbe = time.Now().Add(-time.Second)
	candidate.inheritCircuits(old)
	old.retire()
	defer candidate.retire()
	checked := make(chan struct{}, 1)
	candidate.services["fixture"].pools.short.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		checked <- struct{}{}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	gateway := &Service{lifecycle: t.Context(), healthSlots: make(chan struct{}, 1)}
	gateway.startHealthChecks(candidate)
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("handoff postponed overdue health check")
	}
}

func TestNodeRuntimeObservationsAndDrain(t *testing.T) {
	spec := multiNodeSpec()
	p := newNodePool(spec)
	u := &service{spec: spec, pool: p}
	view := u.runtime(time.Now())
	if view.Nodes[0].First != nil || view.Nodes[2].State != "disabled" || view.Nodes[3].State != "standby" {
		t.Fatal(view)
	}
	held := p.take(nil)
	a, b := p.nodes[0], p.nodes[1]
	p.recordProbe(a, 0, probeStatus{Code: "credential_unavailable"})
	for range 9 {
		p.recordProbe(a, 0, probeStatus{Code: "ok"})
	}
	for range 2 {
		p.recordProbe(a, 0, probeStatus{Code: "timeout"})
		p.take(a).finish(circuitFailure)
	}
	view = u.runtime(time.Now())
	row := view.Nodes[0]
	if row.First.Code != "credential_unavailable" || len(row.History) != 8 || row.History[7].Code != "timeout" || row.Active != 1 || row.State != "probe_failure" || view.Nodes[1].State != "passive_failure" || view.Nodes[3].State != "failover" {
		t.Fatal(view)
	}
	p.recordProbe(b, 1, probeStatus{Code: "ok"})
	p.recordProbe(b, 1, probeStatus{Code: "ok"})
	if u.runtime(time.Now()).Nodes[3].State != "standby" {
		t.Fatal("failover must end on recovery")
	}
	old := &snapshot{services: map[string]*service{"id": u}, inUse: 1}
	gateway := &Service{retired: []*snapshot{old, old}}
	next := newNodePool(spec)
	if drainingRequests("id", p, gateway.drainingSnapshots()) != 0 || drainingRequests("id", next, gateway.drainingSnapshots()) != 1 {
		t.Fatal("drain double-counted shared pool")
	}
	held.finish(circuitIgnore)
	if drainingRequests("id", next, gateway.drainingSnapshots()) != 0 {
		t.Fatal("drain leaked after completion")
	}
	old.release()
	if len(gateway.drainingSnapshots()) != 0 {
		t.Fatal("retired snapshot retained")
	}
}
