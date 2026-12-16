package contract

import (
	"errors"
	"fmt"
)

// MaxStreamHeartbeatIntervalMS keeps downstream traffic inside the supported
// proxy read timeout even while the upstream business stream is quiet.
const MaxStreamHeartbeatIntervalMS = 30000

type EventSpec struct {
	From    string     `json:"from"`
	Schema  Schema     `json:"schema"`
	Mapping Projection `json:"mapping"`
}
type PublicEvent struct {
	Schema Schema `json:"schema"`
}
type StreamPolicy struct {
	Kind                string `json:"kind"`
	CompletionEvent     string `json:"completion_event,omitempty"`
	ErrorEvent          string `json:"error_event,omitempty"`
	Resume              string `json:"resume"`
	FirstEventTimeoutMS int    `json:"first_event_timeout_ms"`
	IdleTimeoutMS       int    `json:"idle_timeout_ms"`
	HeartbeatIntervalMS int    `json:"heartbeat_interval_ms"`
	MaxDurationMS       int    `json:"max_duration_ms"`
	MaxEventBytes       int    `json:"max_event_bytes"`
	MaxEvents           int    `json:"max_events"`
	MaxBytes            int64  `json:"max_bytes"`
}
type eventOutput struct {
	name       string
	projection projectionPlan
}
type eventPlan struct {
	policy  StreamPolicy
	outputs map[string]eventOutput
}

func publicEvents(events map[string]EventSpec) map[string]PublicEvent {
	if events == nil {
		return nil
	}
	out := make(map[string]PublicEvent, len(events))
	for name, event := range events {
		out[name] = PublicEvent{event.Schema}
	}
	return out
}
func compileEvents(route Route) (*eventPlan, error) {
	r := route.PublicResponse
	if r.Mode == "single" && (r.Format == "json" || r.Format == "raw") {
		if len(r.Events) > 0 || route.StreamPolicy != nil {
			return nil, errors.New("single JSON response cannot declare stream configuration")
		}
		return nil, nil
	}
	if r.Mode != "events" || r.Format != "sse" {
		return nil, errors.New("response requires explicit single/json or events/sse mode")
	}
	if r.Status != 200 || r.Schema != nil || r.Mapping != nil || route.Outcome.Success != nil || len(r.Events) == 0 || len(r.Events) > 32 {
		return nil, errors.New("SSE requires status 200, declared events, and no whole-response projection or predicate")
	}
	if route.StreamPolicy == nil {
		return nil, errors.New("SSE requires an explicit stream policy")
	}
	for _, rule := range route.Outcome.Errors {
		if rule.UpstreamStatus == 200 {
			return nil, errors.New("SSE HTTP 200 errors must be represented as declared events")
		}
	}
	p := *route.StreamPolicy
	if (p.Kind != "finite" && p.Kind != "subscription") || p.Resume != "none" || p.IdleTimeoutMS < 100 || p.IdleTimeoutMS > 300000 ||
		p.HeartbeatIntervalMS < 100 || p.HeartbeatIntervalMS > MaxStreamHeartbeatIntervalMS || p.HeartbeatIntervalMS >= p.IdleTimeoutMS || p.MaxDurationMS < 100 || p.MaxDurationMS > 3600000 ||
		p.MaxEventBytes < 64 || p.MaxEventBytes > 1<<20 || p.MaxEvents < 1 || p.MaxEvents > 1000000 || p.MaxBytes < int64(p.MaxEventBytes) || p.MaxBytes > 1<<30 {
		return nil, errors.New("invalid stream lifecycle or resource bounds")
	}
	if p.Kind == "finite" && (p.CompletionEvent == "" || p.FirstEventTimeoutMS < 100 || p.FirstEventTimeoutMS > 300000) {
		return nil, errors.New("finite stream requires completion event and first-event timeout")
	}
	if p.Kind == "subscription" && (p.CompletionEvent != "" || p.FirstEventTimeoutMS != 0) {
		return nil, errors.New("subscription has no completion event or first-event deadline")
	}
	out := &eventPlan{policy: p, outputs: map[string]eventOutput{}}
	for name, event := range r.Events {
		if !Identifier(name) || !Identifier(event.From) {
			return nil, errors.New("invalid SSE event name")
		}
		if _, exists := out.outputs[event.From]; exists {
			return nil, errors.New("upstream event names must map unambiguously")
		}
		budget := maxSchemaNodes
		if err := checkSchema(event.Schema, 0, &budget); err != nil {
			return nil, fmt.Errorf("event %s: %w", name, err)
		}
		projection, err := compileProjection(event.Mapping, event.Schema, true)
		if err != nil {
			return nil, fmt.Errorf("event %s: %w", name, err)
		}
		out.outputs[event.From] = eventOutput{name, projection}
	}
	if p.CompletionEvent != "" {
		if _, ok := r.Events[p.CompletionEvent]; !ok {
			return nil, errors.New("completion event must be declared")
		}
	}
	if p.ErrorEvent != "" {
		if _, exists := r.Events[p.ErrorEvent]; exists {
			return nil, errors.New("gateway error event name must not shadow an upstream event")
		}
	}
	if p.ErrorEvent != "" && !Identifier(p.ErrorEvent) {
		return nil, errors.New("invalid public error event")
	}
	return out, nil
}
func (p *Plan) IsStream() bool { return p != nil && p.events != nil }
func (p *Plan) StreamPolicy() StreamPolicy {
	if !p.IsStream() {
		return StreamPolicy{}
	}
	return p.events.policy
}
func (p *Plan) ProjectEvent(name string, data []byte, publicPath map[string]string) (string, any, bool, error) {
	return p.ProjectEventWithBudget(name, data, NewEvaluationBudget(RequestEvaluationCostLimit), publicPath)
}
func (p *Plan) ProjectEventWithBudget(name string, data []byte, evaluation *EvaluationBudget, publicPath map[string]string) (string, any, bool, error) {
	evaluation = evaluationBudget([]*EvaluationBudget{evaluation})
	if !p.IsStream() {
		return "", nil, false, errors.New("not an event plan")
	}
	output, ok := p.events.outputs[name]
	if !ok {
		return "", nil, false, errors.New("undeclared upstream event")
	}
	if len(data) > p.events.policy.MaxEventBytes {
		return "", nil, false, errors.New("event exceeds size budget")
	}
	value, err := DecodeJSON(data)
	if err != nil {
		return "", nil, false, err
	}
	budget := maxValueNodes
	value, present, err := output.projection.apply(value, &budget, evaluation)
	if errors.Is(err, ErrEvaluationBudget) {
		return "", nil, false, ErrEvaluationBudget
	}
	if err != nil || !present || !withinJSONSize(value) || validateValue(output.projection.schema, value) != nil {
		return "", nil, false, errors.New("event does not satisfy public contract")
	}
	complete := output.name == p.events.policy.CompletionEvent
	if p.task != nil {
		task := *p.task
		task.Role = "status"
		if _, err := TaskHeaders(&task, Result{Code: "OK", Data: value}, publicPath); err != nil {
			return "", nil, false, err
		}
		state := value.(map[string]any)["state"]
		terminal := state == "succeeded" || state == "failed" || state == "cancelled"
		if complete != terminal {
			return "", nil, false, errors.New("task completion event must agree with terminal state")
		}
	}
	return output.name, value, complete, nil
}

// StreamErrorSchema is fixed by the gateway and never reads upstream data.
func StreamErrorSchema() Schema {
	return Schema{Type: "object", Properties: map[string]Schema{"code": {Type: "string"}, "request_id": {Type: "string"}}, Required: []string{"code", "request_id"}}
}
