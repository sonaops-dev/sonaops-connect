package contract

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func modeFixture(request, response string) Route {
	r := snapshotFixture().Routes[0]
	r.RequestMode, r.ResponseMode = request, response
	r.Method, r.UpstreamMethod = "POST", "POST"
	schema := &Schema{Type: "object", Properties: map[string]Schema{"n": {Type: "integer"}}, Required: []string{"n"}}
	r.PublicRequest = RequestSpec{Format: "json", BodyRequired: true}
	r.UpstreamRequest = RequestSpec{Format: "json"}
	if request != "passthrough" {
		r.PublicRequest.Body = schema
	}
	if request == "transform" {
		r.UpstreamRequest = r.PublicRequest
		r.Bindings = []Binding{{Target: "body.n", Source: Source{Kind: "public", Ref: "body.n"}}}
	}
	if response != "passthrough" {
		r.PublicResponse.Schema = schema
	}
	if response == "transform" {
		r.PublicResponse.Mapping = &Projection{Properties: map[string]Projection{"n": {From: "n"}}}
	} else {
		r.Outcome = Outcome{SuccessStatuses: []int{200, 204, 205}, ErrorStatuses: []int{409}}
	}
	return r
}

func TestIndependentJSONModes(t *testing.T) {
	modes := []string{"passthrough", "validate", "transform"}
	raw := []byte(`{ "n" : 9007199254740993 }`)
	value, err := DecodeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range modes {
		for _, resp := range modes {
			t.Run(req+"/"+resp, func(t *testing.T) {
				r := modeFixture(req, resp)
				plan, err := Compile(r)
				if err != nil {
					t.Fatal(err)
				}
				in := RequestValues{HasBody: true, Body: value}
				if req != "transform" {
					in.JSONBytes = raw
				}
				built, err := plan.Build(in, Invocation{})
				if err != nil || !built.HasBody || !bytes.Equal(built.JSONBytes, in.JSONBytes) {
					t.Fatalf("request: %+v %v", built, err)
				}
				result := plan.Respond(200, value, true, nil)
				if !result.Successful() || result.Direct != (resp != "transform") {
					t.Fatalf("response: %+v", result)
				}
				if plan.DirectResponse() {
					for _, status := range []int{200, 409} {
						out := plan.RespondJSON(status, raw)
						if !out.Direct || out.Status != status || !bytes.Equal(out.JSONBytes, raw) {
							t.Fatalf("lost original bytes: %+v", out)
						}
					}
					for _, status := range []int{204, 205} {
						if !plan.RespondJSON(status, nil).Direct || plan.RespondJSON(status, raw).Direct {
							t.Error("invalid empty response handling")
						}
					}
					if plan.RespondJSON(401, raw).Direct || plan.RespondJSON(200, []byte("broken")).Direct {
						t.Error("released invalid or undeclared response")
					}
				}
			})
		}
	}
}

func TestDirectParameterContract(t *testing.T) {
	r := modeFixture("validate", "validate")
	r.Path, r.UpstreamPath = "/api/item/{id}", "/product/{id}"
	p := Parameter{Schema: Schema{Type: "string"}, Required: true}
	r.PublicRequest.Path = map[string]Parameter{"id": p}
	r.PublicRequest.Query = map[string]Parameter{"name": p}
	r.PublicRequest.Headers = map[string]Parameter{"X-Api-Param-Demo": p}
	plan, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	input := RequestValues{Path: map[string]string{"id": "42"}, Query: url.Values{"name": {"x"}}, Headers: http.Header{"X-Api-Param-Demo": {"ok"}, "Authorization": {"secret"}}, JSONBytes: []byte(`{"n":1}`), HasBody: true}
	built, err := plan.Build(input, Invocation{})
	if err != nil || built.Path["id"] != "42" || built.Query.Get("name") != "x" || built.Headers.Get("X-Api-Param-Demo") != "ok" || len(built.Headers) != 1 {
		t.Fatalf("parameter isolation: %+v %v", built, err)
	}
	for _, raw := range []string{`{"n":"1"}`, `{"n":1,"extra":2}`, `{"n":1,"n":2}`} {
		input.JSONBytes = []byte(raw)
		if _, err := plan.Build(input, Invocation{}); err == nil {
			t.Fatal("invalid request accepted", raw)
		}
		if plan.RespondJSON(409, input.JSONBytes).Direct {
			t.Fatal("invalid business error released", raw)
		}
	}
	input.JSONBytes = nil
	input.HasBody = false
	if _, err := plan.Build(input, Invocation{}); err == nil {
		t.Fatal("required body missing")
	}
}

func TestStrictModeRejections(t *testing.T) {
	for _, mutate := range []func(*Route){
		func(r *Route) { r.RequestMode = "" },
		func(r *Route) { r.ResponseMode = "" },
		func(r *Route) { r.RequestMode = "passthrough" },
		func(r *Route) { r.UpstreamRequest.Body = r.PublicRequest.Body },
		func(r *Route) { r.Bindings = []Binding{{Target: "body"}} },
		func(r *Route) { r.PublicRequest.Body.Default = json.RawMessage(`{}`) },
		func(r *Route) { r.PublicResponse.Mapping = &Projection{From: "n"} },
		func(r *Route) { r.Outcome.ErrorStatuses = []int{301} },
		func(r *Route) { r.Outcome.SuccessStatuses = []int{200, 206} },
	} {
		r := modeFixture("validate", "validate")
		mutate(&r)
		if _, err := Compile(r); err == nil {
			t.Fatal("invalid mode combination compiled")
		}
	}
}
