package contract

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestTaskHeadersAreLocalAndStateAware(t *testing.T) {
	task := &TaskOperation{Family: "jobs", Role: "submit", BasePath: "/api/jobs", RetryAfterSeconds: 2}
	result := Result{Status: 202, Code: "OK", Data: map[string]any{"task_id": "a b", "state": "queued"}}
	headers, err := TaskHeaders(task, result, nil)
	if err != nil || headers.Get("Location") != "/api/jobs/a%20b" || headers.Get("Retry-After") != "2" {
		t.Fatalf("headers %v: %v", headers, err)
	}
	result.Data = map[string]any{"task_id": "//outside.invalid", "state": "queued"}
	if _, err := TaskHeaders(task, result, nil); err == nil {
		t.Fatal("unsafe identifier accepted")
	}
	result.Data = map[string]any{"task_id": "one", "state": "succeeded"}
	headers, err = TaskHeaders(task, result, nil)
	if err != nil || headers.Get("Retry-After") != "" {
		t.Fatal("terminal task must not be polled")
	}
	result.Data = map[string]any{"task_id": "one", "state": "private-state"}
	if _, err := TaskHeaders(task, result, nil); err == nil {
		t.Fatal("unknown task state accepted")
	}
}

func TestTaskIdentityRejectsMismatchesBeforeProducingLocation(t *testing.T) {
	for _, role := range []string{"status", "cancel", "events"} {
		task := &TaskOperation{Role: role, BasePath: "/api/jobs", RetryAfterSeconds: 1}
		data := map[string]any{"task_id": "other", "state": "running"}
		if err := ValidateTaskIdentity(task, data, map[string]string{"id": "requested"}); err == nil {
			t.Fatal(role)
		}
		if role != "events" {
			headers, err := TaskHeaders(task, Result{Status: 200, Code: "OK", Data: data}, map[string]string{"id": "requested"})
			if err == nil || headers.Get("Location") != "" {
				t.Fatal("mismatched link escaped")
			}
		}
		if err := ValidateTaskIdentity(task, data, map[string]string{"id": "other"}); err != nil {
			t.Fatal(err)
		}
	}
}

func taskRoute(role, version, mode string, recoverByKey bool) Route {
	base := "/api/" + version + "/jobs"
	method, path := TaskPath(base, role)
	schema := Schema{
		Type: "object", Required: []string{"task_id", "state"},
		Properties: map[string]Schema{"task_id": {Type: "string"}, "state": {Type: "string"}},
	}
	state := schema.Properties["state"]
	for _, value := range TaskStates {
		state.Enum = append(state.Enum, json.RawMessage(strconv.Quote(value)))
	}
	schema.Properties["state"] = state
	if mode == "inline" && role == "status" {
		schema.Properties["result"] = Schema{Type: "string"}
	}
	if role == "result" {
		schema = Schema{Type: "string"}
	}
	projection := Projection{}
	if schema.Type == "object" {
		projection.Properties = map[string]Projection{}
		for name := range schema.Properties {
			projection.Properties[name] = Projection{From: name}
		}
	} else {
		projection.From = "$"
	}
	out := Route{
		ID: version + "-" + role, Name: "Jobs " + role, UpstreamID: "jobs-upstream",
		GroupID: "jobs-group", Method: method, UpstreamMethod: method, Path: path, UpstreamPath: path,
		RequestMode: "transform", ResponseMode: "transform",
		PublicRequest: RequestSpec{Format: "none"}, UpstreamRequest: RequestSpec{Format: "none"},
		PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: http.StatusOK, Schema: &schema, Mapping: &projection},
		Outcome:        Outcome{SuccessStatuses: []int{http.StatusOK}},
		Task: &TaskOperation{
			Family: "jobs", Version: version, Role: role, BasePath: base, ResultMode: mode,
			RetryAfterSeconds: 2, StatusRetentionSeconds: 120,
		},
	}
	if mode != "none" {
		out.Task.ResultRetentionSeconds = 120
	}
	switch role {
	case "submit":
		out.CallPolicy = &CallPolicy{
			PublicSemantics: "idempotent", UpstreamSemantics: "idempotent",
			Idempotency: &IdempotencyPolicy{Required: true, RetentionSeconds: 120},
		}
		if recoverByKey {
			_, out.CallPolicy.Idempotency.ResultPath = TaskPath(base, "lookup")
		}
		body := &Schema{Type: "object"}
		out.PublicRequest = RequestSpec{Format: "json", Body: body}
		out.PublicResponse.Status = http.StatusAccepted
		out.Outcome.SuccessStatuses = []int{http.StatusAccepted}
	default:
		parameter := "id"
		if role == "lookup" {
			parameter = "key"
		}
		out.PublicRequest.Path = map[string]Parameter{parameter: {Required: true, Schema: Schema{Type: "string"}}}
		out.UpstreamRequest.Path = out.PublicRequest.Path
		out.Bindings = []Binding{{Target: "path." + parameter, Source: Source{Kind: "public", Ref: "path." + parameter}}}
	}
	return out
}

func TestTaskFamilyUsesDeclaredRolesAndPinsVersion(t *testing.T) {
	tests := []struct {
		name, mode string
		recovery   bool
		roles      []string
		rejected   string
	}{
		{"minimum", "none", false, []string{"submit", "status"}, ""},
		{"inline", "inline", false, []string{"submit", "status"}, ""},
		{"resource", "resource", true, []string{"submit", "status", "lookup", "result"}, ""},
		{"recovery requires lookup", "none", true, []string{"submit", "status"}, "requires lookup"},
		{"lookup requires recovery", "none", false, []string{"submit", "status", "lookup"}, "without a declared recovery path"},
		{"resource requires result", "resource", false, []string{"submit", "status"}, "requires a result operation"},
		{"inline has no resource", "inline", false, []string{"submit", "status", "result"}, "requires resource mode"},
		{"status required", "none", false, []string{"submit"}, "requires submit and status"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var routes []Route
			for _, role := range tc.roles {
				routes = append(routes, taskRoute(role, "v1", tc.mode, tc.recovery))
			}
			err := ValidateTaskFamilies(routes)
			if tc.rejected != "" {
				if err == nil || !strings.Contains(err.Error(), tc.rejected) {
					t.Fatalf("expected %q, got %v", tc.rejected, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, route := range routes {
				if _, err := Compile(route); err != nil {
					t.Fatalf("compile %s: %v", route.Task.Role, err)
				}
			}
		})
	}
	routes := []Route{
		taskRoute("submit", "v1", "none", true), taskRoute("status", "v1", "none", true), taskRoute("lookup", "v1", "none", true),
		taskRoute("submit", "v2", "none", false), taskRoute("status", "v2", "none", false),
	}
	if err := ValidateTaskFamilies(routes); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"v1-submit": {"v1-status", "v1-lookup"}, "v2-submit": {"v2-status"}}
	if got := TaskDependencies(routes); !reflect.DeepEqual(got, want) {
		t.Fatalf("task dependencies: got %v want %v", got, want)
	}
	for _, modify := range []func(*Route){
		func(row *Route) { row.Task.Version = "v3" },
		func(row *Route) { row.UpstreamID = "other" },
		func(row *Route) { row.GroupID = "other" },
		func(row *Route) { row.Task.StatusRetentionSeconds++ },
	} {
		candidate := append([]Route(nil), routes...)
		peer := *candidate[1].Task
		candidate[1].Task = &peer
		modify(&candidate[1])
		if err := ValidateTaskFamilies(candidate); err == nil {
			t.Fatal("accepted inconsistent task version or dependency")
		}
	}
}

func TestTaskRecoveryValidatesOriginalKeyAndWindow(t *testing.T) {
	submit := taskRoute("submit", "v1", "none", true)
	submit.CallPolicy.Idempotency.RetentionSeconds++
	if _, err := Compile(submit); err == nil {
		t.Fatal("accepted recovery window longer than status retention")
	}
	lookup := taskRoute("lookup", "v1", "none", true)
	plan, err := Compile(lookup)
	if err != nil {
		t.Fatal(err)
	}
	input := RequestValues{Path: map[string]string{"key": "invalid key"}}
	if _, err := plan.Build(input, Invocation{}); err == nil {
		t.Fatal("invalid key reached the upstream request")
	}
	input.Path["key"] = "original-key"
	out, err := plan.Build(input, Invocation{})
	if err != nil || out.Path["key"] != "original-key" {
		t.Fatalf("original key did not reach the upstream request: %v", err)
	}
	body := map[string]any{"task_id": "assigned-id", "state": "queued"}
	representation := plan.Respond(200, body, true, input.Path)
	headers, err := TaskHeaders(lookup.Task, representation, input.Path)
	if err != nil || headers.Get("Location") != "/api/v1/jobs/assigned-id" {
		t.Fatalf("task lookup must return the assigned ID: %v, %v", headers, err)
	}
}

func TestInlineTaskResultAndVisibleResultIdentity(t *testing.T) {
	route := taskRoute("status", "v1", "inline", false)
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	path := map[string]string{"id": "assigned-id"}
	body := map[string]any{"task_id": "assigned-id", "state": "succeeded", "result": "output"}
	if !plan.Respond(200, body, true, path).Successful() {
		t.Fatal("succeeded status must carry the inline result")
	}
	for _, state := range []string{"queued", "running", "failed", "cancelled"} {
		body["state"] = state
		if plan.Respond(200, body, true, path).Successful() {
			t.Fatalf("inline result leaked in %s state", state)
		}
	}
	delete(body, "result")
	if !plan.Respond(200, body, true, path).Successful() {
		t.Fatal("cancelled status without a result was rejected")
	}
	body["state"] = "succeeded"
	if plan.Respond(200, body, true, path).Successful() {
		t.Fatal("succeeded status omitted the result during its retention")
	}
	route.Task.ResultRetentionSeconds = 60
	plan, err = Compile(route)
	if err != nil || !plan.Respond(200, body, true, path).Successful() {
		t.Fatalf("status must outlive a shorter result window: %v", err)
	}
	result := taskRoute("result", "v1", "resource", false)
	if err := ValidateTaskIdentity(result.Task, map[string]any{"task_id": "different-id"}, path); err == nil {
		t.Fatal("resource result exposed another task ID")
	}
}
