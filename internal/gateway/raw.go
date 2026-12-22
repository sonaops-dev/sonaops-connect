package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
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
var errServiceResponseLimit = errors.New("raw response exceeds its declared byte limit")
var errTransferIdle = errors.New("raw transfer idle timeout")
var errContentDigestMismatch = errors.New("raw upload Content-Digest mismatch")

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

func (s *transferState) remaining() int64 {
	return s.maxBytes - s.bytes.Load()
}

// byteBudget bounds an individual body or stream and optionally shares a
// combined quota across the upload and service response.
type byteBudget struct {
	remaining int64
	exceeded  error
	transfer  *transferState
}

func (b *byteBudget) read(reader io.Reader, p []byte) (int, error) {
	limit := b.remaining
	if b.transfer != nil {
		limit = min(limit, b.transfer.remaining())
	}
	n, err := reader.Read(p[:min(int64(len(p)), limit+1)])
	if n == 0 {
		return n, err
	}
	if b.transfer == nil {
		if int64(n) > b.remaining {
			n, err = int(b.remaining), b.exceeded
		}
		b.remaining -= int64(n)
		return n, err
	}
	// An early HTTP response can still be read concurrently with an upload.
	// Claim the bytes against the current shared balance as one operation.
	for {
		used := b.transfer.bytes.Load()
		shared := b.transfer.maxBytes - used
		allowed := min(int64(n), b.remaining, shared)
		if !b.transfer.bytes.CompareAndSwap(used, used+allowed) {
			continue
		}
		if allowed < int64(n) {
			err = b.exceeded
			if shared < b.remaining {
				err = errRawTooLarge
			}
		}
		b.remaining -= allowed
		return int(allowed), err
	}
}

type rawUploadReader struct {
	io.ReadCloser
	ctx        context.Context
	controller *http.ResponseController
	state      *transferState
	idle       time.Duration
	lifetime   time.Time
	budget     byteBudget
	read       int64
	length     int64
	readMu     sync.Mutex
	reading    bool
	complete   atomic.Bool
	err        error
	done       chan struct{}
	once       sync.Once
	digest     hash.Hash
	expected   *[sha256.Size]byte
}

func (r *rawUploadReader) Read(p []byte) (int, error) {
	r.readMu.Lock()
	if r.ctx.Err() != nil {
		r.readMu.Unlock()
		return 0, executionCause(r.ctx)
	}
	deadline, timeoutCause := transferReadDeadline(r.ctx, time.Now().Add(r.idle), r.lifetime)
	r.reading = true
	_ = r.controller.SetReadDeadline(deadline)
	r.readMu.Unlock()

	n, err := r.budget.read(r.ReadCloser, p)
	r.readMu.Lock()
	r.reading = false
	_ = r.controller.SetReadDeadline(time.Time{})
	r.readMu.Unlock()

	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(deadline) &&
		(r.ctx.Err() == nil || errors.Is(executionCause(r.ctx), context.Canceled)) {
		err = timeoutCause
		r.state.abort(err)
	}
	r.read += int64(n)
	if errors.Is(err, errUploadLimit) || errors.Is(err, errRawTooLarge) {
		r.state.abort(err)
	}
	if err == io.EOF && r.length >= 0 && r.read != r.length {
		r.finish(errUploadIncomplete)
		return n, errUploadIncomplete
	}
	if r.digest != nil {
		_, _ = r.digest.Write(p[:n])
	}
	if err == io.EOF || (r.length >= 0 && r.read == r.length && err == nil) {
		if r.digest != nil && !bytes.Equal(r.digest.Sum(nil), r.expected[:]) {
			r.finish(errContentDigestMismatch)
			r.state.abort(errContentDigestMismatch)
			return 0, errContentDigestMismatch
		}
		r.complete.Store(true)
		r.finish(nil)
	} else if err != nil {
		r.finish(err)
	}
	return n, err
}

func (r *rawUploadReader) interruptRead() {
	r.readMu.Lock()
	defer r.readMu.Unlock()
	// Expiring the socket after the body read can cancel net/http's
	// background read and poison the context for the next request.
	if r.reading {
		_ = r.controller.SetReadDeadline(time.Now())
	}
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
	var interruptUpload func()
	if mapped.Raw != nil {
		upload := &rawUploadReader{
			ReadCloser: mapped.Raw.Reader, ctx: ctx, controller: controller, state: state,
			idle: time.Duration(policy.IdleTimeoutMS) * time.Millisecond, lifetime: lifetime,
			budget: byteBudget{remaining: item.spec.PublicRequest.Raw.MaxBytes, exceeded: errUploadLimit, transfer: state},
			length: mapped.Raw.Length, done: make(chan struct{}),
		}
		if mapped.ContentDigest != nil {
			upload.digest, upload.expected = sha256.New(), mapped.ContentDigest
		}
		mapped.Raw = &contract.RawPayload{
			Reader:      upload,
			ContentType: mapped.Raw.ContentType, Length: mapped.Raw.Length,
		}
		interruptUpload = upload.interruptRead
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchContinuous(ctx, 5*time.Second, check, updates, cancel, interruptUpload)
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
	reader io.Reader
	budget byteBudget
	timer  *time.Timer
	idle   time.Duration
}

func (r *transferReader) Read(p []byte) (int, error) {
	r.timer.Reset(r.idle)
	n, err := r.budget.read(r.reader, p)
	r.timer.Stop()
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
	if !item.observeService(record) {
		record.respond(w, 503, "SERVICE_UNAVAILABLE", "Service temporarily unavailable", nil, nil)
		return
	}
	req, err := item.buildServiceRequest(ctx, record.sample.node, mapped, record.requestID, identity)
	if err != nil {
		record.terminate(reasonInternal)
		record.respond(w, 500, "INTERNAL_ERROR", "Could not construct service request", nil, nil)
		return
	}
	req.Header.Set("Accept", item.media.header())
	req.Header.Set("Accept-Encoding", "identity")
	req.GetBody = nil
	req, wrote := attachWriteTrace(req)
	state := ctx.Value(transferContextKey{}).(*transferState)
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { state.abort(errServiceHeaderTimeout) })
	defer stopHeaders()
	response, err := record.clock.send(req, item.outboundClient().Do)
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
		record.clock.phase(phaseResponseMapping)
		output := item.plan.Respond(response.StatusCode, nil, false, mapped.PublicPath)
		record.clock.phase(phaseIdle)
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
	encodings := response.Header.Values("Content-Encoding")
	if len(encodings) > 1 || (len(encodings) == 1 && !strings.EqualFold(strings.TrimSpace(encodings[0]), "identity")) {
		fail(contract.ErrInvalidServiceResponse)
		return
	}
	if len(response.Header.Values("Content-Type")) != 1 || spec.Accepts(response.Header.Get("Content-Type"), -1) != nil {
		fail(contract.ErrInvalidServiceResponse)
		return
	}
	// Test the response declaration first, then the effective shared budget.
	if response.ContentLength > spec.MaxBytes {
		fail(errServiceResponseLimit)
		return
	}
	confirmed = true
	if !item.media.accepts(response.Header.Get("Content-Type")) {
		record.fail(w, executionFailure{reasonInvalidResponse, 406, "NOT_ACCEPTABLE", "Requested response media type is unavailable"})
		return
	}
	if response.ContentLength > state.remaining() {
		fail(errRawTooLarge)
		return
	}
	policy := item.plan.TransferPolicy()
	idle := time.Duration(policy.IdleTimeoutMS) * time.Millisecond
	timer := time.AfterFunc(idle, func() { state.abort(errTransferIdle) })
	defer timer.Stop()
	reader := &transferReader{
		reader: response.Body, timer: timer, idle: idle,
		budget: byteBudget{remaining: spec.MaxBytes, exceeded: errServiceResponseLimit, transfer: state},
	}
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
	record.execution.service = circuitSuccess
	record.terminate(reasonCompleted)
	record.code = "OK"
}

// The service header budget starts after an opaque upload finishes, while the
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
					if upload.err == nil {
						arm()
					}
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

type transferReadCloser struct {
	io.Reader
	io.Closer
}
