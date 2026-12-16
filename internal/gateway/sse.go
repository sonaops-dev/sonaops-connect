package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type streamReader struct {
	reader    io.Reader
	remaining int64
}

func (r *streamReader) Read(p []byte) (int, error) {
	if int64(len(p)) > r.remaining+1 {
		p = p[:r.remaining+1]
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	if r.remaining < 0 {
		return 0, errors.New("stream byte budget exceeded")
	}
	return n, err
}

type sseEvent struct {
	name string
	data []byte
}

type sseUnit struct {
	event *sseEvent
	err   error
}

// Each emitted unit represents upstream progress, including comment heartbeats.
// Network chunks are never treated as events. The unbuffered handoff bounds read-ahead.
func readSSE(ctx context.Context, body io.Reader, maxEvent int, maxBytes int64, out chan<- sseUnit) {
	defer close(out)
	reader := bufio.NewScanner(&streamReader{reader: body, remaining: maxBytes})
	reader.Buffer(make([]byte, min(maxEvent, 4096)), maxEvent+1)
	reader.Split(splitSSELine)
	send := func(u sseUnit) bool {
		select {
		case out <- u:
			return true
		case <-ctx.Done():
			return false
		}
	}
	var data bytes.Buffer
	name := "message"
	first := true
	var total int64
	eventBytes := 0
	for reader.Scan() {
		raw := reader.Bytes()
		total += int64(len(raw) + 1)
		if total > maxBytes {
			send(sseUnit{err: errors.New("stream byte budget exceeded")})
			return
		}
		if first {
			raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
			first = false
		}
		if !utf8.Valid(raw) {
			send(sseUnit{err: errors.New("invalid UTF-8 event")})
			return
		}
		eventBytes += len(raw) + 1
		if eventBytes > maxEvent {
			send(sseUnit{err: errors.New("event budget exceeded")})
			return
		}
		unit := sseUnit{}
		if len(raw) == 0 {
			if data.Len() > 0 {
				payload := append([]byte(nil), data.Bytes()[:data.Len()-1]...)
				unit.event = &sseEvent{name, payload}
			}
			data.Reset()
			name = "message"
			eventBytes = 0
		} else if raw[0] != ':' {
			field, value, _ := bytes.Cut(raw, []byte{':'})
			value = bytes.TrimPrefix(value, []byte{' '})
			switch string(field) {
			case "event":
				name = string(value)
			case "data":
				data.Write(value)
				data.WriteByte('\n')
				// IDs and retry values are deliberately not exposed without a resume contract.
			}
		}
		if !send(unit) {
			return
		}
	}
	if err := reader.Err(); err != nil {
		send(sseUnit{err: err})
		return
	}
	if data.Len() > 0 || eventBytes > 0 {
		send(sseUnit{err: errors.New("incomplete event at EOF")})
	}
}

func splitSSELine(data []byte, atEOF bool) (int, []byte, error) {
	for i, c := range data {
		if c == '\n' {
			return i + 1, data[:i], nil
		}
		if c == '\r' {
			if i+1 == len(data) && !atEOF {
				return 0, nil, nil
			}
			n := i + 1
			if n < len(data) && data[n] == '\n' {
				n++
			}
			return n, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func (item *route) streamRequest(ctx context.Context, mapped contract.BuiltRequest, requestID, token string) (*http.Request, error) {
	destination := item.upstream.origin
	path, ok := item.destinationPath(mapped.Path)
	if !ok {
		return nil, errors.New("invalid destination")
	}
	destination.Path = path
	destination.RawQuery = mapped.Query.Encode()
	if len(destination.RawQuery) > maxQuery {
		return nil, errors.New("query too large")
	}
	var body io.Reader
	if mapped.Raw != nil {
		body = mapped.Raw.Reader
	}
	if mapped.HasBody {
		raw, err := json.Marshal(mapped.Body)
		if err != nil || len(raw) > maxPayload {
			return nil, errors.New("body too large")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, item.spec.UpstreamMethod, destination.String(), body)
	if err != nil {
		return nil, err
	}
	for name, values := range mapped.Headers {
		if businessHeader(name) {
			for _, v := range values {
				req.Header.Add(name, v)
			}
		}
	}
	item.applyBackendAuth(req, token)
	req.Header.Set("X-Request-ID", requestID)
	req.Header.Set("Accept", "text/event-stream")
	if mapped.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", mapped.IdempotencyKey)
		req.Header.Set("X-Sonaops-Request-Digest", mapped.RequestDigest)
	}
	if mapped.HasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if mapped.Raw != nil {
		req.Header.Set("Content-Type", mapped.Raw.ContentType)
		req.ContentLength = mapped.Raw.Length
		req.GetBody = nil
	}
	return req, nil
}

// sendStream owns the response and records terminal state separately from HTTP status.
func (item *route) sendStream(w http.ResponseWriter, r *http.Request, record *callRecord, mapped contract.BuiltRequest, token string, check func(context.Context) error, updates ...<-chan struct{}) {
	started := time.Now()
	if errors.Is(context.Cause(r.Context()), errStreamTokenExpired) {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		record.respond(w, 401, "STREAM_TOKEN_EXPIRED", "Application access token expired", nil, nil)
		return
	}
	p := item.plan.StreamPolicy()
	evaluation := item.evaluation
	if evaluation == nil {
		evaluation = contract.NewStreamEvaluationBudget()
	}
	if item.governance.MaxStreamBytes > 0 {
		p.MaxBytes = min(p.MaxBytes, item.governance.MaxStreamBytes)
	}
	if item.governance.MaxStreamDurationMS > 0 {
		p.MaxDurationMS = min(p.MaxDurationMS, item.governance.MaxStreamDurationMS)
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(p.MaxDurationMS)*time.Millisecond)
	defer cancel()
	epoch, admitted := item.upstream.breaker.allow(time.Now())
	if !admitted {
		record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil, nil)
		return
	}
	failure := false
	defer func() { item.upstream.breaker.record(epoch, time.Now(), failure) }()
	req, err := item.streamRequest(ctx, mapped, record.requestID, token)
	if err != nil {
		record.respond(w, 500, "INTERNAL_ERROR", "Invalid upstream request", nil, nil)
		return
	}
	// Header timeout ends only the handshake, not the lifetime of an accepted stream.
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, cancel)
	defer stopHeaders()
	req, wrote := attachWriteTrace(req)
	response, err := item.outboundClient().Do(req)
	stopped := stopHeaders()
	if err != nil || !stopped {
		if item.plan.IsTransfer() && (transferCause(r.Context()) || errors.Is(context.Cause(r.Context()), errRawTooLarge) || errors.Is(context.Cause(r.Context()), errTransferIdle)) {
			if response != nil {
				response.Body.Close()
			}
			item.respondTransferFailure(w, record, context.Cause(r.Context()), false)
			return
		}
		if errors.Is(context.Cause(r.Context()), errStreamTokenExpired) {
			if response != nil {
				response.Body.Close()
			}
			if uncertainWrite(item) && wrote.Load() {
				record.respond(w, 504, "OUTCOME_UNKNOWN", "Upstream write result is unknown; query with the same idempotency key before retrying", nil, nil)
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			record.respond(w, 401, "STREAM_TOKEN_EXPIRED", "Application access token expired", nil, nil)
			return
		}
		if response != nil {
			response.Body.Close()
		}
		failure = r.Context().Err() == nil
		if uncertainWrite(item) && !wrote.Load() {
			record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream request was not sent", nil, nil)
			return
		}
		if uncertainWrite(item) {
			record.respond(w, 504, "OUTCOME_UNKNOWN", "Upstream write result is unknown; query with the same idempotency key before retrying", nil, nil)
			return
		}
		record.respond(w, 504, "UPSTREAM_TIMEOUT", "Upstream handshake failed", nil, nil)
		return
	}
	defer response.Body.Close()
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != 200 {
		failure = response.StatusCode >= 500
		var decoded any
		hasBody := false
		if item.plan.NeedsResponseBody(response.StatusCode) {
			stop := time.AfterFunc(3*time.Second, cancel)
			raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxPayload+1))
			stop.Stop()
			if readErr != nil || len(raw) > maxPayload || (len(raw) > 0 && !jsonContentType(media)) {
				record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Invalid upstream error response", nil, nil)
				return
			}
			hasBody = len(raw) > 0
			if hasBody {
				decoded, err = contract.DecodeJSON(raw)
				if err != nil {
					record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Invalid upstream error response", nil, nil)
					return
				}
			}
		}
		output := item.plan.RespondWithBudget(response.StatusCode, decoded, hasBody, evaluation)
		record.respond(w, output.Status, output.Code, output.Message, nil, nil)
		return
	}
	if media != "text/event-stream" {
		failure = true
		record.respond(w, 502, "UPSTREAM_RESPONSE_INVALID", "Invalid upstream event stream", nil, nil)
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second))
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	record.status = 200
	record.code = "STREAM_INTERRUPTED"
	record.committed = true
	w.WriteHeader(200)
	if err = controller.Flush(); err != nil {
		record.code = "CLIENT_DISCONNECTED"
		return
	}
	record.streamHandshake = true
	record.handshakeAt = time.Now()
	if item.metrics != nil {
		finish := item.metrics.streams.begin(item.release, record.streamKind)
		defer finish()
	}
	units := make(chan sseUnit)
	if state, ok := ctx.Value(transferContextKey{}).(*transferState); ok {
		response.Body = &budgetReadCloser{ReadCloser: response.Body, state: state}
	}
	go readSSE(ctx, response.Body, p.MaxEventBytes, p.MaxBytes, units)
	idle := time.NewTimer(time.Duration(p.IdleTimeoutMS) * time.Millisecond)
	defer idle.Stop()
	heartbeat := time.NewTicker(time.Duration(p.HeartbeatIntervalMS) * time.Millisecond)
	defer heartbeat.Stop()
	auth := time.NewTicker(10 * time.Second)
	defer auth.Stop()
	var first <-chan time.Time
	var firstTimer *time.Timer
	if p.Kind == "finite" {
		firstTimer = time.NewTimer(max(time.Millisecond, time.Duration(p.FirstEventTimeoutMS)*time.Millisecond-time.Since(started)))
		defer firstTimer.Stop()
		first = firstTimer.C
	}
	write := func(payload []byte) error {
		_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second))
		written, err := w.Write(payload)
		record.bytes += int64(written)
		if err == nil {
			err = controller.Flush()
		}
		return err
	}
	fail := func(code string) {
		record.code = code
		if p.ErrorEvent != "" {
			data, _ := json.Marshal(map[string]string{"code": code, "request_id": record.requestID})
			_ = write([]byte(fmt.Sprintf("event: %s\ndata: %s\n\n", p.ErrorEvent, data)))
		}
	}
	finishCancellation := func() {
		if transferCause(r.Context()) {
			fail("STREAM_AUTHORIZATION_LOST")
		} else if errors.Is(context.Cause(r.Context()), errRawTooLarge) {
			fail("STREAM_BUDGET_EXCEEDED")
		} else if errors.Is(context.Cause(r.Context()), errStreamTokenExpired) {
			fail("STREAM_TOKEN_EXPIRED")
		} else if r.Context().Err() != nil {
			record.code = "CLIENT_CANCELLED"
		} else {
			fail("STREAM_LIFETIME_EXCEEDED")
		}
	}
	var authorizationUpdates <-chan struct{}
	if len(updates) > 0 {
		authorizationUpdates = updates[0]
	}
	validateAuthorization := func() bool {
		if check != nil {
			if err := check(ctx); err != nil {
				if ctx.Err() != nil {
					finishCancellation()
					return false
				}
				fail("STREAM_AUTHORIZATION_LOST")
				return false
			}
		}
		return true
	}
	count := 0
	var outputBytes int64
	for {
		if ctx.Err() != nil {
			finishCancellation()
			return
		}
		select {
		case <-ctx.Done():
			finishCancellation()
			return
		case <-first:
			failure = true
			fail("FIRST_EVENT_TIMEOUT")
			return
		case <-idle.C:
			failure = true
			fail("UPSTREAM_IDLE_TIMEOUT")
			return
		case <-auth.C:
			if !validateAuthorization() {
				return
			}
		case <-authorizationUpdates:
			if !validateAuthorization() {
				return
			}
		case <-heartbeat.C:
			if err := write([]byte(": heartbeat\n\n")); err != nil {
				if errors.Is(context.Cause(r.Context()), errStreamTokenExpired) {
					finishCancellation()
				} else {
					record.code = "CLIENT_DISCONNECTED"
				}
				return
			}
		case unit, ok := <-units:
			if ctx.Err() != nil {
				finishCancellation()
				return
			}
			if !ok {
				if p.Kind == "subscription" {
					record.code = "STREAM_CLOSED"
				} else {
					failure = true
					fail("STREAM_INCOMPLETE")
				}
				return
			}
			if unit.err != nil {
				failure = true
				fail("UPSTREAM_RESPONSE_INVALID")
				return
			}
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(time.Duration(p.IdleTimeoutMS) * time.Millisecond)
			if unit.event == nil {
				continue
			}
			name, value, complete, err := item.plan.ProjectEventWithBudget(unit.event.name, unit.event.data, evaluation)
			if err != nil {
				if errors.Is(err, contract.ErrEvaluationBudget) {
					fail("STREAM_EVALUATION_BUDGET_EXCEEDED")
					return
				}
				failure = true
				fail("UPSTREAM_RESPONSE_INVALID")
				return
			}
			value = item.redactBackend(value, token)
			if item.plan.ValidatePublicEvent(name, value) != nil {
				failure = true
				fail("UPSTREAM_RESPONSE_INVALID")
				return
			}
			raw, err := json.Marshal(value)
			if err != nil {
				failure = true
				fail("UPSTREAM_RESPONSE_INVALID")
				return
			}
			payload := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", name, raw))
			count++
			outputBytes += int64(len(payload))
			if count > p.MaxEvents || outputBytes > p.MaxBytes {
				fail("STREAM_BUDGET_EXCEEDED")
				return
			}
			if err = write(payload); err != nil {
				if errors.Is(context.Cause(r.Context()), errStreamTokenExpired) {
					finishCancellation()
				} else {
					record.code = "CLIENT_DISCONNECTED"
				}
				return
			}
			record.events = int64(count)
			if record.firstEventMS == 0 {
				record.firstEventMS = max(1, time.Since(started).Milliseconds())
			}
			first = nil
			if complete {
				record.code = "OK"
				return
			}
		}
	}
}
