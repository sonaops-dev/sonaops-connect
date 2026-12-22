package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type taskUploadRecorder struct {
	*httptest.ResponseRecorder
	interrupted atomic.Bool
}

func (w *taskUploadRecorder) SetReadDeadline(deadline time.Time) error {
	if !deadline.IsZero() && !deadline.After(time.Now()) {
		w.interrupted.Store(true)
	}
	return nil
}

func TestRawTaskChecksDigestAndStableFingerprintBeforeAcceptance(t *testing.T) {
	const (
		original = "--file\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\noriginal\r\n--file--\r\n"
		changed  = "--file\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\nchanged\r\n--file--\r\n"
	)
	contentDigest := func(value string) string {
		return contract.SHA256ContentDigest(sha256.Sum256([]byte(value)))
	}
	var mu sync.Mutex
	accepted := map[string]string{}
	calls := 0
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("Content-Digest") != contentDigest(string(raw)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Content-Type") != "multipart/form-data; boundary=file" {
			t.Error("multipart MIME parameters changed")
		}
		key, fingerprint := r.Header.Get("Idempotency-Key"), r.Header.Get("X-Sonaops-Request-Digest")
		if !strings.HasPrefix(fingerprint, "sha256:") || key == "" {
			t.Errorf("missing authenticated request fingerprint or key")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if previous := accepted[key]; previous != "" && previous != fingerprint {
			w.WriteHeader(http.StatusConflict)
			return
		}
		accepted[key] = fingerprint
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"imported","state":"queued"}`)
	}, false)
	item.spec.Task = &contract.TaskOperation{
		Family: "import", Version: "v1", Role: "submit", BasePath: item.spec.Path, ResultMode: "none",
		FileInput: contract.TaskFileRaw, RetryAfterSeconds: 2, StatusRetentionSeconds: 86400,
	}
	item.spec.CallPolicy = &contract.CallPolicy{
		PublicSemantics: "idempotent", ServiceSemantics: "idempotent",
		Idempotency: &contract.IdempotencyPolicy{Required: true, RetentionSeconds: 600},
	}
	states := []json.RawMessage{}
	for _, state := range contract.TaskStates {
		states = append(states, json.RawMessage(strconvQuote(state)))
	}
	item.spec.PublicResponse.Schema = &contract.Schema{Type: "object", Required: []string{"task_id", "state"},
		Properties: map[string]contract.Schema{"task_id": {Type: "string"}, "state": {Type: "string", Enum: states}}}
	item.spec.PublicResponse.Mapping = &contract.Projection{Properties: map[string]contract.Projection{
		"task_id": {From: "task_id"}, "state": {From: "state"},
	}}
	item.spec.PublicResponse.Status = 202
	item.spec.Outcome.SuccessStatuses = []int{202}
	item.spec.Outcome.Errors = append(item.spec.Outcome.Errors, contract.ErrorRule{
		ServiceStatus: 409, Status: 409, Code: "TASK_CONFLICT", Message: "Different request for the same key",
	})
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	sample := testInput{
		Raw:     &contract.RawSample{ContentType: "application/pdf", Base64: "cGRm"},
		Headers: http.Header{"Content-Digest": []string{contentDigest("different body")}},
	}
	values, inputErr := sample.values(item.spec.PublicRequest, true)
	if inputErr != nil {
		t.Fatal(inputErr)
	}
	if _, err := item.plan.Build(values, contract.Invocation{}); err == nil {
		t.Fatal("simulation accepted an incorrect sample digest")
	}

	run := func(t *testing.T, payload, digest, key string, length int64) (*httptest.ResponseRecorder, callRecord) {
		t.Helper()
		recorder := &taskUploadRecorder{ResponseRecorder: httptest.NewRecorder()}
		request := httptest.NewRequest("POST", item.spec.Path, strings.NewReader(payload))
		request.ContentLength = length
		request.Header.Set("Content-Type", "multipart/form-data; boundary=file")
		request.Header.Set("Idempotency-Key", key)
		if digest != "" {
			request.Header.Set("Content-Digest", digest)
		}
		input, invalid := readAPIRequest(recorder, request, nil, item)
		if invalid != nil {
			t.Fatal(invalid)
		}
		var record callRecord
		mapped, err := item.plan.Build(input, contract.Invocation{})
		if err != nil {
			respondInputError(recorder, &record, mappingError(err))
			return recorder.ResponseRecorder, record
		}
		if err := bindIdempotency(request, item, input, &mapped); err != nil {
			t.Fatal(err)
		}
		request, finish := beginTransfer(recorder, request, item, &mapped, nil, nil)
		defer func() {
			finish()
			if (record.code == "CONTENT_DIGEST_MISMATCH" || recorder.Code == 202) && recorder.interrupted.Load() {
				t.Error("completed upload interrupted the HTTP connection's reader")
			}
		}()
		if err := requireRawByte(request, item, mapped); err != nil {
			t.Fatal(err)
		}
		item.sendTransfer(recorder, request, &record, mapped, "trusted")
		record.settle()
		return recorder.ResponseRecorder, record
	}
	for _, test := range []struct {
		name, payload, digest, key string
		length                     int64
		status                     int
		code                       string
	}{
		{"missing digest", original, "", "missing-key", -1, 400, "INVALID_FIELD"},
		{"wrong chunked digest", original, contentDigest(changed), "wrong-chunked-key", -1, 400, "CONTENT_DIGEST_MISMATCH"},
		{"wrong fixed digest", original, contentDigest(changed), "wrong-fixed-key", int64(len(original)), 400, "CONTENT_DIGEST_MISMATCH"},
		{"valid fixed", original, contentDigest(original), "known-task-key", int64(len(original)), 202, "OK"},
		{"same key with same bytes", original, contentDigest(original), "known-task-key", -1, 202, "OK"},
		{"same key with different bytes", changed, contentDigest(changed), "known-task-key", -1, 409, "TASK_CONFLICT"},
		{"truncated fixed body", original[:len(original)-1], contentDigest(original), "truncated-key", int64(len(original)), 504, "OUTCOME_UNKNOWN"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response, record := run(t, test.payload, test.digest, test.key, test.length)
			if response.Code != test.status || record.code != test.code {
				t.Fatalf("HTTP %d, audit %s, response %s", response.Code, record.code, response.Body)
			}
			if test.status != 202 && response.Header().Get("Location") != "" {
				t.Fatal("failed upload exposed a task Location")
			}
			if test.code == "CONTENT_DIGEST_MISMATCH" && (record.execution.writeUnknown || record.execution.service != circuitIgnore) {
				t.Fatalf("digest rejection affected write certainty or service health: %+v", record.execution)
			}
		})
	}
	mu.Lock()
	defer mu.Unlock()
	if len(accepted) != 1 || accepted["known-task-key"] == "" || calls > 6 {
		t.Fatalf("accepted=%v calls=%d", accepted, calls)
	}
}
