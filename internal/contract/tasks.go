package contract

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
)

// TaskOperation declares a local HTTP task family, not a gateway-owned job.
type TaskOperation struct {
	Family            string `json:"family"`
	Role              string `json:"role"`
	BasePath          string `json:"base_path"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
}

type PublicTaskOperation struct {
	Family            string `json:"family"`
	Role              string `json:"role"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
}

var TaskStates = []string{"queued", "running", "succeeded", "failed", "cancelled"}

func TaskPath(base, role string) (string, string) {
	switch role {
	case "submit":
		return http.MethodPost, base
	case "status":
		return http.MethodGet, base + "/{id}"
	case "lookup":
		return http.MethodGet, base + "/requests/{key}/task"
	case "cancel":
		return http.MethodDelete, base + "/{id}"
	case "result":
		return http.MethodGet, base + "/{id}/result"
	case "events":
		return http.MethodGet, base + "/{id}/events"
	default:
		return "", ""
	}
}

func validateTask(r Route) error {
	t := r.Task
	if t == nil {
		return nil
	}
	if !ResourceKey(t.Family) || t.RetryAfterSeconds < 1 || t.RetryAfterSeconds > 300 {
		return errors.New("invalid task family or polling interval")
	}
	parts, err := pattern(t.BasePath)
	if err != nil || len(parts) < 2 || parts[0] != "api" || strings.ContainsAny(t.BasePath, "{}") {
		return errors.New("task base must be a literal public API path")
	}
	method, path := TaskPath(t.BasePath, t.Role)
	if method == "" || r.Method != method || r.Path != path {
		return errors.New("task operation does not match its declared family path")
	}
	if t.Role != "submit" && r.PublicRequest.Format != "none" {
		return errors.New("task reads and cancellation must not contain a body")
	}
	if t.Role == "events" {
		if r.StreamPolicy == nil || r.StreamPolicy.Kind != "finite" || r.StreamPolicy.CompletionEvent != "done" {
			return errors.New("task events require a finite stream with done completion")
		}
		for _, name := range []string{"progress", "done"} {
			event, ok := r.PublicResponse.Events[name]
			if !ok {
				return errors.New("task stream requires progress and done events")
			}
			if err := validateTaskSchema(&event.Schema); err != nil {
				return err
			}
		}
		return nil
	}
	if t.Role == "submit" && (r.CallPolicy == nil ||
		r.CallPolicy.PublicSemantics != "idempotent" ||
		r.CallPolicy.UpstreamSemantics != "idempotent" ||
		r.CallPolicy.Idempotency == nil ||
		!r.CallPolicy.Idempotency.Required ||
		r.CallPolicy.Idempotency.ResultPath != t.BasePath+"/requests/{key}/task" ||
		r.PublicResponse.Status != 202 || r.PublicRequest.Format != "json") {
		return errors.New("task submission requires JSON, durable idempotency, local recovery and status 202")
	}
	if t.Role == "cancel" && (r.CallPolicy == nil || r.CallPolicy.PublicSemantics != "idempotent" || r.CallPolicy.UpstreamSemantics != "idempotent") {
		return errors.New("task cancellation requires idempotent semantics on both sides")
	}
	if t.Role == "result" {
		return nil
	}
	if r.PublicResponse.Format != "json" {
		return errors.New("task operation requires a JSON task representation")
	}
	return validateTaskSchema(r.PublicResponse.Schema)
}

func validateTaskSchema(schema *Schema) error {
	if schema == nil || schema.Type != "object" {
		return errors.New("task operation requires a JSON task representation")
	}
	for _, name := range []string{"task_id", "state"} {
		field, ok := schema.Properties[name]
		required := false
		for _, n := range schema.Required {
			required = required || n == name
		}
		if !ok || !required || field.Type != "string" || field.Nullable {
			return errors.New("task_id and state must be required non-null strings")
		}
		if name == "state" {
			if len(field.Enum) != len(TaskStates) {
				return errors.New("task state must declare the five standard states")
			}
			for i, state := range TaskStates {
				if string(field.Enum[i]) != strconv.Quote(state) {
					return errors.New("task state enum must use standard lifecycle order")
				}
			}
		}
	}
	return nil
}

// ValidateTaskFamilies runs against the complete desired release, including
// unchanged routes. It prevents publishing dangling or ambiguous relationships.
func ValidateTaskFamilies(routes []Route) error {
	return validateTaskFamilies(routes, true)
}

func validateTaskFamilies(routes []Route, requireComplete bool) error {
	families := map[string]map[string]Route{}
	for _, r := range routes {
		if r.Task == nil {
			continue
		}
		resolved, err := ResolveRouteSchemas(r, r.SchemaCatalog)
		if err != nil {
			return err
		}
		r = resolved
		if err := validateTask(r); err != nil {
			return err
		}
		t := r.Task
		if families[t.Family] == nil {
			families[t.Family] = map[string]Route{}
		}
		members := families[t.Family]
		if _, exists := members[t.Role]; exists {
			return errors.New("duplicate task family role")
		}
		for _, peer := range members {
			a, b := *peer.Task, *t
			a.Role = ""
			b.Role = ""
			if !reflect.DeepEqual(a, b) || peer.UpstreamID != r.UpstreamID || peer.UpstreamRevision != r.UpstreamRevision {
				return fmt.Errorf("task family %s: %s (%s@%s) conflicts with %s (%s@%s); publish all affected family members with the same upstream revision, base path and polling contract", t.Family, peer.Task.Role, peer.UpstreamID, peer.UpstreamRevision, t.Role, r.UpstreamID, r.UpstreamRevision)
			}
		}
		members[t.Role] = r
	}
	if !requireComplete {
		return nil
	}
	for key, members := range families {
		for _, role := range []string{"submit", "status", "lookup", "cancel", "result"} {
			if _, ok := members[role]; !ok {
				return fmt.Errorf("task family %s is missing %s", key, role)
			}
		}
	}
	return nil
}

// TaskHeaders derives links exclusively from validated local paths and IDs.
func TaskHeaders(t *TaskOperation, result Result, publicPath map[string]string) (http.Header, error) {
	headers := http.Header{}
	if t == nil || result.Code != "OK" || t.Role == "result" || t.Role == "events" {
		return headers, nil
	}
	id, state, err := taskRepresentation(result.Data)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskIdentity(t, result.Data, publicPath); err != nil {
		return nil, err
	}
	headers.Set("Location", t.BasePath+"/"+url.PathEscape(id))
	headers.Set("Cache-Control", "no-store")
	if state == "queued" || state == "running" {
		headers.Set("Retry-After", strconv.Itoa(t.RetryAfterSeconds))
	}
	return headers, nil
}

func taskRepresentation(value any) (string, string, error) {
	data, ok := value.(map[string]any)
	if !ok {
		return "", "", errors.New("invalid task representation")
	}
	id, ok := data["task_id"].(string)
	if !ok || !Segment(id) {
		return "", "", errors.New("invalid task identifier")
	}
	state, ok := data["state"].(string)
	valid := false
	for _, allowed := range TaskStates {
		valid = valid || state == allowed
	}
	if !ok || !valid {
		return "", "", errors.New("invalid task state")
	}
	return id, state, nil
}

// ValidateTaskIdentity binds every visible representation to the original public
// path. Upstream path bindings may rename or transform IDs and are not trusted
// as the public identity. A lookup key identifies a request, never a task ID.
func ValidateTaskIdentity(t *TaskOperation, value any, publicPath map[string]string) error {
	if t == nil || t.Role == "result" {
		return nil
	}
	id, _, err := taskRepresentation(value)
	if err != nil {
		return err
	}
	switch t.Role {
	case "status", "cancel", "events":
		if !Segment(publicPath["id"]) || publicPath["id"] != id {
			return errors.New("returned task_id does not match the public request path id")
		}
	case "lookup":
		if !Segment(publicPath["key"]) {
			return errors.New("task lookup requires a valid public request key")
		}
	}
	return nil
}
