package gateway

import (
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

var streamOutcomeLabels = [...]string{"completed", "closed", "cancelled", "disconnected", "authorization_lost", "lifetime_exceeded", "first_event_timeout", "idle_timeout", "invalid_response", "resource_limit", "evaluation_limit", "rejected", "other", "token_expired", "dependency_failure"}
var streamRejectionLabels = [...]string{"authentication", "authorization", "request", "rate", "concurrency", "availability", "upstream", "downstream", "other"}
var firstEventBounds = [...]float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}
var streamDurationBounds = [...]float64{1, 5, 15, 30, 60, 120, 300, 900, 3600}

type streamMetricSeries struct {
	requests        atomic.Uint64
	accepted        atomic.Uint64
	rejected        atomic.Uint64
	outcomes        [len(streamOutcomeLabels)]atomic.Uint64
	rejections      [len(streamRejectionLabels)]atomic.Uint64
	events          atomic.Uint64
	bytes           atomic.Uint64
	firstBuckets    [len(firstEventBounds)]atomic.Uint64
	firstCount      atomic.Uint64
	firstMillis     atomic.Uint64
	durationBuckets [len(streamDurationBounds)]atomic.Uint64
	durationCount   atomic.Uint64
	durationMillis  atomic.Uint64
}
type streamMetrics struct {
	active atomic.Int64
	series [2]streamMetricSeries
}

func streamKindIndex(kind string) (int, bool) {
	switch kind {
	case "finite":
		return 0, true
	case "subscription":
		return 1, true
	default:
		return 0, false
	}
}
func streamOutcome(code string, handshake bool) int {
	if !handshake {
		return 11
	}
	switch code {
	case "OK":
		return 0
	case "STREAM_CLOSED":
		return 1
	case "CLIENT_CANCELLED":
		return 2
	case "CLIENT_DISCONNECTED":
		return 3
	case "STREAM_AUTHORIZATION_LOST":
		return 4
	case "STREAM_LIFETIME_EXCEEDED":
		return 5
	case "FIRST_EVENT_TIMEOUT":
		return 6
	case "UPSTREAM_IDLE_TIMEOUT":
		return 7
	case "UPSTREAM_RESPONSE_INVALID", "STREAM_INCOMPLETE":
		return 8
	case "STREAM_BUDGET_EXCEEDED":
		return 9
	case "STREAM_EVALUATION_BUDGET_EXCEEDED":
		return 10
	case "STREAM_TOKEN_EXPIRED":
		return 13
	case "STREAM_DEPENDENCY_UNAVAILABLE":
		return 14
	default:
		return 12
	}
}
func streamRejection(code string, status int) int {
	switch code {
	case "RATE_LIMITED":
		return 3
	case "STREAM_LIMIT_EXCEEDED":
		return 4
	case "CLIENT_DISCONNECTED":
		return 7
	}
	switch status {
	case 401:
		return 0
	case 403:
		return 1
	case 400, 406, 413, 415:
		return 2
	case 503:
		return 5
	case 502, 504:
		return 6
	default:
		return 8
	}
}
func (m *streamMetrics) start(kind string) {
	if index, ok := streamKindIndex(kind); ok {
		m.series[index].requests.Add(1)
	}
}
func (m *streamMetrics) begin(snapshot *snapshot, kind string) func() {
	if index, ok := streamKindIndex(kind); ok {
		m.series[index].accepted.Add(1)
	}
	m.active.Add(1)
	if snapshot != nil {
		snapshot.streams.Add(1)
	}
	return func() {
		m.active.Add(-1)
		if snapshot != nil {
			snapshot.streams.Add(-1)
		}
	}
}
func (m *streamMetrics) observe(record callRecord, now time.Time) {
	index, ok := streamKindIndex(record.streamKind)
	if !ok {
		return
	}
	series := &m.series[index]
	series.outcomes[streamOutcome(record.code, record.streamHandshake)].Add(1)
	if !record.streamHandshake {
		series.rejected.Add(1)
		series.rejections[streamRejection(record.code, record.status)].Add(1)
		return
	}
	series.events.Add(uint64(max(0, record.events)))
	series.bytes.Add(uint64(max(0, record.bytes)))
	duration := max(time.Duration(0), now.Sub(record.handshakeAt))
	seconds := duration.Seconds()
	series.durationCount.Add(1)
	series.durationMillis.Add(uint64(duration.Milliseconds()))
	for i, bound := range streamDurationBounds {
		if seconds <= bound {
			series.durationBuckets[i].Add(1)
			break
		}
	}
	if record.firstEventMS > 0 {
		first := float64(record.firstEventMS) / 1000
		series.firstCount.Add(1)
		series.firstMillis.Add(uint64(record.firstEventMS))
		for i, bound := range firstEventBounds {
			if first <= bound {
				series.firstBuckets[i].Add(1)
				break
			}
		}
	}
}
func (s *Service) writeStreamMetrics(w io.Writer) {
	m := &s.metrics.streams
	active := max(int64(0), m.active.Load())
	var current int64
	if snapshot := s.release.Load(); snapshot != nil {
		current = max(int64(0), snapshot.streams.Load())
	}
	fmt.Fprintf(w, "# TYPE sonaops_gateway_streams_active gauge\nsonaops_gateway_streams_active %d\n", active)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_streams_old_generation gauge\nsonaops_gateway_streams_old_generation %d\n", max(int64(0), active-current))
	for _, name := range []string{"requests", "handshakes", "outcomes", "rejections", "events", "bytes"} {
		fmt.Fprintf(w, "# TYPE sonaops_gateway_stream_%s_total counter\n", name)
	}
	fmt.Fprintln(w, "# TYPE sonaops_gateway_stream_first_event_seconds histogram\n# TYPE sonaops_gateway_stream_duration_seconds histogram")
	for i, kind := range []string{"finite", "subscription"} {
		series := &m.series[i]
		fmt.Fprintf(w, "sonaops_gateway_stream_requests_total{kind=%q} %d\n", kind, series.requests.Load())
		fmt.Fprintf(w, "sonaops_gateway_stream_handshakes_total{kind=%q,result=\"accepted\"} %d\n", kind, series.accepted.Load())
		fmt.Fprintf(w, "sonaops_gateway_stream_handshakes_total{kind=%q,result=\"rejected\"} %d\n", kind, series.rejected.Load())
		for j, label := range streamOutcomeLabels {
			fmt.Fprintf(w, "sonaops_gateway_stream_outcomes_total{kind=%q,outcome=%q} %d\n", kind, label, series.outcomes[j].Load())
		}
		for j, label := range streamRejectionLabels {
			fmt.Fprintf(w, "sonaops_gateway_stream_rejections_total{kind=%q,reason=%q} %d\n", kind, label, series.rejections[j].Load())
		}
		fmt.Fprintf(w, "sonaops_gateway_stream_events_total{kind=%q} %d\nsonaops_gateway_stream_bytes_total{kind=%q} %d\n", kind, series.events.Load(), kind, series.bytes.Load())
		var firstCumulative uint64
		for j, bound := range firstEventBounds {
			firstCumulative += series.firstBuckets[j].Load()
			fmt.Fprintf(w, "sonaops_gateway_stream_first_event_seconds_bucket{kind=%q,le=\"%g\"} %d\n", kind, bound, firstCumulative)
		}
		fmt.Fprintf(w, "sonaops_gateway_stream_first_event_seconds_bucket{kind=%q,le=\"+Inf\"} %d\nsonaops_gateway_stream_first_event_seconds_count{kind=%q} %d\nsonaops_gateway_stream_first_event_seconds_sum{kind=%q} %.3f\n", kind, series.firstCount.Load(), kind, series.firstCount.Load(), kind, float64(series.firstMillis.Load())/1000)
		var durationCumulative uint64
		for j, bound := range streamDurationBounds {
			durationCumulative += series.durationBuckets[j].Load()
			fmt.Fprintf(w, "sonaops_gateway_stream_duration_seconds_bucket{kind=%q,le=\"%g\"} %d\n", kind, bound, durationCumulative)
		}
		fmt.Fprintf(w, "sonaops_gateway_stream_duration_seconds_bucket{kind=%q,le=\"+Inf\"} %d\nsonaops_gateway_stream_duration_seconds_count{kind=%q} %d\nsonaops_gateway_stream_duration_seconds_sum{kind=%q} %.3f\n", kind, series.durationCount.Load(), kind, series.durationCount.Load(), kind, float64(series.durationMillis.Load())/1000)
	}
}
