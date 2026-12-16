package gateway

import (
	"bytes"
	"context"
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
		`sonaops_gateway_request_results_total{format="sse",reason="upstream"} 1`,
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

func TestJSONDeliveryFailureDoesNotHealCircuitOrCountAsCompleted(t *testing.T) {
	breaker := &circuit{threshold: 3, failures: 1}
	epoch, _ := breaker.allow(time.Now())
	record := callRecord{status: 200, code: "OK", format: "json", execution: executionResult{outcome: "success", upstream: circuitSuccess}, sample: &circuitSample{breaker: breaker, epoch: epoch}}
	writer := &metricResponseWriter{ResponseWriter: failingFlushWriter{httptest.NewRecorder()}}
	_, _ = writer.Write([]byte("partial"))
	_ = writer.FlushError()
	record.finish(context.Background(), writer)
	if record.execution.outcome != "disconnected" || record.execution.upstream != circuitIgnore || breaker.failures != 1 || record.bytes != 7 || requestFailure(record) == 0 {
		t.Fatal(record, breaker.failures)
	}
	if record.sample != nil {
		t.Fatal("circuit sample retained after delivery")
	}
}

func TestDeliveryFinalizationPreservesCapturedChildLifecycleResult(t *testing.T) {
	for _, test := range []struct {
		code, outcome string
		cause         error
	}{
		{"OK", "success", nil},
		{"OUTCOME_UNKNOWN", "expired", errStreamTokenExpired},
		{"TRANSFER_AUTHORIZATION_LOST", "revoked", errTransferAuthorizationLost},
	} {
		record := callRecord{status: 200, code: test.code, execution: classifyExecution(test.code, 200, circuitSuccess, test.cause)}
		record.finish(context.Background(), &metricResponseWriter{ResponseWriter: httptest.NewRecorder()})
		if record.execution.outcome != test.outcome {
			t.Fatal("child cleanup changed terminal result", record)
		}
	}
}

func TestCommittedHTTP200RequiresExplicitSuccessfulExecution(t *testing.T) {
	record := callRecord{format: "raw", status: 200, code: "TRANSFER_INTERRUPTED"}
	if requestFailure(record) == 0 {
		t.Fatal("committed 200 was mistaken for completed transfer")
	}
}

func TestSocketReadDeadlineDoesNotBecomeClientCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	record := callRecord{status: 408, code: "UPLOAD_IDLE_TIMEOUT"}
	record.finish(ctx, &metricResponseWriter{ResponseWriter: httptest.NewRecorder()})
	if record.code != "UPLOAD_IDLE_TIMEOUT" || record.execution.outcome != "resource_limit" || record.execution.upstream != circuitIgnore {
		t.Fatal(record)
	}
}
