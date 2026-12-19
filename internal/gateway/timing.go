package gateway

import (
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// Accumulate before rounding so many short streaming writes remain measurable.
type interval struct {
	elapsed  time.Duration
	observed bool
}

func (d *interval) add(elapsed time.Duration) {
	d.elapsed += elapsed
	d.observed = true
}

func (d interval) micros() *int64 {
	if !d.observed {
		return nil
	}
	return new(d.elapsed.Microseconds())
}

type requestPhase uint8

const (
	phaseIdle requestPhase = iota
	phaseAuthentication
	phaseAuthorization
	phaseAdmission
	phaseRequestMapping
	phaseResponseMapping
	phaseCount
)

// Only the owning goroutine advances the phase. Duplex relays accumulate
// separately and merge once both directions have stopped.
type timeline struct {
	span     trace.Span
	start    time.Time
	active   requestPhase
	since    time.Time
	phases   [phaseCount]interval
	attempts []contract.CallAttempt
}

func (t *timeline) phase(next requestPhase) {
	t.advance(next, time.Now())
}

func (t *timeline) advance(next requestPhase, now time.Time) {
	if t.active != phaseIdle {
		t.phases[t.active].add(now.Sub(t.since))
	}
	t.active, t.since = next, now
}

func (t *timeline) finish(writes interval) contract.CallTiming {
	if t.active != phaseIdle {
		t.phase(phaseIdle)
	}
	if t.attempts == nil {
		t.attempts = []contract.CallAttempt{}
	}
	return contract.CallTiming{
		Authentication:  t.phases[phaseAuthentication].micros(),
		Authorization:   t.phases[phaseAuthorization].micros(),
		Admission:       t.phases[phaseAdmission].micros(),
		RequestMapping:  t.phases[phaseRequestMapping].micros(),
		ResponseMapping: t.phases[phaseResponseMapping].micros(),
		DownstreamWrite: writes.micros(),
		Attempts:        t.attempts,
	}
}

// Only the trace callbacks share state with the request goroutine. They never
// hold a reference to the request timeline or the queued audit entry.
type attemptTrace struct {
	mu        sync.Mutex
	start     time.Time
	sealed    bool
	firstByte *int64
	reused    *bool
}

func (a *attemptTrace) gotConn(info httptrace.GotConnInfo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.sealed {
		a.reused = new(info.Reused)
	}
}

func (a *attemptTrace) first(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.sealed && a.firstByte == nil {
		a.firstByte = new(now.Sub(a.start).Microseconds())
	}
}

func (a *attemptTrace) seal(response *http.Response, now time.Time) contract.CallAttempt {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sealed = true
	attempt := contract.CallAttempt{Duration: now.Sub(a.start).Microseconds(), FirstByte: a.firstByte, Reused: a.reused, Result: "transport_error"}
	if response != nil {
		attempt.Status = new(response.StatusCode)
		attempt.Headers = new(attempt.Duration)
		attempt.Result = "response"
	}
	return attempt
}

func (t *timeline) send(req *http.Request, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	if t.start.IsZero() || len(t.attempts) >= contract.MaxCallAttempts {
		return send(req)
	}
	var child trace.Span
	if t.span != nil {
		req, child = t.startAttempt(req)
		defer child.End()
	}
	a := &attemptTrace{start: time.Now()}
	trace := &httptrace.ClientTrace{GotConn: a.gotConn, GotFirstResponseByte: func() { a.first(time.Now()) }}
	response, err := send(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	attempt := a.seal(response, time.Now())
	if child != nil {
		if response != nil {
			child.SetAttributes(attribute.Int("http.response.status_code", response.StatusCode))
		}
		if err != nil || response == nil || response.StatusCode >= 400 {
			child.SetStatus(codes.Error, "upstream request failed")
		}
	}
	attempt.Offset = a.start.Sub(t.start).Microseconds()
	t.attempts = append(t.attempts, attempt)
	return response, err
}

func (t *timeline) waited(start time.Time) {
	if n := len(t.attempts); n > 0 {
		t.attempts[n-1].RetryWait = new(time.Since(start).Microseconds())
	}
}

// Measure the HTTP upgrade before the WebSocket library reads a rejected body.
type upgradeTransport struct {
	base     http.RoundTripper
	timeline *timeline
}

func (u upgradeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return u.timeline.send(r, u.base.RoundTrip)
}
