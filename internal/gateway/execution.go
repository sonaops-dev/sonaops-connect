package gateway

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// An ignored observation neither heals nor damages upstream health.
type circuitObservation uint8

const (
	circuitIgnore circuitObservation = iota
	circuitSuccess
	circuitFailure
)

func (o circuitObservation) String() string {
	switch o {
	case circuitSuccess:
		return "success"
	case circuitFailure:
		return "failure"
	default:
		return "ignored"
	}
}
func httpObservation(status int) circuitObservation {
	if status >= 500 {
		return circuitFailure
	}
	return circuitSuccess
}

var (
	errTransferLifetime      = errors.New("transfer lifetime exceeded")
	errStreamLifetime        = errors.New("stream lifetime exceeded")
	errUpstreamHeaderTimeout = errors.New("upstream response header timeout")
	errLiveDependency        = errors.New("live authorization or lease dependency unavailable")
	errUploadIncomplete      = errors.New("upstream responded before accepting the complete upload")
	errUploadIdle            = errors.New("request upload idle timeout")
)

type executionResult struct {
	code     string
	outcome  string
	upstream circuitObservation
}

// Terminal transport state takes precedence over the already committed HTTP
// status. All handlers, request metrics and audit records use this classification.
func classifyExecution(code string, status int, upstream circuitObservation, cause error) executionResult {
	result := executionResult{code: code, upstream: upstream}
	switch {
	case errors.Is(cause, errStreamTokenExpired):
		result.outcome = "expired"
		result.upstream = circuitIgnore
	case errors.Is(cause, errTransferAuthorizationLost):
		result.outcome = "revoked"
		result.upstream = circuitIgnore
	case errors.Is(cause, errLiveDependency):
		result.outcome = "dependency_failure"
		result.upstream = circuitIgnore
	case errors.Is(cause, context.Canceled) && code != "CLIENT_DISCONNECTED":
		result.outcome = "cancelled"
		result.upstream = circuitIgnore
	case errors.Is(cause, errRawTooLarge), errors.Is(cause, errTransferLifetime), errors.Is(cause, errStreamLifetime), errors.Is(cause, errUploadIdle):
		result.outcome = "resource_limit"
		result.upstream = circuitIgnore
	case errors.Is(cause, errUpstreamHeaderTimeout), errors.Is(cause, errTransferIdle):
		result.outcome = "upstream_failure"
		result.upstream = circuitFailure
	default:
		switch code {
		case "INTERNAL_ERROR":
			result.outcome = "internal_failure"
			result.upstream = circuitIgnore
		case "OK", "STREAM_CLOSED":
			result.outcome = "success"
		case "CLIENT_CANCELLED":
			result.outcome = "cancelled"
			result.upstream = circuitIgnore
		case "CLIENT_DISCONNECTED":
			result.outcome = "disconnected"
			result.upstream = circuitIgnore
		case "STREAM_AUTHORIZATION_LOST", "TRANSFER_AUTHORIZATION_LOST":
			result.outcome = "revoked"
			result.upstream = circuitIgnore
		case "STREAM_TOKEN_EXPIRED", "TRANSFER_TOKEN_EXPIRED":
			result.outcome = "expired"
			result.upstream = circuitIgnore
		case "STREAM_LEASE_LOST", "STREAM_QUOTA_UNAVAILABLE", "AUTHORIZATION_UNAVAILABLE", "RATE_LIMIT_UNAVAILABLE", "POLICY_UNAVAILABLE", "TRANSFER_DEPENDENCY_UNAVAILABLE", "STREAM_DEPENDENCY_UNAVAILABLE", "UPSTREAM_AUTH_UNAVAILABLE":
			result.outcome = "dependency_failure"
			result.upstream = circuitIgnore
		case "TRANSFER_BUDGET_EXCEEDED", "STREAM_BUDGET_EXCEEDED", "STREAM_EVALUATION_BUDGET_EXCEEDED", "STREAM_LIFETIME_EXCEEDED", "TRANSFER_LIFETIME_EXCEEDED", "UPLOAD_IDLE_TIMEOUT":
			result.outcome = "resource_limit"
			result.upstream = circuitIgnore
		case "UPSTREAM_RESPONSE_INVALID", "UPSTREAM_ERROR", "UPSTREAM_TIMEOUT", "UPSTREAM_IDLE_TIMEOUT", "FIRST_EVENT_TIMEOUT", "STREAM_INCOMPLETE", "TRANSFER_IDLE_TIMEOUT", "UPLOAD_INCOMPLETE":
			result.outcome = "upstream_failure"
			result.upstream = circuitFailure
		default:
			switch {
			case upstream == circuitFailure:
				result.outcome = "upstream_failure"
			case status >= 500:
				result.outcome = "internal_failure"
			default:
				result.outcome = "rejected"
			}
		}
	}
	return result
}

func (item *route) finishExecution(epoch int, ctx context.Context, code string, status int, observation circuitObservation) {
	execution := classifyExecution(code, status, observation, executionCause(ctx))
	if item.call != nil {
		item.call.sample = &circuitSample{breaker: &item.upstream.breaker, epoch: epoch}
	} else {
		item.upstream.breaker.record(epoch, time.Now(), execution.upstream)
	}
	if item.execution != nil {
		*item.execution = execution
	}
}

func cancellationResponse(cause error) (int, string, string) {
	switch {
	case errors.Is(cause, errRawTooLarge):
		return 413, "TRANSFER_BUDGET_EXCEEDED", "Transfer byte limit exceeded"
	case errors.Is(cause, errTransferAuthorizationLost):
		return 403, "TRANSFER_AUTHORIZATION_LOST", "Transfer authorization was revoked"
	case errors.Is(cause, errLiveDependency):
		return 503, "TRANSFER_DEPENDENCY_UNAVAILABLE", "Transfer authorization or lease dependency unavailable"
	case errors.Is(cause, errStreamTokenExpired):
		return 401, "TRANSFER_TOKEN_EXPIRED", "Application token expired"
	case errors.Is(cause, context.Canceled):
		return 499, "CLIENT_CANCELLED", "Client cancelled the request"
	case errors.Is(cause, errTransferLifetime), errors.Is(cause, errStreamLifetime):
		return 504, "TRANSFER_LIFETIME_EXCEEDED", "Transfer lifetime exceeded"
	case errors.Is(cause, errUploadIdle):
		return 408, "UPLOAD_IDLE_TIMEOUT", "Request upload idle timeout"
	case errors.Is(cause, errTransferIdle):
		return 504, "TRANSFER_IDLE_TIMEOUT", "Upstream transfer idle timeout"
	case errors.Is(cause, errUploadIncomplete):
		return 502, "UPLOAD_INCOMPLETE", "Upstream did not accept the complete upload"
	default:
		return http.StatusBadGateway, "UPSTREAM_ERROR", "Upstream transfer failed"
	}
}

// Public delivery completes the circuit observation. A JSON response may fail
// while writing after its upstream response has already been fully parsed.
type circuitSample struct {
	breaker *circuit
	epoch   int
}

func (record *callRecord) finish(ctx context.Context, writer *metricResponseWriter) {
	record.bytes = writer.bytes
	observation := record.execution.upstream
	code := record.code
	if record.execution.outcome == "" {
		record.execution = classifyExecution(code, record.status, observation, nil)
	}
	// Lifecycle cleanup cancels child contexts before this defer runs. Preserve
	// their captured terminal result and inspect only the original client context.
	controlOutcome := record.execution.outcome == "revoked" || record.execution.outcome == "expired" || record.execution.outcome == "dependency_failure" || record.execution.outcome == "resource_limit"
	if writer.err != nil && !controlOutcome {
		code = "CLIENT_DISCONNECTED"
		record.code = code
	}
	if ctx.Err() != nil && !controlOutcome {
		if writer.err == nil {
			code = "CLIENT_CANCELLED"
			record.code = code
		}
		record.execution = classifyExecution(code, record.status, observation, executionCause(ctx))
	} else if record.execution.outcome == "" || code != record.execution.code {
		record.execution = classifyExecution(code, record.status, observation, nil)
	}
	if record.sample != nil {
		record.sample.breaker.record(record.sample.epoch, time.Now(), record.execution.upstream)
		record.sample = nil
	}
}

// Socket read deadlines also cancel net/http's request context. Preserve a
// recorded transfer policy failure; an ordinary client cancellation has none.
func executionCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if cause == nil || errors.Is(cause, context.Canceled) {
		if state, ok := ctx.Value(transferContextKey{}).(*transferState); ok {
			if failure := state.failure.Load(); failure != nil {
				return failure.err
			}
		}
	}
	return cause
}
