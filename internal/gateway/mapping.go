package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

const maxPayload = 1 << 20
const maxQuery = 8192

type inputError struct {
	status  int
	code    string
	message string
	field   string
}

func readRequest(w http.ResponseWriter, r *http.Request, path map[string]string) (contract.RequestValues, *inputError) {
	input := contract.RequestValues{Path: path, Headers: r.Header}
	if len(r.URL.RawQuery) > maxQuery {
		return input, &inputError{400, "INVALID_QUERY", "Invalid request query", ""}
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return input, &inputError{400, "INVALID_QUERY", "Invalid request query", ""}
	}
	input.Query = query
	if r.Body == nil {
		return input, nil
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPayload))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			return input, &inputError{413, "PAYLOAD_TOO_LARGE", "Request body is too large", ""}
		}
		return input, &inputError{400, "INVALID_BODY", "Could not read request body", ""}
	}
	if len(raw) == 0 {
		return input, nil
	}
	if len(r.Header.Values("Content-Type")) != 1 || !jsonContentType(r.Header.Get("Content-Type")) {
		return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "Request body must be JSON", ""}
	}
	input.Body, err = contract.DecodeJSON(raw)
	if err != nil {
		return input, &inputError{400, "INVALID_BODY", "Request body must contain one JSON value", ""}
	}
	input.HasBody = true
	return input, nil
}

func jsonContentType(s string) bool {
	kind, _, err := mime.ParseMediaType(s)
	return err == nil && (kind == "application/json" ||
		(strings.HasPrefix(kind, "application/") && strings.HasSuffix(kind, "+json")))
}

var errUpstreamAuthUnavailable = errors.New("upstream authentication unavailable")

func mappingError(err error) *inputError {
	var validation *contract.ValidationError
	switch {
	case errors.As(err, &validation):
		return &inputError{400, "INVALID_FIELD", validation.Message, validation.Field}
	case errors.Is(err, errUpstreamAuthUnavailable):
		return &inputError{503, "UPSTREAM_AUTH_UNAVAILABLE", "Upstream authentication unavailable", ""}
	default:
		return &inputError{500, "INTERNAL_ERROR", "Could not build mapped request", ""}
	}
}

func businessHeader(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "x-api-param-") && len(name) > len("x-api-param-")
}

// readAPIRequest keeps opaque byte readers outside JSON parsing and expressions.
func readAPIRequest(w http.ResponseWriter, r *http.Request, fields map[string]string, item *route) (contract.RequestValues, *inputError) {
	if item.plan.IsTransfer() {
		*r = *r.WithContext(context.WithValue(r.Context(), transferStartKey{}, time.Now()))
	}
	if item.spec.PublicRequest.Format != "raw" {
		return readRequest(w, r, fields)
	}
	metadata := r.Clone(r.Context())
	metadata.Body = nil
	input, invalid := readRequest(w, metadata, fields)
	if invalid != nil {
		return input, invalid
	}
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		if item.spec.PublicRequest.BodyRequired {
			return input, &inputError{400, "INVALID_BODY", "Required raw body is missing", "body"}
		}
		return input, nil
	}
	if encoding := r.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "Encoded request bodies are not supported", "body"}
	}
	if len(r.Header.Values("Content-Type")) != 1 {
		return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "One Content-Type is required", "body"}
	}
	limit := item.spec.PublicRequest.Raw.MaxBytes
	if item.governance.MaxStreamBytes > 0 {
		limit = min(limit, item.governance.MaxStreamBytes)
	}
	if r.ContentLength > limit {
		return input, &inputError{413, "PAYLOAD_TOO_LARGE", "Raw request body is too large", "body"}
	}
	if err := item.spec.PublicRequest.Raw.Accepts(r.Header.Get("Content-Type"), r.ContentLength); err != nil {
		return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", err.Error(), "body"}
	}
	if r.ContentLength < 0 && item.spec.PublicRequest.BodyRequired {
		if invalid := requireRawByte(w, r, item); invalid != nil {
			return input, invalid
		}
	}
	input.Raw = &contract.RawPayload{Reader: r.Body, ContentType: r.Header.Get("Content-Type"), Length: r.ContentLength}
	return input, nil
}

var errTransferAuthorizationLost = errors.New("transfer authorization unavailable")

type transferStartKey struct{}

func transferDeadline(r *http.Request, item *route) time.Time {
	start, ok := r.Context().Value(transferStartKey{}).(time.Time)
	if !ok {
		start = time.Now()
	}
	duration := item.plan.TransferPolicy().MaxDurationMS
	if item.governance.MaxStreamDurationMS > 0 {
		duration = min(duration, item.governance.MaxStreamDurationMS)
	}
	return start.Add(time.Duration(duration) * time.Millisecond)
}

// Probe at most one byte before making an upstream call, then replay it through
// the ordinary upload reader so limits and accounting apply exactly once.
func requireRawByte(w http.ResponseWriter, r *http.Request, item *route) *inputError {
	deadline := time.Now().Add(time.Duration(item.plan.TransferPolicy().IdleTimeoutMS) * time.Millisecond)
	cause := errUploadIdle
	if overall := transferDeadline(r, item); overall.Before(deadline) {
		deadline, cause = overall, errTransferLifetime
	}
	ctx, cancel := context.WithDeadlineCause(r.Context(), deadline, cause)
	defer cancel()
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = controller.SetReadDeadline(time.Now())
		_ = r.Body.Close()
	})
	var prefix [1]byte
	n, err := io.ReadFull(r.Body, prefix[:])
	readErr := err
	if !stop() {
		// Preserve the cancellation cause even if a final read wins the deadline race.
		<-done
		err = context.Cause(ctx)
	}
	_ = controller.SetReadDeadline(time.Time{})
	// net/http cancels the connection context on a socket read deadline. Keep
	// our policy timeout rather than misreporting that as a client cancellation.
	var timeout net.Error
	if errors.As(readErr, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) &&
		(ctx.Err() == nil || errors.Is(context.Cause(ctx), context.Canceled)) {
		status, code, message := cancellationResponse(cause)
		return &inputError{status, code, message, "body"}
	}
	if ctx.Err() != nil {
		status, code, message := cancellationResponse(context.Cause(ctx))
		return &inputError{status, code, message, "body"}
	}
	if errors.As(err, &timeout) && timeout.Timeout() {
		status, code, message := cancellationResponse(cause)
		return &inputError{status, code, message, "body"}
	}
	if n == 0 || err != nil {
		return &inputError{400, "INVALID_BODY", "Required raw body is missing or unreadable", "body"}
	}
	r.Body = &transferReadCloser{Reader: io.MultiReader(bytes.NewReader(prefix[:]), r.Body), Closer: r.Body}
	return nil
}
