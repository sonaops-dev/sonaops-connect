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

func readRequest(w http.ResponseWriter, r *http.Request, path map[string]string, direct bool) (contract.RequestValues, *inputError) {
	input := contract.RequestValues{Path: path, Headers: r.Header}
	if nominatedBusinessField(r.Header) {
		return input, &inputError{400, "INVALID_HEADER", "Connection cannot nominate API parameters or representation metadata", ""}
	}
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
	if direct {
		if !directJSONMedia(r.Header) {
			return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "Expected unencoded UTF-8 JSON", "body"}
		}
		input.JSONBytes, input.JSONContentType, input.HasBody = raw, r.Header.Get("Content-Type"), true
		return input, nil
	}
	input.Body, err = contract.DecodeJSON(raw)
	if err != nil {
		return input, &inputError{400, "INVALID_BODY", "Request body must contain one JSON value", "body"}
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
	if errors.Is(err, contract.ErrStreamResumeUnsupported) {
		return &inputError{400, "RESUME_NOT_SUPPORTED", err.Error(), ""}
	}
	if errors.Is(err, contract.ErrInvalidStreamCursor) {
		return &inputError{400, "INVALID_STREAM_CURSOR", err.Error(), ""}
	}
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
		return readRequest(w, r, fields, item.plan.DirectRequest())
	}
	metadata := r.Clone(r.Context())
	metadata.Body = nil
	input, invalid := readRequest(w, metadata, fields, false)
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
	if r.ContentLength > item.spec.PublicRequest.Raw.MaxBytes {
		return input, &inputError{413, "PAYLOAD_TOO_LARGE", "Raw request body is too large", "body"}
	}
	if err := item.spec.PublicRequest.Raw.Accepts(r.Header.Get("Content-Type"), r.ContentLength); err != nil {
		return input, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", err.Error(), "body"}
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
	if item.plan.IsStream() {
		duration = min(duration, item.plan.StreamPolicy().MaxDurationMS)
	}
	if item.governance.MaxStreamDurationMS > 0 {
		duration = min(duration, item.governance.MaxStreamDurationMS)
	}
	return start.Add(time.Duration(duration) * time.Millisecond)
}

var errMissingRawBody = errors.New("required raw body is missing or unreadable")

// Probe only after continuous admission. Replay the byte through the upload
// reader so it is charged once, with the rest of the upload.
func requireRawByte(r *http.Request, item *route, mapped contract.BuiltRequest) error {
	if mapped.Raw == nil {
		return nil
	}
	upload := mapped.Raw.Reader.(*rawUploadReader)
	if mapped.Raw.Length > upload.state.maxBytes {
		return errRawTooLarge
	}
	if mapped.Raw.Length >= 0 || !item.spec.PublicRequest.BodyRequired {
		return nil
	}
	if r.Context().Err() != nil {
		return executionCause(r.Context())
	}
	idleDeadline := time.Now().Add(upload.idle)
	deadline, timeoutCause := transferReadDeadline(r.Context(), idleDeadline, upload.lifetime)
	ctx, cancel := context.WithDeadlineCause(r.Context(), deadline, timeoutCause)
	defer cancel()
	deadlineErr := upload.controller.SetReadDeadline(deadline)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		if deadlineErr != nil {
			_ = upload.ReadCloser.Close()
		} else {
			_ = upload.controller.SetReadDeadline(time.Now())
		}
	})
	var prefix [1]byte
	_, err := io.ReadFull(upload.ReadCloser, prefix[:])
	if !stop() {
		<-done
	}
	_ = upload.controller.SetReadDeadline(time.Time{})
	if cause := executionCause(ctx); cause != nil && cause != context.Canceled {
		return cause
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) {
		return timeoutCause
	}
	if ctx.Err() != nil {
		return executionCause(ctx)
	}
	if err != nil {
		return errMissingRawBody
	}
	upload.ReadCloser = &transferReadCloser{Reader: io.MultiReader(bytes.NewReader(prefix[:]), upload.ReadCloser), Closer: upload.ReadCloser}
	return nil
}
