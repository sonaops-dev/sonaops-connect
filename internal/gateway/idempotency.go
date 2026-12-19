package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func bindIdempotency(r *http.Request, item *route, input contract.RequestValues, mapped *contract.BuiltRequest) error {
	policy := item.spec.CallPolicy
	if policy == nil || policy.Idempotency == nil {
		return nil
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !contract.ValidIdempotencyKey(keys[0]) {
		return errors.New("one Idempotency-Key of 8 to 128 characters required")
	}
	key := keys[0]
	headers := map[string][]string{}
	for name := range item.spec.PublicRequest.Headers {
		headers[http.CanonicalHeaderKey(name)] = input.Headers.Values(name)
	}
	document := map[string]any{"api": item.spec.ID, "path": input.Path, "query": input.Query, "headers": headers, "body": input.Body, "has_body": input.HasBody}
	if mapped.ContentDigest != nil {
		if mapped.Raw == nil {
			return errors.New("raw body is required with Content-Digest")
		}
		media, parameters, err := mime.ParseMediaType(mapped.Raw.ContentType)
		if err != nil {
			return err
		}
		document["body"] = map[string]string{
			"content_type": mime.FormatMediaType(media, parameters),
			"sha256":       hex.EncodeToString(mapped.ContentDigest[:]),
		}
		document["has_body"] = true
	}
	raw, err := json.Marshal(document)
	if err != nil {
		return err
	}
	canonical, err := contract.CanonicalConfigJSON(json.RawMessage(raw))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(canonical)
	mapped.IdempotencyKey = key
	mapped.RequestDigest = "sha256:" + hex.EncodeToString(digest[:])
	return nil
}

func uncertainWrite(item *route) bool {
	if p := item.spec.CallPolicy; p != nil {
		return p.PublicSemantics != "safe" || p.UpstreamSemantics != "safe"
	}
	return item.spec.Method != "GET" || item.spec.UpstreamMethod != "GET"
}

func outcomeUnknown(item *route) contract.Result {
	message := "Upstream write result is unknown; verify the operation result before retrying"
	if task := item.spec.Task; task != nil && task.Role == "cancel" {
		message = "Task cancellation result is unknown; query the same task status before repeating cancellation"
	} else if task != nil && task.Role == "submit" {
		message = "Task submission result is unknown; verify whether the task was created before retrying"
		if policy := item.spec.CallPolicy; policy != nil && policy.Idempotency != nil && policy.Idempotency.ResultPath != "" {
			message = "Task submission result is unknown; query the task using the original idempotency key before retrying"
		}
	} else if policy := item.spec.CallPolicy; policy != nil && policy.Idempotency != nil && policy.Idempotency.ResultPath != "" {
		message = "Upstream write result is unknown; query with the same idempotency key before retrying"
	}
	return result(504, "OUTCOME_UNKNOWN", message)
}

// Only a contract-valid result confirms what effect the upstream operation had.
func (item *route) unconfirmed(record *callRecord, sent bool, failure executionFailure) contract.Result {
	record.terminate(failure.reason)
	if uncertainWrite(item) && sent {
		record.execution.writeUnknown = true
		return outcomeUnknown(item)
	}
	return result(failure.status, failure.code, failure.message)
}

func (item *route) outboundFailure(record *callRecord, ctx context.Context, sent bool, err error) contract.Result {
	cause := executionCause(ctx)
	if cause == nil {
		cause = err
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			cause = errUpstreamHeaderTimeout
		}
	}
	failure := failureForCause(cause)
	if errors.Is(cause, errContentDigestMismatch) {
		record.terminate(reasonRequestRejected)
		return result(400, "CONTENT_DIGEST_MISMATCH", "Content-Digest does not match the uploaded bytes")
	}
	if errors.Is(cause, contract.ErrInvalidUpstreamResponse) {
		failure = invalidResponseFailure
	}
	if uncertainWrite(item) && !sent && failure.reason == reasonUpstreamTransport {
		failure.status, failure.code, failure.message = 503, "UPSTREAM_UNAVAILABLE", "Upstream request was not sent"
	}
	return item.unconfirmed(record, sent, failure)
}

// retryCall shares the operation deadline. Every retry reuses the exact buffered
// payload, idempotency key, digest and verified identity, before any public output.
type cancellingBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancellingBody) Close() error { err := b.ReadCloser.Close(); b.cancel(); return err }

func retryCall(ctx context.Context, item *route, request *http.Request, wrote *atomic.Bool, record *callRecord) (finalResponse *http.Response, finalError error) {
	clock := &record.clock
	if trace := httptrace.ContextClientTrace(request.Context()); trace != nil {
		ctx = httptrace.WithClientTrace(ctx, trace)
	}
	cancel := func() {}
	attempts := 1
	backoff := time.Duration(0)
	budget := time.Duration(0)
	if p := item.spec.CallPolicy; p != nil && p.Retry != nil {
		attempts = p.Retry.MaxAttempts
		backoff = time.Duration(p.Retry.BackoffMS) * time.Millisecond
		budget = time.Duration(p.Retry.BudgetMS) * time.Millisecond
	}
	if budget > 0 {
		ctx, cancel = context.WithTimeout(ctx, budget)
		request = request.Clone(ctx)
	}
	defer func() {
		if finalResponse != nil && finalResponse.Body != nil && finalError == nil {
			finalResponse.Body = &cancellingBody{finalResponse.Body, cancel}
		} else {
			cancel()
		}
	}()
	started := time.Now()
	for attempt := 0; ; attempt++ {
		// Only this loop owns replay of request bodies. Disallow net/http's
		// transparent body replay on reused connections.
		outgoing := request.Clone(ctx)
		outgoing.GetBody = nil
		response, err := clock.send(outgoing, item.outboundClient().Do)
		if attempt+1 >= attempts || ctx.Err() != nil || (uncertainWrite(item) && (wrote.Load() || response != nil)) {
			return response, err
		}
		eligible := err != nil || (response != nil && (response.StatusCode == 502 || response.StatusCode == 503 || response.StatusCode == 504) && response.Header.Get("Retry-After") == "")
		delay := backoff * time.Duration(1<<attempt)
		if !eligible || time.Since(started)+delay >= budget {
			return response, err
		}
		if response != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
			_ = response.Body.Close()
		}
		waitStart := time.Now()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			clock.waited(waitStart)
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
			clock.waited(waitStart)
		}
		next := request.Clone(ctx)
		if request.Body != nil && request.Body != http.NoBody {
			if request.GetBody == nil {
				return nil, errors.New("request cannot be safely replayed")
			}
			next.Body, err = request.GetBody()
			if err != nil {
				return nil, err
			}
		}
		// Replay is already authorized by the policy and write trace above.
		// Attribute only this failed attempt to its node. Keep the same
		// request body, headers, write trace and remaining time budget.
		if ctx.Err() != nil {
			if next.Body != nil {
				next.Body.Close()
			}
			return nil, ctx.Err()
		}
		prior := record.sample
		prior.finish(circuitFailure)
		record.sample = prior.pool.take(prior.node)
		if record.sample == nil {
			record.sample = prior.pool.take(nil)
		}
		if record.sample == nil {
			if next.Body != nil {
				next.Body.Close()
			}
			return nil, errConnect
		}
		next.URL.Host = record.sample.node.origin.Host
		next.Host = next.URL.Host
		request = next
	}
}

func attachWriteTrace(request *http.Request) (*http.Request, *atomic.Bool) {
	wrote := &atomic.Bool{}
	trace := &httptrace.ClientTrace{WroteHeaderField: func(string, []string) { wrote.Store(true) }, WroteHeaders: func() { wrote.Store(true) }, WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			wrote.Store(true)
		}
	}}
	return request.WithContext(httptrace.WithClientTrace(request.Context(), trace)), wrote
}
