package gateway

import (
	"container/list"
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
	applicationSuccessBatchSize    = 128
	applicationSuccessWait         = 200 * time.Millisecond
	applicationSuccessRetryDelay   = time.Second
	applicationSuccessWriteTimeout = 2 * time.Second
)

type pendingApplicationSuccess struct {
	application pgtype.UUID
	at          time.Time
	retryAt     time.Time
	confirmed   chan struct{}
}

// Each application retains its earliest observed successful call until its
// timestamp is confirmed by PostgreSQL. The audit queue is independent.
type applicationSuccessRecorder struct {
	persist      func(context.Context, store.RecordApplicationSuccessesParams) ([]pgtype.UUID, error)
	mu           sync.Mutex
	queue        list.List
	pending      map[pgtype.UUID]*list.Element
	backoffUntil time.Time
	closed       bool
	wake         chan struct{}
	stop         chan struct{}
	done         chan struct{}
	dropped      atomic.Uint64
	retries      atomic.Uint64
	deferred     atomic.Uint64
	waitTimeouts atomic.Uint64
}

func newApplicationSuccessRecorder(persist func(context.Context, store.RecordApplicationSuccessesParams) ([]pgtype.UUID, error)) *applicationSuccessRecorder {
	r := &applicationSuccessRecorder{
		persist: persist,
		pending: make(map[pgtype.UUID]*list.Element),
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
	element := r.pending[application]
	changed := element == nil
	if element == nil {
		if len(r.pending) == pendingApplicationSuccessLimit {
			r.dropped.Add(1)
			return nil
		}
		element = r.queue.PushBack(&pendingApplicationSuccess{application: application, at: at, confirmed: make(chan struct{})})
		r.pending[application] = element
	}
	entry := element.Value.(*pendingApplicationSuccess)
	if at.Before(entry.at) {
		entry.at = at
		changed = true
	}
	now := time.Now()
	if now.Before(r.backoffUntil) || now.Before(entry.retryAt) {
		return nil
	}
	if changed {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
	return entry.confirmed
}

func (r *applicationSuccessRecorder) run() {
	defer close(r.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var scheduled <-chan time.Time
	for {
		select {
		case <-r.stop:
			r.drain()
			return
		case <-r.wake:
		case <-scheduled:
		}
		next := r.flush(context.Background(), time.Now())
		timer.Stop()
		scheduled = nil
		if !next.IsZero() {
			timer.Reset(time.Until(next))
			scheduled = timer.C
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

func (r *applicationSuccessRecorder) drain() {
	ctx, cancel := context.WithTimeout(context.Background(), applicationSuccessWriteTimeout)
	defer cancel()
	for ctx.Err() == nil {
		next := r.flush(ctx, time.Now())
		if next.IsZero() {
			break
		}
		if delay := time.Until(next); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
			timer.Stop()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropped.Add(uint64(len(r.pending)))
	clear(r.pending)
	r.queue.Init()
}

func (r *applicationSuccessRecorder) flush(ctx context.Context, now time.Time) time.Time {
	r.mu.Lock()
	if retryAt := r.backoffUntil; now.Before(retryAt) {
		r.mu.Unlock()
		return retryAt
	}
	size := min(len(r.pending), applicationSuccessBatchSize)
	batch := store.RecordApplicationSuccessesParams{
		ApplicationIds: make([]pgtype.UUID, 0, size),
		SuccessTimes:   make([]pgtype.Timestamptz, 0, size),
	}
	var next time.Time
	for e := r.queue.Front(); e != nil && len(batch.ApplicationIds) < size; e = e.Next() {
		entry := e.Value.(*pendingApplicationSuccess)
		if now.Before(entry.retryAt) {
			if next.IsZero() || entry.retryAt.Before(next) {
				next = entry.retryAt
			}
			continue
		}
		batch.ApplicationIds = append(batch.ApplicationIds, entry.application)
		batch.SuccessTimes = append(batch.SuccessTimes, pgtype.Timestamptz{Time: entry.at, Valid: true})
	}
	r.mu.Unlock()
	if len(batch.ApplicationIds) == 0 {
		return next
	}

	write, cancel := context.WithTimeout(ctx, applicationSuccessWriteTimeout)
	confirmed, err := r.persist(write, batch)
	cancel()
	finishedAt := time.Now()
	next = r.finishBatch(batch, confirmed, err, finishedAt)
	if err != nil {
		slog.Warn("application first success write failed", "applications", len(batch.ApplicationIds))
	}
	return next
}

func (r *applicationSuccessRecorder) finishBatch(batch store.RecordApplicationSuccessesParams, confirmed []pgtype.UUID, err error, finishedAt time.Time) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	retryAt := finishedAt.Add(applicationSuccessRetryDelay)
	if err != nil {
		for _, application := range batch.ApplicationIds {
			r.queue.MoveToBack(r.pending[application])
		}
		r.backoffUntil = retryAt
		r.retries.Add(1)
		return retryAt
	}
	committed := make(map[pgtype.UUID]struct{}, len(confirmed))
	for _, application := range confirmed {
		committed[application] = struct{}{}
	}
	for i, application := range batch.ApplicationIds {
		element := r.pending[application]
		entry := element.Value.(*pendingApplicationSuccess)
		if _, ok := committed[application]; !ok {
			entry.retryAt = retryAt
			r.deferred.Add(1)
		} else if !entry.at.Before(batch.SuccessTimes[i].Time) {
			close(entry.confirmed)
			delete(r.pending, application)
			r.queue.Remove(element)
			continue
		}
		// Other ready applications get a turn before retrying this one.
		r.queue.MoveToBack(element)
	}
	if len(r.pending) == 0 {
		return time.Time{}
	}
	return finishedAt
}

func (r *applicationSuccessRecorder) writeMetrics(w io.Writer) {
	r.mu.Lock()
	pending := len(r.pending)
	r.mu.Unlock()
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_pending gauge\nsonaops_gateway_application_first_success_pending %d\n", pending)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_retries_total counter\nsonaops_gateway_application_first_success_retries_total %d\n", r.retries.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_deferred_total counter\nsonaops_gateway_application_first_success_deferred_total %d\n", r.deferred.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_dropped_total counter\nsonaops_gateway_application_first_success_dropped_total %d\n", r.dropped.Load())
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_gateway_application_first_success_wait_timeouts_total counter\nsonaops_gateway_application_first_success_wait_timeouts_total %d\n", r.waitTimeouts.Load())
}
