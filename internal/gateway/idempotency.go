package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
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
	if len(keys) != 1 || len(keys[0]) < 8 || len(keys[0]) > 128 {
		return errors.New("one Idempotency-Key of 8 to 128 characters required")
	}
	key := keys[0]
	for _, c := range key {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.", c)) {
			return errors.New("invalid Idempotency-Key")
		}
	}
	headers := map[string][]string{}
	for name := range item.spec.PublicRequest.Headers {
		headers[http.CanonicalHeaderKey(name)] = input.Headers.Values(name)
	}
	document := map[string]any{"api": item.spec.ID, "path": input.Path, "query": input.Query, "headers": headers, "body": input.Body, "has_body": input.HasBody}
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
	message := "Upstream write result is unknown; query the operation state before retrying"
	if task := item.spec.Task; task != nil && task.Role == "cancel" {
		message = "Task cancellation result is unknown; query the same task status before repeating cancellation"
	} else if policy := item.spec.CallPolicy; policy != nil && policy.Idempotency != nil {
		message = "Upstream write result is unknown; query with the same idempotency key before retrying"
	}
	return result(504, "OUTCOME_UNKNOWN", message)
}

// retryCall shares the operation deadline. Every retry reuses the exact buffered
// payload, idempotency key, digest and verified identity, before any public output.
type cancellingBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancellingBody) Close() error { err := b.ReadCloser.Close(); b.cancel(); return err }

func retryCall(ctx context.Context, item *route, request *http.Request) (finalResponse *http.Response, finalError error) {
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
		response, err := item.outboundClient().Do(outgoing)
		if attempt+1 >= attempts || ctx.Err() != nil {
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
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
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
		request = next
	}
}

func attachWriteTrace(request *http.Request) (*http.Request, *atomic.Bool) {
	wrote := &atomic.Bool{}
	trace := &httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }, WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			wrote.Store(true)
		}
	}}
	return request.WithContext(httptrace.WithClientTrace(request.Context(), trace)), wrote
}
