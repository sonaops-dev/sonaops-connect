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
	failure  atomic.Pointer[transferFailure]
}

type transferFailure struct{ err error }

func (s *transferState) abort(err error) {
	s.failure.CompareAndSwap(nil, &transferFailure{err: err})
	s.cancel(err)
}

func (s *transferState) charge(n int) error {
	for {
		used := s.bytes.Load()
		if int64(n) > s.maxBytes-used {
			s.abort(errRawTooLarge)
			return errRawTooLarge
		}
		if s.bytes.CompareAndSwap(used, used+int64(n)) {
			return nil
		}
	}
}

type rawUploadReader struct {
	io.ReadCloser
	ctx        context.Context
	controller *http.ResponseController
	state      *transferState
	idle       time.Duration
	limit      int64
	read       int64
	length     int64
	complete   atomic.Bool
	err        error
	done       chan struct{}
	once       sync.Once
}

func (r *rawUploadReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, executionCause(r.ctx)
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
	if errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) &&
		(r.ctx.Err() == nil || errors.Is(executionCause(r.ctx), context.Canceled)) {
		r.state.abort(errUploadIdle)
		err = errUploadIdle
	}
	r.read += int64(n)
	if r.read > r.limit {
		err = errRawTooLarge
		r.state.abort(err)
		n = 0
	}
	if n > 0 {
		if budgetErr := r.state.charge(n); budgetErr != nil {
			n, err = 0, budgetErr
		}
	}
	if err == io.EOF && r.length >= 0 && r.read != r.length {
		r.finish(errUploadIncomplete)
		return n, errUploadIncomplete
	}
	if err == io.EOF || (r.length >= 0 && r.read == r.length && err == nil) {
		r.complete.Store(true)
		r.finish(nil)
	} else if err != nil {
		r.finish(err)
	}
	return n, err
}

func (r *rawUploadReader) finish(err error) {
	r.once.Do(func() {
		r.err = err
		close(r.done)
	})
}
func (r *rawUploadReader) Close() error {
	if r.complete.Load() {
		r.finish(nil)
	} else {
		r.finish(errUploadIncomplete)
	}
	return r.ReadCloser.Close()
}

// A transport may return response headers while still reading an upload. Do not
// commit success until its reader has finished and the shared budget is stable.
func awaitUpload(ctx context.Context, mapped contract.BuiltRequest) error {
	if mapped.Raw == nil {
		return nil
	}
	upload, ok := mapped.Raw.Reader.(*rawUploadReader)
	if !ok {
		return nil
	}
	select {
	case <-ctx.Done():
		return executionCause(ctx)
	case <-upload.done:
		if ctx.Err() != nil {
			return executionCause(ctx)
		}
		return upload.err
	}
}

// beginTransfer owns the transfer lifetime, live authorization and lease checks.
func beginTransfer(w http.ResponseWriter, r *http.Request, item *route, mapped *contract.BuiltRequest, check func(context.Context) error, updates <-chan struct{}) (*http.Request, func()) {
	policy := item.plan.TransferPolicy()
	limited, stop := context.WithDeadlineCause(r.Context(), transferDeadline(r, item), errTransferLifetime)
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
				idle: time.Duration(policy.IdleTimeoutMS) * time.Millisecond, limit: min(item.spec.PublicRequest.Raw.MaxBytes, maxBytes), length: mapped.Raw.Length, done: make(chan struct{})},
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
			if check != nil {
				if err := check(ctx); err != nil {
					cancel(err)
				}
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
		r.state.abort(errRawTooLarge)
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
			item.respondTransferFailure(w, record, executionCause(ctx), false)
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
	observation := circuitIgnore
	defer func() { item.finishExecution(epoch, ctx, record.code, record.status, observation) }()
	req, err := item.buildUpstreamRequest(ctx, mapped, record.requestID, identity)
	if err != nil {
		record.respond(w, 500, "INTERNAL_ERROR", "Could not construct upstream request", nil, nil)
		return
	}
	accepted := negotiateResponse(item, r.Header.Get("Accept"))
	if len(accepted) == 0 {
		record.respond(w, 406, "NOT_ACCEPTABLE", "Requested response media type is unavailable", nil, nil)
		return
	}
	req.Header.Set("Accept", strings.Join(accepted, ", "))
	req.Header.Set("Accept-Encoding", "identity")
	req.GetBody = nil
	req, wrote := attachWriteTrace(req)
	state := ctx.Value(transferContextKey{}).(*transferState)
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { state.abort(errUpstreamHeaderTimeout) })
	defer stopHeaders()
	response, err := item.outboundClient().Do(req)
	stopHeaders()
	if err != nil {
		observation = circuitFailure
		if ctx.Err() != nil {
			item.respondTransferFailure(w, record, executionCause(ctx), false)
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
	observation = httpObservation(response.StatusCode)
	if !item.plan.IsSuccessStatus(response.StatusCode) {
		output := item.plan.Respond(response.StatusCode, nil, false, mapped.PublicPath)
		record.respond(w, output.Status, output.Code, output.Message, nil, nil)
		return
	}
	if err := awaitUpload(ctx, mapped); err != nil {
		item.respondTransferFailure(w, record, err, false)
		return
	}
	spec := item.spec.PublicResponse.Raw
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Encoded upstream body is not allowed", nil, nil)
		observation = circuitFailure
		return
	}
	if len(response.Header.Values("Content-Type")) != 1 || spec.Accepts(response.Header.Get("Content-Type"), response.ContentLength) != nil {
		record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Upstream body does not satisfy its declared media type or byte limit", nil, nil)
		observation = circuitFailure
		return
	}
	if !acceptsResponse(r.Header.Get("Accept"), response.Header.Get("Content-Type")) {
		record.respond(w, 406, "NOT_ACCEPTABLE", "Requested response media type is unavailable", nil, nil)
		return
	}
	// Known lengths must fit the complete remaining budget before a 2xx is sent.
	if response.ContentLength >= 0 && response.ContentLength > min(spec.MaxBytes, state.maxBytes-state.bytes.Load()) {
		state.abort(errRawTooLarge)
		item.respondTransferFailure(w, record, errRawTooLarge, false)
		return
	}
	policy := item.plan.TransferPolicy()
	idle := time.Duration(policy.IdleTimeoutMS) * time.Millisecond
	timer := time.AfterFunc(idle, func() { state.abort(errTransferIdle) })
	defer timer.Stop()
	reader := &transferReader{reader: response.Body, state: state, timer: timer, idle: idle, remaining: spec.MaxBytes}
	buffer := make([]byte, 32<<10)
	// Validate the first chunk before committing a success response.
	n, readErr := reader.Read(buffer)
	if readErr != nil && readErr != io.EOF {
		observation = circuitFailure
		item.respondTransferFailure(w, record, readErr, false)
		return
	}
	if ctx.Err() != nil {
		item.respondTransferFailure(w, record, executionCause(ctx), false)
		return
	}
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeDownloadFilename(spec.Filename, response.Header.Get("Content-Disposition"))}))
	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.Header().Set("X-Accel-Buffering", "no")
	record.committed, record.status, record.code = true, item.spec.PublicResponse.Status, "TRANSFER_INTERRUPTED"
	w.WriteHeader(record.status)
	controller := http.NewResponseController(w)
	for {
		if ctx.Err() != nil {
			item.respondTransferFailure(w, record, executionCause(ctx), true)
		}
		if n > 0 {
			_ = controller.SetWriteDeadline(time.Now().Add(time.Duration(policy.WriteTimeoutMS) * time.Millisecond))
			written, err := w.Write(buffer[:n])
			record.bytes += int64(written)
			if err != nil {
				if ctx.Err() != nil {
					item.respondTransferFailure(w, record, executionCause(ctx), true)
				}
				record.code = "CLIENT_DISCONNECTED"
				panic(http.ErrAbortHandler)
			}
			if err := controller.Flush(); err != nil {
				if ctx.Err() != nil {
					item.respondTransferFailure(w, record, executionCause(ctx), true)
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
		observation = circuitFailure
		cause := executionCause(ctx)
		if cause == nil {
			cause = readErr
		}
		item.respondTransferFailure(w, record, cause, true)
	}
	record.code = "OK"
}

func (item *route) respondTransferFailure(w http.ResponseWriter, record *callRecord, err error, committed bool) {
	status, code, message := cancellationResponse(err)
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
