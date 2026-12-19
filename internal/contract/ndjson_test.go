package contract

import (
	"encoding/json"
	"errors"
	"testing"
)

func ndjsonRoute() Route {
	return Route{
		Name: "Export", Method: "GET", Path: "/api/export", UpstreamMethod: "GET", UpstreamPath: "/export",
		RequestMode: "transform", ResponseMode: "transform",
		PublicRequest: RequestSpec{Format: "none"}, UpstreamRequest: RequestSpec{Format: "none"},
		PublicResponse: ResponseSpec{
			Mode: "records", Format: "ndjson", Status: 200,
			Schema:  &Schema{Type: "object", Properties: map[string]Schema{"type": {Type: "string"}}, Required: []string{"type"}},
			Mapping: &Projection{Properties: map[string]Projection{"type": {From: "kind"}}},
		},
		Outcome: Outcome{SuccessStatuses: []int{200}},
		StreamPolicy: &StreamPolicy{Kind: "finite", Resume: "none", Completion: "record", TerminalField: "type",
			TerminalValue: "done", IdleTimeoutMS: 1000, MaxDurationMS: 3000, MaxEventBytes: 1024, MaxEvents: 5, MaxBytes: 4096, EmitErrorRecord: true},
	}
}

func TestNDJSONCompileAndSharedSample(t *testing.T) {
	route := ndjsonRoute()
	plan, err := Compile(route)
	if err != nil || !plan.IsNDJSON() || !plan.IsStream() || plan.StreamMediaType() != NDJSONMediaType {
		t.Fatalf("NDJSON compilation: %v", err)
	}
	start := json.RawMessage(`{"kind":"entry","private":"secret"}`)
	done := json.RawMessage(`{"kind":"done"}`)
	records, err := plan.ProjectRecordSample([]json.RawMessage{start, done}, NewStreamEvaluationBudget(), nil, 4096)
	raw, _ := json.Marshal(records)
	if err != nil || string(raw) != `[{"type":"entry"},{"type":"done"}]` {
		t.Fatalf("mapped sample %s: %v", raw, err)
	}
	if _, err := plan.ProjectRecordSample([]json.RawMessage{start}, nil, nil, 4096); err == nil {
		t.Fatal("accepted incomplete sample")
	}
	if _, err := plan.ProjectRecordSample([]json.RawMessage{done, start}, nil, nil, 4096); err == nil {
		t.Fatal("accepted sample after terminal record")
	}
	if _, err := plan.ProjectRecordSample([]json.RawMessage{done}, nil, nil, 8); !errors.Is(err, ErrRecordByteBudget) {
		t.Fatalf("fixture byte limit: %v", err)
	}
	if _, _, err := plan.ProjectRecordWithBudget([]byte{'"', 0xff, '"'}, nil); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
	pub, err := route.PublicAPI()
	if err != nil || pub.StreamPolicy.Completion != "record" || pub.StreamPolicy.TerminalField != "type" ||
		!pub.StreamPolicy.EmitErrorRecord || pub.PublicResponse.Schema == nil {
		t.Fatalf("missing public NDJSON contract: %+v %v", pub, err)
	}
}

func TestNDJSONRejectsConflictingProtocolAndUnconfirmedWrites(t *testing.T) {
	for name, configure := range map[string]func(*Route){
		"writes require a terminal": func(r *Route) {
			r.Method, r.UpstreamMethod = "POST", "POST"
			r.StreamPolicy.Completion, r.StreamPolicy.TerminalField, r.StreamPolicy.TerminalValue = "eof", "", ""
		},
		"resume unsupported":              func(r *Route) { r.StreamPolicy.Resume = StreamResumeUpstream },
		"cursor retention unsupported":    func(r *Route) { r.StreamPolicy.CursorRetentionSeconds = 60 },
		"heartbeat unsupported":           func(r *Route) { r.StreamPolicy.HeartbeatIntervalMS = 100 },
		"required terminal discriminator": func(r *Route) { r.PublicResponse.Schema.Required = nil },
		"reserved public error shape": func(r *Route) {
			r.PublicResponse.Schema.Properties[NDJSONErrorField] = Schema{Type: "string"}
		},
		"no retry": func(r *Route) {
			r.CallPolicy = &CallPolicy{PublicSemantics: "safe", UpstreamSemantics: "safe",
				Retry: &RetryPolicy{MaxAttempts: 2, BackoffMS: 10, BudgetMS: 100}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			spec := ndjsonRoute()
			configure(&spec)
			if _, err := Compile(spec); err == nil {
				t.Fatal("overlapping or unsafe NDJSON contract accepted")
			}
		})
	}
	route := ndjsonRoute()
	route.StreamPolicy.Completion, route.StreamPolicy.TerminalField, route.StreamPolicy.TerminalValue = "eof", "", ""
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	records, err := plan.ProjectRecordSample([]json.RawMessage{}, nil, nil, 4096)
	if err != nil || len(records) != 0 {
		t.Fatalf("clean empty EOF stream: %v, %v", records, err)
	}
}
