package gateway

import (
	"context"
	"errors"
	"slices"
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
	r := &applicationSuccessRecorder{pending: make(map[pgtype.UUID]time.Time)}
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
			r.record(app, earliest)
		}
		return nil
	}
	r.record(app, now.Add(-time.Second))
	r.record(app, now)
	for range 4 {
		r.flush()
	}
	want := []time.Time{now.Add(-time.Second), now.Add(-time.Second), earliest}
	if !slices.EqualFunc(attempts, want, time.Time.Equal) || len(r.pending) != 0 || r.retries.Load() != 1 {
		t.Fatalf("attempts %v, pending %v, retries %d", attempts, r.pending, r.retries.Load())
	}
}
