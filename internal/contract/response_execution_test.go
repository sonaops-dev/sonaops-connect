package contract

import (
	"errors"
	"strings"
	"testing"
)

func TestResponseContractReservesSuccessfulPublicCodes(t *testing.T) {
	for _, code := range []string{"OK", "STREAM_CLOSED"} {
		t.Run(code, func(t *testing.T) {
			route := snapshotFixture().Routes[0]
			route.Outcome.Errors = []ErrorRule{{UpstreamStatus: 400, Status: 422, Code: code, Message: "Rejected"}}
			_, err := Compile(route)
			if err == nil || !strings.Contains(err.Error(), "reserved for success") {
				t.Fatalf("reserved success code accepted: %v", err)
			}
		})
	}
}

func TestResponseContractDistinguishesMappedRejectionFromFailure(t *testing.T) {
	route := snapshotFixture().Routes[0]
	route.Outcome.Errors = []ErrorRule{{UpstreamStatus: 422, Status: 502, Code: "UPSTREAM_RESPONSE_INVALID", Message: "Business rule"}}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	mapped := plan.Respond(422, nil, false, nil)
	invalid := plan.Respond(404, nil, false, nil)
	if mapped.Status != invalid.Status || mapped.Code != invalid.Code || mapped.Successful() || invalid.Successful() ||
		mapped.ResponseError() != nil || !errors.Is(invalid.ResponseError(), ErrInvalidUpstreamResponse) {
		t.Fatalf("mapped rejection %#v and contract failure %#v", mapped, invalid)
	}
}

func TestResponseContractPreservesEvaluationBudgetErrors(t *testing.T) {
	predicate := &Predicate{Expression: &Expression{Code: "valid", Inputs: map[string]ExpressionInput{
		"valid": {Ref: "valid", Schema: Schema{Type: "boolean"}},
	}}}
	for _, test := range []struct {
		name      string
		status    int
		configure func(*Route)
	}{
		{"success predicate", 200, func(route *Route) { route.Outcome.Success = predicate }},
		{"error predicate", 422, func(route *Route) {
			route.Outcome.Errors = []ErrorRule{{UpstreamStatus: 422, Status: 422, Code: "BUSINESS_REJECTED", Message: "Rejected", Business: predicate}}
		}},
		{"response projection", 200, func(route *Route) {
			route.PublicResponse.Schema = &Schema{Type: "boolean"}
			route.PublicResponse.Mapping = &Projection{Expression: predicate.Expression}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			route := snapshotFixture().Routes[0]
			test.configure(&route)
			plan, err := Compile(route)
			if err != nil {
				t.Fatal(err)
			}
			result := plan.RespondWithBudget(test.status, map[string]any{"valid": true}, true, NewEvaluationBudget(0), nil)
			if result.Successful() || !errors.Is(result.ResponseError(), ErrEvaluationBudget) || result.Status != 503 || result.Code != "EVALUATION_BUDGET_EXCEEDED" {
				t.Fatalf("wrong result for exhausted evaluation: %#v", result)
			}
		})
	}
}
