package statistics

import (
	"context"
	"time"

	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

// RetainedSince uses the observation time, including for a query ending in the past.
func RetainedSince(ctx context.Context, db store.DBTX, observedAt time.Time) (time.Time, error) {
	_, policy, err := platform.ReadOperatingPolicy(ctx, store.New(db))
	if err != nil {
		return time.Time{}, err
	}
	var since time.Time
	err = db.QueryRow(ctx, "SELECT audit.call_history_since($1,$2)", observedAt, policy.CallRetentionDays).Scan(&since)
	return since.UTC(), err
}
