package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type PublicTaskOperation struct {
	Family                 string `json:"family"`
	Version                string `json:"version"`
	Role                   string `json:"role"`
	FileInput              string `json:"file_input,omitempty"`
	ResultMode             string `json:"result_mode"`
	RetryAfterSeconds      int    `json:"retry_after_seconds"`
	StatusRetentionSeconds int    `json:"status_retention_seconds"`
	ResultRetentionSeconds int    `json:"result_retention_seconds,omitempty"`
}

// TaskOperation declares an HTTP operation on an upstream-owned task.
type TaskOperation struct {
	Family                 string `json:"family"`
	Version                string `json:"version"`
	Role                   string `json:"role"`
	FileInput              string `json:"file_input,omitempty"`
	BasePath               string `json:"base_path"`
	ResultMode             string `json:"result_mode"`
	RetryAfterSeconds      int    `json:"retry_after_seconds"`
	StatusRetentionSeconds int    `json:"status_retention_seconds"`
	ResultRetentionSeconds int    `json:"result_retention_seconds,omitempty"`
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
	if !ResourceKey(t.Family) || !ResourceKey(t.Version) || t.RetryAfterSeconds < 1 || t.RetryAfterSeconds > 300 {
		return errors.New("invalid task family, version or polling interval")
	}
	if t.StatusRetentionSeconds <= 0 {
		return errors.New("task status retention must be positive")
	}
	if t.FileInput != "" && t.FileInput != TaskFileReference && t.FileInput != TaskFileRaw {
		return errors.New("invalid task file input mode")
	}
	switch t.ResultMode {
	case "none":
		if t.ResultRetentionSeconds != 0 {
			return errors.New("task result retention requires an inline or resource result")
		}
	case "inline", "resource":
		if t.ResultRetentionSeconds <= 0 {
			return errors.New("task result retention must be positive")
		}
		if t.ResultMode == "inline" && t.ResultRetentionSeconds > t.StatusRetentionSeconds {
			return errors.New("inline result retention cannot exceed status retention")
		}
	default:
		return errors.New("task result mode must be none, inline or resource")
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
	if method == http.MethodGet && (r.UpstreamMethod != http.MethodGet ||
		r.CallPolicy != nil && (r.CallPolicy.PublicSemantics != "safe" || r.CallPolicy.UpstreamSemantics != "safe")) {
		return errors.New("task retrieval operations require safe reads on both sides")
	}
	switch t.Role {
	case "events":
		if r.StreamPolicy == nil || r.StreamPolicy.Kind != "finite" || r.StreamPolicy.CompletionEvent != "done" {
			return errors.New("task events require a finite stream with done completion")
		}
		if len(r.PublicResponse.Events) != 2 {
			return errors.New("task stream requires exactly progress and done events")
		}
		for _, name := range []string{"progress", "done"} {
			event, ok := r.PublicResponse.Events[name]
			if !ok {
				return errors.New("task stream requires progress and done events")
			}
			if err := validateTaskSchema(&event.Schema, false); err != nil {
				return err
			}
		}
		return nil
	case "submit":
		if r.CallPolicy == nil ||
			r.CallPolicy.PublicSemantics != "idempotent" ||
			r.CallPolicy.UpstreamSemantics != "idempotent" ||
			r.CallPolicy.Idempotency == nil ||
			!r.CallPolicy.Idempotency.Required ||
			r.PublicResponse.Status != 202 {
			return errors.New("task submission requires durable idempotency and status 202")
		}
		if err := validateTaskFileSubmit(r); err != nil {
			return err
		}
		if recovery := r.CallPolicy.Idempotency; recovery.ResultPath != "" {
			_, expected := TaskPath(t.BasePath, "lookup")
			if recovery.ResultPath != expected {
				return errors.New("task submission recovery must use the declared task lookup path")
			}
			if recovery.RetentionSeconds > t.StatusRetentionSeconds {
				return errors.New("task status retention must cover the declared key recovery window")
			}
		}
	case "cancel":
		if r.CallPolicy == nil || r.CallPolicy.PublicSemantics != "idempotent" || r.CallPolicy.UpstreamSemantics != "idempotent" {
			return errors.New("task cancellation requires idempotent semantics on both sides")
		}
	case "result":
		if t.ResultMode != "resource" || r.PublicResponse.Mode != "single" ||
			(r.PublicResponse.Format != "json" && r.PublicResponse.Format != "raw") {
			return errors.New("task result requires resource mode and a single JSON or Raw response")
		}
		return nil
	}
	if r.PublicResponse.Format != "json" {
		return errors.New("task operation requires a JSON task representation")
	}
	return validateTaskSchema(r.PublicResponse.Schema, t.Role == "status" && t.ResultMode == "inline")
}

func validateTaskSchema(schema *Schema, inlineResult bool) error {
	if schema == nil || schema.Type != "object" {
		return errors.New("task operation requires a JSON task representation")
	}
	for _, name := range []string{"task_id", "state"} {
		field, ok := schema.Properties[name]
		if !ok || !slices.Contains(schema.Required, name) || field.Type != "string" || field.Nullable {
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
	if field, ok := schema.Properties["progress"]; ok {
		if slices.Contains(schema.Required, "progress") || field.Type != "integer" || field.Nullable ||
			field.Minimum == nil || field.Maximum == nil {
			return errors.New("task progress must be an optional integer bounded by 0 and 100")
		}
		minimum, minValid := rational(*field.Minimum)
		maximum, maxValid := rational(*field.Maximum)
		if !minValid || !maxValid || minimum.Sign() < 0 || maximum.Cmp(taskProgressMax) > 0 {
			return errors.New("task progress must be an optional integer bounded by 0 and 100")
		}
	}
	if _, ok := schema.Properties["result"]; ok != inlineResult || slices.Contains(schema.Required, "result") {
		return errors.New("inline task result must be declared as an optional status field")
	}
	return nil
}

var taskProgressMax, _ = rational(json.Number("100"))

type taskFamilyKey struct {
	family  string
	version string
}

func (t TaskOperation) familyKey() taskFamilyKey {
	return taskFamilyKey{t.Family, t.Version}
}

func taskRequiresLookup(submit Route) bool {
	return submit.CallPolicy != nil && submit.CallPolicy.Idempotency != nil && submit.CallPolicy.Idempotency.ResultPath != ""
}

// ValidateTaskFamilies runs against the complete desired release, including
// unchanged routes. It prevents publishing dangling or ambiguous relationships.
func ValidateTaskFamilies(routes []Route) error {
	return validateTaskFamilies(routes, true)
}

func validateTaskFamilies(routes []Route, requireComplete bool) error {
	families := map[taskFamilyKey]map[string]Route{}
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
		key := t.familyKey()
		if families[key] == nil {
			families[key] = map[string]Route{}
		}
		members := families[key]
		if _, exists := members[t.Role]; exists {
			return fmt.Errorf("task family %s@%s has duplicate %s operations", key.family, key.version, t.Role)
		}
		for _, peer := range members {
			a, b := *peer.Task, *t
			a.Role = ""
			b.Role = ""
			if a != b || peer.GroupID != r.GroupID || peer.UpstreamID != r.UpstreamID || peer.UpstreamRevision != r.UpstreamRevision {
				return fmt.Errorf("task family %s@%s: %s (%s@%s) conflicts with %s (%s@%s); publish the affected members together with consistent group, upstream revision, path, retention and polling settings", key.family, key.version, peer.Task.Role, peer.UpstreamID, peer.UpstreamRevision, t.Role, r.UpstreamID, r.UpstreamRevision)
			}
		}
		members[t.Role] = r
	}
	for key, members := range families {
		submit, hasSubmit := members["submit"]
		_, hasStatus := members["status"]
		_, hasLookup := members["lookup"]
		_, hasResult := members["result"]
		if requireComplete && (!hasSubmit || !hasStatus) {
			return fmt.Errorf("task family %s@%s requires submit and status", key.family, key.version)
		}
		if hasSubmit && hasLookup && !taskRequiresLookup(submit) {
			return fmt.Errorf("task family %s@%s has lookup without a declared recovery path", key.family, key.version)
		}
		if requireComplete && taskRequiresLookup(submit) && !hasLookup {
			return fmt.Errorf("task family %s@%s requires lookup for its recovery path", key.family, key.version)
		}
		if requireComplete && submit.Task.ResultMode == "resource" && !hasResult {
			return fmt.Errorf("task family %s@%s requires a result operation in resource mode", key.family, key.version)
		}
	}
	return nil
}

// TaskDependencies indexes the status and declared recovery API IDs required
// to submit a task. Use the complete validated release as input.
func TaskDependencies(routes []Route) map[string][]string {
	peers := map[taskFamilyKey]map[string]string{}
	for _, route := range routes {
		if route.Task == nil || route.Task.Role != "status" && route.Task.Role != "lookup" {
			continue
		}
		key := route.Task.familyKey()
		if peers[key] == nil {
			peers[key] = map[string]string{}
		}
		peers[key][route.Task.Role] = route.ID
	}
	required := map[string][]string{}
	for _, route := range routes {
		if route.Task == nil || route.Task.Role != "submit" {
			continue
		}
		members := peers[route.Task.familyKey()]
		ids := []string{members["status"]}
		if taskRequiresLookup(route) {
			ids = append(ids, members["lookup"])
		}
		required[route.ID] = ids
	}
	return required
}

// TaskHeaders derives links exclusively from validated local paths and IDs.
func TaskHeaders(t *TaskOperation, result Result, publicPath map[string]string) (http.Header, error) {
	headers := http.Header{}
	if t == nil || !result.Successful() || t.Role == "events" {
		return headers, nil
	}
	if t.Role == "result" {
		return headers, ValidateTaskIdentity(t, result.Data, publicPath)
	}
	id, state, err := validatedTaskRepresentation(t, result.Data, publicPath)
	if err != nil {
		return nil, err
	}
	headers.Set("Location", t.BasePath+"/"+url.PathEscape(id))
	headers.Set("Cache-Control", "no-store")
	if state == "queued" || state == "running" {
		headers.Set("Retry-After", strconv.Itoa(t.RetryAfterSeconds))
	}
	return headers, nil
}

func validatedTaskRepresentation(t *TaskOperation, value any, publicPath map[string]string) (string, string, error) {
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
	if progress, exists := data["progress"]; exists {
		number, ok := progress.(json.Number)
		if !ok {
			return "", "", errors.New("invalid task progress")
		}
		value, valid := rational(number)
		if !valid || !value.IsInt() || value.Sign() < 0 || value.Cmp(taskProgressMax) > 0 {
			return "", "", errors.New("invalid task progress")
		}
	}
	_, hasResult := data["result"]
	inlineSuccess := t.Role == "status" && t.ResultMode == "inline" && state == "succeeded"
	if hasResult && !inlineSuccess {
		return "", "", errors.New("task result is only available for succeeded inline status")
	}
	if inlineSuccess && !hasResult && t.ResultRetentionSeconds == t.StatusRetentionSeconds {
		return "", "", errors.New("succeeded inline status requires a result")
	}
	switch t.Role {
	case "status", "cancel", "events":
		if !Segment(publicPath["id"]) || publicPath["id"] != id {
			return "", "", errors.New("returned task_id does not match the public request path id")
		}
	case "lookup":
		if !ValidIdempotencyKey(publicPath["key"]) {
			return "", "", errors.New("task lookup requires a valid public request key")
		}
	}
	return id, state, nil
}

// ValidateTaskIdentity binds every visible representation to the original public
// path. A lookup key identifies a request, never a task ID.
func ValidateTaskIdentity(t *TaskOperation, value any, publicPath map[string]string) error {
	if t == nil {
		return nil
	}
	if t.Role == "result" {
		if data, ok := value.(map[string]any); ok {
			if visible, exists := data["task_id"]; exists {
				id, ok := visible.(string)
				if !ok || !Segment(id) || id != publicPath["id"] {
					return errors.New("returned task result task_id does not match the public request path id")
				}
			}
		}
		return nil
	}
	_, _, err := validatedTaskRepresentation(t, value, publicPath)
	return err
}
