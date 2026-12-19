package contract

import (
	"encoding/json"
	"slices"
	"testing"
)

func streamFixture() Route {
	r := snapshotFixture().Routes[0]
	r.PublicResponse = ResponseSpec{Mode: "events", Format: "sse", Status: 200, Events: map[string]EventSpec{
		"delta": {From: "token", Schema: Schema{Type: "object", Properties: map[string]Schema{"text": {Type: "string"}}, Required: []string{"text"}}, Mapping: Projection{Properties: map[string]Projection{"text": {From: "content"}}}},
		"done":  {From: "finish", Schema: Schema{Type: "boolean"}, Mapping: Projection{From: "ok"}},
	}}
	r.StreamPolicy = &StreamPolicy{Kind: "finite", CompletionEvent: "done", Resume: "none", FirstEventTimeoutMS: 30000, IdleTimeoutMS: 45000, HeartbeatIntervalMS: 15000, MaxDurationMS: 300000, MaxEventBytes: 262144, MaxEvents: 10000, MaxBytes: 16777216}
	return r
}

func TestStreamContractProjectsAndCompletes(t *testing.T) {
	r := streamFixture()
	p, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	name, value, done, err := p.ProjectEvent("token", []byte(`{"content":"hello","secret":"hidden"}`), nil)
	if err != nil || name != "delta" || done {
		t.Fatal(name, value, done, err)
	}
	raw, _ := json.Marshal(value)
	if string(raw) != `{"text":"hello"}` {
		t.Fatal(string(raw))
	}
	_, _, done, err = p.ProjectEvent("finish", []byte(`{"ok":true}`), nil)
	if !done || err != nil {
		t.Fatal(done, err)
	}
	if _, _, _, err = p.ProjectEvent("unknown", []byte("{}"), nil); err == nil {
		t.Fatal("unknown event accepted")
	}
	r.StreamPolicy.Kind = "subscription"
	r.StreamPolicy.CompletionEvent = ""
	r.StreamPolicy.FirstEventTimeoutMS = 0
	if _, err := Compile(r); err != nil {
		t.Fatal(err)
	}
	r.StreamPolicy.FirstEventTimeoutMS = 100
	if _, err := Compile(r); err == nil {
		t.Fatal("subscription first-event deadline accepted")
	}
	projected, err := r.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(projected)
	if string(public) == "" {
		t.Fatal("empty public API")
	}
}

func TestStrictResponseModeAndStreamBounds(t *testing.T) {
	r := snapshotFixture().Routes[0]
	r.PublicResponse.Mode = ""
	if _, err := Compile(r); err == nil {
		t.Fatal("missing mode accepted")
	}
	r = streamFixture()
	r.PublicResponse.Mapping = &Projection{}
	if _, err := Compile(r); err == nil {
		t.Fatal("whole response mapping accepted")
	}
	r = streamFixture()
	r.StreamPolicy.MaxEventBytes = 1 << 21
	if _, err := Compile(r); err == nil {
		t.Fatal("unbounded event accepted")
	}
}

func TestSubscriptionHeartbeatStaysWithinProxyReadTimeout(t *testing.T) {
	r := streamFixture()
	r.StreamPolicy.Kind = "subscription"
	r.StreamPolicy.CompletionEvent = ""
	r.StreamPolicy.FirstEventTimeoutMS = 0
	r.StreamPolicy.IdleTimeoutMS = 300000
	r.StreamPolicy.HeartbeatIntervalMS = 30000
	plan, err := Compile(r)
	if err != nil {
		t.Fatalf("quiet subscription with timely local heartbeats rejected: %v", err)
	}
	if got := plan.StreamPolicy(); got.IdleTimeoutMS != 300000 || got.HeartbeatIntervalMS != 30000 {
		t.Fatalf("compiler changed explicit stream policy: %+v", got)
	}
	for _, heartbeat := range []int{30001, 100000} {
		r.StreamPolicy.HeartbeatIntervalMS = heartbeat
		if _, err := Compile(r); err == nil {
			t.Fatalf("heartbeat %d exceeding platform maximum accepted", heartbeat)
		}
	}
}

func TestSnapshotRequiresOneConfigurationPerUpstream(t *testing.T) {
	s := snapshotFixture()
	second := s.Upstreams[0]
	second.Revision = "second"
	second.Nodes = slices.Clone(second.Nodes)
	second.Nodes[0].Host = "second.example.invalid"
	s.Upstreams = append(s.Upstreams, second)
	if _, err := EncodeSnapshot(s); err == nil {
		t.Fatal("duplicate upstream identity accepted")
	}
	s.Upstreams = s.Upstreams[:1]
	s.Routes[0].UpstreamID = "00000000-0000-4000-8000-000000000004"
	if _, err := EncodeSnapshot(s); err == nil {
		t.Fatal("dangling upstream identity accepted")
	}
}

func TestStrictDocumentRejectsDuplicateKeys(t *testing.T) {
	var spec ResponseSpec
	if err := DecodeDocument([]byte(`{"mode":"single","mode":"events","format":"json","status":200}`), &spec); err == nil {
		t.Fatal("duplicate discriminator accepted")
	}
	if CompilerDigest() != CompilerDigest() || len(CompilerDigest()) != 71 {
		t.Fatal("unstable compiler identity")
	}
}

func TestGeneratedStreamErrorContract(t *testing.T) {
	r := streamFixture()
	r.StreamPolicy.ErrorEvent = "stream_error"
	if _, err := Compile(r); err != nil {
		t.Fatal(err)
	}
	public, err := r.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	schema := public.PublicResponse.Events["stream_error"].Schema
	if err := validateValue(schema, map[string]any{"code": "UPSTREAM_FAILED", "request_id": "request"}); err != nil {
		t.Fatal(err)
	}
	if err := validateValue(schema, map[string]any{"code": "UPSTREAM_FAILED", "request_id": "request", "secret": "hidden"}); err == nil {
		t.Fatal("undeclared error field accepted")
	}
	r.StreamPolicy.ErrorEvent = "delta"
	if _, err := Compile(r); err == nil {
		t.Fatal("error event collision accepted")
	}
}

func TestStreamHandshakeErrorsUseDeclaredMappings(t *testing.T) {
	r := streamFixture()
	r.Outcome.Errors = []ErrorRule{{UpstreamStatus: 429, Status: 503, Code: "MODEL_BUSY", Message: "Try later"}}
	p, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	if result := p.Respond(429, nil, false, nil); result.Status != 503 || result.Code != "MODEL_BUSY" {
		t.Fatalf("%+v", result)
	}
	if result := p.Respond(500, nil, false, nil); result.Status != 502 {
		t.Fatalf("%+v", result)
	}
	r.Outcome.Errors[0].UpstreamStatus = 200
	if _, err := Compile(r); err == nil {
		t.Fatal("whole successful stream error predicate accepted")
	}
}
