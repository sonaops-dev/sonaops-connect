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
	onRead func()
}

func (r *streamReader) Read(p []byte) (int, error) {
	count, err := r.budget.read(r.reader, p)
	if count > 0 && r.onRead != nil {
		r.onRead()
	}
	return count, err
}

type sseEvent struct {
	name string
	data []byte
	id   string
}

type sseUnit struct {
	event *sseEvent
	err   error
}

// Each emitted unit represents upstream progress, including comment heartbeats.
// Network chunks are never treated as events. The unbuffered handoff bounds read-ahead.
func readSSE(ctx context.Context, body io.Reader, maxEvent int, maxBytes int64, out chan<- sseUnit, withCursor bool) {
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
	cursor := ""
	hasCursor := false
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
				if withCursor && !hasCursor {
					send(sseUnit{err: errors.New("resumable event is missing its cursor")})
					return
				}
				payload := append([]byte(nil), data.Bytes()[:data.Len()-1]...)
				unit.event = &sseEvent{name: name, data: payload, id: cursor}
			} else if hasCursor {
				send(sseUnit{err: errors.New("cursor is not attached to a business event")})
				return
			}
			data.Reset()
			name = "message"
			cursor, hasCursor = "", false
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
			case "id":
				if withCursor {
					if hasCursor || !contract.ValidStreamCursor(string(value)) {
						send(sseUnit{err: errors.New("invalid or duplicate event cursor")})
						return
					}
					cursor, hasCursor = string(value), true
				}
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
	req, err := item.buildUpstreamRequest(ctx, record.sample.node, mapped, record.requestID, token)
	if err != nil {
		record.terminate(reasonInternal)
		record.respond(w, 500, "INTERNAL_ERROR", "Invalid upstream request", nil, nil)
		return
	}
	streamMedia := item.plan.StreamMediaType()
	req.Header.Set("Accept", streamMedia)
	if mapped.ResumeCursor != "" {
		req.Header.Set("Last-Event-ID", mapped.ResumeCursor)
	}
	req.GetBody = nil
	// Header timeout ends only the handshake, independently of stream lifetime.
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { cancel(errUpstreamHeaderTimeout) })
	defer stopHeaders()
	req, wrote := attachWriteTrace(req)
	response, err := record.clock.send(req, item.outboundClient().Do)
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
		record.clock.phase(phaseResponseMapping)
		output := item.plan.RespondWithBudget(response.StatusCode, decoded, hasBody, evaluation, mapped.PublicPath)
		record.clock.phase(phaseIdle)
		record.respondResult(w, item.mappedResult(record, response.StatusCode, output))
		return
	}
	media, params, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaErr != nil || media != streamMedia || len(response.Header.Values("Content-Type")) != 1 || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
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
	w.Header().Set("Content-Type", streamMedia+"; charset=utf-8")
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
	ndjson := item.plan.IsNDJSON()
	var activity <-chan struct{}
	if ndjson {
		upstreamRead := make(chan struct{}, 1)
		activity = upstreamRead
		go readNDJSON(ctx, response.Body, p.MaxEventBytes, inputBytes, upstreamRead, units)
	} else {
		go readSSE(ctx, response.Body, p.MaxEventBytes, inputBytes, units, p.Resume == contract.StreamResumeUpstream)
	}
	idle := time.NewTimer(time.Duration(p.IdleTimeoutMS) * time.Millisecond)
	defer idle.Stop()
	var heartbeat <-chan time.Time
	if p.HeartbeatIntervalMS > 0 {
		ticker := time.NewTicker(time.Duration(p.HeartbeatIntervalMS) * time.Millisecond)
		defer ticker.Stop()
		heartbeat = ticker.C
	}
	var first <-chan time.Time
	var firstTimer *time.Timer
	if p.FirstEventTimeoutMS > 0 {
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
		problem := map[string]string{"code": code, "request_id": record.requestID}
		if ndjson {
			if p.EmitErrorRecord {
				raw, _ := json.Marshal(map[string]any{contract.NDJSONErrorField: problem})
				if len(raw)+1 <= p.MaxEventBytes && write(append(raw, '\n')) == nil {
					return
				}
			}
			panic(http.ErrAbortHandler)
		}
		if p.ErrorEvent != "" {
			data, _ := json.Marshal(problem)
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
		case <-activity:
			idle.Reset(time.Duration(p.IdleTimeoutMS) * time.Millisecond)
		case <-heartbeat:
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
				if p.Completion == "eof" {
					record.terminate(reasonCompleted)
					record.code = "OK"
				} else if p.Kind == "subscription" {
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
			var payload []byte
			var complete bool
			var err error
			record.clock.phase(phaseResponseMapping)
			if ndjson {
				payload, complete, err = item.ndjsonRecord(unit.event.data, token, evaluation)
			} else {
				payload, complete, err = item.ssePayload(unit.event, token, mapped.PublicPath, evaluation)
			}
			record.clock.phase(phaseIdle)
			if err != nil {
				switch {
				case errors.Is(err, contract.ErrEvaluationBudget):
					fail(reasonEvaluation, "STREAM_EVALUATION_BUDGET_EXCEEDED")
				case errors.Is(err, contract.ErrRecordByteBudget):
					fail(reasonStreamBudget, "STREAM_BUDGET_EXCEEDED")
				default:
					fail(reasonInvalidResponse, "UPSTREAM_RESPONSE_INVALID")
				}
				return
			}
			if complete {
				record.execution.writeUnknown = false
			}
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
			if count == 1 {
				record.firstEventMS = time.Since(started).Milliseconds()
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

func (item *route) ssePayload(event *sseEvent, token string, path map[string]string, evaluation *contract.EvaluationBudget) ([]byte, bool, error) {
	name, value, complete, err := item.plan.ProjectEventWithBudget(event.name, event.data, evaluation, path)
	if err != nil {
		return nil, false, err
	}
	value = item.redactBackend(value, token)
	if item.plan.ValidatePublicEvent(name, value) != nil || contract.ValidateTaskIdentity(item.spec.Task, value, path) != nil {
		return nil, false, contract.ErrInvalidUpstreamResponse
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, false, err
	}
	payload := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", name, raw))
	if event.id != "" {
		if item.redactBackend(event.id, token) != event.id {
			return nil, false, contract.ErrInvalidUpstreamResponse
		}
		payload = append([]byte("id: "+event.id+"\n"), payload...)
	}
	return payload, complete, nil
}
