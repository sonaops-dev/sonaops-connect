package contract

import "testing"

func TestTaskHeadersAreLocalAndStateAware(t *testing.T) {
	task := &TaskOperation{Family: "jobs", Role: "submit", BasePath: "/api/jobs", RetryAfterSeconds: 2}
	result := Result{Status: 202, Code: "OK", Data: map[string]any{"task_id": "a b", "state": "queued"}}
	headers, err := TaskHeaders(task, result)
	if err != nil || headers.Get("Location") != "/api/jobs/a%20b" || headers.Get("Retry-After") != "2" {
		t.Fatalf("headers %v: %v", headers, err)
	}
	result.Data = map[string]any{"task_id": "//outside.invalid", "state": "queued"}
	if _, err := TaskHeaders(task, result); err == nil {
		t.Fatal("unsafe identifier accepted")
	}
	result.Data = map[string]any{"task_id": "one", "state": "succeeded"}
	headers, err = TaskHeaders(task, result)
	if err != nil || headers.Get("Retry-After") != "" {
		t.Fatal("terminal task must not be polled")
	}
	result.Data = map[string]any{"task_id": "one", "state": "private-state"}
	if _, err := TaskHeaders(task, result); err == nil {
		t.Fatal("unknown task state accepted")
	}
}
