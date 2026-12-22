package contract

import (
	"bytes"
	"encoding/base64"
	"io"
	"testing"
)

func rawFixture() Route {
	r := snapshotFixture().Routes[0]
	r.Path, r.ServicePath = "/api/v1/files", "/files"
	r.Method, r.ServiceMethod = "POST", "POST"
	r.RequestMode, r.ResponseMode = "passthrough", "passthrough"
	r.PublicRequest = RequestSpec{Format: "raw", BodyRequired: true, Raw: &RawBodySpec{MediaTypes: []string{"multipart/form-data", "application/pdf"}, MaxBytes: 1024}}
	r.ServiceRequest = r.PublicRequest
	r.Bindings = nil
	r.PublicResponse = ResponseSpec{Mode: "single", Format: "raw", Status: 200, Raw: &RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 1024}}
	r.Outcome = Outcome{SuccessStatuses: []int{200}}
	r.TransferPolicy = &TransferPolicy{MaxDurationMS: 30000, IdleTimeoutMS: 5000, WriteTimeoutMS: 5000}
	return r
}

func TestRawContractsKeepOpaqueBytesOutsideExpressions(t *testing.T) {
	r := rawFixture()
	plan, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("%PDF-1.7\nopaque\x00bytes")
	built, err := plan.Build(RequestValues{Raw: &RawPayload{Reader: io.NopCloser(bytes.NewReader(body)), ContentType: "application/pdf", Length: int64(len(body))}}, Invocation{})
	if err != nil || built.Raw == nil || built.HasBody {
		t.Fatal("raw request entered JSON mapping", err)
	}
	sample := RawSample{ContentType: "application/pdf", Base64: base64.StdEncoding.EncodeToString(body)}
	result, err := plan.RawSampleResult(200, &sample)
	if err != nil || result.Data != SummarizeRaw(sample.ContentType, body) {
		t.Fatal(result, err)
	}
	r.Bindings = []Binding{{Target: "body.private", Source: Source{Kind: "public", Ref: "body.private"}}}
	if _, err := Compile(r); err == nil {
		t.Fatal("raw bytes were available as fields")
	}
}

func TestRawContractsRejectAmbiguousOrUnboundedDefinitions(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Route)
	}{
		{"missing limits", func(r *Route) { r.PublicRequest.Raw = nil }},
		{"wildcard media", func(r *Route) { r.PublicResponse.Raw.MediaTypes = []string{"*/*"} }},
		{"JSON projection", func(r *Route) {
			r.PublicResponse.Schema = &Schema{Type: "string"}
			r.PublicResponse.Mapping = &Projection{}
		}},
		{"unmatched sides", func(r *Route) { r.ServiceRequest = RequestSpec{Format: "none"} }},
		{"no lifetime", func(r *Route) { r.TransferPolicy = nil }},
		{"JSON digest", func(r *Route) {
			r.CallPolicy = &CallPolicy{PublicSemantics: "idempotent", ServiceSemantics: "idempotent", Idempotency: &IdempotencyPolicy{Required: true, RetentionSeconds: 60, ResultPath: "/api/v1/result/{key}"}}
		}},
		{"business condition", func(r *Route) { r.Outcome.Success = &Predicate{Path: "private", Equals: []byte("true")} }},
		{"unused raw", func(r *Route) { r.PublicResponse.Format = "json" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := rawFixture()
			c.change(&r)
			if _, err := Compile(r); err == nil {
				t.Fatal("invalid raw contract accepted")
			}
		})
	}
}

func TestRawSamplesEnforceEncodingMediaAndBytes(t *testing.T) {
	spec := &RawBodySpec{MediaTypes: []string{"application/pdf", "multipart/form-data"}, MaxBytes: 4}
	for _, sample := range []RawSample{
		{ContentType: "application/pdf", Base64: base64.StdEncoding.EncodeToString([]byte("12345"))},
		{ContentType: "text/html", Base64: "MTIz"},
		{ContentType: "multipart/form-data", Base64: "MTIz"},
		{ContentType: "application/pdf", Base64: "MTIz\n"},
	} {
		if _, err := sample.Decode(spec); err == nil {
			t.Fatal("invalid raw sample accepted", sample.ContentType)
		}
	}
}

func TestRequiredRawSamplesRejectKnownEmptyBodies(t *testing.T) {
	plan, err := Compile(rawFixture())
	if err != nil {
		t.Fatal(err)
	}
	input := RequestValues{Raw: &RawPayload{Reader: io.NopCloser(bytes.NewReader(nil)), ContentType: "application/pdf", Length: 0}}
	if _, err := plan.Build(input, Invocation{}); err == nil {
		t.Fatal("required empty raw sample accepted while runtime rejects it")
	}
}
