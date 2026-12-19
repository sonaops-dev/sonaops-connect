package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	workerCount    = 4
	attemptTimeout = 10 * time.Second
	leaseSeconds   = 30
	maxAttempts    = 8
	cleanupBatch   = 100
)

type claimedDelivery struct {
	id           string
	eventID      string
	endpointID   string
	targetURL    string
	source       string
	payload      []byte
	attempt      int
	cycleAttempt int
	lease        string
	expiresAt    time.Time
}

type attemptResult struct {
	status     *int
	reason     string
	retry      bool
	retryAfter time.Duration
}

func (s *Service) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for range workerCount {
		workers.Go(func() { s.runWorker(ctx) })
	}
	workers.Go(func() { s.runCleanup(ctx) })
	workers.Wait()
}

func (s *Service) runWorker(ctx context.Context) {
	for ctx.Err() == nil {
		hadWork, err := s.workOne(ctx)
		if hadWork && err == nil {
			continue
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("webhook delivery queue unavailable")
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Service) runCleanup(ctx context.Context) {
	for ctx.Err() == nil {
		next := time.Minute
		removed, err := s.purgeExpired(ctx)
		if err != nil && ctx.Err() == nil {
			s.cleanupFailures.Add(1)
			slog.Warn("webhook delivery retention unavailable")
		}
		if removed == cleanupBatch {
			// A full batch indicates that more eligible events may remain.
			next = time.Second
		}
		timer := time.NewTimer(next)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Service) purgeExpired(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var removed int64
	err := s.db.QueryRow(ctx, "SELECT management.prune_webhook_delivery_events($1)", cleanupBatch).Scan(&removed)
	if err != nil {
		return 0, err
	}
	s.cleanupRemoved.Add(uint64(removed))
	return removed, nil
}

func (s *Service) workOne(ctx context.Context) (bool, error) {
	item, hadWork, err := s.claim(ctx)
	if err != nil || item == nil {
		return hadWork, err
	}
	deadlineCtx, cancelExpiry := context.WithDeadline(ctx, item.expiresAt)
	attemptCtx, cancelAttempt := context.WithTimeout(deadlineCtx, attemptTimeout)
	result := s.dispatch(attemptCtx, item)
	cancelAttempt()
	cancelExpiry()
	// Preserve the outcome of an in-flight attempt during a normal shutdown.
	// A crash leaves the attempt to the next worker after lease expiration.
	settleCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	return true, s.settle(settleCtx, item, result)
}

func (s *Service) claim(ctx context.Context) (*claimedDelivery, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)
	var item claimedDelivery
	var state string
	var expired bool
	err = tx.QueryRow(ctx, `
SELECT d.id::text, d.event_id::text, d.endpoint_id, d.target_url, d.state, d.attempts, d.cycle_attempts,
  e.source, e.body_ciphertext, e.expires_at, e.expires_at <= now()
FROM management.webhook_deliveries d
JOIN management.webhook_delivery_events e ON e.id=d.event_id
JOIN management.event_endpoints endpoint ON endpoint.id=d.endpoint_id
WHERE d.state IN ('pending', 'sending') AND d.next_attempt_at <= now()
  AND (d.state='sending' OR NOT EXISTS (
    SELECT 1 FROM management.webhook_deliveries occupied
    WHERE occupied.endpoint_id=d.endpoint_id AND occupied.state='sending'
  ))
ORDER BY d.next_attempt_at, d.id FOR UPDATE OF d,endpoint SKIP LOCKED LIMIT 1`).Scan(
		&item.id, &item.eventID, &item.endpointID, &item.targetURL, &state, &item.attempt, &item.cycleAttempt,
		&item.source, &item.payload, &item.expiresAt, &expired,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if state == "sending" {
		_, err := tx.Exec(ctx, `
UPDATE management.webhook_delivery_attempts
SET outcome='lease_expired', reason='lease_expired', finished_at=now()
WHERE delivery_id=$1 AND number=$2 AND outcome='sending'`, item.id, item.attempt)
		if err != nil {
			return nil, false, err
		}
	}
	if expired || item.cycleAttempt >= maxAttempts {
		reason := "lease_expired"
		if expired {
			reason = "retention_expired"
		}
		if _, err := tx.Exec(ctx, `
UPDATE management.webhook_deliveries
SET state='failed', lease_token=NULL, last_reason=$2, last_status=NULL, updated_at=now()
WHERE id=$1`, item.id, reason); err != nil {
			return nil, false, err
		}
		return nil, true, tx.Commit(ctx)
	}
	item.attempt++
	item.cycleAttempt++
	item.lease = platform.UUID()
	// The endpoint lock serializes claims. Recheck availability with a fresh
	// statement snapshot after acquiring it, since another worker may have
	// committed its lease after the first statement began.
	tag, err := tx.Exec(ctx, `
UPDATE management.webhook_deliveries
SET state='sending', attempts=attempts+1, cycle_attempts=cycle_attempts+1,
 next_attempt_at=now() + make_interval(secs => $2), lease_token=$3, updated_at=now()
WHERE id=$1 AND (state='sending' OR NOT EXISTS (
  SELECT 1 FROM management.webhook_deliveries occupied
  WHERE occupied.endpoint_id=$4 AND occupied.state='sending'
))`, item.id, leaseSeconds, item.lease, item.endpointID)
	if err != nil {
		return nil, false, err
	}
	if tag.RowsAffected() == 0 {
		return nil, true, nil
	}
	if _, err = tx.Exec(ctx, `INSERT INTO management.webhook_delivery_attempts(delivery_id, number)
VALUES($1, $2)`, item.id, item.attempt); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return &item, true, nil
}

func (s *Service) dispatch(ctx context.Context, item *claimedDelivery) attemptResult {
	if ctx.Err() != nil {
		return attemptResult{reason: "cancelled", retry: true}
	}
	var keyID string
	var encryptedKey []byte
	err := s.db.QueryRow(ctx, `
SELECT credential_id::text, credential_ciphertext
FROM management.authorized_event_deliveries WHERE id=$1`, item.id).Scan(&keyID, &encryptedKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return attemptResult{reason: "authorization_revoked"}
	}
	if err != nil {
		return attemptResult{reason: "storage_unavailable", retry: true}
	}
	key, err := platform.OpenAuthSecret(s.masterKey, item.endpointID, "", keyID, "webhook-delivery-signing", encryptedKey)
	if err != nil {
		return attemptResult{reason: "signing_key_unavailable"}
	}
	defer clear(key)
	payload, err := platform.OpenAuthSecret(s.masterKey, item.source, "", item.eventID, "webhook-delivery-event", item.payload)
	if err != nil {
		return attemptResult{reason: "event_unavailable"}
	}
	defer clear(payload)
	target, err := s.policy.target(item.targetURL)
	if err != nil {
		return attemptResult{reason: "target_restricted"}
	}
	return postWebhook(ctx, s.client, target.String(), item.eventID, payload, key)
}

func signedPost(ctx context.Context, url, eventID string, payload, key []byte) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.GetBody = nil
	timestamp := time.Now()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(contract.WebhookIDHeader, eventID)
	request.Header.Set(contract.WebhookTimestampHeader, strconv.FormatInt(timestamp.Unix(), 10))
	request.Header.Set(contract.WebhookSignatureHeader, contract.SignStandardWebhook(key, eventID, timestamp, payload))
	return request, nil
}

func postWebhook(ctx context.Context, client *http.Client, url, eventID string, payload, key []byte) attemptResult {
	request, err := signedPost(ctx, url, eventID, payload, key)
	if err != nil {
		return attemptResult{reason: "target_restricted"}
	}
	response, err := client.Do(request)
	switch {
	case errors.Is(err, errRestricted):
		return attemptResult{reason: "target_restricted"}
	case errors.Is(err, errResolve):
		return attemptResult{reason: "resolve_failed", retry: true}
	case errors.Is(err, context.Canceled):
		return attemptResult{reason: "cancelled", retry: true}
	case errors.Is(err, context.DeadlineExceeded):
		return attemptResult{reason: "timeout", retry: true}
	case err != nil:
		return attemptResult{reason: "transport_failed", retry: true}
	}
	response.Body.Close()
	status := response.StatusCode
	switch {
	case status >= 200 && status <= 299:
		return attemptResult{status: &status, reason: "delivered"}
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 && status < 600:
		return attemptResult{
			status: &status, reason: "http_retryable", retry: true,
			retryAfter: retryAfter(response.Header.Get("Retry-After"), time.Now()),
		}
	default:
		return attemptResult{status: &status, reason: "http_rejected"}
	}
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return min(time.Duration(seconds)*time.Second, time.Hour)
	}
	if date, err := http.ParseTime(value); err == nil {
		return min(max(date.Sub(now), 0), time.Hour)
	}
	return 0
}

func backoff(attempt int) time.Duration {
	schedule := [...]time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}
	delay := schedule[min(max(attempt-1, 0), len(schedule)-1)]
	return delay + rand.N(delay/5)
}

func (s *Service) settle(ctx context.Context, item *claimedDelivery, result attemptResult) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	state, outcome, delaySeconds := "failed", "failed", 0.0
	if result.reason == "authorization_revoked" {
		state, outcome = "cancelled", "cancelled"
	} else if result.reason == "delivered" {
		state, outcome = "succeeded", "succeeded"
	} else if result.retry && item.cycleAttempt < maxAttempts {
		delay := max(backoff(item.cycleAttempt), result.retryAfter)
		if time.Now().Add(delay).Before(item.expiresAt) {
			state, outcome, delaySeconds = "pending", "retry", delay.Seconds()
		}
	}
	row, err := tx.Exec(ctx, `
UPDATE management.webhook_deliveries
SET state=$3, lease_token=NULL, last_reason=$4, last_status=$5,
  next_attempt_at=now() + make_interval(secs => $6), updated_at=now()
WHERE id=$1 AND lease_token=$2 AND state='sending' AND next_attempt_at > now()`,
		item.id, item.lease, state, result.reason, result.status, delaySeconds,
	)
	if err != nil || row.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE management.webhook_delivery_attempts
SET outcome=$3, reason=$4, status=$5, finished_at=now()
WHERE delivery_id=$1 AND number=$2 AND outcome='sending'`,
		item.id, item.attempt, outcome, result.reason, result.status,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) Metrics(ctx context.Context, w io.Writer) error {
	rows, err := s.db.Query(ctx, `
SELECT 'deliveries', state, count(*) FROM management.webhook_deliveries GROUP BY state
UNION ALL
SELECT 'attempts', outcome, count(*) FROM management.webhook_delivery_attempts GROUP BY outcome
UNION ALL
SELECT 'backlog','due',count(*) FROM management.webhook_deliveries
 WHERE state IN ('pending','sending') AND next_attempt_at<=now()
UNION ALL
SELECT 'backlog','waiting_for_endpoint',count(*) FROM management.webhook_deliveries d
 WHERE d.state='pending' AND d.next_attempt_at<=now()
   AND EXISTS (SELECT 1 FROM management.webhook_deliveries occupied
               WHERE occupied.endpoint_id=d.endpoint_id AND occupied.state='sending')
UNION ALL
SELECT 'backlog','failed_over_day',count(*) FROM management.webhook_deliveries
 WHERE state='failed' AND updated_at<=now()-interval '24 hours'
UNION ALL
SELECT 'age','oldest',greatest(0,floor(extract(epoch FROM now()-min(created_at))))::bigint
 FROM management.webhook_deliveries WHERE state IN ('pending','sending')
UNION ALL
SELECT 'age','oldest_expired',greatest(0,floor(extract(epoch FROM now()-min(expires_at))))::bigint
 FROM management.webhook_delivery_events WHERE expires_at<=now()`)
	if err != nil {
		return err
	}
	defer rows.Close()
	values := make(map[string]int64)
	for rows.Next() {
		var metric, label string
		var count int64
		if err := rows.Scan(&metric, &label, &count); err != nil {
			return err
		}
		values[metric+":"+label] = count
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, group := range []struct {
		name   string
		labels []string
	}{
		{"backlog", []string{"due", "waiting_for_endpoint", "failed_over_day"}},
		{"deliveries", []string{"pending", "sending", "succeeded", "failed", "cancelled"}},
		{"attempts", []string{"sending", "succeeded", "retry", "failed", "cancelled", "lease_expired"}},
	} {
		if _, err := fmt.Fprintf(w, "# TYPE sonaops_webhook_%s gauge\n", group.name); err != nil {
			return err
		}
		for _, label := range group.labels {
			if _, err := fmt.Fprintf(w, "sonaops_webhook_%s{state=%q} %d\n", group.name, label, values[group.name+":"+label]); err != nil {
				return err
			}
		}
	}
	_, err = fmt.Fprintf(w, `# TYPE sonaops_webhook_oldest_backlog_seconds gauge
sonaops_webhook_oldest_backlog_seconds %d
# TYPE sonaops_webhook_oldest_expired_seconds gauge
sonaops_webhook_oldest_expired_seconds %d
# TYPE sonaops_webhook_cleanup_removed_events_total counter
sonaops_webhook_cleanup_removed_events_total %d
# TYPE sonaops_webhook_cleanup_failures_total counter
sonaops_webhook_cleanup_failures_total %d
`, values["age:oldest"], values["age:oldest_expired"], s.cleanupRemoved.Load(), s.cleanupFailures.Load())
	return err
}
