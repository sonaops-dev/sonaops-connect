package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func TestTraceBoundary(t *testing.T) {
	traces, err := newTracing(t.Context(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer traces.close()
	var ids []trace.SpanContext
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Baggage") != "" || r.Header.Get("Tracestate") != "" || len(r.Header.Values("Traceparent")) != 1 {
			t.Error("untrusted metadata escaped")
		}
		ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() || !sc.IsRemote() || sc.IsSampled() {
			t.Errorf("invalid or sampled context %v", sc)
		}
		w.Header().Set("Traceparent", r.Header.Get("Traceparent"))
		w.WriteHeader(204)
	}))
	defer server.Close()
	c := callRecord{clock: timeline{start: time.Now()}}
	traces.begin(&c)
	defer c.endTrace()
	for _, header := range []string{"invalid", "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb-01"} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Traceparent", header)
		req.Header.Set("Tracestate", "vendor=secret")
		req.Header.Set("Baggage", "token=secret")
		resp, err := c.clock.send(req, server.Client().Do)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		ctx := propagation.TraceContext{}.Extract(t.Context(), propagation.HeaderCarrier(resp.Header))
		ids = append(ids, trace.SpanContextFromContext(ctx))
	}
	if ids[0].TraceID() != ids[1].TraceID() || ids[0].TraceID().String() != c.traceID || c.traceID == strings.Repeat("a", 32) || ids[0].SpanID() == ids[1].SpanID() || ids[0].SpanID().String() == c.spanID || ids[1].SpanID().String() == c.spanID {
		t.Fatal("outbound attempts must be distinct siblings of one new root")
	}
}

func TestTraceExportShutdown(t *testing.T) {
	for _, endpoint := range []string{"http://private/v1/traces", "https://user:secret@private/v1/traces", "https://private/v1/traces?token=bad", "https://private"} {
		if _, err := newTracing(t.Context(), endpoint, ""); err == nil {
			t.Fatal("accepted unsafe endpoint")
		}
	}
	var received bytes.Buffer
	done := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" || r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-protobuf" {
			t.Error("wrong OTLP request")
		}
		if _, err := io.Copy(&received, r.Body); err != nil {
			t.Error(err)
		}
		w.WriteHeader(200)
		close(done)
	}))
	defer server.Close()
	traces, err := newTracing(t.Context(), server.URL+"/v1/traces", "")
	if err != nil {
		t.Fatal(err)
	}
	traces.client.Transport = server.Client().Transport
	c := callRecord{clock: timeline{start: time.Now()}, requestID: "gateway-test-id", responseFormat: "sse", status: 200, code: "secret-code"}
	traces.begin(&c)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://private-host/secret-path?secret-query", nil)
	req.Header.Set("Authorization", "secret-token")
	_, _ = c.clock.send(req, func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.Header.Get("Traceparent"), "-01") {
			t.Error("unsampled export")
		}
		return &http.Response{StatusCode: 200}, nil
	})
	c.execution.reason = reasonInternal
	c.clock.phase(phaseAuthentication)
	c.timing = c.clock.finish(interval{})
	c.endTrace()
	traces.close()
	select {
	case <-done:
	default:
		t.Fatal("shutdown did not flush spans")
	}
	for _, name := range []string{"gateway.request", "upstream.request", "gateway-test-id", "internal_failure", "sonaops.authentication_us"} {
		if !strings.Contains(received.String(), name) {
			t.Errorf("missing %s", name)
		}
	}
	if strings.Contains(received.String(), "secret") || strings.Contains(received.String(), "private-host") {
		t.Fatal("sensitive metadata in OTLP export")
	}
}

func TestTraceSamplingAndUnconfirmed(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "collector-sensitive", 500) }))
	defer server.Close()
	for _, bad := range []string{"NaN", "-1", "1.0001", "+Inf", "bogus"} {
		if _, err := newTracing(t.Context(), server.URL+"/v1/traces", bad); err == nil {
			t.Fatal("invalid ratio accepted", bad)
		}
	}
	for _, ratio := range []string{"0", "1", "0.5"} {
		traces, err := newTracing(t.Context(), server.URL+"/v1/traces", ratio)
		if err != nil {
			t.Fatal(err)
		}
		traces.client.Transport = server.Client().Transport
		for range 128 {
			c := callRecord{clock: timeline{start: time.Now()}}
			traces.begin(&c)
			req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://example.test", nil)
			_, child := c.clock.startAttempt(req)
			if child.SpanContext().IsSampled() != c.clock.span.SpanContext().IsSampled() || child.SpanContext().TraceID() != c.clock.span.SpanContext().TraceID() {
				t.Fatal("inconsistent root decision")
			}
			child.End()
			c.endTrace()
		}
		traces.close()
		n := traces.stats.sampled.Load()
		if n+traces.stats.unsampled.Load() != 128 || ratio == "0" && n != 0 || ratio == "1" && n != 128 || ratio == "0.5" && (n == 0 || n == 128) {
			t.Fatalf("sampling ratio %s, observed %d", ratio, n)
		}
		if traces.stats.unconfirmed.Load() != n*2 || traces.stats.delivered.Load() != 0 {
			t.Fatal("failed export misclassified")
		}
		var output strings.Builder
		traces.writeMetrics(&output)
		if strings.Contains(output.String(), "collector-sensitive") || !strings.Contains(output.String(), "sonaops_gateway_trace_spans_total") {
			t.Fatal(output.String())
		}
	}
}
