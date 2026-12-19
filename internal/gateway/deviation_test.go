package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoundedDeviation(t *testing.T) {
	for field, expected := range map[string]string{"query.user-value": "request_query", "body.secret[0]": "request_body", "unexpected-sensitive-value": "request_field"} {
		record := &callRecord{}
		respondInputError(httptest.NewRecorder(), record, &inputError{400, "INVALID_FIELD", "private", field})
		if got := record.deviation(); got != expected {
			t.Fatalf("unexpected category %q", got)
		}
		record.terminate(reasonBusinessRejected)
		if record.deviation() != "" {
			t.Fatal("business code collision")
		}
	}
	for format, expected := range map[string]string{"sse": "stream", "websocket": "response_message", "json": "response"} {
		record := &callRecord{responseFormat: format}
		record.terminate(reasonInvalidResponse)
		if got := record.deviation(); got != expected {
			t.Fatal(got)
		}
		record.terminate(reasonUpstreamTimeout)
		if record.deviation() != "" {
			t.Fatal("timeout is not proof of contract deviation")
		}
	}
}

func TestBodyDeviationRequiresValidatorEvidence(t *testing.T) {
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"secret":`))
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	_, err := readRequest(w, request, nil, false)
	if err == nil {
		t.Fatal("malformed JSON accepted")
	}
	record := &callRecord{}
	respondInputError(w, record, err)
	if record.deviation() != "request_body" || strings.Contains(w.Body.String(), "secret") {
		t.Fatal("expected bounded JSON deviation")
	}
	record = &callRecord{}
	respondInputError(httptest.NewRecorder(), record, &inputError{400, "INVALID_BODY", "reader failed", ""})
	if record.deviation() != "" {
		t.Fatal("reader failure is not a contract deviation")
	}
}
