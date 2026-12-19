package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func rejectWebhook(w http.ResponseWriter, record *callRecord) {
	record.terminate(reasonAuthentication)
	record.respond(w, 401, "INVALID_WEBHOOK_SIGNATURE", "Valid webhook signature required", nil, nil)
}

func (s *Service) serveInboundWebhook(w http.ResponseWriter, r *http.Request, base *route, current *snapshot, record *callRecord) {
	policy := base.inbound.Definition
	if r.URL.EscapedPath() != base.spec.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Content-Encoding")) != 0 {
		record.terminate(reasonRequestRejected)
		record.respond(w, 400, "INVALID_WEBHOOK_REQUEST", "Use the webhook URL without unsigned parameters or body encoding", nil, nil)
		return
	}
	tolerance := time.Duration(policy.ToleranceSeconds) * time.Second
	record.clock.phase(phaseAuthentication)
	proof, err := contract.ParseStandardWebhookProof(r.Header, time.Now(), tolerance)
	record.clock.phase(phaseIdle)
	if err != nil {
		rejectWebhook(w, record)
		return
	}
	select {
	case s.webhookAdmission <- struct{}{}:
		defer func() { <-s.webhookAdmission }()
	default:
		w.Header().Set("Retry-After", "5")
		record.terminate(reasonConcurrency)
		record.respond(w, 429, "WEBHOOK_ADMISSION_LIMITED", "Webhook receiver is busy", nil, nil)
		return
	}
	if !directJSONMedia(r.Header) {
		respondInputError(w, record, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "Webhook body must be JSON", ""})
		return
	}
	if r.ContentLength > int64(policy.MaxBodyBytes) {
		respondInputError(w, record, &inputError{413, "PAYLOAD_TOO_LARGE", "Webhook body is too large", ""})
		return
	}
	var raw []byte
	if r.Body != nil {
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(10 * time.Second))
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, int64(policy.MaxBodyBytes)))
		_ = controller.SetReadDeadline(time.Time{})
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				respondInputError(w, record, &inputError{413, "PAYLOAD_TOO_LARGE", "Webhook body is too large", ""})
			} else {
				respondInputError(w, record, &inputError{400, "INVALID_BODY", "Could not read webhook body", ""})
			}
			return
		}
	}
	record.clock.phase(phaseAuthentication)
	if !proof.Fresh(time.Now(), tolerance) {
		rejectWebhook(w, record)
		return
	}
	endpointID, credentialID, err := s.verifyWebhook(r.Context(), base, proof, raw)
	if err != nil {
		webhookUnavailable(w, record)
		return
	}
	if credentialID == "" {
		rejectWebhook(w, record)
		return
	}

	record.clock.phase(phaseAdmission)
	item := *base
	effective, err := contract.ResolveGovernance(current.policy, item.upstream.spec, item.governanceSpec(), nil)
	if err != nil {
		webhookUnavailable(w, record)
		return
	}
	item.governance, item.release, item.metrics = effective.Limits, current, &s.metrics
	item.spec.TimeoutMS = effective.Limits.TimeoutMS
	item.evaluation = contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)
	for _, bucket := range []struct {
		key   string
		limit int
	}{
		{"webhook:" + item.spec.ID, effective.Limits.RatePerMinute},
		{"aggregate-rate:api:" + item.spec.ID, effective.Limits.APIRatePerMinute},
		{"aggregate-rate:upstream:" + item.spec.UpstreamID, effective.Limits.UpstreamRatePerMinute},
		{"aggregate-rate:instance:" + s.status.InstanceID, effective.Limits.InstanceRatePerMinute},
	} {
		allowed, err := platform.Allow(r.Context(), s.resources.Redis, "sonaops:"+bucket.key, bucket.limit, time.Minute)
		if err != nil {
			webhookUnavailable(w, record)
			return
		}
		if !allowed {
			w.Header().Set("Retry-After", "60")
			record.terminate(reasonRate)
			record.respond(w, 429, "RATE_LIMITED", "Webhook request rate exceeded", nil, nil)
			return
		}
	}
	record.clock.phase(phaseRequestMapping)
	values := contract.RequestValues{HasBody: true}
	if item.plan.DirectRequest() {
		values.JSONBytes = raw
		values.JSONContentType = r.Header.Get("Content-Type")
	} else {
		values.Body, err = contract.DecodeJSON(raw)
	}
	if err != nil {
		respondInputError(w, record, &inputError{400, "INVALID_BODY", "Webhook body must contain one JSON value", "body"})
		return
	}
	invocation := contract.Invocation{
		ApplicationID: endpointID, APIID: item.spec.ID, RequestID: record.requestID,
		ClientIP: platform.RemoteIP(r), WebhookEventID: proof.ID,
	}
	identity := s.identityFor(r.Context(), &item, invocation, "")
	invocation.Credential = credentialResolver(identity)
	mapped, err := item.plan.BuildWithBudget(values, invocation, item.evaluation)
	if err != nil {
		if errors.Is(err, contract.ErrEvaluationBudget) {
			record.fail(w, executionFailure{reasonEvaluation, 503, "EVALUATION_BUDGET_EXCEEDED", "Request mapping exceeded its evaluation budget"})
		} else {
			respondInputError(w, record, mappingError(err))
		}
		return
	}
	digest := sha256.Sum256(raw)
	mapped.WebhookEventID = proof.ID
	mapped.IdempotencyKey = proof.ID
	mapped.RequestDigest = "sha256:" + hex.EncodeToString(digest[:])
	record.clock.phase(phaseAdmission)
	nonce := platform.UUID()
	decision, err := s.claimWebhook(r.Context(), &item, credentialID, proof.ID, digest, nonce, record.requestID)
	if err != nil {
		webhookUnavailable(w, record)
		return
	}
	record.clock.phase(phaseIdle)
	switch decision {
	case "accepted":
		ackWebhook(w, record)
	case "conflict":
		record.terminate(reasonRequestRejected)
		record.respond(w, 409, "WEBHOOK_EVENT_CONFLICT", "Webhook ID was already used for a different body", nil, nil)
	case "denied":
		rejectWebhook(w, record)
	case "pending":
		w.Header().Set("Retry-After", "5")
		record.terminate(reasonConcurrency)
		record.respond(w, 503, "WEBHOOK_EVENT_PENDING", "Webhook event is being processed", nil, nil)
	case "claimed":
		s.deliverInboundWebhook(w, r, &item, mapped, identity, nonce, record)
	default:
		webhookUnavailable(w, record)
	}
}

func (s *Service) verifyWebhook(ctx context.Context, item *route, proof contract.StandardWebhookProof, raw []byte) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := s.resources.DB.Query(ctx, "SELECT endpoint_id::text,id::text,ciphertext FROM gateway.inbound_credentials($1,$2,$3)",
		item.id, item.upstreamID, item.inbound.Revision)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	var matchedEndpoint, matchedKey string
	for rows.Next() {
		var endpoint, key string
		var ciphertext []byte
		if err := rows.Scan(&endpoint, &key, &ciphertext); err != nil {
			return "", "", err
		}
		secret, err := platform.OpenAuthSecret(s.masterKey, item.spec.ID, endpoint, key, contract.WebhookCredentialKind, ciphertext)
		if err != nil {
			return "", "", err
		}
		match := proof.Verify(secret, raw)
		clear(secret)
		if match && matchedKey == "" {
			matchedEndpoint, matchedKey = endpoint, key
		}
	}
	return matchedEndpoint, matchedKey, rows.Err()
}

func (s *Service) claimWebhook(ctx context.Context, item *route, credentialID, eventID string, digest [sha256.Size]byte, nonce, requestID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var decision string
	err := s.resources.DB.QueryRow(ctx, "SELECT gateway.claim_inbound_receipt($1,$2,$3,$4,$5,$6,$7,$8,$9)",
		item.id, item.upstreamID, item.inbound.Revision, credentialID, eventID, digest[:], nonce,
		item.inbound.Definition.RetentionSeconds, requestID).Scan(&decision)
	return decision, err
}

func (s *Service) finishWebhook(ctx context.Context, item *route, eventID, nonce string, accepted bool) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var finished bool
	err := s.resources.DB.QueryRow(ctx, "SELECT gateway.finish_inbound_receipt($1,$2,$3,$4)",
		item.id, eventID, nonce, accepted).Scan(&finished)
	return err == nil && finished
}

func (s *Service) deliverInboundWebhook(w http.ResponseWriter, r *http.Request, item *route, mapped contract.BuiltRequest, identity func() (string, error), nonce string, record *callRecord) {
	token, err := identity()
	if err == nil {
		err = s.prepareBackendAuth(r.Context(), item, token)
	}
	if err != nil {
		s.finishWebhook(r.Context(), item, mapped.WebhookEventID, nonce, false)
		respondInputError(w, record, mappingError(err))
		return
	}
	output := item.sendWithDiagnostics(r.Context(), mapped, record.requestID, token, nil, record)
	if record.execution.writeUnknown {
		w.Header().Set("Retry-After", "45")
		record.respondResult(w, output)
		return
	}
	if !s.finishWebhook(r.Context(), item, mapped.WebhookEventID, nonce, output.Successful()) {
		webhookUnavailable(w, record)
		return
	}
	if output.Successful() {
		ackWebhook(w, record)
	} else {
		record.respondResult(w, output)
	}
}

func ackWebhook(w http.ResponseWriter, record *callRecord) {
	record.terminate(reasonCompleted)
	record.committed, record.status, record.code = true, 204, "OK"
	w.WriteHeader(http.StatusNoContent)
}

func webhookUnavailable(w http.ResponseWriter, record *callRecord) {
	record.terminate(reasonDependency)
	record.respond(w, 503, "WEBHOOK_UNAVAILABLE", "Webhook admission is unavailable", nil, nil)
}

func (s *Service) pruneWebhookReceipts(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
			for range 16 {
				var removed int
				err := s.resources.DB.QueryRow(deadline, "SELECT gateway.prune_inbound_receipts()").Scan(&removed)
				if err != nil || removed < 256 {
					break
				}
			}
			cancel()
		}
	}
}
