package gateway

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

var requestFormats = [...]string{"json", "sse", "raw", "unmatched"}
var requestFailures = [...]string{"none", "authentication", "authorization", "capacity", "upstream_authentication", "upstream", "contract", "dependency", "other"}
var executionOutcomes = [...]string{"success", "rejected", "cancelled", "disconnected", "revoked", "expired", "resource_limit", "upstream_failure", "dependency_failure", "internal_failure"}

var requestDurationBounds = [...]float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 300, 3600}
var backendAuthenticationKinds = [...]string{"none", "signed_identity", "basic", "bearer", "api_key", "oauth2_client_credentials"}

type requestMetricSeries struct {
	count    atomic.Uint64
	bytes    atomic.Uint64
	failures [len(requestFailures)]atomic.Uint64
	outcomes [len(executionOutcomes)]atomic.Uint64
	upstream [3]atomic.Uint64
	buckets  [len(requestDurationBounds)]atomic.Uint64
	micros   atomic.Uint64
}

type requestMetrics struct {
	active         atomic.Int64
	series         [len(requestFormats)]requestMetricSeries
	authentication [len(backendAuthenticationKinds)][2]atomic.Uint64
	oauthFetches   [2]atomic.Uint64
	oauthCacheHits atomic.Uint64
}

func requestFailure(record callRecord) int {
	if record.code == "UPSTREAM_AUTH_UNAVAILABLE" {
		return 4
	}
	execution := record.execution
	if execution.outcome == "" {
		execution = classifyExecution(record.code, record.status, circuitIgnore, nil)
	}
	switch execution.outcome {
	case "success":
		return 0
	case "revoked":
		return 2
	case "expired":
		return 1
	case "resource_limit":
		return 3
	case "dependency_failure":
		return 7
	case "upstream_failure":
		return 5
	case "cancelled", "disconnected":
		return 8
	}
	switch record.code {
	case "UPSTREAM_AUTH_UNAVAILABLE":
		return 4
	case "AUTHORIZATION_UNAVAILABLE", "RATE_LIMIT_UNAVAILABLE", "POLICY_UNAVAILABLE", "STREAM_LEASE_LOST":
		return 7
	case "UPSTREAM_RESPONSE_INVALID", "STREAM_INCOMPLETE", "STREAM_EVALUATION_BUDGET_EXCEEDED", "TRANSFER_INTERRUPTED", "TRANSFER_IDLE_TIMEOUT", "TRANSFER_BUDGET_EXCEEDED":
		return 6
	}
	switch {
	case record.status < 400:
		return 8
	case record.status == 401:
		return 1
	case record.status == 403:
		return 2
	case record.status == 429:
		return 3
	case record.status == 502 || record.status == 504:
		return 5
	case record.status == 400 || record.status == 413 || record.status == 415 || record.status == 422:
		return 6
	default:
		return 8
	}
}

func (m *requestMetrics) observe(record callRecord, elapsed time.Duration, bytes int64) {
	index := len(requestFormats) - 1
	for i, name := range requestFormats {
		if name == record.format {
			index = i
			break
		}
	}
	series := &m.series[index]
	series.count.Add(1)
	series.bytes.Add(uint64(max(int64(0), bytes)))
	series.micros.Add(uint64(max(int64(0), elapsed.Microseconds())))
	series.failures[requestFailure(record)].Add(1)
	execution := record.execution
	if execution.outcome == "" {
		execution = classifyExecution(record.code, record.status, circuitIgnore, nil)
	}
	for i, outcome := range executionOutcomes {
		if outcome == execution.outcome {
			series.outcomes[i].Add(1)
			break
		}
	}
	series.upstream[execution.upstream].Add(1)
	for i, bound := range requestDurationBounds {
		if elapsed.Seconds() <= bound {
			series.buckets[i].Add(1)
			break
		}
	}
}

func (m *requestMetrics) write(w io.Writer) {
	fmt.Fprintf(w, "# TYPE sonaops_gateway_requests_active gauge\nsonaops_gateway_requests_active %d\n", max(int64(0), m.active.Load()))
	fmt.Fprintln(w, "# TYPE sonaops_gateway_execution_outcomes_total counter\n# TYPE sonaops_gateway_upstream_observations_total counter")
	fmt.Fprintln(w, "# TYPE sonaops_gateway_requests_total counter\n# TYPE sonaops_gateway_response_bytes_total counter\n# TYPE sonaops_gateway_request_results_total counter\n# TYPE sonaops_gateway_request_duration_seconds histogram")
	for i, format := range requestFormats {
		series := &m.series[i]
		fmt.Fprintf(w, "sonaops_gateway_requests_total{format=%q} %d\n", format, series.count.Load())
		fmt.Fprintf(w, "sonaops_gateway_response_bytes_total{format=%q} %d\n", format, series.bytes.Load())
		for j, reason := range requestFailures {
			fmt.Fprintf(w, "sonaops_gateway_request_results_total{format=%q,reason=%q} %d\n", format, reason, series.failures[j].Load())
		}
		for j, outcome := range executionOutcomes {
			fmt.Fprintf(w, "sonaops_gateway_execution_outcomes_total{format=%q,outcome=%q} %d\n", format, outcome, series.outcomes[j].Load())
		}
		for j := range series.upstream {
			fmt.Fprintf(w, "sonaops_gateway_upstream_observations_total{format=%q,result=%q} %d\n", format, circuitObservation(j).String(), series.upstream[j].Load())
		}
		var count uint64
		for j, bound := range requestDurationBounds {
			count += series.buckets[j].Load()
			fmt.Fprintf(w, "sonaops_gateway_request_duration_seconds_bucket{format=%q,le=\"%g\"} %d\n", format, bound, count)
		}
		fmt.Fprintf(w, "sonaops_gateway_request_duration_seconds_bucket{format=%q,le=\"+Inf\"} %d\n", format, series.count.Load())
		fmt.Fprintf(w, "sonaops_gateway_request_duration_seconds_count{format=%q} %d\n", format, series.count.Load())
		fmt.Fprintf(w, "sonaops_gateway_request_duration_seconds_sum{format=%q} %.6f\n", format, float64(series.micros.Load())/1e6)
	}
	fmt.Fprintln(w, "# TYPE sonaops_gateway_backend_authentication_total counter")
	for i, kind := range backendAuthenticationKinds {
		for j, result := range []string{"success", "failure"} {
			fmt.Fprintf(w, "sonaops_gateway_backend_authentication_total{kind=%q,result=%q} %d\n", kind, result, m.authentication[i][j].Load())
		}
	}
	fmt.Fprintln(w, "# TYPE sonaops_gateway_oauth_fetches_total counter")
	for i, result := range []string{"success", "failure"} {
		fmt.Fprintf(w, "sonaops_gateway_oauth_fetches_total{result=%q} %d\n", result, m.oauthFetches[i].Load())
	}
	fmt.Fprintf(w, "# TYPE sonaops_gateway_oauth_cache_hits_total counter\nsonaops_gateway_oauth_cache_hits_total %d\n", m.oauthCacheHits.Load())
}

type metricResponseWriter struct {
	http.ResponseWriter
	bytes int64
	err   error
}

func (w *metricResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil && w.err == nil {
		w.err = err
	}
	return n, err
}

func (w *metricResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *metricResponseWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err != nil && w.err == nil {
		w.err = err
	}
	return err
}
