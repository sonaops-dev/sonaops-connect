package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type oneByte struct{ io.Reader }

func (r oneByte) Read(b []byte) (int, error) { return r.Reader.Read(b[:1]) }

func TestSSEParserFramingAndBounds(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		limit       int
		wantErr     bool
	}{
		{"unicode-crlf", "\ufeff: keepalive\r\nevent: token\rdata: {\"text\":\r\ndata: \"你好\"}\r\n\r\n", 512, false},
		{"oversized", "data: " + strings.Repeat("x", 100) + "\n\n", 64, true},
		{"truncated", "data: {}", 64, true},
		{"invalid-utf8", "data: \xff\n\n", 64, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out := make(chan sseUnit)
			go readSSE(context.Background(), oneByte{strings.NewReader(tt.input)}, tt.limit, 4096, out, false)
			failed := false
			events := 0
			for u := range out {
				if u.err != nil {
					failed = true
				}
				if u.event != nil {
					events++
					if u.event.name != "token" || !strings.Contains(string(u.event.data), "你好") {
						t.Fatalf("wrong event %#v", u.event)
					}
				}
			}
			if failed != tt.wantErr {
				t.Fatalf("error=%v", failed)
			}
			if !tt.wantErr && events != 1 {
				t.Fatalf("events=%d", events)
			}
		})
	}
}

func streamFixture(t *testing.T, kind string, handler http.HandlerFunc) *route {
	t.Helper()
	object := contract.Schema{Type: "object", Properties: map[string]contract.Schema{"text": {Type: "string"}}, Required: []string{"text"}}
	spec := contract.Route{RequestMode: "transform", ResponseMode: "transform",
		ID: platform.UUID(), ProductID: platform.UUID(), Product: "Fixture product", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		Name: "Events", Method: "GET", Path: "/api/events", ServiceMethod: "GET", ServicePath: "/events",
		TimeoutMS:     1000,
		PublicRequest: contract.RequestSpec{Format: "none"}, ServiceRequest: contract.RequestSpec{Format: "none"},
		PublicResponse: contract.ResponseSpec{
			Mode: "events", Format: "sse", Status: 200,
			Events: map[string]contract.EventSpec{
				"delta": {
					From: "token", Schema: object,
					Mapping: contract.Projection{Properties: map[string]contract.Projection{"text": {From: "content"}}},
				},
				"done": {
					From: "finish", Schema: object,
					Mapping: contract.Projection{Properties: map[string]contract.Projection{"text": {From: "content"}}},
				},
			},
		},
		Outcome: contract.Outcome{SuccessStatuses: []int{200}},
		StreamPolicy: &contract.StreamPolicy{
			Kind: kind, Resume: "none", IdleTimeoutMS: 500, HeartbeatIntervalMS: 100,
			MaxDurationMS: 2000, MaxEventBytes: 4096, MaxEvents: 100, MaxBytes: 65536,
		},
	}
	if kind == "finite" {
		spec.StreamPolicy.CompletionEvent = "done"
		spec.StreamPolicy.FirstEventTimeoutMS = 100
	}
	plan, err := contract.Compile(spec)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	origin, _ := url.Parse(server.URL)
	return &route{
		spec: spec, plan: plan,
		service: &service{
			pool: fixtureNodes(*origin), pools: outboundPools{short: server.Client(), continuous: server.Client()},
			spec: contract.Service{
				Authentication: contract.ServiceAuthentication{Type: "signed_identity"},
				CallerIdentity: contract.CallerIdentity{Type: "signed_jwt"},
			},
		},
	}
}

func TestSSEStreamsBeforeCompletionAndProjects(t *testing.T) {
	release := make(chan struct{})
	target := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Error("wrong Accept")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: token\ndata: {\"content\":\"first\",\"secret\":\"hidden\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "event: finish\ndata: {\"content\":\"complete\"}\n\n")
	})
	record := &callRecord{requestID: platform.UUID()}
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target.sendStream(w, r, record, contract.BuiltRequest{}, "credential", nil)
	}))
	defer edge.Close()
	response, err := http.Get(edge.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	lines := bufio.NewReader(response.Body)
	var first strings.Builder
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		first.WriteString(line)
		if line == "\n" {
			break
		}
	}
	if !strings.Contains(first.String(), "first") || strings.Contains(first.String(), "hidden") {
		t.Fatal(first.String())
	}
	close(release)
	rest, err := io.ReadAll(lines)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rest), "complete") {
		t.Fatal(string(rest))
	}
	if record.code != "OK" {
		t.Fatalf("terminal code=%s", record.code)
	}
}

func TestSlowStreamReaderHitsWriteDeadlineAndCancelsService(t *testing.T) {
	serviceDone := make(chan struct{})
	target := streamFixture(t, "subscription", func(w http.ResponseWriter, r *http.Request) {
		defer close(serviceDone)
		w.Header().Set("Content-Type", "text/event-stream")
		payload := "event: token\ndata: {\"content\":\"" + strings.Repeat("x", 32768) + "\"}\n\n"
		for {
			if _, err := io.WriteString(w, payload); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			if r.Context().Err() != nil {
				return
			}
		}
	})
	target.spec.StreamPolicy.MaxDurationMS = 30000
	target.spec.StreamPolicy.MaxEventBytes = 65536
	target.spec.StreamPolicy.MaxBytes = 1 << 30
	target.spec.StreamPolicy.MaxEvents = 1000000
	var err error
	target.plan, err = contract.Compile(target.spec)
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan callRecord, 1)
	edge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := callRecord{requestID: platform.UUID(), clock: timeline{start: time.Now()}}
		writer := &metricResponseWriter{ResponseWriter: w}
		target.sendStream(writer, r, &record, contract.BuiltRequest{}, "credential", nil)
		record.timing = record.clock.finish(writer.writes)
		finished <- record
	}))
	defer edge.Close()
	connection, err := net.DialTimeout("tcp", strings.TrimPrefix(edge.URL, "http://"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err = connection.(*net.TCPConn).SetReadBuffer(1024); err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(connection, "GET / HTTP/1.1\r\nHost: slow.fixture.invalid\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	// Leave the real TCP receive buffer unread. The write bound must cancel
	// the service before the longer stream lifetime can expire.
	select {
	case record := <-finished:
		if record.timing.DownstreamWrite == nil || *record.timing.DownstreamWrite < time.Second.Microseconds() || record.timing.ResponseMapping == nil || len(record.timing.Attempts) != 1 {
			t.Fatalf("missing slow write timings %+v", record.timing)
		}
		if record.code != "CLIENT_DISCONNECTED" || time.Since(started) < 14*time.Second || time.Since(started) > 22*time.Second {
			t.Fatalf("unexpected slow reader termination %s after %s", record.code, time.Since(started))
		}
	case <-time.After(24 * time.Second):
		t.Fatal("slow reader retained stream beyond write deadline")
	}
	select {
	case <-serviceDone:
	case <-time.After(2 * time.Second):
		t.Fatal("slow reader did not cancel service")
	}
}

func TestSubscriptionAllowsSilentBusinessAndFiniteTimesOut(t *testing.T) {
	for _, kind := range []string{"finite", "subscription"} {
		t.Run(kind, func(t *testing.T) {
			target := streamFixture(t, kind, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				for i := 0; i < 3; i++ {
					time.Sleep(75 * time.Millisecond)
					fmt.Fprint(w, ": alive\n\n")
					w.(http.Flusher).Flush()
				}
				fmt.Fprint(w, "event: token\ndata: {\"content\":\"later\"}\n\n")
			})
			record := &callRecord{requestID: platform.UUID()}
			w := httptest.NewRecorder()
			target.sendStream(w, httptest.NewRequest("GET", "/", nil), record, contract.BuiltRequest{}, "credential", nil)
			if kind == "finite" {
				if record.code != "FIRST_EVENT_TIMEOUT" {
					t.Fatal(record.code)
				}
			} else if !strings.Contains(w.Body.String(), "later") {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestSSEHandshakeMapsControlledErrorsBeforeCommit(t *testing.T) {
	target := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"detail":"private service error"}`)
	})
	target.spec.Outcome.Errors = []contract.ErrorRule{{ServiceStatus: 429, Status: 503, Code: "PROVIDER_BUSY", Message: "Service busy"}}
	plan, err := contract.Compile(target.spec)
	if err != nil {
		t.Fatal(err)
	}
	target.plan = plan
	record := &callRecord{requestID: platform.UUID()}
	response := httptest.NewRecorder()
	target.sendStream(response, httptest.NewRequest("GET", "/", nil), record, contract.BuiltRequest{}, "credential", nil)
	if response.Code != 503 || record.code != "PROVIDER_BUSY" || strings.Contains(response.Body.String(), "private") {
		t.Fatalf("unexpected error mapping %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Header().Get("Content-Type"), "application/json") {
		t.Fatal("handshake error was not JSON")
	}
}

func TestGatewayFencesStalePublicTrafficWithoutExtendingDeadline(t *testing.T) {
	s := &Service{}
	start := time.Now().Add(-31 * time.Second)
	s.pendingSince = start
	s.status.Generation = 1
	s.status.AttemptedGeneration = 2
	for i := 0; i < 3; i++ {
		s.setLoadError("Invalid desired snapshot")
	}
	if !s.pendingSince.Equal(start) || !s.publicFenced(time.Now()) {
		t.Fatal("refresh extended failure deadline")
	}
	if s.publicFenced(start.Add(29 * time.Second)) {
		t.Fatal("premature fencing")
	}
	s.status.Generation = 2
	s.setLoadError("")
	if s.publicFenced(time.Now()) || !s.pendingSince.IsZero() {
		t.Fatal("successful convergence did not recover")
	}
}

func TestOfflineSSESimulationRequiresCompleteFiniteSequence(t *testing.T) {
	target := streamFixture(t, "finite", func(http.ResponseWriter, *http.Request) { t.Error("offline simulation accessed network") })
	result := &apiTestResult{}
	fixture := &fixtureResponse{Status: 200, Events: []fixtureEvent{{Event: "token", Data: []byte(`{"content":"one","private":"hidden"}`)}, {Event: "finish", Data: []byte(`{"content":"complete"}`)}}}
	result.simulate(target, contract.RequestValues{}, contract.Invocation{}, fixture)
	if result.Response == nil || result.Response.Code != "OK" || strings.Contains(fmt.Sprint(result.Response.Data), "private") {
		t.Fatalf("invalid event sample %+v", result)
	}
	for _, events := range [][]fixtureEvent{fixture.Events[:1], {{Event: "secret", Data: []byte(`{}`)}}, append(fixture.Events, fixture.Events[0])} {
		invalid := &apiTestResult{}
		invalid.simulate(target, contract.RequestValues{}, contract.Invocation{}, &fixtureResponse{Status: 200, Events: events})
		if invalid.Validation == nil || invalid.Response != nil {
			t.Fatalf("invalid sequence accepted %+v", invalid)
		}
	}
}

func TestAuthorizationInvalidationWakesEveryStreamAndCoalesces(t *testing.T) {
	s := &Service{}
	first, second := make(chan struct{}, 1), make(chan struct{}, 1)
	s.activeChecks.Store("first", first)
	s.activeChecks.Store("second", second)
	for i := 0; i < 1000; i++ {
		s.signalStreamChecks()
	}
	if len(first) != 1 || len(second) != 1 {
		t.Fatal("invalidation was lost or failed to coalesce")
	}
	s.activeChecks.Delete("first")
	<-first
	<-second
	s.signalStreamChecks()
	if len(first) != 0 || len(second) != 1 {
		t.Fatal("stream registry cleanup failed")
	}
}
