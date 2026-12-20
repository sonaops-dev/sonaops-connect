package gateway

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func TestApplicationSuccessRetriesAndRetainsEarlierInFlightCompletion(t *testing.T) {
	app, _ := platform.ParseUUID(platform.UUID())
	now := time.Now()
	earliest := now.Add(-2 * time.Second)
	var attempts []time.Time
	r := &applicationSuccessRecorder{pending: make(map[pgtype.UUID]pendingApplicationSuccess)}
	r.persist = func(_ context.Context, arg store.RecordApplicationSuccessesParams) error {
		apps, times := arg.ApplicationIds, arg.SuccessTimes
		if len(apps) != 1 || apps[0] != app {
			t.Fatalf("first success write should coalesce by application: %v", apps)
		}
		attempts = append(attempts, times[0].Time)
		switch len(attempts) {
		case 1:
			return errors.New("database unavailable")
		case 2:
			r.enqueue(app, earliest)
		}
		return nil
	}
	confirmation := r.enqueue(app, now.Add(-time.Second))
	if r.enqueue(app, now) != confirmation {
		t.Fatal("concurrent candidates did not share one confirmation")
	}
	r.flush(true)
	if r.enqueue(app, now) != nil {
		t.Fatal("a failed batch caused another request to wait during backoff")
	}
	r.flush(true)
	if len(attempts) != 1 {
		t.Fatal("a new candidate triggered a write during backoff")
	}
	r.flush(false)
	select {
	case <-confirmation:
		t.Fatal("confirmed while an earlier candidate was still pending")
	default:
	}
	r.flush(true)
	select {
	case <-confirmation:
	default:
		t.Fatal("the earliest write was not confirmed")
	}
	want := []time.Time{now.Add(-time.Second), now.Add(-time.Second), earliest}
	if !slices.EqualFunc(attempts, want, time.Time.Equal) || len(r.pending) != 0 || r.retries.Load() != 1 {
		t.Fatalf("attempts %v, pending %v, retries %d", attempts, r.pending, r.retries.Load())
	}
}

func TestApplicationFirstSuccessWakesWriterAndSharesCommit(t *testing.T) {
	app, _ := platform.ParseUUID(platform.UUID())
	at := time.Now()
	writes := make(chan store.RecordApplicationSuccessesParams, 2)
	commit := make(chan struct{})
	r := newApplicationSuccessRecorder(func(ctx context.Context, batch store.RecordApplicationSuccessesParams) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case writes <- batch:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-commit:
			return nil
		}
	})
	t.Cleanup(func() { <-r.close() })
	confirmed := r.enqueue(app, at)
	select {
	case batch := <-writes:
		if len(batch.ApplicationIds) != 1 || batch.ApplicationIds[0] != app || !batch.SuccessTimes[0].Time.Equal(at) {
			t.Fatalf("wrong initial batch: %+v", batch)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("new candidate did not wake the writer before the retry tick")
	}
	var callers sync.WaitGroup
	for range 32 {
		callers.Go(func() {
			if r.enqueue(app, at.Add(time.Second)) != confirmed {
				t.Error("another completion opened a duplicate write")
			}
		})
	}
	callers.Wait()
	select {
	case <-confirmed:
		t.Fatal("record confirmed before persistence")
	default:
	}
	close(commit)
	select {
	case <-confirmed:
	case <-time.After(time.Second):
		t.Fatal("committed batch did not notify waiting requests")
	}
	<-r.close()
	if len(writes) != 0 {
		t.Fatal("coalesced completions wrote again on shutdown")
	}
}

func TestApplicationSuccessWaitIsBoundedAndGracefulCloseConfirmsPending(t *testing.T) {
	app, _ := platform.ParseUUID(platform.UUID())
	commit := make(chan struct{})
	r := newApplicationSuccessRecorder(func(ctx context.Context, _ store.RecordApplicationSuccessesParams) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-commit:
			return nil
		}
	})
	t.Cleanup(func() { <-r.close() })
	start := time.Now()
	r.confirm(app, start)
	if elapsed := time.Since(start); elapsed < applicationSuccessWait || elapsed > time.Second || r.waitTimeouts.Load() != 1 {
		t.Fatalf("unexpected request wait: %v, timeouts %d", elapsed, r.waitTimeouts.Load())
	}
	confirmed := r.enqueue(app, start)
	done := r.close()
	close(commit)
	<-done
	select {
	case <-confirmed:
	default:
		t.Fatal("request timeout discarded a pending success during graceful close")
	}
}
