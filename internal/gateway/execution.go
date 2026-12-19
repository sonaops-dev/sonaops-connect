package gateway

import (
	"context"
	"errors"
	"net/http"
)

// An ignored observation neither heals nor damages service health.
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
	errTransferLifetime     = errors.New("transfer lifetime exceeded")
	errStreamLifetime       = errors.New("stream lifetime exceeded")
	errServiceHeaderTimeout = errors.New("service response header timeout")
	errLiveDependency       = errors.New("live authorization or lease dependency unavailable")
	errUploadIncomplete     = errors.New("service responded before accepting the complete upload")
	errUploadIdle           = errors.New("request upload idle timeout")
)

type executionReason string

const (
	reasonCompleted          executionReason = "completed"
	reasonStreamClosed       executionReason = "stream_closed"
	reasonRequestRejected    executionReason = "request_rejected"
	reasonBusinessRejected   executionReason = "business_rejected"
	reasonAuthentication     executionReason = "authentication"
	reasonAuthorization      executionReason = "authorization"
	reasonRate               executionReason = "rate_limit"
	reasonConcurrency        executionReason = "concurrency_limit"
	reasonCancelled          executionReason = "client_cancelled"
	reasonDisconnected       executionReason = "client_disconnected"
	reasonRevoked            executionReason = "authorization_revoked"
	reasonExpired            executionReason = "token_expired"
	reasonEvaluation         executionReason = "evaluation_budget"
	reasonUploadLimit        executionReason = "upload_limit"
	reasonTransferBudget     executionReason = "transfer_budget"
	reasonStreamBudget       executionReason = "stream_budget"
	reasonLifetime           executionReason = "lifetime_limit"
	reasonUploadIdle         executionReason = "upload_idle"
	reasonResponseLimit      executionReason = "service_response_limit"
	reasonInvalidResponse    executionReason = "invalid_service_response"
	reasonServiceStatus      executionReason = "service_status"
	reasonServiceTimeout     executionReason = "service_timeout"
	reasonServiceTransport   executionReason = "service_transport"
	reasonServiceIdle        executionReason = "service_idle"
	reasonFirstEvent         executionReason = "first_event_timeout"
	reasonStreamIncomplete   executionReason = "stream_incomplete"
	reasonUploadIncomplete   executionReason = "upload_incomplete"
	reasonServiceUnavailable executionReason = "service_unavailable"
	reasonDependency         executionReason = "dependency_unavailable"
	reasonServiceAuth        executionReason = "service_authentication"
	reasonInternal           executionReason = "internal_failure"
)

type executionResult struct {
	reason       executionReason
	outcome      string
	service      circuitObservation
	writeUnknown bool
}

func (r *executionResult) resolve() {
	switch r.reason {
	case reasonCompleted, reasonStreamClosed:
		r.outcome = "success"
	case reasonCancelled:
		r.outcome, r.service = "cancelled", circuitIgnore
	case reasonDisconnected:
		r.outcome, r.service = "disconnected", circuitIgnore
	case reasonRevoked:
		r.outcome, r.service = "revoked", circuitIgnore
	case reasonExpired:
		r.outcome, r.service = "expired", circuitIgnore
	case reasonEvaluation, reasonUploadLimit, reasonTransferBudget, reasonStreamBudget, reasonLifetime, reasonUploadIdle, reasonConcurrency, reasonRate:
		r.outcome, r.service = "resource_limit", circuitIgnore
	case reasonDependency, reasonServiceAuth:
		r.outcome, r.service = "dependency_failure", circuitIgnore
	case reasonResponseLimit, reasonInvalidResponse, reasonServiceStatus, reasonServiceTimeout, reasonServiceTransport, reasonServiceIdle, reasonFirstEvent, reasonStreamIncomplete, reasonUploadIncomplete:
		r.outcome, r.service = "service_failure", circuitFailure
	case reasonServiceUnavailable:
		r.outcome, r.service = "service_failure", circuitIgnore
	case reasonRequestRejected, reasonBusinessRejected, reasonAuthentication, reasonAuthorization:
		r.outcome = "rejected"
	default:
		r.reason, r.outcome, r.service = reasonInternal, "internal_failure", circuitIgnore
	}
}

type executionFailure struct {
	reason        executionReason
	status        int
	code, message string
}

func failureForCause(cause error) executionFailure {
	switch {
	case errors.Is(cause, errRawTooLarge):
		return executionFailure{reasonTransferBudget, 413, "TRANSFER_BUDGET_EXCEEDED", "Transfer byte limit exceeded"}
	case errors.Is(cause, errUploadLimit):
		return executionFailure{reasonUploadLimit, 413, "PAYLOAD_TOO_LARGE", "Raw request body is too large"}
	case errors.Is(cause, errServiceResponseLimit):
		return executionFailure{reasonResponseLimit, 502, "SERVICE_RESPONSE_INVALID", "Service body exceeds its declared byte limit"}
	case errors.Is(cause, errTransferAuthorizationLost):
		return executionFailure{reasonRevoked, 403, "TRANSFER_AUTHORIZATION_LOST", "Transfer authorization was revoked"}
	case errors.Is(cause, errLiveDependency):
		return executionFailure{reasonDependency, 503, "TRANSFER_DEPENDENCY_UNAVAILABLE", "Transfer authorization or lease dependency unavailable"}
	case errors.Is(cause, errStreamTokenExpired):
		return executionFailure{reasonExpired, 401, "TOKEN_EXPIRED", "Application token expired"}
	case errors.Is(cause, context.Canceled):
		return executionFailure{reasonCancelled, 499, "CLIENT_CANCELLED", "Client cancelled the request"}
	case errors.Is(cause, errTransferLifetime), errors.Is(cause, errStreamLifetime):
		return executionFailure{reasonLifetime, 504, "TRANSFER_LIFETIME_EXCEEDED", "Transfer lifetime exceeded"}
	case errors.Is(cause, errUploadIdle):
		return executionFailure{reasonUploadIdle, 408, "UPLOAD_IDLE_TIMEOUT", "Request upload idle timeout"}
	case errors.Is(cause, errTransferIdle):
		return executionFailure{reasonServiceIdle, 504, "TRANSFER_IDLE_TIMEOUT", "Service transfer idle timeout"}
	case errors.Is(cause, errUploadIncomplete):
		return executionFailure{reasonUploadIncomplete, 502, "UPLOAD_INCOMPLETE", "Service did not accept the complete upload"}
	case errors.Is(cause, errServiceHeaderTimeout), errors.Is(cause, context.DeadlineExceeded):
		return executionFailure{reasonServiceTimeout, 504, "SERVICE_TIMEOUT", "Service request timed out"}
	default:
		return executionFailure{reasonServiceTransport, 502, "SERVICE_ERROR", "Service request failed"}
	}
}

func (record *callRecord) terminate(reason executionReason) {
	record.execution.reason = reason
}

func (record *callRecord) fail(w http.ResponseWriter, failure executionFailure) {
	if failure.reason == reasonExpired {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	}
	record.terminate(failure.reason)
	record.respond(w, failure.status, failure.code, failure.message, nil, nil)
}

// The circuit samples public delivery only after the response writer reports
// its outcome. A private test uses a local record and settles it at its boundary.
type circuitSample struct {
	pool       *nodePool
	node       *backendNode
	generation uint64
	epoch      int
}

func (record *callRecord) finish(ctx context.Context, writer *metricResponseWriter) {
	record.bytes = writer.bytes
	// If error delivery also fails, retain the cause that ended the execution.
	// Successful and ordinary rejected operations can still fail at delivery.
	switch record.execution.reason {
	case "", reasonCompleted, reasonStreamClosed, reasonRequestRejected, reasonBusinessRejected:
		if writer.err != nil {
			record.terminate(reasonDisconnected)
		} else if record.execution.reason == "" && ctx.Err() != nil {
			record.terminate(reasonCancelled)
		}
	}
	record.settle()
}

func (record *callRecord) settle() {
	record.execution.resolve()
	if record.sample != nil {
		record.sample.finish(record.execution.service)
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
