package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestTimelineMeasuresOnlyEnteredPhases(t *testing.T) {
	start := time.Now()
	clock := timeline{start: start}
	clock.advance(phaseAuthentication, start)
	clock.advance(phaseAdmission, start)
	clock.advance(phaseIdle, start.Add(4*time.Microsecond))
	clock.advance(phaseAdmission, start.Add(time.Second))
	clock.advance(phaseIdle, start.Add(time.Second+7*time.Microsecond))
	timing := clock.finish(interval{})
	if timing.Authentication == nil || *timing.Authentication != 0 || timing.Authorization != nil ||
		timing.Admission == nil || *timing.Admission != 11 || timing.DownstreamWrite != nil {
		t.Fatalf("unexpected timing %+v", timing)
	}
}

func TestAttemptSealsLateCallbacks(t *testing.T) {
	start := time.Now()
	a := attemptTrace{start: start}
	a.first(start.Add(500 * time.Nanosecond))
	a.first(start.Add(time.Millisecond))
	result := a.seal(nil, start.Add(2*time.Millisecond))
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			a.gotConn(httptrace.GotConnInfo{Reused: true})
			a.first(time.Now())
		})
	}
	wg.Wait()
	if a.reused != nil || result.FirstByte == nil || *result.FirstByte != 0 || result.Headers != nil || result.Duration != 2000 || result.Status != nil {
		t.Fatalf("late callback changed snapshot %+v", result)
	}
	var d interval
	if d.micros() != nil {
		t.Fatal("absent phase recorded")
	}
	d.add(700 * time.Nanosecond)
	d.add(600 * time.Nanosecond)
	if *d.micros() != 1 {
		t.Fatal("rounded each write before accumulating")
	}
}

func TestDelayedHeadersReuseAndPrivateStages(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.Header().Set("Set-Cookie", "private-value")
		w.WriteHeader(204)
	}))
	defer backend.Close()
	clock := timeline{start: time.Now()}
	req, err := http.NewRequest("GET", backend.URL+"/secret-path?key=private-value", nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		response, err := clock.send(req, backend.Client().Do)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		a := clock.attempts[i]
		if a.Reused == nil || *a.Reused != (i == 1) || a.FirstByte == nil || *a.FirstByte <= 0 ||
			a.Headers == nil || *a.Headers < *a.FirstByte || a.Status == nil || *a.Status != 204 {
			t.Fatalf("attempt %d: %+v", i, a)
		}
	}
	clock.phases[phaseAuthentication].add(0)
	timing := clock.finish(interval{})
	raw, err := json.Marshal(timing)
	if err != nil {
		t.Fatal(err)
	}
	var metrics stageMetrics
	metrics.observe(timing)
	var buf bytes.Buffer
	metrics.write(&buf)
	for _, s := range []string{backend.URL, "private-value", "secret-path"} {
		if strings.Contains(buf.String(), s) || bytes.Contains(raw, []byte(s)) {
			t.Fatal("private transport metadata exposed")
		}
	}
	for _, want := range []string{`_count{stage="authentication"} 1`, `_count{stage="authorization"} 0`, `_count{stage="service_headers"} 2`, `_count{stage="retry_wait"} 0`} {
		if !strings.Contains(buf.String(), want) {
			t.Fatal(want)
		}
	}
}

func TestEmptyReleaseTimingAndQueueOverflow(t *testing.T) {
	gateway := Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	gateway.release.Store(&releaseState{snapshot: &snapshot{}})
	for range 2 {
		gateway.call(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/missing", nil))
	}
	row := <-gateway.logger.queue
	if row.version != nil || row.timing.Authentication != nil || row.timing.DownstreamWrite == nil || row.timing.Attempts == nil || gateway.logger.dropped.Load() != 1 {
		t.Fatalf("unexpected early diagnostics %+v", row.timing)
	}
}

func BenchmarkRejectedGatewayCall(b *testing.B) {
	gateway := Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	item := &route{
		plan: new(contract.Plan),
		spec: contract.Route{Method: "GET", Path: "/api/v1/test", PublicResponse: contract.ResponseSpec{Format: "json"}},
	}
	current := &snapshot{version: 7}
	if err := current.addRoute(item); err != nil {
		b.Fatal(err)
	}
	gateway.release.Store(&releaseState{snapshot: current})
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	b.ReportAllocs()
	for b.Loop() {
		gateway.call(httptest.NewRecorder(), req)
		if row := <-gateway.logger.queue; row.status != 401 {
			b.Fatal(row.status)
		}
	}
}
