package gateway

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

const (
	pendingApplicationSuccessLimit = 4096
	applicationSuccessWait         = 200 * time.Millisecond
)

type pendingApplicationSuccess struct {
	at        time.Time
	confirmed chan struct{}
}

// Each application retains its earliest observed successful call until its
// timestamp is confirmed by PostgreSQL. The audit queue is independent.
type applicationSuccessRecorder struct {
	persist      func(context.Context, store.RecordApplicationSuccessesParams) error
	mu           sync.Mutex
	pending      map[pgtype.UUID]pendingApplicationSuccess
	retrying     bool
	closed       bool
	wake         chan struct{}
	stop         chan struct{}
	done         chan struct{}
	dropped      atomic.Uint64
	retries      atomic.Uint64
	waitTimeouts atomic.Uint64
}

func newApplicationSuccessRecorder(persist func(context.Context, store.RecordApplicationSuccessesParams) error) *applicationSuccessRecorder {
	r := &applicationSuccessRecorder{
		persist: persist,
		pending: make(map[pgtype.UUID]pendingApplicationSuccess),
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *applicationSuccessRecorder) confirm(application pgtype.UUID, at time.Time) {
	confirmed := r.enqueue(application, at)
	if confirmed == nil {
		return
	}
	timer := time.NewTimer(applicationSuccessWait)
	defer timer.Stop()
	select {
	case <-confirmed:
	case <-timer.C:
		r.waitTimeouts.Add(1)
	}
}

func (r *applicationSuccessRecorder) enqueue(application pgtype.UUID, at time.Time) <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		r.dropped.Add(1)
		return nil
	}
	entry, exists := r.pending[application]
	if !exists {
		if len(r.pending) == pendingApplicationSuccessLimit {
			r.dropped.Add(1)
			return nil
		}
		entry = pendingApplicationSuccess{at: at, confirmed: make(chan struct{})}
		r.pending[application] = entry
		r.signal()
	} else if at.Before(entry.at) {
		entry.at = at
		r.pending[application] = entry
		r.signal()
	}
	if r.retrying {
		return nil
	}
	return entry.confirmed
}

func (r *applicationSuccessRecorder) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *applicationSuccessRecorder) run() {
	defer close(r.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.stop:
			r.flush(false)
			r.mu.Lock()
			r.dropped.Add(uint64(len(r.pending)))
			clear(r.pending)
			r.mu.Unlock()
			return
		case <-r.wake:
			r.flush(true)
		case <-ticker.C:
			r.flush(false)
		}
	}
}

func (r *applicationSuccessRecorder) close() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed {
		r.closed = true
		close(r.stop)
	}
	return r.done
}

func (r *applicationSuccessRecorder) flush(immediate bool) {
	r.mu.Lock()
	if len(r.pending) == 0 || (immediate && r.retrying) {
		r.mu.Unlock()
		return
	}
	applications := make([]pgtype.UUID, 0, len(r.pending))
	times := make([]pgtype.Timestamptz, 0, len(r.pending))
	for application, entry := range r.pending {
		applications = append(applications, application)
		times = append(times, pgtype.Timestamptz{Time: entry.at, Valid: true})
	}
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.persist(ctx, store.RecordApplicationSuccessesParams{ApplicationIds: applications, SuccessTimes: times}); err != nil {
		r.mu.Lock()
		r.retrying = true
		r.mu.Unlock()
		r.retries.Add(1)
		slog.Warn("application first success write failed", "applications", len(applications))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retrying = false
	for i, application := range applications {
		// An earlier successful call may have finished during the write.
		entry := r.pending[application]
		if times[i].Time.Equal(entry.at) {
			close(entry.confirmed)
			delete(r.pending, application)
		}
	}
	if len(r.pending) != 0 {
		r.signal()
	}
}

func (r *applicationSuccessRecorder) writeMetrics(w io.Writer) {
	r.mu.Lock()
	pending := len(r.pending)
	r.mu.Unlock()
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_pending gauge\nsonaops_gateway_application_first_success_pending %d\n", pending)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_retries_total counter\nsonaops_gateway_application_first_success_retries_total %d\n", r.retries.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_dropped_total counter\nsonaops_gateway_application_first_success_dropped_total %d\n", r.dropped.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_wait_timeouts_total counter\nsonaops_gateway_application_first_success_wait_timeouts_total %d\n", r.waitTimeouts.Load())
}
