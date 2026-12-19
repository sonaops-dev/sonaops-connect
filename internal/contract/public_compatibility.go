package contract

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

const PublicCompatibilityRulesVersion = 2

type CompatibilityLevel string

const (
	PublicCompatible     CompatibilityLevel = "compatible"
	PublicBreaking       CompatibilityLevel = "breaking"
	PublicReviewRequired CompatibilityLevel = "review_required"
	PublicUnknown        CompatibilityLevel = "unknown"
)

type PublicChange struct {
	Classification CompatibilityLevel `json:"classification"`
	Path           string             `json:"path"`
	Reason         string             `json:"reason"`
	Before         any                `json:"before"`
	After          any                `json:"after"`
}

type PublicComparison struct {
	Classification CompatibilityLevel `json:"classification"`
	Changes        []PublicChange     `json:"changes"`
}

var compatibilitySeverity = map[CompatibilityLevel]int{
	PublicCompatible: 0, PublicReviewRequired: 1, PublicUnknown: 2, PublicBreaking: 3,
}

// ComparePublic compares expanded public operations. A compatible request accepts
// every old input. A compatible response preserves old fields and guarantees.
func ComparePublic(previous, desired PublicAPI) PublicComparison {
	diff := PublicComparison{Classification: PublicCompatible, Changes: []PublicChange{}}
	diff.changed("/method", PublicBreaking, "public HTTP method changed", previous.Method, desired.Method)
	diff.changed("/path", PublicBreaking, "public route changed", previous.Path, desired.Path)
	diff.changed("/request_mode", PublicReviewRequired, "request processing changed", previous.RequestMode, desired.RequestMode)
	diff.changed("/response_mode", PublicBreaking, "public response processing changed", previous.ResponseMode, desired.ResponseMode)
	diff.changed("/success_statuses", PublicBreaking, "public success statuses changed", previous.SuccessStatuses, desired.SuccessStatuses)
	diff.changed("/error_statuses", PublicBreaking, "public error statuses changed", previous.ErrorStatuses, desired.ErrorStatuses)
	diff.compareRequest(previous.PublicRequest, desired.PublicRequest)
	diff.compareResponse(previous.PublicResponse, desired.PublicResponse)
	diff.compareStream(previous.StreamPolicy, desired.StreamPolicy)
	diff.compareWebSocket(previous.WebSocketPolicy, desired.WebSocketPolicy)
	diff.compareCall(previous.CallPolicy, desired.CallPolicy)
	diff.compareTask(previous.Task, desired.Task)
	diff.compareTransfer(previous.TransferPolicy, desired.TransferPolicy)
	diff.compareErrors(previous.ErrorResponses, desired.ErrorResponses)
	slices.SortStableFunc(diff.Changes, func(a, b PublicChange) int { return cmp.Compare(a.Path, b.Path) })
	return diff
}

func (diff *PublicComparison) compareWebSocket(before, after *PublicWebSocketPolicy) {
	base := "/websocket_policy"
	if before == nil || after == nil {
		diff.changed(base, PublicBreaking, "WebSocket session support changed", before, after)
		return
	}
	diff.compareSchema(base+"/client_message", &before.ClientMessage, &after.ClientMessage, requestDirection)
	diff.compareSchema(base+"/server_message", &before.ServerMessage, &after.ServerMessage, responseDirection)
	for _, origin := range before.AllowedOrigins {
		if !slices.Contains(after.AllowedOrigins, origin) {
			diff.add(base+"/allowed_origins", PublicBreaking, "allowed WebSocket origin removed", origin, nil)
		}
	}
	diff.changed(base+"/max_message_bytes", PublicBreaking, "WebSocket message limit changed", before.MaxMessageBytes, after.MaxMessageBytes)
	diff.changed(base+"/max_messages", PublicBreaking, "WebSocket message count limit changed", before.MaxMessages, after.MaxMessages)
	diff.changed(base+"/max_bytes", PublicBreaking, "WebSocket byte limit changed", before.MaxBytes, after.MaxBytes)
	diff.changed(base+"/max_duration_ms", PublicBreaking, "WebSocket session lifetime changed", before.MaxDurationMS, after.MaxDurationMS)
	diff.changed(base+"/idle_timeout_ms", PublicReviewRequired, "WebSocket inactivity handling changed", before.IdleTimeoutMS, after.IdleTimeoutMS)
	diff.changed(base+"/heartbeat_interval_ms", PublicReviewRequired, "WebSocket heartbeat interval changed", before.HeartbeatIntervalMS, after.HeartbeatIntervalMS)
	diff.changed(base+"/write_timeout_ms", PublicReviewRequired, "WebSocket write deadline changed", before.WriteTimeoutMS, after.WriteTimeoutMS)
}

func (diff *PublicComparison) add(path string, classification CompatibilityLevel, reason string, before, after any) {
	diff.Changes = append(diff.Changes, PublicChange{classification, path, reason, before, after})
	if compatibilitySeverity[classification] > compatibilitySeverity[diff.Classification] {
		diff.Classification = classification
	}
}

func (diff *PublicComparison) changed(path string, classification CompatibilityLevel, reason string, before, after any) {
	if !reflect.DeepEqual(before, after) {
		diff.add(path, classification, reason, before, after)
	}
}

func childPath(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func unionKeys[T any](first, second map[string]T) []string {
	keys := make([]string, 0, len(first)+len(second))
	for key := range first {
		keys = append(keys, key)
	}
	for key := range second {
		if _, exists := first[key]; !exists {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

type contractDirection bool

const (
	requestDirection  contractDirection = false
	responseDirection contractDirection = true
)

// Request constraints may widen and response constraints may narrow.
func (direction contractDirection) domain(tighter bool) CompatibilityLevel {
	if tighter == bool(direction) {
		return PublicCompatible
	}
	return PublicBreaking
}

func (diff *PublicComparison) compareRequest(before, after RequestSpec) {
	if before.Format != after.Format {
		level := PublicBreaking
		if before.Format == "none" && after.Format != "none" && !after.BodyRequired {
			level = PublicCompatible
		}
		diff.add("/public_request/format", level, "request body format changed", before.Format, after.Format)
	} else {
		diff.compareSchema("/public_request/body", before.Body, after.Body, requestDirection)
	}
	if before.BodyRequired != after.BodyRequired {
		diff.add("/public_request/body_required", requestDirection.domain(after.BodyRequired),
			"request body requirement changed", before.BodyRequired, after.BodyRequired)
	}
	diff.compareRaw("/public_request/raw", before.Raw, after.Raw, requestDirection)
	diff.compareParams("/public_request/path", before.Path, after.Path)
	diff.compareParams("/public_request/query", before.Query, after.Query)
	diff.compareParams("/public_request/headers", before.Headers, after.Headers)
}

func (diff *PublicComparison) compareParams(path string, before, after map[string]Parameter) {
	for _, name := range unionKeys(before, after) {
		field := childPath(path, name)
		old, oldExists := before[name]
		next, newExists := after[name]
		switch {
		case !newExists:
			diff.add(field, PublicBreaking, "previous request parameter is no longer accepted", old, nil)
		case !oldExists:
			level := PublicCompatible
			if next.Required {
				level = PublicBreaking
			} else if len(next.Default) > 0 {
				level = PublicReviewRequired
			}
			diff.add(field, level, "request parameter added", nil, next)
		default:
			if old.Required != next.Required {
				diff.add(field+"/required", requestDirection.domain(next.Required),
					"parameter requirement changed", old.Required, next.Required)
			}
			diff.compareDefault(field+"/default", old.Default, next.Default)
			diff.compareSchema(field+"/schema", &old.Schema, &next.Schema, requestDirection)
		}
	}
}

func (diff *PublicComparison) compareResponse(before, after PublicResponse) {
	diff.changed("/public_response/mode", PublicBreaking, "delivery mode changed", before.Mode, after.Mode)
	diff.changed("/public_response/format", PublicBreaking, "response format changed", before.Format, after.Format)
	diff.changed("/public_response/status", PublicBreaking, "success status changed", before.Status, after.Status)
	diff.compareSchema("/public_response/schema", before.Schema, after.Schema, responseDirection)
	diff.compareRaw("/public_response/raw", before.Raw, after.Raw, responseDirection)
	for _, name := range unionKeys(before.Events, after.Events) {
		path := childPath("/public_response/events", name)
		old, oldExists := before.Events[name]
		next, newExists := after.Events[name]
		switch {
		case !newExists:
			diff.add(path, PublicBreaking, "public event removed", old, nil)
		case !oldExists:
			diff.add(path, PublicReviewRequired, "clients may dispatch only known events", nil, next)
		default:
			diff.compareSchema(path+"/schema", &old.Schema, &next.Schema, responseDirection)
		}
	}
}

func (diff *PublicComparison) compareSchema(path string, before, after *Schema, direction contractDirection) {
	if before == nil || after == nil {
		diff.changed(path, PublicBreaking, "representation presence changed", before, after)
		return
	}
	if before.Reference != nil || after.Reference != nil {
		diff.add(path, PublicUnknown, "resolve public schema references before comparing", before, after)
		return
	}
	if before.Type != after.Type {
		diff.add(path+"/type", PublicBreaking, "field type changed", before.Type, after.Type)
		return
	}
	if before.Nullable != after.Nullable {
		diff.add(path+"/nullable", direction.domain(!after.Nullable), "nullability changed", before.Nullable, after.Nullable)
	}
	if direction == requestDirection {
		diff.compareDefault(path+"/default", before.Default, after.Default)
	}
	diff.compareEnum(path+"/enum", before.Enum, after.Enum, direction)
	// Every enumerated value has already passed its schema's other constraints.
	if len(before.Enum) == 0 || len(after.Enum) == 0 {
		diff.compareScalarBounds(path, *before, *after, direction)
	}
	switch before.Type {
	case "object":
		diff.compareProperties(path+"/properties", *before, *after, direction)
	case "array":
		diff.compareSchema(path+"/items", before.Items, after.Items, direction)
	}
}

func (diff *PublicComparison) compareDefault(path string, before, after json.RawMessage) {
	if len(before) == 0 || len(after) == 0 {
		diff.changed(path, PublicReviewRequired, "default for an omitted value changed", before, after)
		return
	}
	old, oldErr := CanonicalConfigJSON(before)
	next, newErr := CanonicalConfigJSON(after)
	if oldErr != nil || newErr != nil {
		diff.add(path, PublicUnknown, "default could not be compared", nil, nil)
	} else if !slices.Equal(old, next) {
		diff.add(path, PublicReviewRequired, "default for an omitted value changed", before, after)
	}
}

func (diff *PublicComparison) compareProperties(path string, before, after Schema, direction contractDirection) {
	for _, name := range unionKeys(before.Properties, after.Properties) {
		field := childPath(path, name)
		old, oldExists := before.Properties[name]
		next, newExists := after.Properties[name]
		oldRequired := slices.Contains(before.Required, name)
		newRequired := slices.Contains(after.Required, name)
		switch {
		case !newExists:
			diff.add(field, PublicBreaking, "public field removed", old, nil)
		case !oldExists:
			level := PublicCompatible
			if newRequired && direction == requestDirection || direction == responseDirection {
				level = PublicBreaking
			} else if len(next.Default) > 0 {
				level = PublicReviewRequired
			}
			diff.add(field, level, "field added to a closed public object", nil, next)
		default:
			if oldRequired != newRequired {
				diff.add(field+"/required", direction.domain(newRequired),
					"field requirement changed", oldRequired, newRequired)
			}
			diff.compareSchema(field, &old, &next, direction)
		}
	}
}

func (diff *PublicComparison) compareScalarBounds(path string, before, after Schema, direction contractDirection) {
	if before.Format != after.Format {
		level := PublicUnknown
		if before.Format == "" || after.Format == "" {
			level = direction.domain(after.Format != "")
		}
		diff.add(path+"/format", level, "string format changed", before.Format, after.Format)
	}
	for _, bound := range []struct {
		name          string
		before, after *int
		minimum       bool
	}{
		{"minLength", before.MinLength, after.MinLength, true},
		{"maxLength", before.MaxLength, after.MaxLength, false},
		{"minItems", before.MinItems, after.MinItems, true},
		{"maxItems", before.MaxItems, after.MaxItems, false},
	} {
		change := compareOptionalValue(bound.before, bound.after, bound.minimum, cmp.Compare[int])
		if change != 0 {
			diff.add(childPath(path, bound.name), direction.domain((change < 0) == bound.minimum),
				"size bound changed", bound.before, bound.after)
		}
	}
	for _, bound := range []struct {
		name          string
		before, after *json.Number
		minimum       bool
	}{
		{"minimum", before.Minimum, after.Minimum, true},
		{"maximum", before.Maximum, after.Maximum, false},
	} {
		valid := true
		change := compareOptionalValue(bound.before, bound.after, bound.minimum, func(a, b json.Number) int {
			left, leftOK := rational(a)
			right, rightOK := rational(b)
			valid = leftOK && rightOK
			if !valid {
				return 0
			}
			return left.Cmp(right)
		})
		switch {
		case !valid:
			diff.add(childPath(path, bound.name), PublicUnknown, "numeric bound could not be compared", bound.before, bound.after)
		case change != 0:
			diff.add(childPath(path, bound.name), direction.domain((change < 0) == bound.minimum),
				"numeric bound changed", bound.before, bound.after)
		}
	}
}

func compareOptionalValue[T any](a, b *T, minimum bool, compare func(T, T) int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		if minimum {
			return -1
		}
		return 1
	case b == nil:
		if minimum {
			return 1
		}
		return -1
	default:
		return compare(*a, *b)
	}
}

func (diff *PublicComparison) compareEnum(path string, before, after []json.RawMessage, direction contractDirection) {
	old, oldOK := canonicalEnum(before)
	next, newOK := canonicalEnum(after)
	if !oldOK || !newOK {
		diff.add(path, PublicUnknown, "enum could not be compared", nil, nil)
		return
	}
	if slices.Equal(old, next) {
		return
	}
	removed := len(next) > 0 && (len(old) == 0 || !containsAll(next, old))
	added := len(old) > 0 && (len(next) == 0 || !containsAll(old, next))
	level := PublicCompatible
	if removed && direction == requestDirection {
		level = PublicBreaking
	} else if added && direction == responseDirection {
		level = PublicReviewRequired
	}
	diff.add(path, level, "accepted or emitted enum values changed", before, after)
}

func canonicalEnum(items []json.RawMessage) ([]string, bool) {
	ordered := make([]string, 0, len(items))
	for _, item := range items {
		raw, err := CanonicalConfigJSON(item)
		if err != nil {
			return nil, false
		}
		ordered = append(ordered, string(raw))
	}
	slices.Sort(ordered)
	return ordered, true
}

func containsAll(all, wanted []string) bool {
	for _, item := range wanted {
		if !slices.Contains(all, item) {
			return false
		}
	}
	return true
}

func (diff *PublicComparison) compareRaw(path string, before, after *RawBodySpec, direction contractDirection) {
	if before == nil || after == nil {
		return // The enclosing request or response format already captures the change.
	}
	oldMedia := slices.Sorted(slices.Values(before.MediaTypes))
	newMedia := slices.Sorted(slices.Values(after.MediaTypes))
	if !slices.Equal(oldMedia, newMedia) {
		level := PublicCompatible
		if !containsAll(newMedia, oldMedia) {
			level = PublicBreaking
		} else if direction == responseDirection {
			level = PublicReviewRequired
		}
		diff.add(path+"/media_types", level, "available media types changed", oldMedia, newMedia)
	} else if direction == responseDirection && !slices.Equal(before.MediaTypes, after.MediaTypes) {
		diff.add(path+"/media_types", PublicReviewRequired, "media preference order changed", before.MediaTypes, after.MediaTypes)
	}
	if before.MaxBytes != after.MaxBytes {
		level := direction.domain(after.MaxBytes < before.MaxBytes)
		if level == PublicCompatible && direction == responseDirection {
			level = PublicReviewRequired
		}
		diff.add(path+"/max_bytes", level, "raw body byte limit changed", before.MaxBytes, after.MaxBytes)
	}
	diff.changed(path+"/filename", PublicReviewRequired, "download filename changed", before.Filename, after.Filename)
}

func (diff *PublicComparison) compareStream(before, after *PublicStreamPolicy) {
	if before == nil || after == nil {
		diff.changed("/stream_policy", PublicBreaking, "stream contract added or removed", before, after)
		return
	}
	diff.changed("/stream_policy/kind", PublicBreaking, "stream lifecycle changed", before.Kind, after.Kind)
	diff.changed("/stream_policy/completion_event", PublicBreaking, "stream completion event changed", before.CompletionEvent, after.CompletionEvent)
	diff.changed("/stream_policy/error_event", PublicBreaking, "stream error event changed", before.ErrorEvent, after.ErrorEvent)
	diff.changed("/stream_policy/resume", PublicBreaking, "stream recovery changed", before.Resume, after.Resume)
	diff.compareRetention("/stream_policy/cursor_retention_seconds", before.CursorRetentionSeconds, after.CursorRetentionSeconds)
	diff.changed("/stream_policy/completion", PublicBreaking, "NDJSON completion mode changed", before.Completion, after.Completion)
	diff.changed("/stream_policy/terminal_field", PublicBreaking, "NDJSON terminal field changed", before.TerminalField, after.TerminalField)
	diff.changed("/stream_policy/terminal_value", PublicBreaking, "NDJSON terminal value changed", before.TerminalValue, after.TerminalValue)
	diff.changed("/stream_policy/emit_error_record", PublicBreaking, "NDJSON error record contract changed", before.EmitErrorRecord, after.EmitErrorRecord)
}

func (diff *PublicComparison) compareCall(before, after *PublicCallPolicy) {
	if reflect.DeepEqual(before, after) {
		return
	}
	if before == nil || after == nil {
		diff.add("/call_policy", PublicBreaking, "declared call semantics or idempotency changed", before, after)
		return
	}
	diff.changed("/call_policy/semantics", PublicBreaking, "declared call semantics changed", before.Semantics, after.Semantics)
	old, next := before.Idempotency, after.Idempotency
	const path = "/call_policy/idempotency"
	if old == nil || next == nil {
		diff.changed(path, PublicBreaking, "idempotency contract added or removed", old, next)
		return
	}
	diff.changed(path+"/required", PublicBreaking, "idempotency key requirement changed", old.Required, next.Required)
	diff.changed(path+"/result_path", PublicBreaking, "write recovery path changed", old.ResultPath, next.ResultPath)
	diff.compareRetention(path+"/retention_seconds", old.RetentionSeconds, next.RetentionSeconds)
}

func (diff *PublicComparison) compareRetention(path string, before, after int) {
	level := PublicReviewRequired
	if after < before {
		level = PublicBreaking
	}
	diff.changed(path, level, "retention window changed", before, after)
}

func (diff *PublicComparison) compareTask(before, after *PublicTaskOperation) {
	if before == nil || after == nil {
		diff.changed("/task", PublicBreaking, "task contract added or removed", before, after)
		return
	}
	diff.changed("/task/family", PublicBreaking, "task family changed", before.Family, after.Family)
	diff.changed("/task/version", PublicBreaking, "task version changed", before.Version, after.Version)
	diff.changed("/task/role", PublicBreaking, "task operation changed", before.Role, after.Role)
	diff.changed("/task/file_input", PublicBreaking, "task file input mode changed", before.FileInput, after.FileInput)
	diff.changed("/task/result_mode", PublicBreaking, "task result mode changed", before.ResultMode, after.ResultMode)
	diff.changed("/task/retry_after_seconds", PublicReviewRequired, "task polling interval changed", before.RetryAfterSeconds, after.RetryAfterSeconds)
	diff.compareRetention("/task/status_retention_seconds", before.StatusRetentionSeconds, after.StatusRetentionSeconds)
	diff.compareRetention("/task/result_retention_seconds", before.ResultRetentionSeconds, after.ResultRetentionSeconds)
}

func (diff *PublicComparison) compareTransfer(before, after *TransferPolicy) {
	if before == nil || after == nil {
		return // The enclosing contract covers the addition or removal of a raw body.
	}
	for _, limit := range []struct {
		name      string
		old, next int
	}{
		{"max_duration_ms", before.MaxDurationMS, after.MaxDurationMS},
		{"idle_timeout_ms", before.IdleTimeoutMS, after.IdleTimeoutMS},
		{"write_timeout_ms", before.WriteTimeoutMS, after.WriteTimeoutMS},
	} {
		level := PublicReviewRequired
		if limit.next < limit.old {
			level = PublicBreaking
		}
		diff.changed(childPath("/transfer_policy", limit.name), level, "transfer time limit changed", limit.old, limit.next)
	}
}

func publicErrorCodes(errors []PublicError) map[string][]int {
	byCode := map[string][]int{}
	for _, item := range errors {
		if !slices.Contains(byCode[item.Code], item.Status) {
			byCode[item.Code] = append(byCode[item.Code], item.Status)
		}
	}
	for _, statuses := range byCode {
		slices.Sort(statuses)
	}
	return byCode
}

func (diff *PublicComparison) compareErrors(before, after []PublicError) {
	old, next := publicErrorCodes(before), publicErrorCodes(after)
	for _, code := range unionKeys(old, next) {
		level := PublicReviewRequired
		for _, status := range old[code] {
			if !slices.Contains(next[code], status) {
				level = PublicBreaking
				break
			}
		}
		diff.changed(childPath("/error_responses", code), level, "documented error status or code changed", old[code], next[code])
	}
}
