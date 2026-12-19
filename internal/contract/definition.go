package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
)

type RequestSpec struct {
	Raw          *RawBodySpec         `json:"raw,omitempty"`
	Format       string               `json:"format"`
	Path         map[string]Parameter `json:"path,omitempty"`
	Query        map[string]Parameter `json:"query,omitempty"`
	Headers      map[string]Parameter `json:"headers,omitempty"`
	Body         *Schema              `json:"body,omitempty"`
	BodyRequired bool                 `json:"body_required,omitempty"`
}

type Parameter struct {
	Schema   Schema          `json:"schema"`
	Required bool            `json:"required,omitempty"`
	Default  json.RawMessage `json:"default,omitempty"`
}

type Schema struct {
	Reference   *SchemaReference  `json:"reference,omitempty"`
	Type        string            `json:"-"`
	Nullable    bool              `json:"-"`
	Properties  map[string]Schema `json:"properties,omitempty"`
	Required    []string          `json:"required,omitempty"`
	Items       *Schema           `json:"items,omitempty"`
	Minimum     *json.Number      `json:"minimum,omitempty"`
	Maximum     *json.Number      `json:"maximum,omitempty"`
	MinLength   *int              `json:"minLength,omitempty"`
	MaxLength   *int              `json:"maxLength,omitempty"`
	MinItems    *int              `json:"minItems,omitempty"`
	MaxItems    *int              `json:"maxItems,omitempty"`
	Format      string            `json:"format,omitempty"`
	Enum        []json.RawMessage `json:"enum,omitempty"`
	Description string            `json:"description,omitempty"`
	Default     json.RawMessage   `json:"default,omitempty"`
}

type schemaFields Schema

// Objects in the supported subset always have a closed list of properties.
func (s Schema) MarshalJSON() ([]byte, error) {
	if s.Reference != nil {
		if err := s.Reference.Validate(); err != nil {
			return nil, err
		}
		copy := s
		copy.Reference = nil
		if !reflect.DeepEqual(copy, Schema{}) {
			return nil, errors.New("schema reference cannot contain inline fields")
		}
		return json.Marshal(struct {
			Reference *SchemaReference `json:"reference"`
		}{s.Reference})
	}
	var kind any = s.Type
	if s.Nullable {
		kind = []string{s.Type, "null"}
	}
	var additional *bool
	if s.Type == "object" {
		value := false
		additional = &value
	}
	return json.Marshal(struct {
		schemaFields
		Type       any   `json:"type"`
		Additional *bool `json:"additionalProperties,omitempty"`
	}{schemaFields(s), kind, additional})
}

func (s *Schema) UnmarshalJSON(raw []byte) error {
	var doc struct {
		schemaFields
		Type       json.RawMessage `json:"type"`
		Additional json.RawMessage `json:"additionalProperties"`
	}
	if err := DecodeDocument(raw, &doc); err != nil {
		return err
	}
	if doc.Reference != nil {
		copy := Schema(doc.schemaFields)
		copy.Reference = nil
		if len(doc.Type) > 0 || len(doc.Additional) > 0 || !reflect.DeepEqual(copy, Schema{}) {
			return errors.New("schema reference cannot contain inline fields")
		}
		if err := doc.Reference.Validate(); err != nil {
			return err
		}
		*s = Schema{Reference: doc.Reference}
		return nil
	}
	var kind string
	nullable := false
	if err := json.Unmarshal(doc.Type, &kind); err != nil {
		var kinds []string
		if json.Unmarshal(doc.Type, &kinds) != nil || len(kinds) != 2 || kinds[0] == "null" || kinds[1] != "null" {
			return errors.New("type must be a single type or [type, null]")
		}
		kind, nullable = kinds[0], true
	}
	if len(doc.Additional) > 0 && (kind != "object" || string(doc.Additional) != "false") {
		return errors.New("only additionalProperties: false is supported on objects")
	}
	*s = Schema(doc.schemaFields)
	s.Type, s.Nullable = kind, nullable
	return nil
}

// DecodeDocument is used for typed administration payloads as well as definitions
// embedded in other JSON documents.
func DecodeDocument(raw []byte, dst any) error {
	// Verify duplicate keys and nesting before decoding the typed document.
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	budget := maxValueNodes
	if _, err := readJSON(check, 0, &budget, true); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return errors.New("expected one JSON value")
	}
	return nil
}

type Binding struct {
	Target string `json:"target"`
	Source Source `json:"source"`
}

type Source struct {
	Expression *Expression     `json:"expression,omitempty"`
	Kind       string          `json:"kind"`
	Ref        string          `json:"ref,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	Parts      []Source        `json:"parts,omitempty"`
	Conversion *Conversion     `json:"conversion,omitempty"`
}

type ResponseSpec struct {
	Raw     *RawBodySpec         `json:"raw,omitempty"`
	Mode    string               `json:"mode"`
	Format  string               `json:"format"`
	Events  map[string]EventSpec `json:"events,omitempty"`
	Status  int                  `json:"status"`
	Schema  *Schema              `json:"schema,omitempty"`
	Mapping *Projection          `json:"mapping,omitempty"`
}

type Projection struct {
	Expression *Expression           `json:"expression,omitempty"`
	From       string                `json:"from,omitempty"`
	Properties map[string]Projection `json:"properties,omitempty"`
	Items      *Projection           `json:"items,omitempty"`
	Conversion *Conversion           `json:"conversion,omitempty"`
	When       *Predicate            `json:"when,omitempty"`
}

type Conversion struct {
	Kind   string                     `json:"kind"`
	Values map[string]json.RawMessage `json:"values,omitempty"`
}

type Predicate struct {
	Expression *Expression     `json:"expression,omitempty"`
	Path       string          `json:"path,omitempty"`
	Equals     json.RawMessage `json:"equals,omitempty"`
}

type ErrorRule struct {
	UpstreamStatus int        `json:"upstream_status"`
	Business       *Predicate `json:"business,omitempty"`
	Status         int        `json:"status"`
	Code           string     `json:"code"`
	Message        string     `json:"message"`
}

type Outcome struct {
	ErrorStatuses   []int       `json:"error_statuses,omitempty"`
	SuccessStatuses []int       `json:"success_statuses"`
	Success         *Predicate  `json:"success,omitempty"`
	Errors          []ErrorRule `json:"errors,omitempty"`
}

type PublicResponse struct {
	Raw    *RawBodySpec           `json:"raw,omitempty"`
	Mode   string                 `json:"mode"`
	Format string                 `json:"format"`
	Events map[string]PublicEvent `json:"events,omitempty"`
	Status int                    `json:"status"`
	Schema *Schema                `json:"schema,omitempty"`
}

type PublicError struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PublicStreamPolicy struct {
	Kind                   string `json:"kind"`
	CompletionEvent        string `json:"completion_event,omitempty"`
	ErrorEvent             string `json:"error_event,omitempty"`
	Resume                 string `json:"resume"`
	CursorRetentionSeconds int    `json:"cursor_retention_seconds,omitempty"`
	Completion             string `json:"completion,omitempty"`
	TerminalField          string `json:"terminal_field,omitempty"`
	TerminalValue          string `json:"terminal_value,omitempty"`
	EmitErrorRecord        bool   `json:"emit_error_record,omitempty"`
}

type PublicAPI struct {
	SuccessStatuses []int                  `json:"success_statuses,omitempty"`
	ErrorStatuses   []int                  `json:"error_statuses,omitempty"`
	InboundWebhook  *PublicInboundWebhook  `json:"inbound_webhook,omitempty"`
	WebSocketPolicy *PublicWebSocketPolicy `json:"websocket_policy,omitempty"`
	ConsumerVersion *PublicConsumerVersion `json:"consumer_version,omitempty"`
	Task            *PublicTaskOperation   `json:"task,omitempty"`
	TransferPolicy  *TransferPolicy        `json:"transfer_policy,omitempty"`
	CallPolicy      *PublicCallPolicy      `json:"call_policy,omitempty"`
	StreamPolicy    *PublicStreamPolicy    `json:"stream_policy,omitempty"`
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	Description     string                 `json:"description,omitempty"`
	GroupID         string                 `json:"group_id"`
	Group           string                 `json:"group,omitempty"`
	Method          string                 `json:"method"`
	Path            string                 `json:"path"`
	RequestMode     string                 `json:"request_mode"`
	ResponseMode    string                 `json:"response_mode"`
	PublicRequest   RequestSpec            `json:"public_request"`
	PublicResponse  PublicResponse         `json:"public_response"`
	ErrorResponses  []PublicError          `json:"error_responses"`
}

func (r Route) PublicAPI() (PublicAPI, error) {
	expanded, err := ResolveRouteSchemas(r, r.SchemaCatalog)
	if err != nil {
		return PublicAPI{}, err
	}
	r = expanded
	api := PublicAPI{
		ID: r.ID, Name: r.Name, Description: r.Description, GroupID: r.GroupID, Group: r.Group,
		RequestMode: r.RequestMode, ResponseMode: r.ResponseMode, Method: r.Method, Path: r.Path, PublicRequest: r.PublicRequest,
		TransferPolicy: r.TransferPolicy,
		PublicResponse: PublicResponse{Raw: r.PublicResponse.Raw, Mode: r.PublicResponse.Mode, Format: r.PublicResponse.Format, Status: r.PublicResponse.Status, Schema: r.PublicResponse.Schema, Events: publicEvents(r.PublicResponse.Events)},
		ErrorResponses: []PublicError{},
	}
	if r.directResponse() {
		api.SuccessStatuses = r.Outcome.SuccessStatuses
		api.ErrorStatuses = r.Outcome.ErrorStatuses
	}
	if r.Task != nil {
		api.Task = &PublicTaskOperation{
			Family: r.Task.Family, Version: r.Task.Version, Role: r.Task.Role, ResultMode: r.Task.ResultMode,
			FileInput:         r.Task.FileInput,
			RetryAfterSeconds: r.Task.RetryAfterSeconds, StatusRetentionSeconds: r.Task.StatusRetentionSeconds,
			ResultRetentionSeconds: r.Task.ResultRetentionSeconds,
		}
	}
	if r.ConsumerVersion != nil {
		api.ConsumerVersion = r.ConsumerVersion.public()
	}
	if r.InboundWebhook != nil {
		api.InboundWebhook = r.InboundWebhook.public()
	}
	if p := r.WebSocketPolicy; p != nil {
		api.WebSocketPolicy = &PublicWebSocketPolicy{
			WebSocketLimits: p.WebSocketLimits,
			ClientMessage:   p.ClientToUpstream.Input,
			ServerMessage:   p.UpstreamToClient.Output,
		}
	}
	if r.CallPolicy != nil {
		api.CallPolicy = &PublicCallPolicy{Semantics: r.CallPolicy.PublicSemantics, Idempotency: r.CallPolicy.Idempotency}
	}
	if r.StreamPolicy != nil {
		p := r.StreamPolicy
		api.StreamPolicy = &PublicStreamPolicy{
			Kind: p.Kind, CompletionEvent: p.CompletionEvent, ErrorEvent: p.ErrorEvent, Resume: p.Resume,
			CursorRetentionSeconds: p.CursorRetentionSeconds,
			Completion:             p.Completion, TerminalField: p.TerminalField, TerminalValue: p.TerminalValue,
			EmitErrorRecord: p.EmitErrorRecord,
		}
	}
	if r.StreamPolicy != nil && r.StreamPolicy.ErrorEvent != "" {
		if api.PublicResponse.Events == nil {
			api.PublicResponse.Events = map[string]PublicEvent{}
		}
		api.PublicResponse.Events[r.StreamPolicy.ErrorEvent] = PublicEvent{Schema: StreamErrorSchema()}
	}
	for _, rule := range r.Outcome.Errors {
		response := PublicError{rule.Status, rule.Code, rule.Message}
		duplicate := false
		for _, previous := range api.ErrorResponses {
			duplicate = duplicate || previous == response
		}
		if !duplicate {
			api.ErrorResponses = append(api.ErrorResponses, response)
		}
	}
	return api, nil
}
