package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

var errWebSocketShutdown = errors.New("WebSocket gateway shutting down")

func webSocketHTTPClient(base *http.Client) *http.Client {
	client := *base
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if transport, ok := base.Transport.(*http.Transport); ok {
		upgrade := transport.Clone()
		upgrade.Protocols = new(http.Protocols)
		upgrade.Protocols.SetHTTP1(true)
		upgrade.ForceAttemptHTTP2 = false
		upgrade.TLSNextProto = nil
		if upgrade.TLSClientConfig != nil {
			upgrade.TLSClientConfig.NextProtos = []string{"http/1.1"}
		}
		client.Transport = upgrade
	}
	return &client
}

func webSocketHeaderToken(values []string, want string) bool {
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), want) {
				return true
			}
		}
	}
	return false
}

func validateWebSocketHandshake(r *http.Request, limits contract.WebSocketLimits) *executionFailure {
	upgrade := r.Header.Values("Upgrade")
	if r.ProtoMajor != 1 || r.ProtoMinor < 1 ||
		!webSocketHeaderToken(r.Header.Values("Connection"), "upgrade") ||
		len(upgrade) != 1 || !strings.EqualFold(strings.TrimSpace(upgrade[0]), "websocket") {
		return &executionFailure{reasonRequestRejected, 426, "WEBSOCKET_UPGRADE_REQUIRED", "Use a WebSocket HTTP/1.1 upgrade"}
	}
	key := r.Header.Values("Sec-WebSocket-Key")
	version := r.Header.Values("Sec-WebSocket-Version")
	if r.Method != http.MethodGet || r.ContentLength != 0 || len(r.TransferEncoding) != 0 ||
		len(key) != 1 || len(version) != 1 || version[0] != "13" || len(r.Header.Values("Sec-WebSocket-Protocol")) != 0 {
		return &executionFailure{reasonRequestRejected, 400, "INVALID_WEBSOCKET_HANDSHAKE", "Invalid WebSocket opening handshake"}
	}
	value, err := base64.StdEncoding.Strict().DecodeString(key[0])
	if err != nil || len(value) != 16 || base64.StdEncoding.EncodeToString(value) != key[0] {
		return &executionFailure{reasonRequestRejected, 400, "INVALID_WEBSOCKET_HANDSHAKE", "Invalid WebSocket opening handshake"}
	}
	origin := r.Header.Values("Origin")
	if len(origin) > 1 || len(origin) == 1 && !slices.Contains(limits.AllowedOrigins, origin[0]) {
		return &executionFailure{reasonAuthorization, 403, "WEBSOCKET_ORIGIN_DENIED", "WebSocket origin is not allowed"}
	}
	return nil
}

type webSocketEnd struct {
	reason executionReason
	status websocket.StatusCode
	code   string
}

func webSocketContextEnd(ctx context.Context) webSocketEnd {
	cause := executionCause(ctx)
	if errors.Is(cause, errWebSocketShutdown) {
		return webSocketEnd{reasonCancelled, websocket.StatusGoingAway, "GATEWAY_SHUTDOWN"}
	}
	failure := failureForCause(cause)
	status := websocket.StatusPolicyViolation
	if failure.reason == reasonDependency || failure.reason == reasonUpstreamAuth {
		status = websocket.StatusTryAgainLater
	} else if failure.reason == reasonCancelled {
		status = websocket.StatusGoingAway
	}
	return webSocketEnd{failure.reason, status, failure.code}
}

type webSocketUsage struct {
	debug                                   *debugSocket
	mu                                      sync.Mutex
	bytes                                   int64
	messages                                int
	maxBytes                                int64
	maxMessages                             int
	outputBytes                             atomic.Int64
	requestMapping, responseMapping, writes interval
	firstOutput                             time.Time
	outputs                                 int64
}

func (u *webSocketUsage) charge(n int, incoming bool) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if int64(n) > u.maxBytes-u.bytes || incoming && u.messages >= u.maxMessages {
		return false
	}
	u.bytes += int64(n)
	if incoming {
		u.messages++
	}
	return true
}

// Each peer has exactly one reader. It reads the next data message after the
// destination accepts the current one, with the network naturally applying backpressure.
func (item *route) relayWebSocket(ctx context.Context, source, destination *websocket.Conn, fromClient bool, token string,
	limits contract.WebSocketLimits, usage *webSocketUsage, check func(context.Context) error, cancel context.CancelCauseFunc) webSocketEnd {
	evaluation := contract.NewStreamEvaluationBudget()
	budgetExceeded := webSocketEnd{reasonStreamBudget, websocket.StatusMessageTooBig, "WEBSOCKET_BUDGET_EXCEEDED"}
	invalidMessage := webSocketEnd{reasonInvalidResponse, websocket.StatusInternalError, "UPSTREAM_RESPONSE_INVALID"}
	if fromClient {
		invalidMessage = webSocketEnd{reasonRequestRejected, websocket.StatusInvalidFramePayloadData, "INVALID_WEBSOCKET_MESSAGE"}
	}
	for ctx.Err() == nil {
		kind, data, err := source.Read(context.Background())
		if err != nil {
			if errors.Is(err, websocket.ErrMessageTooBig) {
				if fromClient {
					return budgetExceeded
				}
				return webSocketEnd{reasonResponseLimit, websocket.StatusMessageTooBig, "UPSTREAM_RESPONSE_INVALID"}
			}
			switch websocket.CloseStatus(err) {
			case websocket.StatusNormalClosure, websocket.StatusGoingAway, websocket.StatusNoStatusRcvd:
				return webSocketEnd{reasonStreamClosed, websocket.StatusNormalClosure, "OK"}
			}
			if fromClient {
				return webSocketEnd{reasonDisconnected, websocket.StatusGoingAway, "CLIENT_DISCONNECTED"}
			}
			return webSocketEnd{reasonUpstreamTransport, websocket.StatusInternalError, "UPSTREAM_ERROR"}
		}
		if fromClient && usage.debug != nil {
			data = usage.debug.unwrap(data)
			if data == nil {
				return invalidMessage
			}
			if len(data) > limits.MaxMessageBytes {
				return budgetExceeded
			}
		}
		if !usage.charge(len(data), true) {
			return budgetExceeded
		}
		if kind != websocket.MessageText {
			if fromClient {
				invalidMessage.status = websocket.StatusUnsupportedData
			}
			return invalidMessage
		}
		start := time.Now()
		value, err := item.plan.ProjectWebSocket(fromClient, data, evaluation)
		if fromClient {
			usage.requestMapping.add(time.Since(start))
		} else {
			usage.responseMapping.add(time.Since(start))
		}
		if errors.Is(err, contract.ErrEvaluationBudget) {
			return webSocketEnd{reasonEvaluation, websocket.StatusPolicyViolation, "EVALUATION_BUDGET_EXCEEDED"}
		}
		if err != nil {
			return invalidMessage
		}
		if !fromClient {
			value = item.redactBackend(value, token)
			if item.plan.ValidateWebSocketOutput(false, value) != nil {
				return invalidMessage
			}
		}
		out, err := json.Marshal(value)
		if err != nil {
			return invalidMessage
		}
		if len(out) > limits.MaxMessageBytes || !usage.charge(len(out), false) {
			return budgetExceeded
		}
		if check != nil {
			if err = check(ctx); err != nil {
				cancel(err)
				return webSocketContextEnd(ctx)
			}
		}
		if ctx.Err() != nil {
			break
		}
		if !fromClient && usage.debug != nil {
			out = append(append([]byte(`{"type":"message","data":`), out...), '}')
		}
		write, cancel := context.WithTimeout(ctx, time.Duration(limits.WriteTimeoutMS)*time.Millisecond)
		start = time.Now()
		err = destination.Write(write, websocket.MessageText, out)
		if !fromClient {
			usage.writes.add(time.Since(start))
		}
		cancel()
		if err != nil {
			if fromClient {
				return webSocketEnd{reasonUpstreamTimeout, websocket.StatusInternalError, "UPSTREAM_WRITE_FAILED"}
			}
			return webSocketEnd{reasonDisconnected, websocket.StatusGoingAway, "CLIENT_DISCONNECTED"}
		}
		if !fromClient {
			if usage.outputs == 0 {
				usage.firstOutput = time.Now()
			}
			usage.outputs++
			usage.outputBytes.Add(int64(len(out)))
		}
	}
	return webSocketContextEnd(ctx)
}

func checkWebSocketHeartbeat(ctx context.Context, conn *websocket.Conn, limits contract.WebSocketLimits, lost webSocketEnd, end chan<- webSocketEnd) {
	ticker := time.NewTicker(time.Duration(limits.HeartbeatIntervalMS) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		timeout := time.Duration(limits.IdleTimeoutMS-limits.HeartbeatIntervalMS) * time.Millisecond
		ping, cancel := context.WithTimeout(ctx, timeout)
		err := conn.Ping(ping)
		cancel()
		if err != nil {
			end <- lost
			return
		}
	}
}

func (item *route) sendWebSocket(w http.ResponseWriter, r *http.Request, record *callRecord, mapped contract.BuiltRequest,
	identity string, check func(context.Context) error, updates <-chan struct{}, lifecycle context.Context, debug *debugSocket) {
	limits := item.plan.WebSocketLimits()
	if item.governance.MaxStreamDurationMS > 0 {
		limits.MaxDurationMS = min(limits.MaxDurationMS, item.governance.MaxStreamDurationMS)
	}
	if item.governance.MaxStreamBytes > 0 {
		limits.MaxBytes = min(limits.MaxBytes, item.governance.MaxStreamBytes)
	}
	limited, stopLifetime := context.WithTimeoutCause(r.Context(), time.Duration(limits.MaxDurationMS)*time.Millisecond, errStreamLifetime)
	defer stopLifetime()
	ctx, cancel := context.WithCancelCause(limited)
	defer cancel(nil)
	if lifecycle != nil {
		stop := context.AfterFunc(lifecycle, func() { cancel(errWebSocketShutdown) })
		defer stop()
	}
	if check != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchContinuous(ctx, 5*time.Second, check, updates, cancel, nil)
		}()
		defer func() {
			cancel(nil)
			<-done
		}()
	}
	if ctx.Err() != nil {
		record.failWebSocketHandshake(w, ctx)
		return
	}
	if !item.observeUpstream(record) {
		record.respond(w, 503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil, nil)
		return
	}
	request, err := item.buildUpstreamRequest(ctx, record.sample.node, mapped, record.requestID, identity)
	if err != nil {
		record.fail(w, executionFailure{reasonInternal, 500, "INTERNAL_ERROR", "Invalid WebSocket destination"})
		return
	}
	client := webSocketHTTPClient(item.outboundClient())
	defer client.CloseIdleConnections()
	upgradeClient := *client
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	handshake := timeline{start: record.clock.start, span: record.clock.span}
	upgradeClient.Transport = upgradeTransport{base, &handshake}
	stopHeaders := responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, func() { cancel(errUpstreamHeaderTimeout) })
	upstream, response, err := websocket.Dial(ctx, request.URL.String(), &websocket.DialOptions{
		HTTPClient: &upgradeClient, HTTPHeader: request.Header,
	})
	record.clock.attempts = handshake.attempts
	stopHeaders()
	if ctx.Err() != nil {
		if upstream != nil {
			_ = upstream.CloseNow()
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		record.failWebSocketHandshake(w, ctx)
		return
	}
	if err != nil {
		if ctx.Err() == nil && response != nil && response.StatusCode != 101 && response.StatusCode != 200 {
			defer response.Body.Close()
			input, hasBody, readErr := item.readUpstreamJSON(ctx, response, nil)
			if readErr == nil {
				record.clock.phase(phaseResponseMapping)
				output := item.plan.Respond(response.StatusCode, input, hasBody, mapped.PublicPath)
				record.clock.phase(phaseIdle)
				record.respondResult(w, item.mappedResult(record, response.StatusCode, output))
				return
			}
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if ctx.Err() == nil && response != nil {
			err = contract.ErrInvalidUpstreamResponse
		}
		record.respondResult(w, item.outboundFailure(record, ctx, false, err))
		return
	}
	defer upstream.CloseNow()
	if check != nil {
		if err := check(ctx); err != nil {
			cancel(err)
		}
	}
	if ctx.Err() != nil {
		record.failWebSocketHandshake(w, ctx)
		return
	}
	var downstream *websocket.Conn
	limit := int64(limits.MaxMessageBytes)
	if debug != nil {
		downstream = debug.conn
		limit += envelopeLimit
		if debug.control("ready", record.requestID, "") != nil {
			record.terminate(reasonDisconnected)
			record.code = "CLIENT_DISCONNECTED"
			return
		}
	} else {
		// Public clients upgrade only after the upstream accepts the handshake.
		downstream, err = websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			record.terminate(reasonDisconnected)
			record.committed, record.status, record.code = true, 101, "CLIENT_DISCONNECTED"
			return
		}
	}
	defer downstream.CloseNow()
	record.committed, record.status, record.code = true, 101, "WEBSOCKET_INTERRUPTED"
	record.execution.upstream = circuitSuccess
	upstream.SetReadLimit(int64(limits.MaxMessageBytes))
	downstream.SetReadLimit(limit)
	usage := &webSocketUsage{debug: debug, maxBytes: limits.MaxBytes, maxMessages: limits.MaxMessages}
	ended := make(chan webSocketEnd, 4)
	var running sync.WaitGroup
	start := func(fn func()) {
		running.Go(fn)
	}
	start(func() {
		ended <- item.relayWebSocket(ctx, downstream, upstream, true, identity, limits, usage, check, cancel)
	})
	start(func() {
		ended <- item.relayWebSocket(ctx, upstream, downstream, false, identity, limits, usage, check, cancel)
	})
	start(func() {
		checkWebSocketHeartbeat(ctx, upstream, limits, webSocketEnd{reasonUpstreamIdle, websocket.StatusInternalError, "UPSTREAM_IDLE_TIMEOUT"}, ended)
	})
	start(func() {
		checkWebSocketHeartbeat(ctx, downstream, limits, webSocketEnd{reasonDisconnected, websocket.StatusGoingAway, "CLIENT_DISCONNECTED"}, ended)
	})
	var ending webSocketEnd
	select {
	case ending = <-ended:
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		ending = webSocketContextEnd(ctx)
	}
	record.terminate(ending.reason)
	record.code = ending.code
	cancel(nil)
	var closing sync.WaitGroup
	upstreamStatus := websocket.StatusGoingAway
	switch ending.reason {
	case reasonStreamClosed:
		upstreamStatus = websocket.StatusNormalClosure
	case reasonInvalidResponse, reasonResponseLimit:
		upstreamStatus = websocket.StatusPolicyViolation
	}
	closing.Go(func() {
		if debug != nil {
			debug.close(ending.status, record.requestID, ending.code)
			return
		}
		_ = downstream.Close(ending.status, ending.code)
	})
	closing.Go(func() { _ = upstream.Close(upstreamStatus, "") })
	closing.Wait()
	running.Wait()
	if usage.requestMapping.observed {
		record.clock.phases[phaseRequestMapping].add(usage.requestMapping.elapsed)
	}
	record.clock.phases[phaseResponseMapping] = usage.responseMapping
	if usage.outputs > 0 && !record.clock.start.IsZero() {
		record.events = usage.outputs
		record.firstEventMS = usage.firstOutput.Sub(record.clock.start).Milliseconds()
	}
	if writer, ok := w.(*metricResponseWriter); ok {
		if usage.writes.observed {
			writer.writes.add(usage.writes.elapsed)
		}
		writer.addSocketBytes(usage.outputBytes.Load())
	}
}

func (record *callRecord) failWebSocketHandshake(w http.ResponseWriter, ctx context.Context) {
	cause := executionCause(ctx)
	if errors.Is(cause, errWebSocketShutdown) {
		record.fail(w, executionFailure{reasonCancelled, 503, "GATEWAY_SHUTDOWN", "Gateway is shutting down"})
		return
	}
	record.fail(w, failureForCause(cause))
}
