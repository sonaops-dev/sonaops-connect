package contract

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"
)

const NDJSONMediaType = "application/x-ndjson"
const NDJSONErrorField = "_stream_error"

var ErrRecordByteBudget = errors.New("NDJSON record exceeds its byte limit")

type recordPlan struct {
	policy     StreamPolicy
	projection projectionPlan
}

func compileNDJSON(route Route) (*recordPlan, error) {
	response := route.PublicResponse
	if response.Mode != "records" || response.Format != "ndjson" {
		return nil, nil
	}
	if route.StreamPolicy == nil || response.Status != http.StatusOK || response.Schema == nil ||
		response.Mapping == nil || len(response.Events) > 0 || route.Outcome.Success != nil {
		return nil, errors.New("NDJSON requires status 200, an explicit record schema and mapping, and a stream policy")
	}
	if !slices.Equal(route.Outcome.SuccessStatuses, []int{http.StatusOK}) {
		return nil, errors.New("NDJSON upstream success status must be 200")
	}
	for _, rule := range route.Outcome.Errors {
		if rule.UpstreamStatus == http.StatusOK {
			return nil, errors.New("NDJSON HTTP 200 cannot carry a handshake error")
		}
	}
	policy := *route.StreamPolicy
	if !validStreamLimits(policy) || policy.Resume != StreamResumeNone || policy.CursorRetentionSeconds != 0 || policy.CompletionEvent != "" ||
		policy.ErrorEvent != "" || policy.HeartbeatIntervalMS != 0 || policy.FirstEventTimeoutMS != 0 {
		return nil, errors.New("invalid NDJSON stream policy")
	}
	safe := route.Method == http.MethodGet && route.UpstreamMethod == http.MethodGet &&
		(route.CallPolicy == nil || route.CallPolicy.PublicSemantics == "safe" && route.CallPolicy.UpstreamSemantics == "safe")
	switch policy.Completion {
	case "":
		if policy.Kind != "subscription" || !safe {
			return nil, errors.New("NDJSON without a completion condition requires a safe subscription")
		}
	case "eof":
		if policy.Kind != "finite" || !safe {
			return nil, errors.New("NDJSON EOF completion requires a finite safe operation")
		}
	case "record":
		if policy.Kind != "finite" {
			return nil, errors.New("NDJSON terminal records require a finite stream")
		}
		field := response.Schema.Properties[policy.TerminalField]
		if response.Schema.Type != "object" || response.Schema.Nullable ||
			!slices.Contains(response.Schema.Required, policy.TerminalField) || field.Type != "string" || field.Nullable ||
			policy.TerminalValue == "" || len(policy.TerminalValue) > 128 || !utf8.ValidString(policy.TerminalValue) ||
			validateValue(field, policy.TerminalValue) != nil {
			return nil, errors.New("NDJSON terminal record must identify an allowed value of a required string field")
		}
	default:
		return nil, errors.New("NDJSON completion must be eof or record for a finite stream")
	}
	if policy.Completion != "record" && (policy.TerminalField != "" || policy.TerminalValue != "") {
		return nil, errors.New("NDJSON terminal field and value require record completion")
	}
	if _, reserved := response.Schema.Properties[NDJSONErrorField]; policy.EmitErrorRecord && reserved {
		return nil, errors.New("NDJSON business records cannot use the reserved error field")
	}
	budget := maxSchemaNodes
	if err := checkSchema(*response.Schema, 0, &budget); err != nil {
		return nil, err
	}
	projection, err := compileProjection(*response.Mapping, *response.Schema, true)
	if err != nil {
		return nil, err
	}
	return &recordPlan{policy, projection}, nil
}

func (p *Plan) IsNDJSON() bool { return p != nil && p.records != nil }

func (p *Plan) ProjectRecordWithBudget(data []byte, evaluation *EvaluationBudget) (any, bool, error) {
	if !p.IsNDJSON() {
		return nil, false, errors.New("NDJSON response plan required")
	}
	if len(data)+1 > p.records.policy.MaxEventBytes {
		return nil, false, ErrRecordByteBudget
	}
	if !utf8.Valid(data) {
		return nil, false, errors.New("NDJSON record must use UTF-8")
	}
	source, err := DecodeJSON(data)
	if err != nil {
		return nil, false, err
	}
	budget := maxValueNodes
	evaluation = evaluationBudget([]*EvaluationBudget{evaluation})
	value, exists, err := p.records.projection.apply(source, &budget, evaluation)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, errors.New("NDJSON record mapping produced no public value")
	}
	complete, err := p.ValidatePublicRecord(value)
	return value, complete, err
}

// ValidatePublicRecord checks the projected representation after any redaction.
func (p *Plan) ValidatePublicRecord(value any) (bool, error) {
	if !p.IsNDJSON() {
		return false, errors.New("NDJSON response plan required")
	}
	if !withinJSONSize(value) {
		return false, ErrRecordByteBudget
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	if len(raw)+1 > p.records.policy.MaxEventBytes {
		return false, ErrRecordByteBudget
	}
	if err := validateValue(p.records.projection.schema, value); err != nil {
		return false, err
	}
	if p.records.policy.Completion == "record" {
		object, ok := value.(map[string]any)
		if ok {
			return object[p.records.policy.TerminalField] == p.records.policy.TerminalValue, nil
		}
	}
	return false, nil
}

func NDJSONErrorSchema() Schema {
	return Schema{Type: "object", Properties: map[string]Schema{NDJSONErrorField: StreamErrorSchema()}, Required: []string{NDJSONErrorField}}
}

// ProjectRecordSample applies the same projection and completion rules to
// explicit, bounded simulation records. Each fixture item represents one line.
func (p *Plan) ProjectRecordSample(records []json.RawMessage, evaluation *EvaluationBudget, sanitize func(any) any, byteLimit int64) ([]any, error) {
	if !p.IsNDJSON() || records == nil {
		return nil, errors.New("NDJSON fixture requires an explicit records array")
	}
	evaluation = evaluationBudget([]*EvaluationBudget{evaluation})
	policy := p.records.policy
	if len(records) > min(256, policy.MaxEvents) {
		return nil, errors.New("NDJSON fixture exceeds its record count")
	}
	limit := min(policy.MaxBytes, byteLimit)
	projected := make([]any, 0, len(records))
	var inputBytes, outputBytes int64
	complete := false
	for _, record := range records {
		if complete {
			return nil, errors.New("NDJSON fixture contains records after completion")
		}
		inputBytes += int64(len(record)) + 1
		if inputBytes > limit {
			return nil, ErrRecordByteBudget
		}
		value, done, err := p.ProjectRecordWithBudget(record, evaluation)
		if err != nil {
			return nil, err
		}
		if sanitize != nil {
			value = sanitize(value)
			finalDone, err := p.ValidatePublicRecord(value)
			if err != nil {
				return nil, err
			}
			if done != finalDone {
				return nil, errors.New("NDJSON terminal record changed after redaction")
			}
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		outputBytes += int64(len(raw)) + 1
		if outputBytes > limit {
			return nil, ErrRecordByteBudget
		}
		projected = append(projected, value)
		complete = done
	}
	if policy.Completion == "record" && !complete || policy.Kind == "subscription" && len(projected) == 0 {
		return nil, errors.New("NDJSON fixture does not establish the declared stream behavior")
	}
	return projected, nil
}
