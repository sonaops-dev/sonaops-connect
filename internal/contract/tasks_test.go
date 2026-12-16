package contract

import "testing"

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
