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

const pendingApplicationSuccessLimit = 4096

// Each application retains its earliest observed successful call until its
// timestamp is confirmed by PostgreSQL. The audit queue is independent.
type applicationSuccessRecorder struct {
	persist func(context.Context, store.RecordApplicationSuccessesParams) error
	mu      sync.Mutex
	pending map[pgtype.UUID]time.Time
	closed  bool
	stop    chan struct{}
	done    chan struct{}
	dropped atomic.Uint64
	retries atomic.Uint64
}

func newApplicationSuccessRecorder(persist func(context.Context, store.RecordApplicationSuccessesParams) error) *applicationSuccessRecorder {
	r := &applicationSuccessRecorder{
		persist: persist,
		pending: make(map[pgtype.UUID]time.Time),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *applicationSuccessRecorder) record(application pgtype.UUID, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		r.dropped.Add(1)
		return
	}
	if previous, ok := r.pending[application]; ok {
		if at.Before(previous) {
			r.pending[application] = at
		}
		return
	}
	if len(r.pending) == pendingApplicationSuccessLimit {
		r.dropped.Add(1)
		return
	}
	r.pending[application] = at
}

func (r *applicationSuccessRecorder) run() {
	defer close(r.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.stop:
			r.flush()
			return
		case <-ticker.C:
			r.flush()
		}
	}
}

func (r *applicationSuccessRecorder) close() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	close(r.stop)
	return r.done
}

func (r *applicationSuccessRecorder) flush() {
	r.mu.Lock()
	if len(r.pending) == 0 {
		r.mu.Unlock()
		return
	}
	applications := make([]pgtype.UUID, 0, len(r.pending))
	times := make([]pgtype.Timestamptz, 0, len(r.pending))
	for application, at := range r.pending {
		applications = append(applications, application)
		times = append(times, pgtype.Timestamptz{Time: at, Valid: true})
	}
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.persist(ctx, store.RecordApplicationSuccessesParams{ApplicationIds: applications, SuccessTimes: times}); err != nil {
		r.retries.Add(1)
		slog.Warn("application first success write failed", "applications", len(applications))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, application := range applications {
		// An earlier successful call may have finished during the write.
		if times[i].Time.Equal(r.pending[application]) {
			delete(r.pending, application)
		}
	}
}

func (r *applicationSuccessRecorder) writeMetrics(w io.Writer) {
	r.mu.Lock()
	pending := len(r.pending)
	r.mu.Unlock()
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_pending gauge\nsonaops_gateway_application_first_success_pending %d\n", pending)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_retries_total counter\nsonaops_gateway_application_first_success_retries_total %d\n", r.retries.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_dropped_total counter\nsonaops_gateway_application_first_success_dropped_total %d\n", r.dropped.Load())
}
