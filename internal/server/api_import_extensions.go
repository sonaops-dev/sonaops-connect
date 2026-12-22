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
	requestMode     *string
	responseMode    *string
	successStatuses *[]int
	errorStatuses   *[]int
	task            *importTaskExtension
	stream          *contract.PublicStreamPolicy
	idempotency     *contract.IdempotencyPolicy
	transfer        *contract.TransferPolicy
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
		readImportExtension(op.Extensions, "x-sonaops-request-mode", &ext.requestMode),
		readImportExtension(op.Extensions, "x-sonaops-response-mode", &ext.responseMode),
		readImportExtension(op.Extensions, "x-sonaops-success-statuses", &ext.successStatuses),
		readImportExtension(op.Extensions, "x-sonaops-error-statuses", &ext.errorStatuses),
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
	sourceRecovery := ""
	if ext.idempotency != nil {
		sourceRecovery = ext.idempotency.ResultPath
		if sourceRecovery != "" && ext.task == nil {
			path, err := proposeImportPath(sourceRecovery)
			if err != nil || contract.ValidateServicePath(sourceRecovery) != nil {
				c.Status = "unsupported"
				c.diagnose("INVALID_RECOVERY_PATH", "The recovery path cannot be expressed as a public API business path.", "Fix the recovery path in the source operation.")
				return
			}
			ext.idempotency.ResultPath = path
		}
		route.CallPolicy = &contract.CallPolicy{
			PublicSemantics: "idempotent", ServiceSemantics: "idempotent", Idempotency: ext.idempotency,
		}
		c.warn("The service's durable idempotency behavior requires confirmation.")
	}
	if route.CallPolicy == nil && ext.stream != nil && ext.stream.Resume == contract.StreamResumeService &&
		route.Method == "GET" && route.ServiceMethod == "GET" {
		route.CallPolicy = &contract.CallPolicy{PublicSemantics: "safe", ServiceSemantics: "safe"}
	}
	if task := ext.task; task != nil {
		sourceBase, ok := importTaskBase(c.Source.Path, task.Role)
		if !ok || !slices.Equal(task.States, contract.TaskStates) {
			c.Status = "unsupported"
			c.diagnose("INVALID_TASK_RELATION", "The task role, states or operation path is inconsistent.", "Correct the public task metadata in the source.")
			return
		}
		for _, role := range slices.Sorted(maps.Keys(task.Operations)) {
			_, expected := contract.TaskPath(sourceBase, role)
			if expected == "" || task.Operations[role] != expected {
				c.Status = "unsupported"
				c.diagnose("INVALID_TASK_RELATION", "The task relationship points outside the declared public family.", "Correct the related operation paths in the source.")
				return
			}
		}
		if sourceRecovery != "" {
			_, expected := contract.TaskPath(sourceBase, "lookup")
			if task.Role != "submit" || sourceRecovery != expected {
				c.Status = "unsupported"
				c.diagnose("INVALID_RECOVERY_PATH", "Task recovery must use the declared lookup path.", "Correct the recovery path in the source operation.")
				return
			}
		}
		base, err := proposeImportPath(sourceBase)
		if err != nil {
			base = contract.PublicRoutePrefix + initialAPIMajor + "/imported-task"
			if c.Status == "ready" {
				c.Status = "needs_review"
			}
			c.diagnose("INVALID_PUBLIC_PATH", "The task family needs a separate public business path.", "Choose one public base path for the related v1 drafts.")
		}
		_, route.Path = contract.TaskPath(base, task.Role)
		if sourceRecovery != "" {
			_, ext.idempotency.ResultPath = contract.TaskPath(base, "lookup")
		}
		route.Task = &contract.TaskOperation{
			Family: task.Family, Version: initialAPIMajor, Role: task.Role, BasePath: base,
			FileInput:  task.FileInput,
			ResultMode: task.ResultMode, RetryAfterSeconds: task.RetryAfterSeconds,
			StatusRetentionSeconds: task.StatusRetentionSeconds, ResultRetentionSeconds: task.ResultRetentionSeconds,
		}
		if task.Role == "cancel" && route.CallPolicy == nil {
			route.CallPolicy = &contract.CallPolicy{PublicSemantics: "idempotent", ServiceSemantics: "idempotent"}
		}
		c.warn("Task imports require explicit service ownership and durable lifecycle validation.")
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
	if c.extensions.task != nil {
		if route.Task == nil {
			return errors.New("retain the declared task relationship")
		}
		expected := *c.Route.Task
		expected.BasePath = route.Task.BasePath
		if !reflect.DeepEqual(expected, *route.Task) {
			return errors.New("the reviewed task contract must preserve the declared task relationship")
		}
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
	if c.extensions.idempotency != nil {
		expected := *c.extensions.idempotency
		if c.extensions.task != nil && expected.ResultPath != "" {
			_, expected.ResultPath = contract.TaskPath(route.Task.BasePath, "lookup")
		}
		if route.CallPolicy == nil || !reflect.DeepEqual(&expected, route.CallPolicy.Idempotency) {
			return errors.New("the reviewed recovery policy must match the declared idempotency extension")
		}
	}
	return nil
}

// Public OpenAPI describes a proposed wire boundary. Never infer disclosure
// of a business error from the presence of an ordinary HTTP error response.
func (c *importCandidate) applyProcessingModes(op *openapi3.Operation) {
	r, ext := &c.Route, c.extensions
	if ext.requestMode != nil {
		r.RequestMode = *ext.requestMode
		if r.RequestMode != "transform" && r.PublicRequest.Format != "raw" {
			if r.RequestMode == "passthrough" && op.RequestBody != nil && op.RequestBody.Value != nil && op.RequestBody.Value.Content["application/json"] != nil {
				r.PublicRequest.Format = "json"
				r.PublicRequest.BodyRequired = op.RequestBody.Value.Required
				r.PublicRequest.Body = nil
			}
			r.ServiceRequest = contract.RequestSpec{Format: r.PublicRequest.Format}
			r.Bindings = []contract.Binding{}
		}
	}
	if ext.responseMode != nil {
		r.ResponseMode = *ext.responseMode
	}
	if !contract.ValidProcessingMode(r.RequestMode) || !contract.ValidProcessingMode(r.ResponseMode) {
		c.Status = "unsupported"
		c.diagnose("INVALID_EXTENSION", "Unknown processing mode.", "Declare passthrough, validate or transform.")
		return
	}
	if r.ResponseMode == "transform" || r.PublicResponse.Format != "json" {
		return
	}
	r.PublicResponse.Mapping = nil
	if r.ResponseMode == "passthrough" {
		r.PublicResponse.Schema = nil
	}
	if ext.successStatuses != nil && len(*ext.successStatuses) > 0 {
		r.Outcome.SuccessStatuses = *ext.successStatuses
		r.PublicResponse.Status = r.Outcome.SuccessStatuses[0]
	}
	if ext.errorStatuses != nil {
		r.Outcome.ErrorStatuses = *ext.errorStatuses
	}
	for _, status := range slices.Concat(r.Outcome.SuccessStatuses, r.Outcome.ErrorStatuses) {
		if op.Responses == nil || op.Responses.Value(fmt.Sprint(status)) == nil {
			c.Status = "unsupported"
			c.diagnose("INVALID_EXTENSION", "Missing declared response status.", "Document each direct response status.")
			return
		}
	}
	c.warn("Review the complete service body for every exposed success and error status.")
}
