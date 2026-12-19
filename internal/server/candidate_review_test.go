package server

import (
	"context"
	"encoding/json"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"testing"
)

// The lifecycle fixture is GET /orders with an empty request and an explicitly
// empty public data result. Keep this expected request/result independent of
// the implementation under test.
func reviewLifecyclePlan(t *testing.T, s *service, ctx context.Context, p apiChangePreview) string {
	t.Helper()
	for _, candidate := range p.Candidates {
		sample := candidateSample{CaseKey: "success", APIID: candidate.APIID, ExpectedUpstream: &sampleUpstream{}, Fixture: candidateFixture{Status: 200},
			Expected: sampleResponse{Status: 200, Code: "OK", Data: json.RawMessage("null")}}
		result, err := s.runCandidateSample(ctx, p.ID, sample)
		if err != nil || !result.Passed {
			t.Fatalf("candidate sample did not pass: %+v %v", result, err)
		}
	}
	review, err := s.reviewCandidates(ctx, p.ID, p.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return review.Revision
}
func TestCandidateSampleAssertsMappedRequestAndPublicResult(t *testing.T) {
	route := fixtureBundle().APIs[0].Definition.Route("00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002")
	in := candidateSample{ExpectedUpstream: &sampleUpstream{}, Fixture: candidateFixture{Status: 200}, Expected: sampleResponse{Status: 200, Code: "OK", Data: json.RawMessage("null")}}
	if _, err := executeCandidateSample(route, in); err != nil {
		t.Fatal(err)
	}
	in.Expected.Code = "WRONG"
	if _, err := executeCandidateSample(route, in); err == nil {
		t.Fatal("incorrect expected result accepted")
	}
	in.Expected.Code = "OK"
	in.ExpectedUpstream.Query = map[string][]string{"unexpected": {"value"}}
	if _, err := executeCandidateSample(route, in); err == nil {
		t.Fatal("incorrect expected upstream accepted")
	}
}

func TestCandidateSampleCanAssertRejectedPublicInput(t *testing.T) {
	route := fixtureBundle().APIs[0].Definition.Route("00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002")
	route.Method = "POST"
	route.UpstreamMethod = "POST"
	route.PublicRequest.Format = "json"
	route.UpstreamRequest.Format = "json"
	route.PublicRequest.Body = &contract.Schema{Type: "integer"}
	route.PublicRequest.BodyRequired = true
	route.UpstreamRequest.Body = &contract.Schema{Type: "integer"}
	route.UpstreamRequest.BodyRequired = true
	route.Bindings = []contract.Binding{{Target: "body", Source: contract.Source{Kind: "public", Ref: "body"}}}
	in := candidateSample{ExpectedValidation: &sampleValidation{Field: "body", Message: "required request body is missing"}}
	if actual, err := executeCandidateSample(route, in); err != nil || actual.Validation == nil {
		t.Fatalf("%+v %v", actual, err)
	}
	in.ExpectedValidation.Message = "wrong"
	if _, err := executeCandidateSample(route, in); err == nil {
		t.Fatal("incorrect validation assertion accepted")
	}
}
