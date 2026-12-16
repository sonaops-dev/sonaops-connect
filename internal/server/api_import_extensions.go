package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type importExtensions struct {
	task        *importTaskExtension
	stream      *contract.PublicStreamPolicy
	idempotency *contract.IdempotencyPolicy
	transfer    *contract.TransferPolicy
}

type importTaskExtension struct {
	contract.PublicTaskOperation
	Operations map[string]string `json:"operations"`
	States     []string          `json:"states"`
	Ownership  string            `json:"ownership"`
}

func readImportExtension[T any](extensions map[string]any, key string, dst **T) error {
	value, exists := extensions[key]
	if !exists {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var out T
	if err := contract.DecodeDocument(raw, &out); err != nil || string(raw) == "null" {
		return fmt.Errorf("Invalid %s extension", key)
	}
	*dst = &out
	return nil
}

func (c *importCandidate) readExtensions(op *openapi3.Operation) {
	ext := &c.extensions
	for _, err := range []error{
		readImportExtension(op.Extensions, "x-sonaops-task", &ext.task),
		readImportExtension(op.Extensions, "x-sonaops-stream", &ext.stream),
		readImportExtension(op.Extensions, "x-sonaops-idempotency", &ext.idempotency),
		readImportExtension(op.Extensions, "x-sonaops-transfer-policy", &ext.transfer),
	} {
		if err != nil {
			c.Status = "unsupported"
			c.diagnose("INVALID_EXTENSION", err.Error(), "Fix the extension on the original operation.")
		}
	}
}

func (c *importCandidate) applyExtensions() {
	route, ext := &c.Route, c.extensions
	if p := ext.stream; p != nil {
		route.StreamPolicy = &contract.StreamPolicy{
			Kind: p.Kind, CompletionEvent: p.CompletionEvent, ErrorEvent: p.ErrorEvent, Resume: p.Resume,
			CursorRetentionSeconds: p.CursorRetentionSeconds,
			Completion:             p.Completion, TerminalField: p.TerminalField, TerminalValue: p.TerminalValue,
			EmitErrorRecord: p.EmitErrorRecord,
			IdleTimeoutMS:   30000, MaxDurationMS: 300000, MaxEventBytes: 65536, MaxEvents: 10000, MaxBytes: 16 << 20,
		}
		if route.PublicResponse.Format == "sse" {
			route.StreamPolicy.HeartbeatIntervalMS = 10000
			if p.Kind == "finite" {
				route.StreamPolicy.FirstEventTimeoutMS = 10000
			}
		}
	}
	if ext.transfer != nil {
		route.TransferPolicy = ext.transfer
	}
	if ext.idempotency != nil {
		route.CallPolicy = &contract.CallPolicy{
			PublicSemantics: "idempotent", UpstreamSemantics: "idempotent", Idempotency: ext.idempotency,
		}
		c.warn("The upstream's durable idempotency behavior requires confirmation.")
	}
	if route.CallPolicy == nil && ext.stream != nil && ext.stream.Resume == contract.StreamResumeUpstream &&
		route.Method == "GET" && route.UpstreamMethod == "GET" {
		route.CallPolicy = &contract.CallPolicy{PublicSemantics: "safe", UpstreamSemantics: "safe"}
	}
	if task := ext.task; task != nil {
		base, ok := importTaskBase(route.Path, task.Role)
		if !ok || !slices.Equal(task.States, contract.TaskStates) {
			c.Status = "unsupported"
			c.diagnose("INVALID_TASK_RELATION", "The task role, states or operation path is inconsistent.", "Correct the public task metadata in the source.")
			return
		}
		for _, role := range slices.Sorted(maps.Keys(task.Operations)) {
			_, expected := contract.TaskPath(base, role)
			if expected == "" || task.Operations[role] != expected {
				c.Status = "unsupported"
				c.diagnose("INVALID_TASK_RELATION", "The task relationship points outside the declared public family.", "Correct the related operation paths in the source.")
				return
			}
		}
		route.Task = &contract.TaskOperation{
			Family: task.Family, Version: task.Version, Role: task.Role, BasePath: base,
			FileInput:  task.FileInput,
			ResultMode: task.ResultMode, RetryAfterSeconds: task.RetryAfterSeconds,
			StatusRetentionSeconds: task.StatusRetentionSeconds, ResultRetentionSeconds: task.ResultRetentionSeconds,
		}
		if task.Role == "cancel" && route.CallPolicy == nil {
			route.CallPolicy = &contract.CallPolicy{PublicSemantics: "idempotent", UpstreamSemantics: "idempotent"}
		}
		c.warn("Task imports require explicit upstream ownership and durable lifecycle validation.")
	}
}

func importTaskBase(path, role string) (string, bool) {
	_, suffix := contract.TaskPath("", role)
	if _, expected := contract.TaskPath(path, role); expected == path && role == "submit" {
		return path, true
	}
	if suffix == "" || len(path) <= len(suffix) || path[len(path)-len(suffix):] != suffix {
		return "", false
	}
	return path[:len(path)-len(suffix)], true
}

func importEventSchemas(media *openapi3.MediaType, policy *contract.PublicStreamPolicy, warnings *[]string) map[string]contract.EventSpec {
	if media.ItemSchema == nil || media.ItemSchema.Value == nil {
		return nil
	}
	item := media.ItemSchema
	variants := item.Value.OneOf
	if len(variants) == 0 {
		variants = openapi3.SchemaRefs{item}
	}
	events := map[string]contract.EventSpec{}
	for _, variant := range variants {
		if variant == nil || variant.Value == nil {
			continue
		}
		event, data := variant.Value.Properties["event"], variant.Value.Properties["data"]
		if event == nil || event.Value == nil || data == nil || data.Value == nil {
			continue
		}
		name, ok := event.Value.Const.(string)
		if !ok || !contract.Identifier(name) || !data.Value.Type.Is("string") ||
			data.Value.ContentMediaType != "application/json" || policy != nil && name == policy.ErrorEvent {
			continue
		}
		if schema, ok := importedSchema(data.Value.ContentSchema, false, 0, warnings); ok {
			events[name] = contract.EventSpec{Schema: schema}
		}
	}
	return events
}

func (c importCandidate) validateExtensions(route contract.Route) error {
	if c.extensions.task != nil && !reflect.DeepEqual(c.Route.Task, route.Task) {
		return errors.New("the reviewed task contract must match the declared task relationship")
	}
	if c.extensions.stream != nil {
		// Operational budgets are local configuration and may be reviewed independently.
		public, err := route.PublicAPI()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(c.extensions.stream, public.StreamPolicy) {
			return errors.New("the reviewed stream policy must match the declared stream extension")
		}
	}
	if c.extensions.transfer != nil && !reflect.DeepEqual(c.extensions.transfer, route.TransferPolicy) {
		return errors.New("the reviewed transfer policy must match the declared transfer extension")
	}
	if c.extensions.idempotency != nil && (route.CallPolicy == nil || !reflect.DeepEqual(c.extensions.idempotency, route.CallPolicy.Idempotency)) {
		return errors.New("the reviewed recovery policy must match the declared idempotency extension")
	}
	return nil
}
