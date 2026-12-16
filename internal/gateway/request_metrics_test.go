package gateway

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestMetricsKeepLabelsBoundedAndSeparateStreamFailures(t *testing.T) {
	var metrics requestMetrics
	metrics.observe(callRecord{format: "json", status: 200, code: "OK"}, 40*time.Millisecond, 120)
	metrics.observe(callRecord{format: "json", status: 503, code: "UPSTREAM_AUTH_UNAVAILABLE"}, time.Second, 80)
	metrics.observe(callRecord{format: "sse", status: 200, streamHandshake: true, code: "STREAM_INCOMPLETE"}, 2*time.Second, 200)
	metrics.observe(callRecord{format: "private-user-input", requestID: "private-request", appID: "private-app", status: 403}, time.Millisecond, 20)
	var output bytes.Buffer
	metrics.write(&output)
	for _, expected := range []string{
		`sonaops_gateway_requests_total{format="json"} 2`,
		`sonaops_gateway_response_bytes_total{format="json"} 200`,
		`sonaops_gateway_request_results_total{format="json",reason="upstream_authentication"} 1`,
		`sonaops_gateway_request_results_total{format="sse",reason="contract"} 1`,
		`sonaops_gateway_request_duration_seconds_bucket{format="json",le="0.05"} 1`,
		`sonaops_gateway_request_duration_seconds_count{format="json"} 2`,
		`sonaops_gateway_request_duration_seconds_sum{format="json"} 1.040000`,
	} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("missing %s", expected)
		}
	}
	for _, private := range []string{"private-user-input", "private-request", "private-app"} {
		if strings.Contains(output.String(), private) {
			t.Fatal("unbounded metric label")
		}
	}
}

type failingFlushWriter struct{ *httptest.ResponseRecorder }

func (w failingFlushWriter) FlushError() error { return errors.New("closed downstream") }

func TestMetricWriterPreservesResponseControllerErrorsAndCountsOnlyWrittenBytes(t *testing.T) {
	writer := &metricResponseWriter{ResponseWriter: failingFlushWriter{httptest.NewRecorder()}}
	if err := http.NewResponseController(writer).Flush(); err == nil {
		t.Fatal("flush failure concealed")
	}
	if _, err := writer.Write([]byte("abc")); err != nil || writer.bytes != 3 {
		t.Fatal("wire bytes missing")
	}
}
