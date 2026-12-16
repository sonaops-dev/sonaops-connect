package gateway

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

var requestFormats = [...]string{"json", "sse", "raw", "websocket", "unmatched"}
var executionReasons = [...]executionReason{
	reasonCompleted, reasonStreamClosed, reasonRequestRejected, reasonBusinessRejected, reasonAuthentication, reasonAuthorization,
	reasonRate, reasonConcurrency, reasonCancelled, reasonDisconnected, reasonRevoked, reasonExpired,
	reasonEvaluation, reasonUploadLimit, reasonTransferBudget, reasonStreamBudget, reasonLifetime, reasonUploadIdle,
	reasonResponseLimit, reasonInvalidResponse, reasonUpstreamStatus, reasonUpstreamTimeout, reasonUpstreamTransport,
	reasonUpstreamIdle, reasonFirstEvent, reasonStreamIncomplete, reasonUploadIncomplete, reasonUpstreamUnavailable,
	reasonDependency, reasonUpstreamAuth, reasonInternal,
}
var executionOutcomes = [...]string{"success", "rejected", "cancelled", "disconnected", "revoked", "expired", "resource_limit", "upstream_failure", "dependency_failure", "internal_failure"}

var requestDurationBounds = [...]float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 300, 3600}
var backendAuthenticationKinds = [...]string{"none", "signed_identity", "basic", "bearer", "api_key", "oauth2_client_credentials"}

type requestMetricSeries struct {
	count    atomic.Uint64
	bytes    atomic.Uint64
	reasons  [len(executionReasons)]atomic.Uint64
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

func (m *requestMetrics) observe(record callRecord, elapsed time.Duration) {
	index := len(requestFormats) - 1
	for i, name := range requestFormats {
		if name == record.format {
			index = i
			break
		}
	}
	series := &m.series[index]
	series.count.Add(1)
	series.bytes.Add(uint64(max(int64(0), record.bytes)))
	series.micros.Add(uint64(max(int64(0), elapsed.Microseconds())))
	if i := slices.Index(executionReasons[:], record.execution.reason); i >= 0 {
		series.reasons[i].Add(1)
	}
	if i := slices.Index(executionOutcomes[:], record.execution.outcome); i >= 0 {
		series.outcomes[i].Add(1)
	}
	series.upstream[record.execution.upstream].Add(1)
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
		for j, reason := range executionReasons {
			fmt.Fprintf(w, "sonaops_gateway_request_results_total{format=%q,reason=%q} %d\n", format, reason, series.reasons[j].Load())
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

func (w *metricResponseWriter) addSocketBytes(n int64) { w.bytes += n }

func (w *metricResponseWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err != nil && w.err == nil {
		w.err = err
	}
	return err
}
