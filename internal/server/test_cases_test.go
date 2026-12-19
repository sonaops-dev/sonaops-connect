package server

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestStrictCandidateWire(t *testing.T) {
	valid := `{"api_id":"test","case_key":"missing-field","source":{"kind":"inline","definition":{"input":{},"expectation":{"kind":"validation_error","validation":{"field":"body","message":"required"}}}}}`
	var s service
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{valid, true},
		{`{"input":{},"expected_upstream":{}}`, false},
		{`{"case_key":"a","case_key":"b"}`, false},
		{`{"case_key":"a","source":{"kind":"inline","revision":"x","definition":{}}}`, false},
		{`{"case_key":"a","source":{"kind":"inline","definition":{"input":{"query":{"id":"one"}}}}}`, false},
		{`{"case_key":"a","source":{"kind":"inline","definition":{"input":{},"fixture":{"status":200},"expectation":{"kind":"validation_error","validation":{"field":"body","message":"bad"}}}}}`, false},
	} {
		var in caseRequest
		err := contract.DecodeDocument([]byte(tc.raw), &in)
		if err == nil {
			_, err = s.resolveCase(context.Background(), in)
		}
		if (err == nil) != tc.valid {
			t.Fatalf("unexpected result for %s: %v", tc.raw, err)
		}
	}
}

func TestSavedCaseCredentialsAndRaw(t *testing.T) {
	for _, raw := range []string{`{"password":"sensitive"}`, `{"a":[{"Authorization":"secret"}]}`, `{"note":"Bearer token"}`, `{"cookie":"session"}`} {
		d := caseDefinition{Input: &caseInput{Body: json.RawMessage(raw)}}
		if err := validateStoredCase(d); err == nil {
			t.Fatal("persisted sensitive fixture")
		}
	}
	if err := validateStoredCase(caseDefinition{Input: &caseInput{Raw: &contract.RawSample{}}}); err == nil {
		t.Fatal("saved raw file")
	}
}

func TestCaseDifferencePaths(t *testing.T) {
	want := map[string]any{"a/b": []any{1, nil}, "gone": nil}
	got := map[string]any{"a/b": []any{2, nil}, "new": true}
	if paths := mismatchPaths("/response", want, got); !slices.Equal(paths, []string{"/response/a~1b/0", "/response/gone", "/response/new"}) {
		t.Fatal(paths)
	}
}

func TestDatasetSubstitution(t *testing.T) {
	d := caseDefinition{Input: &caseInput{Path: map[string]string{"id": "{{id}}"}, Body: json.RawMessage(`{"amount":"{{num}}"}`)}, Expectation: caseExpectation{Kind: "validation_error", Validation: &sampleValidation{Field: "body", Message: "required"}}}
	row := caseParameters{Key: "a", Values: map[string]json.RawMessage{"id": json.RawMessage(`"{{num}}"`), "num": json.RawMessage(`9007199254740993`)}}
	d.Dataset = []caseParameters{row}
	samples, err := d.samples("api", "ok")
	if err != nil || samples[0].Input.Path["id"] != "{{num}}" || string(samples[0].Input.Body) != `{"amount":9007199254740993}` {
		t.Fatalf("type or precision lost: %+v %v", samples, err)
	}
	for _, rows := range [][]caseParameters{{}, {row, row}, {{Key: "bad", Values: map[string]json.RawMessage{"id": []byte(`"x"`)}}}} {
		d.Dataset = rows
		if _, err = d.samples("api", "ok"); err == nil {
			t.Fatalf("accepted %+v", rows)
		}
	}
}
