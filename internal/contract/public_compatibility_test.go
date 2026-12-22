package contract

import (
	"encoding/json"
	"reflect"
	"testing"
)

func publicComparisonFixture() PublicAPI {
	return PublicAPI{
		ID: "example", Method: "POST", Path: "/api/v1/example",
		PublicRequest: RequestSpec{
			Format: "json", BodyRequired: true,
			Body: &Schema{Type: "object", Properties: map[string]Schema{
				"format": {Type: "string", Enum: []json.RawMessage{json.RawMessage(`"a"`), json.RawMessage(`"b"`)}},
			}},
		},
		PublicResponse: PublicResponse{
			Status: 200, Format: "json", Mode: "single",
			Schema: &Schema{Type: "object", Required: []string{"state"}, Properties: map[string]Schema{
				"state": {Type: "string", Enum: []json.RawMessage{json.RawMessage(`"a"`), json.RawMessage(`"b"`)}},
			}},
		},
	}
}

func TestPublicCompatibilityPropagatesRequestAndResponseDirection(t *testing.T) {
	for _, test := range []struct {
		name           string
		modify         func(*PublicAPI)
		classification CompatibilityLevel
		path           string
	}{
		{"optional request field", func(next *PublicAPI) {
			next.PublicRequest.Body.Properties["name"] = Schema{Type: "string"}
		}, PublicCompatible, "/public_request/body/properties/name"},
		{"required request field", func(next *PublicAPI) {
			next.PublicRequest.Body.Required = []string{"format"}
		}, PublicBreaking, "/public_request/body/properties/format/required"},
		{"request enum widened", func(next *PublicAPI) {
			field := next.PublicRequest.Body.Properties["format"]
			field.Enum = append(field.Enum, json.RawMessage(`"c"`))
			next.PublicRequest.Body.Properties["format"] = field
		}, PublicCompatible, "/public_request/body/properties/format/enum"},
		{"request enum narrowed", func(next *PublicAPI) {
			field := next.PublicRequest.Body.Properties["format"]
			field.Enum = field.Enum[:1]
			next.PublicRequest.Body.Properties["format"] = field
		}, PublicBreaking, "/public_request/body/properties/format/enum"},
		{"response field removed", func(next *PublicAPI) {
			delete(next.PublicResponse.Schema.Properties, "state")
			next.PublicResponse.Schema.Required = nil
		}, PublicBreaking, "/public_response/schema/properties/state"},
		{"response requirement weakened", func(next *PublicAPI) {
			next.PublicResponse.Schema.Required = nil
		}, PublicBreaking, "/public_response/schema/properties/state/required"},
		{"response enum expanded", func(next *PublicAPI) {
			field := next.PublicResponse.Schema.Properties["state"]
			field.Enum = append(field.Enum, json.RawMessage(`"c"`))
			next.PublicResponse.Schema.Properties["state"] = field
		}, PublicReviewRequired, "/public_response/schema/properties/state/enum"},
		{"closed response adds field", func(next *PublicAPI) {
			next.PublicResponse.Schema.Properties["detail"] = Schema{Type: "string"}
		}, PublicBreaking, "/public_response/schema/properties/detail"},
		{"string format uncertain", func(next *PublicAPI) {
			next.PublicRequest.Query = map[string]Parameter{"at": {Schema: Schema{Type: "string", Format: "date-time"}}}
		}, PublicUnknown, "/public_request/query/at/schema/format"},
		{"unresolved published schema", func(next *PublicAPI) {
			next.PublicRequest.Body = &Schema{Reference: &SchemaReference{Key: "example"}}
		}, PublicUnknown, "/public_request/body"},
		{"success status changed", func(next *PublicAPI) {
			next.PublicResponse.Status = 201
		}, PublicBreaking, "/public_response/status"},
	} {
		t.Run(test.name, func(t *testing.T) {
			previous, desired := publicComparisonFixture(), publicComparisonFixture()
			if test.name == "string format uncertain" {
				previous.PublicRequest.Query = map[string]Parameter{"at": {Schema: Schema{Type: "string", Format: "date"}}}
			}
			test.modify(&desired)
			actual := ComparePublic(previous, desired)
			if actual.Classification != test.classification || len(actual.Changes) != 1 || actual.Changes[0].Path != test.path {
				t.Fatalf("unexpected result %#v", actual)
			}
		})
	}
}

func TestPublicCompatibilityKeepsProofStableForEquivalentConstraints(t *testing.T) {
	previous, desired := publicComparisonFixture(), publicComparisonFixture()
	field := desired.PublicRequest.Body.Properties["format"]
	field.Enum[0], field.Enum[1] = field.Enum[1], field.Enum[0]
	field.Description = "A changed description"
	desired.PublicRequest.Body.Properties["format"] = field
	oldLimit, newLimit := json.Number("1.00"), json.Number("1e0")
	previous.PublicRequest.Query = map[string]Parameter{"limit": {Schema: Schema{Type: "number", Minimum: &oldLimit}}}
	desired.PublicRequest.Query = map[string]Parameter{"limit": {Schema: Schema{Type: "number", Minimum: &newLimit}}}
	desired.Name = "Improved title"
	if actual := ComparePublic(previous, desired); actual.Classification != PublicCompatible || len(actual.Changes) != 0 {
		t.Fatalf("equivalent constraints changed compatibility: %+v", actual)
	}
}

func TestPublicCompatibilityCoversStreamMediaRecoveryAndRetention(t *testing.T) {
	old := PublicAPI{
		Method: "POST", Path: "/api/v1/job-stream",
		PublicRequest: RequestSpec{Format: "raw", Raw: &RawBodySpec{MediaTypes: []string{"text/plain", "application/xml"}, MaxBytes: 1024}},
		PublicResponse: PublicResponse{
			Mode: "events", Format: "sse", Status: 200,
			Events: map[string]PublicEvent{"done": {Schema: Schema{Type: "string"}}},
		},
		StreamPolicy: &PublicStreamPolicy{Kind: "finite", CompletionEvent: "done", Resume: "none"},
		CallPolicy:   &PublicCallPolicy{Semantics: "idempotent", Idempotency: &IdempotencyPolicy{Required: true, RetentionSeconds: 60}},
		Task:         &PublicTaskOperation{Family: "jobs", Version: "v1", Role: "submit", ResultMode: "none", StatusRetentionSeconds: 120},
	}
	next := old
	next.PublicRequest.Raw = &RawBodySpec{MediaTypes: []string{"application/xml"}, MaxBytes: 2048}
	next.PublicResponse.Events = map[string]PublicEvent{"end": {Schema: Schema{Type: "string"}}}
	next.StreamPolicy = &PublicStreamPolicy{Kind: "finite", CompletionEvent: "end", Resume: "service_cursor"}
	next.CallPolicy = &PublicCallPolicy{Semantics: "idempotent", Idempotency: &IdempotencyPolicy{Required: true, RetentionSeconds: 120, ResultPath: "/api/v1/jobs/{key}"}}
	next.Task = &PublicTaskOperation{Family: "jobs", Version: "v1", Role: "submit", ResultMode: "inline", StatusRetentionSeconds: 60, ResultRetentionSeconds: 60}

	actual := ComparePublic(old, next)
	out := map[string]CompatibilityLevel{}
	for _, change := range actual.Changes {
		out[change.Path] = change.Classification
	}
	want := map[string]CompatibilityLevel{
		"/public_request/raw/max_bytes":              PublicCompatible,
		"/public_request/raw/media_types":            PublicBreaking,
		"/public_response/events/done":               PublicBreaking,
		"/public_response/events/end":                PublicReviewRequired,
		"/stream_policy/completion_event":            PublicBreaking,
		"/stream_policy/resume":                      PublicBreaking,
		"/call_policy/idempotency/retention_seconds": PublicReviewRequired,
		"/call_policy/idempotency/result_path":       PublicBreaking,
		"/task/result_mode":                          PublicBreaking,
		"/task/result_retention_seconds":             PublicReviewRequired,
		"/task/status_retention_seconds":             PublicBreaking,
	}
	if actual.Classification != PublicBreaking || !reflect.DeepEqual(out, want) {
		t.Fatalf("unexpected change details %+v", actual.Changes)
	}
	if repeated := ComparePublic(old, next); !reflect.DeepEqual(actual, repeated) {
		t.Fatalf("nondeterministic classification %+v, %+v", actual, repeated)
	}
}
