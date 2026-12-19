package server

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func directFixture() contract.Route {
	r := fixtureBundle().APIs[0].Definition.Route(platform.UUID(), platform.UUID())
	r.ID = platform.UUID()
	r.RequestMode, r.ResponseMode = "passthrough", "passthrough"
	r.Method, r.UpstreamMethod = "POST", "POST"
	r.PublicRequest = contract.RequestSpec{Format: "json", BodyRequired: true}
	r.UpstreamRequest = contract.RequestSpec{Format: "json"}
	r.Outcome = contract.Outcome{SuccessStatuses: []int{200, 204, 205}, ErrorStatuses: []int{409}}
	return r
}

func TestDirectPublicContractAndImport(t *testing.T) {
	r := directFixture()
	api, err := r.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(publicDocument([]contract.PublicAPI{api}, "https://api.example.test"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths.Value(r.Path).Post
	if op.RequestBody == nil || op.Responses.Value("409") == nil || len(op.Responses.Value("205").Value.Content) != 0 || len(jsonSchema(op.Responses.Value("200").Value.Content).Value.Properties) > 0 {
		t.Fatal("invalid direct response documentation")
	}
	imported, err := analyzeAPIDocument(importInput{GroupID: r.GroupID, UpstreamID: r.UpstreamID, Format: "openapi", Document: string(raw)})
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %+v %v", imported, err)
	}
	proposal := imported[0].Route
	if proposal.RequestMode != r.RequestMode || proposal.ResponseMode != r.ResponseMode || !slices.Equal(proposal.Outcome.ErrorStatuses, r.Outcome.ErrorStatuses) || !slices.Equal(proposal.Outcome.SuccessStatuses, r.Outcome.SuccessStatuses) || contract.Validate(proposal) != nil {
		t.Fatalf("lost public processing semantics: %+v %v", proposal, contract.Validate(proposal))
	}
}

func TestDirectCandidateAndDisclosure(t *testing.T) {
	r := directFixture()
	summary, err := diffRoutes(nil, []contract.Route{r})
	if err != nil || len(summary.Added) != 1 || len(summary.Added[0].Warnings) == 0 {
		t.Fatalf("missing disclosure: %+v %v", summary, err)
	}
	old := r
	old.ResponseMode = "transform"
	old.Outcome = contract.Outcome{SuccessStatuses: []int{200}}
	summary, err = diffRoutes([]contract.Route{old}, []contract.Route{r})
	if err != nil || len(summary.Changed) != 1 || summary.Changed[0].Compatibility.Classification != contract.PublicBreaking {
		t.Fatalf("envelope change not breaking: %+v %v", summary, err)
	}
	raw := json.RawMessage(`{ "code": "OK", "secret-looking-key": 3.00 }`)
	sample := candidateSample{Input: draftTestInput{Body: raw}, ExpectedUpstream: &sampleUpstream{HasBody: true, Body: raw}, Fixture: candidateFixture{Status: 409, Body: raw}, Expected: sampleResponse{Status: 409, Code: "UPSTREAM_BUSINESS_ERROR", Data: raw}}
	if _, err := executeCandidateSample(r, sample); err != nil {
		t.Fatal(err)
	}
	if successfulSample(r, sample) || !slices.Contains(sampleScenarios(r, sample), "error/409/409/UPSTREAM_BUSINESS_ERROR") {
		t.Fatal("misclassified business error")
	}
	sample.Fixture = candidateFixture{Status: 204}
	sample.Expected = sampleResponse{Status: 204, Code: "OK", Data: json.RawMessage("null")}
	if _, err := executeCandidateSample(r, sample); err != nil {
		t.Fatal(err)
	}
	sample.Fixture.Body = raw
	if _, err := executeCandidateSample(r, sample); err == nil {
		t.Fatal("accepted 204 with a response body")
	}
}

func TestProcessingContractRequiresCurrentBundleAndModes(t *testing.T) {
	b := fixtureBundle()
	b.APIVersion = "sonaops.io/v7"
	if err := b.Validate(); err == nil {
		t.Fatal("obsolete bundle accepted")
	}
	b.APIVersion = contract.BundleVersion
	b.APIs[0].Definition.ResponseMode = ""
	if err := b.Validate(); err == nil {
		t.Fatal("missing mode accepted")
	}
}
