package server

import (
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestCoverageScenarios(t *testing.T) {
	r := fixtureBundle().APIs[0].Definition.Route("g", "u")
	r.Outcome.Errors = []contract.ErrorRule{{UpstreamStatus: 404, Status: 422, Code: "MISSING"}}
	in := candidateSample{Fixture: candidateFixture{Status: 404}, Expected: sampleResponse{Status: 422, Code: "MISSING"}}
	if !slices.Equal(sampleScenarios(r, in), []string{"error/404/422/MISSING"}) {
		t.Fatal(sampleScenarios(r, in))
	}
	in.Fixture.Status = 400
	if len(sampleScenarios(r, in)) != 0 {
		t.Fatal("unmatched mapping counted")
	}
	in.ExpectedValidation = &sampleValidation{Field: "body", Message: "required"}
	if !slices.Equal(sampleScenarios(r, in), []string{"validation"}) {
		t.Fatal("validation mistaken for upstream request")
	}
}
