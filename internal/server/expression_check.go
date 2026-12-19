package server

import (
	"net/http"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type expressionCheckInput struct {
	Expression contract.Expression `json:"expression"`
	Condition  bool                `json:"condition"`
}
type expressionCheckResult struct {
	References []contract.ExpressionReference `json:"references,omitempty"`
	Output     string                         `json:"output,omitempty"`
	Diagnostic string                         `json:"diagnostic,omitempty"`
}

func checkExpression(in expressionCheckInput) expressionCheckResult {
	output, refs, err := contract.InspectExpression(&in.Expression, in.Condition)
	if err != nil {
		return expressionCheckResult{Diagnostic: err.Error()}
	}
	return expressionCheckResult{Output: output, References: refs}
}

func (s *service) checkExpressionHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in expressionCheckInput
	if !decode(w, r, &in, 128<<10) {
		return
	}
	platform.JSON(w, 200, checkExpression(in))
}
