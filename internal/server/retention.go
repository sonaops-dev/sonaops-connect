package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

func (s *service) retain(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	var managementSweep time.Time
	for ctx.Err() == nil {
		s.retainCalls(ctx)
		if now := time.Now(); !now.Before(managementSweep) {
			s.retainManagement(ctx)
			managementSweep = now.Add(time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s *service) retentionFailed(ctx context.Context, operation string, err error) {
	s.retentionFailures.Add(1)
	slog.WarnContext(ctx, "retention operation failed", "operation", operation, "error", err)
}

func (s *service) retainCalls(ctx context.Context) {
	// Prepare current and future partitions independently of pruning. Lock
	// contention dropping an old partition must not undo future coverage.
	prepare, stop := context.WithTimeout(ctx, 3*time.Second)
	_, err := s.DB.Exec(prepare, "SELECT audit.prepare_call_partitions()")
	stop()
	if err != nil && ctx.Err() == nil {
		s.retentionFailed(ctx, "prepare_call_partitions", err)
	}
	policy, ok := s.policy.Current()
	if !ok || ctx.Err() != nil {
		return
	}

	drop, stop := context.WithTimeout(ctx, 3*time.Second)
	_, err = s.DB.Exec(drop, "SELECT audit.drop_expired_call_partition($1)", policy.CallRetentionDays)
	stop()
	if err != nil && ctx.Err() == nil {
		s.retentionFailed(ctx, "drop_expired_call_partition", err)
	}

	// Bound work at the rolling cutoff. A complete day is removed by dropping
	// its partition on a later pass, even if boundary cleanup falls behind.
	boundary, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	for range 10 {
		var removed int
		err := s.DB.QueryRow(boundary, "SELECT audit.prune_call_boundary($1)", policy.CallRetentionDays).Scan(&removed)
		if err != nil {
			if ctx.Err() == nil {
				s.retentionFailed(ctx, "prune_call_boundary", err)
			}
			return
		}
		if removed == 0 {
			return
		}
	}
}

func (s *service) retainManagement(ctx context.Context) {
	parent := ctx
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		if parent.Err() == nil {
			s.retentionFailed(ctx, "begin_management_retention", err)
		}
		return
	}
	defer tx.Rollback(ctx)
	var acquired bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(802551)").Scan(&acquired); err != nil {
		s.retentionFailed(ctx, "lock_management_retention", err)
		return
	}
	if !acquired {
		return
	}
	if _, err := tx.Exec(ctx, "SELECT management.prune_temporary_state()"); err != nil {
		s.retentionFailed(ctx, "prune_temporary_state", err)
		return
	}
	if policy, ok := s.policy.Current(); ok {
		if _, err := tx.Exec(ctx, `DELETE FROM audit.events WHERE id IN (
SELECT id FROM audit.events WHERE occurred_at < now()-make_interval(days=>$1) ORDER BY occurred_at LIMIT 100000)`,
			policy.AuditRetentionDays); err != nil {
			s.retentionFailed(ctx, "prune_audit_events", err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		s.retentionFailed(ctx, "commit_management_retention", err)
	}
}

func (s *service) writeRetentionMetrics(w http.ResponseWriter, r *http.Request) {
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_server_retention_failures_total counter\nsonaops_server_retention_failures_total %d\n",
		s.retentionFailures.Load())
	policy, ok := s.policy.Current()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	var expiredAge, coverage float64
	err := s.DB.QueryRow(ctx, `
WITH boundary AS (
  SELECT now()-make_interval(hours=>$1::int*24) AS cutoff, (now() AT TIME ZONE 'UTC')::date AS today
), oldest AS (
  SELECT c.occurred_at FROM audit.calls c, boundary WHERE c.occurred_at < boundary.cutoff
  ORDER BY c.occurred_at LIMIT 1
), missing AS (
  SELECT min(b.today+days.day_offset) AS first_day
  FROM boundary b CROSS JOIN generate_series(0,8) AS days(day_offset)
  WHERE NOT EXISTS (SELECT FROM audit.call_partitions() p WHERE p.utc_day=b.today+days.day_offset)
)
SELECT coalesce(EXTRACT(epoch FROM (boundary.cutoff-oldest.occurred_at)),0)::float8,
       greatest(EXTRACT(epoch FROM ((missing.first_day::timestamp AT TIME ZONE 'UTC')-now())),0)::float8
FROM boundary CROSS JOIN missing LEFT JOIN oldest ON true`, policy.CallRetentionDays).Scan(&expiredAge, &coverage)
	if err != nil {
		slog.DebugContext(ctx, "call retention metrics unavailable", "error", err)
		return
	}
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_server_call_retention_overdue_seconds gauge\nsonaops_server_call_retention_overdue_seconds %.3f\n", expiredAge)
	_, _ = fmt.Fprintf(w, "# TYPE sonaops_server_call_partition_coverage_seconds gauge\nsonaops_server_call_partition_coverage_seconds %.3f\n", coverage)
}
