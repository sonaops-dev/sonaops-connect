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
var errUploadLimit = errors.New("raw upload exceeds its declared byte limit")
var errUpstreamResponseLimit = errors.New("raw response exceeds its declared byte limit")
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
	lifetime   time.Time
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
	deadline, timeoutCause := transferReadDeadline(r.ctx, time.Now().Add(r.idle), r.lifetime)
	_ = r.controller.SetReadDeadline(deadline)
	if int64(len(p)) > r.limit-r.read+1 {
		p = p[:r.limit-r.read+1]
	}
	n, err := r.ReadCloser.Read(p)
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) &&
		(r.ctx.Err() == nil || errors.Is(executionCause(r.ctx), context.Canceled)) {
		err = timeoutCause
		r.state.abort(err)
	}
	r.read += int64(n)
	if r.read > r.limit {
		err = errUploadLimit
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

// Socket deadlines may cancel net/http's request context before its own
// deadline fires. Remember which configured bound chose the socket deadline.
func transferReadDeadline(ctx context.Context, idle, lifetime time.Time) (time.Time, error) {
	if end, ok := ctx.Deadline(); ok && end.Before(idle) {
		if end.Before(lifetime) {
			return end, errStreamTokenExpired
		}
		return end, errTransferLifetime
	}
	return idle, errUploadIdle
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
	lifetime := transferDeadline(r, item)
	limited, stop := context.WithDeadlineCause(r.Context(), lifetime, errTransferLifetime)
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
				idle: time.Duration(policy.IdleTimeoutMS) * time.Millisecond, lifetime: lifetime, limit: item.spec.PublicRequest.Raw.MaxBytes,
				length: mapped.Raw.Length, done: make(chan struct{})},
			ContentType: mapped.Raw.ContentType, Length: mapped.Raw.Length,
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchContinuous(ctx, 5*time.Second, check, updates, cancel, func() {
			_ = controller.SetReadDeadline(time.Now())
		})
	}()
	return r.WithContext(ctx), func() {
		cancel(nil)
		stop()
		<-done
		_ = controller.SetReadDeadline(time.Time{})
		_ = controller.SetWriteDeadline(time.Time{})
	}
}

func watchContinuous(ctx context.Context, interval time.Duration, check func(context.Context) error, updates <-chan struct{}, cancel context.CancelCauseFunc, stop func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
			}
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
		return 0, errUpstreamResponseLimit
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
		record.respondResult(w, item.sendWithDiagnostics(ctx, mapped, record.requestID, identity, nil, record))
		return
	}
	if !item.observeUpstream(record) {
		record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil, nil)
		return
	}
	req, err := item.buildUpstreamRequest(ctx, mapped, record.requestID, identity)
	if err != nil {
		record.terminate(reasonInternal)
		record.respond(w, 500, "INTERNAL_ERROR", "Could not construct upstream request", nil, nil)
		return
	}
	req.Header.Set("Accept", item.media.header())
	req.Header.Set("Accept-Encoding", "identity")
	req.GetBody = nil
	req, wrote := attachWriteTrace(req)
	state := ctx.Value(transferContextKey{}).(*transferState)
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { state.abort(errUpstreamHeaderTimeout) })
	defer stopHeaders()
	response, err := item.outboundClient().Do(req)
	stopped := stopHeaders()
	if err != nil || !stopped {
		if response != nil {
			response.Body.Close()
		}
		record.respondResult(w, item.outboundFailure(record, ctx, wrote.Load() || response != nil, err))
		return
	}
	defer response.Body.Close()
	if !item.plan.IsSuccessStatus(response.StatusCode) {
		output := item.plan.Respond(response.StatusCode, nil, false, mapped.PublicPath)
		record.respondResult(w, item.mappedResult(record, response.StatusCode, output))
		return
	}
	confirmed := false
	fail := func(err error) {
		output := item.outboundFailure(record, ctx, !confirmed, err)
		if record.committed {
			record.code = output.Code
			panic(http.ErrAbortHandler)
		}
		record.respondResult(w, output)
	}
	if err := awaitUpload(ctx, mapped); err != nil {
		fail(err)
		return
	}
	spec := item.spec.PublicResponse.Raw
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		fail(contract.ErrInvalidUpstreamResponse)
		return
	}
	if len(response.Header.Values("Content-Type")) != 1 || spec.Accepts(response.Header.Get("Content-Type"), -1) != nil {
		fail(contract.ErrInvalidUpstreamResponse)
		return
	}
	confirmed = true
	if !item.media.accepts(response.Header.Get("Content-Type")) {
		record.fail(w, executionFailure{reasonInvalidResponse, 406, "NOT_ACCEPTABLE", "Requested response media type is unavailable"})
		return
	}
	// Test the response declaration first, then the effective shared budget.
	if response.ContentLength > spec.MaxBytes {
		fail(errUpstreamResponseLimit)
		return
	}
	if response.ContentLength > state.maxBytes-state.bytes.Load() {
		fail(errRawTooLarge)
		return
	}
	policy := item.plan.TransferPolicy()
	idle := time.Duration(policy.IdleTimeoutMS) * time.Millisecond
	timer := time.AfterFunc(idle, func() { state.abort(errTransferIdle) })
	defer timer.Stop()
	reader := &transferReader{reader: response.Body, state: state, timer: timer, idle: idle, remaining: spec.MaxBytes}
	buffer := make([]byte, 32<<10)
	n, readErr := reader.Read(buffer)
	if readErr != nil && readErr != io.EOF {
		fail(readErr)
		return
	}
	if ctx.Err() != nil {
		fail(executionCause(ctx))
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
			fail(executionCause(ctx))
		}
		if n > 0 {
			_ = controller.SetWriteDeadline(time.Now().Add(time.Duration(policy.WriteTimeoutMS) * time.Millisecond))
			_, err := w.Write(buffer[:n])
			if err == nil {
				err = controller.Flush()
			}
			if err != nil {
				if ctx.Err() != nil {
					fail(executionCause(ctx))
				}
				record.terminate(reasonDisconnected)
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
		fail(readErr)
	}
	record.execution.writeUnknown = false
	record.execution.upstream = circuitSuccess
	record.terminate(reasonCompleted)
	record.code = "OK"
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
