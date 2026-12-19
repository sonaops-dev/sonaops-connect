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
	for _, sample := range []struct {
		record  callRecord
		elapsed time.Duration
	}{
		{callRecord{format: "json", status: 200, code: "OK", bytes: 120, execution: executionResult{reason: reasonCompleted, upstream: circuitSuccess}}, 40 * time.Millisecond},
		{callRecord{format: "json", status: 503, code: "UPSTREAM_AUTH_UNAVAILABLE", bytes: 80, execution: executionResult{reason: reasonUpstreamAuth}}, time.Second},
		{callRecord{format: "json", status: 504, code: "UPSTREAM_TIMEOUT", execution: executionResult{reason: reasonBusinessRejected, upstream: circuitSuccess}}, time.Second},
		{callRecord{format: "sse", status: 200, streamHandshake: true, code: "STREAM_INCOMPLETE", bytes: 200, execution: executionResult{reason: reasonStreamIncomplete}}, 2 * time.Second},
		{callRecord{format: "private-user-input", requestID: "private-request", appID: "private-app", status: 403, bytes: 20, execution: executionResult{reason: reasonAuthorization}}, time.Millisecond},
	} {
		sample.record.settle()
		metrics.observe(sample.record, sample.elapsed)
	}
	var output bytes.Buffer
	metrics.write(&output)
	for _, expected := range []string{
		`sonaops_gateway_requests_total{format="json"} 3`,
		`sonaops_gateway_response_bytes_total{format="json"} 200`,
		`sonaops_gateway_request_results_total{format="json",reason="upstream_authentication"} 1`,
		`sonaops_gateway_request_results_total{format="json",reason="business_rejected"} 1`,
		`sonaops_gateway_request_results_total{format="json",reason="upstream_timeout"} 0`,
		`sonaops_gateway_request_results_total{format="sse",reason="stream_incomplete"} 1`,
		`sonaops_gateway_execution_outcomes_total{format="sse",outcome="upstream_failure"} 1`,
		`sonaops_gateway_upstream_observations_total{format="sse",result="failure"} 1`,
		`sonaops_gateway_request_duration_seconds_bucket{format="json",le="0.05"} 1`,
		`sonaops_gateway_request_duration_seconds_count{format="json"} 3`,
		`sonaops_gateway_request_duration_seconds_sum{format="json"} 2.040000`,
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
	record := callRecord{status: 200, code: "OK", format: "json", execution: executionResult{reason: reasonCompleted, upstream: circuitSuccess}, sample: &circuitSample{node: &backendNode{breaker: breaker, active: 1}, pool: &nodePool{fail: 3}, epoch: epoch}}
	writer := &metricResponseWriter{ResponseWriter: failingFlushWriter{httptest.NewRecorder()}}
	_, _ = writer.Write([]byte("partial"))
	_ = writer.FlushError()
	record.finish(context.Background(), writer)
	if record.execution.outcome != "disconnected" || record.execution.reason != reasonDisconnected || record.execution.upstream != circuitIgnore || breaker.failures != 1 || record.bytes != 7 {
		t.Fatal(record, breaker.failures)
	}
	if record.sample != nil {
		t.Fatal("circuit sample retained after delivery")
	}
}

func TestDeliveryFinalizationPreservesCapturedChildLifecycleResult(t *testing.T) {
	for _, test := range []struct {
		code, outcome string
		reason        executionReason
	}{
		{"OK", "success", reasonCompleted},
		{"OUTCOME_UNKNOWN", "expired", reasonExpired},
		{"TRANSFER_AUTHORIZATION_LOST", "revoked", reasonRevoked},
	} {
		record := callRecord{status: 200, code: test.code, execution: executionResult{reason: test.reason, upstream: circuitSuccess}}
		record.finish(context.Background(), &metricResponseWriter{ResponseWriter: httptest.NewRecorder()})
		if record.execution.outcome != test.outcome {
			t.Fatal("child cleanup changed terminal result", record)
		}
	}
}

func TestCommittedHTTP200RequiresExplicitSuccessfulExecution(t *testing.T) {
	record := callRecord{format: "raw", status: 200, code: "OK"}
	record.finish(context.Background(), &metricResponseWriter{ResponseWriter: httptest.NewRecorder()})
	if record.execution.outcome == "success" {
		t.Fatal("committed 200 was mistaken for completed transfer")
	}
}

func TestSocketReadDeadlineDoesNotBecomeClientCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	record := callRecord{status: 408, code: "UPLOAD_IDLE_TIMEOUT", execution: executionResult{reason: reasonUploadIdle}}
	record.finish(ctx, &metricResponseWriter{ResponseWriter: httptest.NewRecorder()})
	if record.code != "UPLOAD_IDLE_TIMEOUT" || record.execution.outcome != "resource_limit" || record.execution.upstream != circuitIgnore {
		t.Fatal(record)
	}
}
