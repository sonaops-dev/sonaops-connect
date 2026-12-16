package gateway

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

var errRawTooLarge = errors.New("raw transfer byte limit exceeded")
var errTransferIdle = errors.New("raw transfer idle timeout")

type transferContextKey struct{}

type transferState struct {
	cancel   context.CancelCauseFunc
	bytes    atomic.Int64
	maxBytes int64
}

func (s *transferState) charge(n int) error {
	if s.bytes.Add(int64(n)) > s.maxBytes {
		s.cancel(errRawTooLarge)
		return errRawTooLarge
	}
	return nil
}

type rawUploadReader struct {
	io.ReadCloser
	ctx        context.Context
	controller *http.ResponseController
	state      *transferState
	idle       time.Duration
	limit      int64
	read       int64
	done       chan struct{}
	once       sync.Once
}

func (r *rawUploadReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, context.Cause(r.ctx)
	}
	deadline := time.Now().Add(r.idle)
	if end, ok := r.ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	_ = r.controller.SetReadDeadline(deadline)
	if int64(len(p)) > r.limit-r.read+1 {
		p = p[:r.limit-r.read+1]
	}
	n, err := r.ReadCloser.Read(p)
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() && r.ctx.Err() == nil {
		r.state.cancel(errTransferIdle)
	}
	r.read += int64(n)
	if r.read > r.limit {
		err = errRawTooLarge
		r.state.cancel(err)
		n = 0
	}
	if n > 0 {
		if budgetErr := r.state.charge(n); budgetErr != nil {
			n, err = 0, budgetErr
		}
	}
	if err != nil {
		r.once.Do(func() { close(r.done) })
	}
	return n, err
}

// beginTransfer owns the transfer lifetime, live authorization and lease checks.
func beginTransfer(w http.ResponseWriter, r *http.Request, item *route, mapped *contract.BuiltRequest, check func(context.Context) error, updates <-chan struct{}) (*http.Request, func()) {
	policy := item.plan.TransferPolicy()
	maxDuration := policy.MaxDurationMS
	if item.governance.MaxStreamDurationMS > 0 {
		maxDuration = min(maxDuration, item.governance.MaxStreamDurationMS)
	}
	limited, stop := context.WithTimeout(r.Context(), time.Duration(maxDuration)*time.Millisecond)
	ctx, cancel := context.WithCancelCause(limited)
	maxBytes := int64(contract.MaxRawBytes)
	if item.governance.MaxStreamBytes > 0 {
		maxBytes = item.governance.MaxStreamBytes
	}
	state := &transferState{cancel: cancel, maxBytes: maxBytes}
	ctx = context.WithValue(ctx, transferContextKey{}, state)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Time{})
	_ = controller.SetWriteDeadline(time.Time{})
	_ = controller.EnableFullDuplex()
	if mapped.Raw != nil {
		mapped.Raw = &contract.RawPayload{
			Reader: &rawUploadReader{ReadCloser: mapped.Raw.Reader, ctx: ctx, controller: controller, state: state,
				idle: time.Duration(policy.IdleTimeoutMS) * time.Millisecond, limit: min(item.spec.PublicRequest.Raw.MaxBytes, maxBytes), done: make(chan struct{})},
			ContentType: mapped.Raw.ContentType, Length: mapped.Raw.Length,
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = controller.SetReadDeadline(time.Now())
				_ = controller.SetWriteDeadline(time.Now())
				return
			case <-ticker.C:
			case <-updates:
			}
			if check != nil && check(ctx) != nil {
				cancel(errTransferAuthorizationLost)
			}
		}
	}()
	return r.WithContext(ctx), func() {
		cancel(nil)
		stop()
		<-done
		_ = controller.SetReadDeadline(time.Time{})
		_ = controller.SetWriteDeadline(time.Time{})
	}
}

type transferReader struct {
	reader    io.Reader
	state     *transferState
	timer     *time.Timer
	idle      time.Duration
	remaining int64
}

func (r *transferReader) Read(p []byte) (int, error) {
	if int64(len(p)) > r.remaining+1 {
		p = p[:r.remaining+1]
	}
	r.timer.Reset(r.idle)
	n, err := r.reader.Read(p)
	r.timer.Stop()
	r.remaining -= int64(n)
	if r.remaining < 0 {
		r.state.cancel(errRawTooLarge)
		return 0, errRawTooLarge
	}
	if n > 0 {
		if budgetErr := r.state.charge(n); budgetErr != nil {
			return 0, budgetErr
		}
	}
	return n, err
}

func safeDownloadFilename(configured, disposition string) string {
	name := configured
	if name == "" {
		_, params, err := mime.ParseMediaType(disposition)
		if err == nil {
			name = params["filename"]
		}
	}
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" || len(name) > 120 {
		return "download"
	}
	return name
}

func (item *route) sendTransfer(w http.ResponseWriter, r *http.Request, record *callRecord, mapped contract.BuiltRequest, identity string) {
	ctx := r.Context()
	if !item.plan.IsRawResponse() {
		output := item.sendWithDiagnostics(ctx, mapped, record.requestID, identity, nil)
		if ctx.Err() != nil {
			item.respondTransferFailure(w, record, context.Cause(ctx), false)
			return
		}
		record.respond(w, output.Status, output.Code, output.Message, output.Data, nil)
		return
	}
	epoch, admitted := item.upstream.breaker.allow(time.Now())
	if !admitted {
		record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil, nil)
		return
	}
	failure := false
	defer func() { item.upstream.breaker.record(epoch, time.Now(), failure) }()
	req, err := item.streamRequest(ctx, mapped, record.requestID, identity)
	if err != nil {
		record.respond(w, 500, "INTERNAL_ERROR", "Could not construct upstream request", nil, nil)
		return
	}
	req.Header.Set("Accept", strings.Join(item.spec.PublicResponse.Raw.MediaTypes, ", "))
	req.Header.Set("Accept-Encoding", "identity")
	req.GetBody = nil
	req, wrote := attachWriteTrace(req)
	state := ctx.Value(transferContextKey{}).(*transferState)
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { state.cancel(context.DeadlineExceeded) })
	defer stopHeaders()
	response, err := item.outboundClient().Do(req)
	stopHeaders()
	if err != nil {
		failure = ctx.Err() == nil
		if ctx.Err() != nil {
			item.respondTransferFailure(w, record, context.Cause(ctx), false)
			return
		}
		if uncertainWrite(item) && wrote.Load() {
			record.respond(w, 504, "OUTCOME_UNKNOWN", "Upstream write result is unknown; verify its result before retrying", nil, nil)
			return
		}
		record.respond(w, 502, "UPSTREAM_ERROR", "Upstream request failed", nil, nil)
		return
	}
	defer response.Body.Close()
	failure = response.StatusCode >= 500
	if !item.plan.IsSuccessStatus(response.StatusCode) {
		output := item.plan.Respond(response.StatusCode, nil, false)
		record.respond(w, output.Status, output.Code, output.Message, nil, nil)
		return
	}
	spec := item.spec.PublicResponse.Raw
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Encoded upstream body is not allowed", nil, nil)
		failure = true
		return
	}
	if len(response.Header.Values("Content-Type")) != 1 || spec.Accepts(response.Header.Get("Content-Type"), response.ContentLength) != nil {
		record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Upstream body does not satisfy its declared media type or byte limit", nil, nil)
		failure = true
		return
	}
	if !acceptsResponse(r.Header.Get("Accept"), strings.Split(response.Header.Get("Content-Type"), ";")[0]) {
		record.respond(w, 406, "NOT_ACCEPTABLE", "Requested response media type is unavailable", nil, nil)
		return
	}
	policy := item.plan.TransferPolicy()
	idle := time.Duration(policy.IdleTimeoutMS) * time.Millisecond
	timer := time.AfterFunc(idle, func() { state.cancel(errTransferIdle) })
	defer timer.Stop()
	reader := &transferReader{reader: response.Body, state: state, timer: timer, idle: idle, remaining: spec.MaxBytes}
	buffer := make([]byte, 32<<10)
	// Validate the first chunk before committing a success response.
	n, readErr := reader.Read(buffer)
	if readErr != nil && readErr != io.EOF {
		failure = true
		item.respondTransferFailure(w, record, readErr, false)
		return
	}
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeDownloadFilename(spec.Filename, response.Header.Get("Content-Disposition"))}))
	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.Header().Set("X-Accel-Buffering", "no")
	record.committed, record.status, record.code = true, item.spec.PublicResponse.Status, "OK"
	w.WriteHeader(record.status)
	controller := http.NewResponseController(w)
	for {
		if n > 0 {
			_ = controller.SetWriteDeadline(time.Now().Add(time.Duration(policy.WriteTimeoutMS) * time.Millisecond))
			if _, err := w.Write(buffer[:n]); err != nil {
				if ctx.Err() != nil {
					item.respondTransferFailure(w, record, context.Cause(ctx), true)
				}
				record.code = "CLIENT_DISCONNECTED"
				panic(http.ErrAbortHandler)
			}
			if err := controller.Flush(); err != nil {
				if ctx.Err() != nil {
					item.respondTransferFailure(w, record, context.Cause(ctx), true)
				}
				record.code = "CLIENT_DISCONNECTED"
				panic(http.ErrAbortHandler)
			}
		}
		if readErr != nil {
			break
		}
		n, readErr = reader.Read(buffer)
	}
	if readErr != io.EOF || ctx.Err() != nil {
		failure = true
		item.respondTransferFailure(w, record, context.Cause(ctx), true)
	}
}

func (item *route) respondTransferFailure(w http.ResponseWriter, record *callRecord, err error, committed bool) {
	status, code, message := 504, "TRANSFER_INTERRUPTED", "Transfer did not complete"
	switch {
	case errors.Is(err, errRawTooLarge):
		status, code, message = 413, "TRANSFER_BUDGET_EXCEEDED", "Transfer byte limit exceeded"
	case errors.Is(err, errTransferAuthorizationLost):
		status, code, message = 403, "TRANSFER_AUTHORIZATION_LOST", "Transfer authorization could not be confirmed"
	case errors.Is(err, errStreamTokenExpired):
		status, code, message = 401, "TRANSFER_TOKEN_EXPIRED", "Application token expired"
	case errors.Is(err, errTransferIdle):
		status, code, message = 504, "TRANSFER_IDLE_TIMEOUT", "Transfer idle timeout"
	}
	if committed {
		record.code = code
		panic(http.ErrAbortHandler)
	}
	record.respond(w, status, code, message, nil, nil)
}

// The upstream header budget starts after an opaque upload finishes, while the
// overall transfer lifetime and upload idle deadline remain active throughout.
func responseHeaderTimeout(ctx context.Context, mapped contract.BuiltRequest, timeout time.Duration, cancel func()) func() bool {
	var mu sync.Mutex
	var timer *time.Timer
	complete, expired := false, false
	arm := func() {
		mu.Lock()
		defer mu.Unlock()
		if !complete && ctx.Err() == nil {
			timer = time.AfterFunc(timeout, func() {
				mu.Lock()
				defer mu.Unlock()
				if !complete {
					expired = true
					cancel()
				}
			})
		}
	}
	if mapped.Raw != nil {
		if upload, ok := mapped.Raw.Reader.(*rawUploadReader); ok {
			go func() {
				select {
				case <-ctx.Done():
				case <-upload.done:
					arm()
				}
			}()
		} else {
			arm()
		}
	} else {
		arm()
	}
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		complete = true
		if timer != nil {
			timer.Stop()
		}
		return !expired
	}
}

type budgetReadCloser struct {
	io.ReadCloser
	state *transferState
}

func (r *budgetReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 {
		if budgetErr := r.state.charge(n); budgetErr != nil {
			return 0, budgetErr
		}
	}
	return n, err
}

type transferReadCloser struct {
	io.Reader
	io.Closer
}
