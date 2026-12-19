package webhook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	maxEventBytes      = 65536
	maxTargetsPerEvent = 16
	maxQueue           = 10000
	queueLock          = 1397706310
)

var (
	ErrInvalid     = errors.New("invalid webhook delivery configuration or event")
	ErrConflict    = errors.New("webhook delivery state conflicts with the request")
	ErrNotFound    = errors.New("webhook delivery resource not found")
	ErrCapacity    = errors.New("webhook delivery queue is at capacity")
	sourceEventKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type Service struct {
	db        *pgxpool.Pool
	masterKey []byte
	policy    egressPolicy
	client    *http.Client
	audit     func(context.Context, pgx.Tx, string, string) error
}

type TargetInput struct {
	Key string `json:"key"`
	URL string `json:"url"`
}
type Target struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	URL          string    `json:"url"`
	Enabled      bool      `json:"enabled"`
	CredentialID string    `json:"credential_id"`
	CreatedAt    time.Time `json:"created_at"`
	RotatedAt    time.Time `json:"rotated_at"`
}
type TargetCredential struct {
	Target Target `json:"target"`
	Secret string `json:"secret"`
}
type EventInput struct {
	ID      string          `json:"id"`
	Targets []string        `json:"targets"`
	Payload json.RawMessage `json:"payload"`
}
type Delivery struct {
	ID            string    `json:"id"`
	EventID       string    `json:"event_id"`
	TargetKey     string    `json:"target_key"`
	State         string    `json:"state"`
	Attempts      int       `json:"attempts"`
	Replays       int       `json:"replays"`
	LastReason    string    `json:"last_reason,omitempty"`
	LastStatus    *int      `json:"last_status,omitempty"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
type EventReceipt struct {
	ID         string     `json:"id"`
	Deliveries []Delivery `json:"deliveries"`
	Replayed   bool       `json:"replayed"`
}
type Attempt struct {
	Number     int        `json:"number"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Outcome    string     `json:"outcome"`
	Reason     string     `json:"reason,omitempty"`
	Status     *int       `json:"status,omitempty"`
}

func New(db *pgxpool.Pool, masterKey []byte, protectedCIDRs, protectedHosts []string) (*Service, error) {
	if db == nil || len(masterKey) != 32 {
		return nil, ErrInvalid
	}
	policy, err := newEgress(protectedCIDRs, protectedHosts)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, masterKey: bytes.Clone(masterKey), policy: policy, client: policy.client()}, nil
}

// SetAuditor installs the management audit callback before the Service is served.
func (s *Service) SetAuditor(auditor func(context.Context, pgx.Tx, string, string) error) {
	s.audit = auditor
}

func (s *Service) mutation(ctx context.Context, tx pgx.Tx, action, subject string) error {
	if s.audit != nil {
		if err := s.audit(ctx, tx, action, subject); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

const targetFields = "id::text, key, url, enabled, credential_id::text, created_at, rotated_at"

func scanTarget(row pgx.Row, out *Target) error {
	return row.Scan(&out.ID, &out.Key, &out.URL, &out.Enabled, &out.CredentialID, &out.CreatedAt, &out.RotatedAt)
}

func (s *Service) CreateTarget(ctx context.Context, input TargetInput) (TargetCredential, error) {
	var out TargetCredential
	origin, err := s.policy.target(input.URL)
	if err != nil || !contract.ResourceKey(input.Key) {
		return out, ErrInvalid
	}
	credentialID, key := platform.UUID(), platform.GenerateUpstreamKey()
	ciphertext, err := s.sealSigningKey(input.Key, credentialID, key)
	if err != nil {
		return out, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	err = scanTarget(tx.QueryRow(ctx, `
INSERT INTO management.webhook_delivery_targets(id, key, url, credential_id, credential_ciphertext)
VALUES($1, $2, $3, $4, $5) RETURNING `+targetFields, platform.UUID(), input.Key, origin.String(), credentialID, ciphertext), &out.Target)
	defer clear(key)
	if err != nil {
		return out, databaseError(err)
	}
	if err := s.mutation(ctx, tx, "webhook.target.create", out.Target.ID); err != nil {
		return TargetCredential{}, err
	}
	out.Secret = "whsec_" + base64.StdEncoding.EncodeToString(key)
	return out, nil
}

func (s *Service) RotateTarget(ctx context.Context, targetKey string) (TargetCredential, error) {
	var out TargetCredential
	if !contract.ResourceKey(targetKey) {
		return out, ErrInvalid
	}
	credentialID, key := platform.UUID(), platform.GenerateUpstreamKey()
	ciphertext, err := s.sealSigningKey(targetKey, credentialID, key)
	if err != nil {
		return out, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	err = scanTarget(tx.QueryRow(ctx, `
UPDATE management.webhook_delivery_targets
SET credential_id=$2, credential_ciphertext=$3, rotated_at=now()
WHERE key=$1 AND enabled RETURNING `+targetFields, targetKey, credentialID, ciphertext), &out.Target)
	defer clear(key)
	if err != nil {
		return out, databaseError(err)
	}
	if err := s.mutation(ctx, tx, "webhook.target.rotate", out.Target.ID); err != nil {
		return TargetCredential{}, err
	}
	out.Secret = "whsec_" + base64.StdEncoding.EncodeToString(key)
	return out, nil
}

func (s *Service) sealSigningKey(key, credentialID string, secret []byte) ([]byte, error) {
	return platform.SealAuthSecret(s.masterKey, key, "", credentialID, "webhook-delivery-signing", secret)
}

func (s *Service) DisableTarget(ctx context.Context, targetKey string) error {
	if !contract.ResourceKey(targetKey) {
		return ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `
UPDATE management.webhook_delivery_targets SET enabled=false WHERE key=$1 RETURNING id::text`, targetKey).Scan(&id)
	if err != nil {
		return databaseError(err)
	}
	return s.mutation(ctx, tx, "webhook.target.disable", id)
}

func (s *Service) ListTargets(ctx context.Context) ([]Target, error) {
	rows, err := s.db.Query(ctx, "SELECT "+targetFields+" FROM management.webhook_delivery_targets ORDER BY key LIMIT 1000")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Target{}
	for rows.Next() {
		var target Target
		if err := scanTarget(rows, &target); err != nil {
			return nil, err
		}
		out = append(out, target)
	}
	return out, rows.Err()
}

func (s *Service) Target(ctx context.Context, targetKey string) (Target, error) {
	var target Target
	if !contract.ResourceKey(targetKey) {
		return target, ErrInvalid
	}
	err := scanTarget(s.db.QueryRow(ctx, "SELECT "+targetFields+" FROM management.webhook_delivery_targets WHERE key=$1", targetKey), &target)
	return target, databaseError(err)
}

func ValidateEventInput(input EventInput) error {
	if !sourceEventKey.MatchString(input.ID) || len(input.Targets) < 1 || len(input.Targets) > maxTargetsPerEvent ||
		len(input.Payload) < 1 || len(input.Payload) > maxEventBytes || !utf8.Valid(input.Payload) || !json.Valid(input.Payload) {
		return ErrInvalid
	}
	for i, target := range input.Targets {
		if !contract.ResourceKey(target) || slices.Contains(input.Targets[:i], target) {
			return ErrInvalid
		}
	}
	return nil
}

func validateEvent(source string, input EventInput) ([]string, [32]byte, error) {
	if len(source) < 1 || len(source) > 512 || strings.ContainsRune(source, 0) || !utf8.ValidString(source) {
		return nil, [32]byte{}, ErrInvalid
	}
	if err := ValidateEventInput(input); err != nil {
		return nil, [32]byte{}, err
	}
	targets := slices.Clone(input.Targets)
	slices.Sort(targets)
	digest := sha256.New()
	for _, target := range targets {
		digest.Write([]byte(target))
		digest.Write([]byte{0})
	}
	digest.Write([]byte{0})
	digest.Write(input.Payload)
	return targets, [32]byte(digest.Sum(nil)), nil
}

func (s *Service) Accept(ctx context.Context, source string, input EventInput) (EventReceipt, error) {
	var out EventReceipt
	keys, digest, err := validateEvent(source, input)
	if err != nil {
		return out, err
	}
	id := platform.UUID()
	body, err := platform.SealAuthSecret(s.masterKey, source, "", id, "webhook-delivery-event", input.Payload)
	if err != nil {
		return out, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	row, err := tx.Exec(ctx, `
INSERT INTO management.webhook_delivery_events(id, source, source_event_id, digest, body_ciphertext)
VALUES($1, $2, $3, $4, $5) ON CONFLICT (source, source_event_id) DO NOTHING`, id, source, input.ID, digest[:], body)
	if err != nil {
		return out, err
	}
	if row.RowsAffected() == 0 {
		var recorded []byte
		var active bool
		err := tx.QueryRow(ctx, `
SELECT id::text, digest, expires_at > now() FROM management.webhook_delivery_events
WHERE source=$1 AND source_event_id=$2`, source, input.ID).Scan(&out.ID, &recorded, &active)
		if err != nil {
			return out, databaseError(err)
		}
		if !active || !bytes.Equal(recorded, digest[:]) {
			return EventReceipt{}, ErrConflict
		}
		out.Deliveries, err = listEventDeliveries(ctx, tx, out.ID)
		if err != nil {
			return EventReceipt{}, err
		}
		out.Replayed = true
		return out, tx.Commit(ctx)
	}
	if err := reserveQueue(ctx, tx, len(keys)); err != nil {
		return out, err
	}
	for _, key := range keys {
		var targetURL string
		if err := tx.QueryRow(ctx, `
SELECT url FROM management.webhook_delivery_targets WHERE key=$1 AND enabled FOR SHARE`, key).Scan(&targetURL); err != nil {
			return out, databaseError(err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO management.webhook_deliveries(id, event_id, target_key, target_url) VALUES($1, $2, $3, $4)`,
			platform.UUID(), id, key, targetURL); err != nil {
			return out, err
		}
	}
	out.ID = id
	out.Deliveries, err = listEventDeliveries(ctx, tx, id)
	if err != nil {
		return EventReceipt{}, err
	}
	return out, s.mutation(ctx, tx, "webhook.event.accept", id)
}

func reserveQueue(ctx context.Context, tx pgx.Tx, count int) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", queueLock); err != nil {
		return err
	}
	var queued int
	if err := tx.QueryRow(ctx, `
SELECT count(*) FROM (SELECT id FROM management.webhook_deliveries WHERE state IN ('pending', 'sending') LIMIT 10000) queue`).Scan(&queued); err != nil {
		return err
	}
	if queued+count > maxQueue {
		return ErrCapacity
	}
	return nil
}

const deliveryFields = "id::text, event_id::text, target_key, state, attempts, replays, last_reason, last_status, next_attempt_at, created_at, updated_at"

func scanDelivery(row pgx.Row, out *Delivery) error {
	return row.Scan(&out.ID, &out.EventID, &out.TargetKey, &out.State, &out.Attempts, &out.Replays,
		&out.LastReason, &out.LastStatus, &out.NextAttemptAt, &out.CreatedAt, &out.UpdatedAt)
}

func listEventDeliveries(ctx context.Context, tx pgx.Tx, eventID string) ([]Delivery, error) {
	rows, err := tx.Query(ctx, "SELECT "+deliveryFields+
		" FROM management.webhook_deliveries WHERE event_id=$1 ORDER BY created_at DESC, id", eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var delivery Delivery
		if err := scanDelivery(rows, &delivery); err != nil {
			return nil, err
		}
		out = append(out, delivery)
	}
	return out, rows.Err()
}

type DeliveryHistoryRow struct {
	Delivery
	EventKey string `json:"event_key"`
}

type FailureCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

type DeliveryBacklog struct {
	Pending       int64          `json:"pending"`
	Sending       int64          `json:"sending"`
	Due           int64          `json:"due"`
	OldestSeconds *int64         `json:"oldest_seconds"`
	Failed        int64          `json:"failed"`
	FailedOverDay int64          `json:"failed_over_day"`
	Failures      []FailureCount `json:"failures"`
}

type DeliverySummary struct {
	Backlog   DeliveryBacklog `json:"backlog"`
	Total     int64           `json:"total"`
	Succeeded int64           `json:"succeeded"`
	Failed    int64           `json:"failed"`
	P50MS     *int64          `json:"p50_ms"`
	P95MS     *int64          `json:"p95_ms"`
	Failures  []FailureCount  `json:"failures"`
}

type DeliveryPage struct {
	Summary DeliverySummary      `json:"summary"`
	Rows    []DeliveryHistoryRow `json:"rows"`
	Total   int64                `json:"total"`
}

func (s *Service) ListDeliveries(ctx context.Context, targetKey string, page, pageSize int) (DeliveryPage, error) {
	out := DeliveryPage{Rows: []DeliveryHistoryRow{}}
	if !contract.ResourceKey(targetKey) || page < 1 || page > 1_000_000 || pageSize < 1 || pageSize > 100 {
		return out, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := deliveryBacklog(ctx, tx, targetKey, &out.Total, &out.Summary.Backlog); err != nil {
		return out, err
	}
	if err := deliverySummary(ctx, tx, targetKey, &out.Summary); err != nil {
		return out, err
	}
	offset := int64(page-1) * int64(pageSize)
	if offset >= out.Total {
		return out, tx.Commit(ctx)
	}
	rows, err := tx.Query(ctx, `
SELECT d.id::text,d.event_id::text,d.target_key,d.state,d.attempts,d.replays,d.last_reason,
       d.last_status,d.next_attempt_at,d.created_at,d.updated_at,e.source_event_id
FROM management.webhook_deliveries d
JOIN management.webhook_delivery_events e ON e.id=d.event_id
WHERE d.target_key=$1
ORDER BY d.created_at DESC,d.id LIMIT $2 OFFSET $3`, targetKey, pageSize, offset)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item DeliveryHistoryRow
		if err := rows.Scan(&item.ID, &item.EventID, &item.TargetKey, &item.State, &item.Attempts,
			&item.Replays, &item.LastReason, &item.LastStatus, &item.NextAttemptAt, &item.CreatedAt,
			&item.UpdatedAt, &item.EventKey); err != nil {
			rows.Close()
			return out, err
		}
		out.Rows = append(out.Rows, item)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

// Retained rows include delayed retries. Only due work should be picked up
// immediately. The age of a terminal failure starts at its last settlement.
func deliveryBacklog(ctx context.Context, tx pgx.Tx, key string, total *int64, out *DeliveryBacklog) error {
	return tx.QueryRow(ctx, `
WITH failures AS (
 SELECT last_reason reason,count(*) AS count FROM management.webhook_deliveries
 WHERE target_key=$1 AND state='failed' GROUP BY last_reason
)
SELECT count(*),
 count(*) FILTER(WHERE state='pending'),
 count(*) FILTER(WHERE state='sending'),
 count(*) FILTER(WHERE state IN ('pending','sending') AND next_attempt_at<=now()),
 max(greatest(0,floor(extract(epoch FROM now()-created_at)))) FILTER(WHERE state IN ('pending','sending'))::bigint,
 count(*) FILTER(WHERE state='failed'),
 count(*) FILTER(WHERE state='failed' AND updated_at<=now()-interval '24 hours'),
 coalesce((SELECT jsonb_agg(f ORDER BY f.count DESC,f.reason) FROM failures f),'[]'::jsonb)
FROM management.webhook_deliveries WHERE target_key=$1`, key).Scan(total, &out.Pending, &out.Sending, &out.Due, &out.OldestSeconds, &out.Failed, &out.FailedOverDay, &out.Failures)
}

// Count the current state once per delivery, including all retries and replay
// time in the successful end-to-end duration. Share the page's read snapshot.
func deliverySummary(ctx context.Context, tx pgx.Tx, key string, out *DeliverySummary) error {
	return tx.QueryRow(ctx, `
WITH recent AS MATERIALIZED (
 SELECT state,last_reason,greatest(0,floor(extract(epoch FROM updated_at-created_at)*1000))::bigint ms
 FROM management.webhook_deliveries
 WHERE target_key=$1 AND created_at>=now()-interval '24 hours' AND created_at<=now()
), failures AS (
 SELECT last_reason reason,count(*) AS count FROM recent WHERE state='failed' GROUP BY last_reason
)
SELECT count(*),count(*) FILTER(WHERE state='succeeded'),count(*) FILTER(WHERE state='failed'),
 percentile_disc(0.50) WITHIN GROUP(ORDER BY ms) FILTER(WHERE state='succeeded'),
 percentile_disc(0.95) WITHIN GROUP(ORDER BY ms) FILTER(WHERE state='succeeded'),
 coalesce((SELECT jsonb_agg(f ORDER BY f.count DESC,f.reason) FROM failures f),'[]'::jsonb)
FROM recent`, key).Scan(&out.Total, &out.Succeeded, &out.Failed, &out.P50MS, &out.P95MS, &out.Failures)
}

func (s *Service) TargetKey(ctx context.Context, deliveryID string) (string, error) {
	if !platform.IsUUID(deliveryID) {
		return "", ErrInvalid
	}
	var target string
	err := s.db.QueryRow(ctx, `SELECT target_key FROM management.webhook_deliveries WHERE id=$1`, deliveryID).Scan(&target)
	return target, databaseError(err)
}

func (s *Service) ListAttempts(ctx context.Context, deliveryID string) ([]Attempt, error) {
	if !platform.IsUUID(deliveryID) {
		return nil, ErrInvalid
	}
	rows, err := s.db.Query(ctx, `
SELECT number, started_at, finished_at, outcome, reason, status
FROM management.webhook_delivery_attempts WHERE delivery_id=$1 ORDER BY number`, deliveryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attempt{}
	for rows.Next() {
		var record Attempt
		if err := rows.Scan(&record.Number, &record.StartedAt, &record.FinishedAt, &record.Outcome, &record.Reason, &record.Status); err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func (s *Service) Replay(ctx context.Context, deliveryID string) (Delivery, error) {
	var out Delivery
	if !platform.IsUUID(deliveryID) {
		return out, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := reserveQueue(ctx, tx, 1); err != nil {
		return out, err
	}
	err = scanDelivery(tx.QueryRow(ctx, `
UPDATE management.webhook_deliveries AS delivery
SET state='pending', cycle_attempts=0, replays=replays+1, next_attempt_at=now(),
  last_reason='', last_status=NULL, updated_at=now()
WHERE delivery.id=$1 AND state='failed' AND replays<3
  AND EXISTS (SELECT 1 FROM management.webhook_delivery_events
    WHERE id=delivery.event_id AND expires_at > now())
  AND EXISTS (SELECT 1 FROM management.webhook_delivery_targets
    WHERE key=delivery.target_key AND enabled)
RETURNING `+deliveryFields, deliveryID), &out)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrConflict
	}
	if err != nil {
		return out, err
	}
	return out, s.mutation(ctx, tx, "webhook.delivery.replay", deliveryID)
}

func databaseError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}
