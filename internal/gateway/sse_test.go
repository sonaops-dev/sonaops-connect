package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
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
			go readSSE(context.Background(), oneByte{strings.NewReader(tt.input)}, tt.limit, 4096, out)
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
	spec := contract.Route{ID: platform.UUID(), GroupID: platform.UUID(), UpstreamID: platform.UUID(), UpstreamRevision: "r1", Name: "Events", Method: "GET", Path: "/api/events", UpstreamMethod: "GET", UpstreamPath: "/events", TimeoutMS: 1000, PublicResponse: contract.ResponseSpec{Mode: "events", Format: "sse", Status: 200, Events: map[string]contract.EventSpec{"delta": {From: "token", Schema: object, Mapping: contract.Projection{Properties: map[string]contract.Projection{"text": {From: "content"}}}}, "done": {From: "finish", Schema: object, Mapping: contract.Projection{Properties: map[string]contract.Projection{"text": {From: "content"}}}}}}, Outcome: contract.Outcome{SuccessStatuses: []int{200}}, StreamPolicy: &contract.StreamPolicy{Kind: kind, Resume: "none", IdleTimeoutMS: 500, HeartbeatIntervalMS: 100, MaxDurationMS: 2000, MaxEventBytes: 4096, MaxEvents: 100, MaxBytes: 65536}}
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
	return &route{spec: spec, plan: plan, upstream: &upstream{origin: *origin, http: server.Client(), spec: contract.Upstream{TimeoutMS: 1000}}}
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
		fmt.Fprint(w, `{"detail":"private upstream error"}`)
	})
	target.spec.Outcome.Errors = []contract.ErrorRule{{UpstreamStatus: 429, Status: 503, Code: "PROVIDER_BUSY", Message: "Service busy"}}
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
