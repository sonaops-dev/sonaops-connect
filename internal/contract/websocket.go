package contract

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

type WebSocketLimits struct {
	AllowedOrigins      []string `json:"allowed_origins,omitempty"`
	MaxMessageBytes     int      `json:"max_message_bytes"`
	MaxMessages         int      `json:"max_messages"`
	MaxBytes            int64    `json:"max_bytes"`
	MaxDurationMS       int      `json:"max_duration_ms"`
	IdleTimeoutMS       int      `json:"idle_timeout_ms"`
	HeartbeatIntervalMS int      `json:"heartbeat_interval_ms"`
	WriteTimeoutMS      int      `json:"write_timeout_ms"`
}

type WebSocketMessage struct {
	Input   Schema     `json:"input"`
	Output  Schema     `json:"output"`
	Mapping Projection `json:"mapping"`
}

type WebSocketPolicy struct {
	WebSocketLimits
	ClientToUpstream WebSocketMessage `json:"client_to_upstream"`
	UpstreamToClient WebSocketMessage `json:"upstream_to_client"`
}

type PublicWebSocketPolicy struct {
	WebSocketLimits
	ClientMessage Schema `json:"client_message"`
	ServerMessage Schema `json:"server_message"`
}

type webSocketPlan struct {
	limits WebSocketLimits
	client webSocketMessagePlan
	server webSocketMessagePlan
}

type webSocketMessagePlan struct {
	input   Schema
	output  Schema
	mapping projectionPlan
}

func compileWebSocket(route Route) (*webSocketPlan, error) {
	p, r := route.WebSocketPolicy, route.PublicResponse
	if p == nil && r.Format != "websocket" && r.Mode != "session" {
		return nil, nil
	}
	if p == nil || r.Format != "websocket" || r.Mode != "session" || r.Status != 101 ||
		r.Schema != nil || r.Mapping != nil || r.Raw != nil || len(r.Events) != 0 ||
		route.Method != http.MethodGet || route.UpstreamMethod != http.MethodGet ||
		route.PublicRequest.Format != "none" || route.UpstreamRequest.Format != "none" ||
		route.TransferPolicy != nil || route.StreamPolicy != nil || route.Task != nil ||
		!slices.Equal(route.Outcome.SuccessStatuses, []int{101}) || route.Outcome.Success != nil ||
		route.CallPolicy != nil {
		return nil, errors.New("WebSocket requires a GET session on both sides, HTTP 101 and no HTTP bodies, retries or stream policy")
	}
	limits := p.WebSocketLimits
	if limits.MaxMessageBytes < 1 || limits.MaxMessageBytes > 1<<20 || limits.MaxMessages < 1 || limits.MaxMessages > 1000000 ||
		limits.MaxBytes < int64(limits.MaxMessageBytes) || limits.MaxBytes > 1<<30 ||
		limits.MaxDurationMS < 100 || limits.MaxDurationMS > 3600000 ||
		limits.IdleTimeoutMS < 200 || limits.IdleTimeoutMS > min(limits.MaxDurationMS, 300000) ||
		limits.HeartbeatIntervalMS < 100 || limits.HeartbeatIntervalMS >= limits.IdleTimeoutMS ||
		limits.HeartbeatIntervalMS > MaxStreamHeartbeatIntervalMS ||
		limits.WriteTimeoutMS < 100 || limits.WriteTimeoutMS > min(limits.MaxDurationMS, 30000) || len(limits.AllowedOrigins) > 16 {
		return nil, errors.New("WebSocket requires bounded message, session, idle, heartbeat and write limits")
	}
	seenOrigins := make(map[string]bool, len(limits.AllowedOrigins))
	for _, origin := range limits.AllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
			u.User != nil || len(origin) > 256 || strings.ContainsAny(u.Host, "*%") ||
			origin != u.Scheme+"://"+u.Host || seenOrigins[origin] {
			return nil, errors.New("WebSocket origins must be unique exact HTTP or HTTPS origins")
		}
		seenOrigins[origin] = true
	}
	client, err := compileWebSocketMessage(p.ClientToUpstream)
	if err != nil {
		return nil, fmt.Errorf("client_to_upstream: %w", err)
	}
	server, err := compileWebSocketMessage(p.UpstreamToClient)
	if err != nil {
		return nil, fmt.Errorf("upstream_to_client: %w", err)
	}
	return &webSocketPlan{limits: limits, client: client, server: server}, nil
}

func compileWebSocketMessage(spec WebSocketMessage) (webSocketMessagePlan, error) {
	for _, schema := range []Schema{spec.Input, spec.Output} {
		budget := maxSchemaNodes
		if err := checkSchema(schema, 0, &budget); err != nil {
			return webSocketMessagePlan{}, err
		}
	}
	mapping, err := compileProjection(spec.Mapping, spec.Output, true)
	return webSocketMessagePlan{input: spec.Input, output: spec.Output, mapping: mapping}, err
}

func (p *Plan) IsWebSocket() bool { return p != nil && p.webSocket != nil }

func (p *Plan) WebSocketLimits() WebSocketLimits { return p.webSocket.limits }

// ProjectWebSocket applies the same validator and projection in runtime and candidate evidence.
func (p *Plan) ProjectWebSocket(fromClient bool, data []byte, evaluation *EvaluationBudget) (any, error) {
	if !p.IsWebSocket() || len(data) > p.webSocket.limits.MaxMessageBytes || !utf8.Valid(data) {
		return nil, errors.New("invalid WebSocket message")
	}
	message := p.webSocket.server
	if fromClient {
		message = p.webSocket.client
	}
	value, err := DecodeJSON(data)
	if err != nil || validateValue(message.input, value) != nil {
		return nil, errors.New("WebSocket message does not satisfy its input contract")
	}
	budget := maxValueNodes
	output, present, err := message.mapping.apply(value, &budget, evaluationBudget([]*EvaluationBudget{evaluation}))
	if err != nil {
		return nil, err
	}
	if !present || validateValue(message.output, output) != nil {
		return nil, errors.New("WebSocket message does not satisfy its output contract")
	}
	return output, nil
}

func (p *Plan) ValidateWebSocketOutput(fromClient bool, message any) error {
	if fromClient {
		return validateValue(p.webSocket.client.output, message)
	}
	return validateValue(p.webSocket.server.output, message)
}
