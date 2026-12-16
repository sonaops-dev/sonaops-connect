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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

var errStreamByteBudget = errors.New("stream byte budget exceeded")

type streamReader struct {
	reader io.Reader
	budget byteBudget
}

func (r *streamReader) Read(p []byte) (int, error) {
	return r.budget.read(r.reader, p)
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
	state, _ := ctx.Value(transferContextKey{}).(*transferState)
	reader := bufio.NewScanner(&streamReader{
		reader: body, budget: byteBudget{remaining: maxBytes, exceeded: errStreamByteBudget, transfer: state},
	})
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
	eventBytes := 0
	for reader.Scan() {
		raw := reader.Bytes()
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

// sendStream owns the response and records terminal state separately from HTTP status.
func (item *route) sendStream(w http.ResponseWriter, r *http.Request, record *callRecord, mapped contract.BuiltRequest, token string, check func(context.Context) error, updates ...<-chan struct{}) {
	started := time.Now()
	if transferStart, ok := r.Context().Value(transferStartKey{}).(time.Time); ok {
		started = transferStart
	}
	if errors.Is(executionCause(r.Context()), errStreamTokenExpired) {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		record.terminate(reasonExpired)
		record.respond(w, 401, "STREAM_TOKEN_EXPIRED", "Application access token expired", nil, nil)
		return
	}
	p := item.plan.StreamPolicy()
	evaluation := item.evaluation
	if evaluation == nil {
		evaluation = contract.NewStreamEvaluationBudget()
	}
	inputBytes, outputLimit := p.MaxBytes, p.MaxBytes
	if governed := item.governance.MaxStreamBytes; governed > 0 {
		if !item.plan.IsTransfer() {
			inputBytes = min(inputBytes, governed)
		}
		outputLimit = min(outputLimit, governed)
	}
	if item.governance.MaxStreamDurationMS > 0 {
		p.MaxDurationMS = min(p.MaxDurationMS, item.governance.MaxStreamDurationMS)
	}
	limited := r.Context()
	if !item.plan.IsTransfer() {
		var stop context.CancelFunc
		limited, stop = context.WithTimeoutCause(limited, time.Duration(p.MaxDurationMS)*time.Millisecond, errStreamLifetime)
		defer stop()
	}
	ctx, cancel := context.WithCancelCause(limited)
	defer cancel(nil)
	if check != nil {
		var authorizationUpdates <-chan struct{}
		if len(updates) > 0 {
			authorizationUpdates = updates[0]
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchContinuous(ctx, 10*time.Second, check, authorizationUpdates, cancel, nil)
		}()
		defer func() {
			cancel(nil)
			<-done
		}()
	}
	if !item.observeUpstream(record) {
		record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil, nil)
		return
	}
	req, err := item.buildUpstreamRequest(ctx, mapped, record.requestID, token)
	if err != nil {
		record.terminate(reasonInternal)
		record.respond(w, 500, "INTERNAL_ERROR", "Invalid upstream request", nil, nil)
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	req.GetBody = nil
	// Header timeout ends only the handshake, independently of stream lifetime.
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { cancel(errUpstreamHeaderTimeout) })
	defer stopHeaders()
	req, wrote := attachWriteTrace(req)
	response, err := item.outboundClient().Do(req)
	stopped := stopHeaders()
	respondFailure := func(sent bool, err error) {
		output := item.outboundFailure(record, ctx, sent, err)
		if record.execution.reason == reasonExpired && !record.execution.writeUnknown {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			output.Code = "STREAM_TOKEN_EXPIRED"
		}
		record.respondResult(w, output)
	}
	if err != nil || !stopped {
		if response != nil {
			response.Body.Close()
		}
		respondFailure(wrote.Load() || response != nil, err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		if !item.plan.IsTransfer() {
			timer := time.AfterFunc(3*time.Second, func() { cancel(errTransferIdle) })
			defer timer.Stop()
		}
		decoded, hasBody, err := item.readUpstreamJSON(ctx, response, nil)
		if err != nil {
			respondFailure(true, err)
			return
		}
		output := item.plan.RespondWithBudget(response.StatusCode, decoded, hasBody, evaluation, mapped.PublicPath)
		record.respondResult(w, item.mappedResult(record, response.StatusCode, output))
		return
	}
	media, params, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaErr != nil || media != "text/event-stream" || len(response.Header.Values("Content-Type")) != 1 || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		respondFailure(true, contract.ErrInvalidUpstreamResponse)
		return
	}
	if err := awaitUpload(ctx, mapped); err != nil {
		respondFailure(true, err)
		return
	}
	if ctx.Err() != nil {
		respondFailure(true, executionCause(ctx))
		return
	}
	record.execution.upstream = circuitSuccess
	record.execution.writeUnknown = p.Kind == "finite" && uncertainWrite(item)
	controller := http.NewResponseController(w)
	writeTimeout := 15 * time.Second
	if transfer := item.plan.TransferPolicy(); transfer != nil {
		writeTimeout = time.Duration(transfer.WriteTimeoutMS) * time.Millisecond
	}
	_ = controller.SetWriteDeadline(time.Now().Add(writeTimeout))
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	record.status = 200
	record.code = "STREAM_INTERRUPTED"
	record.committed = true
	w.WriteHeader(200)
	if err = controller.Flush(); err != nil {
		record.terminate(reasonDisconnected)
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
	go readSSE(ctx, response.Body, p.MaxEventBytes, inputBytes, units)
	idle := time.NewTimer(time.Duration(p.IdleTimeoutMS) * time.Millisecond)
	defer idle.Stop()
	heartbeat := time.NewTicker(time.Duration(p.HeartbeatIntervalMS) * time.Millisecond)
	defer heartbeat.Stop()
	var first <-chan time.Time
	var firstTimer *time.Timer
	if p.Kind == "finite" {
		firstTimer = time.NewTimer(time.Duration(p.FirstEventTimeoutMS) * time.Millisecond)
		defer firstTimer.Stop()
		first = firstTimer.C
	}
	var outputBytes int64
	write := func(payload []byte) error {
		if int64(len(payload)) > outputLimit-outputBytes {
			return errStreamByteBudget
		}
		_ = controller.SetWriteDeadline(time.Now().Add(writeTimeout))
		n, err := w.Write(payload)
		outputBytes += int64(n)
		if err == nil {
			err = controller.Flush()
		}
		return err
	}
	fail := func(reason executionReason, code string) {
		record.terminate(reason)
		record.code = code
		if p.ErrorEvent != "" {
			data, _ := json.Marshal(map[string]string{"code": code, "request_id": record.requestID})
			_ = write([]byte(fmt.Sprintf("event: %s\ndata: %s\n\n", p.ErrorEvent, data)))
		}
	}
	finishCancellation := func() {
		failure := failureForCause(executionCause(ctx))
		switch failure.reason {
		case reasonDependency:
			fail(reasonDependency, "STREAM_DEPENDENCY_UNAVAILABLE")
		case reasonRevoked:
			fail(reasonRevoked, "STREAM_AUTHORIZATION_LOST")
		case reasonTransferBudget:
			fail(reasonTransferBudget, "STREAM_BUDGET_EXCEEDED")
		case reasonExpired:
			fail(reasonExpired, "STREAM_TOKEN_EXPIRED")
		case reasonUpstreamIdle:
			fail(reasonUpstreamIdle, "UPSTREAM_IDLE_TIMEOUT")
		case reasonLifetime:
			fail(reasonLifetime, "STREAM_LIFETIME_EXCEEDED")
		case reasonCancelled:
			record.terminate(reasonCancelled)
			record.code = "CLIENT_CANCELLED"
		default:
			fail(failure.reason, failure.code)
		}
	}
	count := 0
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
			fail(reasonFirstEvent, "FIRST_EVENT_TIMEOUT")
			return
		case <-idle.C:
			fail(reasonUpstreamIdle, "UPSTREAM_IDLE_TIMEOUT")
			return
		case <-heartbeat.C:
			if err := write([]byte(": heartbeat\n\n")); err != nil {
				if errors.Is(err, errStreamByteBudget) {
					fail(reasonStreamBudget, "STREAM_BUDGET_EXCEEDED")
				} else if ctx.Err() != nil && !errors.Is(executionCause(ctx), context.Canceled) {
					finishCancellation()
				} else {
					record.terminate(reasonDisconnected)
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
					record.terminate(reasonStreamClosed)
					record.code = "STREAM_CLOSED"
				} else {
					fail(reasonStreamIncomplete, "STREAM_INCOMPLETE")
				}
				return
			}
			if unit.err != nil {
				if errors.Is(unit.err, errRawTooLarge) {
					fail(reasonTransferBudget, "STREAM_BUDGET_EXCEEDED")
					return
				}
				if errors.Is(unit.err, errStreamByteBudget) {
					fail(reasonStreamBudget, "STREAM_BUDGET_EXCEEDED")
					return
				}
				fail(reasonInvalidResponse, "UPSTREAM_RESPONSE_INVALID")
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
			name, value, complete, err := item.plan.ProjectEventWithBudget(unit.event.name, unit.event.data, evaluation, mapped.PublicPath)
			if err != nil {
				if errors.Is(err, contract.ErrEvaluationBudget) {
					fail(reasonEvaluation, "STREAM_EVALUATION_BUDGET_EXCEEDED")
					return
				}
				fail(reasonInvalidResponse, "UPSTREAM_RESPONSE_INVALID")
				return
			}
			value = item.redactBackend(value, token)
			if item.plan.ValidatePublicEvent(name, value) != nil || contract.ValidateTaskIdentity(item.spec.Task, value, mapped.PublicPath) != nil {
				fail(reasonInvalidResponse, "UPSTREAM_RESPONSE_INVALID")
				return
			}
			raw, err := json.Marshal(value)
			if err != nil {
				fail(reasonInvalidResponse, "UPSTREAM_RESPONSE_INVALID")
				return
			}
			if complete {
				record.execution.writeUnknown = false
			}
			payload := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", name, raw))
			count++
			if count > p.MaxEvents {
				fail(reasonStreamBudget, "STREAM_BUDGET_EXCEEDED")
				return
			}
			if err = write(payload); err != nil {
				if errors.Is(err, errStreamByteBudget) {
					fail(reasonStreamBudget, "STREAM_BUDGET_EXCEEDED")
				} else if ctx.Err() != nil && !errors.Is(executionCause(ctx), context.Canceled) {
					finishCancellation()
				} else {
					record.terminate(reasonDisconnected)
					record.code = "CLIENT_DISCONNECTED"
				}
				return
			}
			record.events = int64(count)
			if record.firstEventMS == 0 {
				record.firstEventMS = max(1, time.Since(started).Milliseconds())
				if firstTimer != nil {
					firstTimer.Stop()
				}
				first = nil
			}
			if complete {
				record.terminate(reasonCompleted)
				record.code = "OK"
				return
			}
		}
	}
}
