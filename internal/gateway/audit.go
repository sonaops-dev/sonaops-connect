package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const auditBatchSize = 100

type callRecord struct {
	serviceID       string
	inputDeviation  string
	traceID         string
	spanID          string
	clock           timeline
	timing          contract.CallTiming
	version         *int64
	sample          *circuitSample
	responseHeaders http.Header
	execution       executionResult
	responseFormat  string
	format          string
	streamKind      string
	streamHandshake bool
	handshakeAt     time.Time
	events          int64
	bytes           int64
	firstEventMS    int64
	committed       bool
	occurred        time.Time
	requestID       string
	appID           string
	apiID           string
	method          string
	status          int
	code            string
	latency         int32
}

func (c *callRecord) respond(w http.ResponseWriter, status int, code, message string, data, details any) {
	if c.clock.active != phaseIdle {
		c.clock.phase(phaseIdle)
	}
	if c.committed {
		return
	}
	c.committed = true
	if c.status == http.StatusSwitchingProtocols {
		c.code = code
		return
	}
	c.status, c.code = status, code
	platform.JSON(w, status, contract.Envelope{
		Code: code, Message: message, Timestamp: c.occurred, RequestID: c.requestID,
		Data: data, Details: details,
	})
}

func (c *callRecord) respondResult(w http.ResponseWriter, output contract.Result) {
	if output.Direct {
		if c.committed {
			return
		}
		c.clock.phase(phaseIdle)
		c.committed, c.status, c.code = true, output.Status, output.Code
		if len(output.JSONBytes) > 0 {
			w.Header().Set("Content-Type", output.JSONContentType)
			w.Header().Set("Content-Length", strconv.Itoa(len(output.JSONBytes)))
		}
		w.WriteHeader(output.Status)
		if len(output.JSONBytes) > 0 {
			_, _ = w.Write(output.JSONBytes)
		}
		return
	}
	for name, values := range c.responseHeaders {
		w.Header()[name] = values
	}
	c.respond(w, output.Status, output.Code, output.Message, output.Data, nil)
}

type callLogger struct {
	resources *platform.Resources
	mu        sync.RWMutex
	closed    bool
	queue     chan callRecord
	done      chan struct{}
	dropped   atomic.Uint64
	written   atomic.Uint64
}

func newCallLogger(resources *platform.Resources) *callLogger {
	l := &callLogger{resources: resources, queue: make(chan callRecord, 4096), done: make(chan struct{})}
	go l.run()
	return l
}

func (l *callLogger) close() {
	l.mu.Lock()
	l.closed = true
	close(l.queue)
	l.mu.Unlock()
	select {
	case <-l.done:
	case <-time.After(5 * time.Second):
	}
}

func (l *callLogger) record(call callRecord) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		l.dropped.Add(1)
		return
	}
	select {
	case l.queue <- call:
	default:
		l.dropped.Add(1)
	}
}

func (l *callLogger) run() {
	defer close(l.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	batch := make([]callRecord, 0, auditBatchSize)
	for {
		select {
		case entry, open := <-l.queue:
			if !open {
				l.write(batch)
				return
			}
			batch = append(batch, entry)
			if len(batch) == auditBatchSize {
				l.write(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			l.write(batch)
			batch = batch[:0]
		}
	}
}

// Only classified terminal failures count. Business mappings are allowed
// to reuse public codes and must never generate contract diagnostics.
func (c *callRecord) deviation() string {
	switch c.execution.reason {
	case reasonInvalidResponse:
		switch c.responseFormat {
		case "sse", "ndjson":
			return "stream"
		case "websocket":
			return "response_message"
		default:
			return "response"
		}
	case reasonRequestRejected:
		switch c.code {
		case "INVALID_FIELD", "INVALID_BODY":
			return c.inputDeviation
		case "INVALID_QUERY":
			return "request_query"
		case "UNSUPPORTED_MEDIA_TYPE":
			return "request_media"
		case "INVALID_WEBSOCKET_MESSAGE":
			return "request_message"
		}
	}
	return ""
}

func (l *callLogger) write(batch []callRecord) {
	if len(batch) == 0 {
		return
	}
	at := make([]time.Time, len(batch))
	traceIDs, spanIDs := make([]string, len(batch)), make([]string, len(batch))
	requestIDs := make([]string, len(batch))
	appIDs := make([]string, len(batch))
	apiIDs := make([]string, len(batch))
	methods := make([]string, len(batch))
	formats := make([]string, len(batch))
	statuses := make([]int32, len(batch))
	codes := make([]string, len(batch))
	latencies := make([]int32, len(batch))
	events := make([]int64, len(batch))
	bytes := make([]int64, len(batch))
	first := make([]int64, len(batch))
	outcomes := make([]string, len(batch))
	observations := make([]string, len(batch))
	reasons := make([]string, len(batch))
	unknownWrites := make([]bool, len(batch))
	timings := make([]contract.CallTiming, len(batch))
	versions := make([]*int64, len(batch))
	services, deviations := make([]*string, len(batch)), make([]*string, len(batch))
	for i, call := range batch {
		traceIDs[i], spanIDs[i] = call.traceID, call.spanID
		if call.serviceID != "" {
			services[i] = &call.serviceID
		}
		if deviation := call.deviation(); deviation != "" {
			deviations[i] = &deviation
		}
		timings[i], versions[i] = call.timing, call.version
		formats[i] = call.responseFormat
		at[i], requestIDs[i], appIDs[i], apiIDs[i] = call.occurred, call.requestID, call.appID, call.apiID
		methods[i], statuses[i], codes[i], latencies[i] = call.method, int32(call.status), call.code, call.latency
		events[i], bytes[i], first[i] = call.events, call.bytes, call.firstEventMS
		outcomes[i], observations[i] = call.execution.outcome, call.execution.service.String()
		reasons[i], unknownWrites[i] = string(call.execution.reason), call.execution.writeUnknown
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := l.resources.DB.Exec(ctx, `INSERT INTO audit.calls(
  occurred_at, request_id, app_id, api_id, method, status, code, latency_ms, event_count, response_bytes,
  first_event_ms, outcome, service_observation, termination_reason, write_outcome_unknown, response_format, timing, version_id, trace_id, span_id, service_id, deviation
)
SELECT * FROM unnest(
  $1::timestamptz[], $2::text[], $3::text[], $4::text[], $5::text[], $6::int[], $7::text[], $8::int[], $9::bigint[],
  $10::bigint[], $11::bigint[], $12::text[], $13::text[], $14::text[], $15::boolean[], $16::text[], $17::jsonb[], $18::bigint[], $19::text[], $20::text[], $21::text[]::uuid[], $22::text[]
)`, at, requestIDs, appIDs, apiIDs, methods, statuses, codes, latencies, events, bytes, first, outcomes, observations, reasons, unknownWrites, formats, timings, versions, traceIDs, spanIDs, services, deviations)
	if err != nil {
		l.dropped.Add(uint64(len(batch)))
		slog.Warn("gateway call audit batch unavailable", "count", len(batch))
		return
	}
	l.written.Add(uint64(len(batch)))
}

type metrics struct {
	stages          stageMetrics
	requests        requestMetrics
	streams         streamMetrics
	responses       [6]atomic.Uint64
	releaseFailures atomic.Uint64
}

func (m *metrics) observe(status int) {
	group := status / 100
	if group >= 2 && group < len(m.responses) {
		m.responses[group].Add(1)
	}
}

func (s *Service) writeMetrics(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	w.Header().Set("Cache-Control", "no-store")
	s.metrics.stages.write(w)
	s.metrics.requests.write(w)
	s.writeOperationalMetrics(w)
	s.writeStreamMetrics(w)
	if s.successRecorder != nil {
		s.successRecorder.writeMetrics(w)
	}
	_, _ = fmt.Fprintln(w, "# TYPE sonaops_gateway_responses_total counter")
	for status := 2; status <= 5; status++ {
		_, _ = fmt.Fprintf(w, "sonaops_gateway_responses_total{status_class=\"%dxx\"} %d\n", status, s.metrics.responses[status].Load())
	}
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_audit_written_total counter\nsonaops_gateway_audit_written_total %d\n", s.logger.written.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_audit_dropped_total counter\nsonaops_gateway_audit_dropped_total %d\n", s.logger.dropped.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_audit_queued gauge\nsonaops_gateway_audit_queued %d\n", len(s.logger.queue))
	var version, generation int64
	var schema int
	if current := s.releaseState().snapshot; current != nil {
		version, generation = current.version, current.generation
		schema = current.schema
	}
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_release_version gauge\nsonaops_gateway_release_version %d\n", version)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_release_generation gauge\nsonaops_gateway_release_generation %d\n", generation)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_release_schema_version gauge\nsonaops_gateway_release_schema_version %d\n", schema)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_release_load_failures_total counter\nsonaops_gateway_release_load_failures_total %d\n", s.metrics.releaseFailures.Load())
}
