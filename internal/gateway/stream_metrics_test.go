package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamMetricsSeparateHandshakeAndCompletionAndBoundLabels(t *testing.T) {
	s := &Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	current := &snapshot{}
	s.release.Store(current)
	m := &s.metrics.streams
	m.start("finite")
	finish := m.begin(current, "finite")
	live := httptest.NewRecorder()
	s.writeMetrics(live)
	if !strings.Contains(live.Body.String(), "sonaops_gateway_streams_active 1\n") || !strings.Contains(live.Body.String(), `sonaops_gateway_stream_handshakes_total{kind="finite",result="accepted"} 1`) {
		t.Fatal(live.Body.String())
	}
	now := time.Now()
	m.observe(callRecord{streamKind: "finite", streamHandshake: true, handshakeAt: now.Add(-2 * time.Second), code: "OK", status: 200, events: 3, bytes: 250, firstEventMS: 40}, now)
	finish()
	m.start("finite")
	finish = m.begin(current, "finite")
	m.observe(callRecord{streamKind: "finite", streamHandshake: true, handshakeAt: now.Add(-time.Second), code: "UPSTREAM_RESPONSE_INVALID", status: 200, events: 1, bytes: 100, firstEventMS: 100}, now)
	finish()
	m.start("subscription")
	m.observe(callRecord{streamKind: "subscription", code: "STREAM_LIMIT_EXCEEDED", status: 429}, now)
	m.start("finite")
	m.observe(callRecord{streamKind: "finite", code: "attacker-app-request-label", status: 403, appID: "private-app", requestID: "private-request"}, now)
	recorded := httptest.NewRecorder()
	s.writeMetrics(recorded)
	output := recorded.Body.String()
	for _, expected := range []string{
		"sonaops_gateway_streams_active 0\n",
		`sonaops_gateway_stream_handshakes_total{kind="finite",result="accepted"} 2`,
		`sonaops_gateway_stream_outcomes_total{kind="finite",outcome="completed"} 1`,
		`sonaops_gateway_stream_outcomes_total{kind="finite",outcome="invalid_response"} 1`,
		`sonaops_gateway_stream_rejections_total{kind="subscription",reason="concurrency"} 1`,
		`sonaops_gateway_stream_events_total{kind="finite"} 4`,
		`sonaops_gateway_stream_bytes_total{kind="finite"} 350`,
		`sonaops_gateway_stream_first_event_seconds_bucket{kind="finite",le="0.05"} 1`,
		`sonaops_gateway_stream_first_event_seconds_count{kind="finite"} 2`,
		`sonaops_gateway_stream_first_event_seconds_sum{kind="finite"} 0.140`,
		`sonaops_gateway_stream_duration_seconds_sum{kind="finite"} 3.000`,
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("missing %s\n%s", expected, output)
		}
	}
	for _, private := range []string{"attacker-app-request-label", "private-app", "private-request"} {
		if strings.Contains(output, private) {
			t.Fatal("unbounded or private metric label", output)
		}
	}
}

func TestOldGenerationStreamGaugeTracksSnapshotSwitchAndDrain(t *testing.T) {
	s := &Service{logger: &callLogger{queue: make(chan callRecord, 1)}}
	old, current := &snapshot{}, &snapshot{}
	s.release.Store(old)
	finishOld := s.metrics.streams.begin(old, "subscription")
	s.release.Store(current)
	finishCurrent := s.metrics.streams.begin(current, "finite")
	response := httptest.NewRecorder()
	s.writeMetrics(response)
	if !strings.Contains(response.Body.String(), "sonaops_gateway_streams_active 2\n") || !strings.Contains(response.Body.String(), "sonaops_gateway_streams_old_generation 1\n") {
		t.Fatal(response.Body.String())
	}
	finishOld()
	response = httptest.NewRecorder()
	s.writeMetrics(response)
	if !strings.Contains(response.Body.String(), "sonaops_gateway_streams_active 1\n") || !strings.Contains(response.Body.String(), "sonaops_gateway_streams_old_generation 0\n") {
		t.Fatal(response.Body.String())
	}
	finishCurrent()
	if s.metrics.streams.active.Load() != 0 || old.streams.Load() != 0 || current.streams.Load() != 0 {
		t.Fatal("stream gauges leaked after drain")
	}
}
