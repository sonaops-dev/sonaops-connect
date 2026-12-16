package contract

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestExplicitEvaluationBudgetAccumulatesAndIsolatesInvocations(t *testing.T) {
	expression, err := compileExpression(&Expression{Code: "n+1", Inputs: map[string]ExpressionInput{"n": {Ref: "n", Schema: Schema{Type: "integer"}}}}, Schema{Type: "integer"})
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(string) (any, bool) { return json.Number("2"), true }
	measurement := NewEvaluationBudget(10000)
	if _, err = expression.evaluate(resolve, measurement); err != nil || measurement.Cost() == 0 {
		t.Fatal(measurement, err)
	}
	bounded := NewEvaluationBudget(measurement.Cost())
	if _, err = expression.evaluate(resolve, bounded); err != nil {
		t.Fatal(err)
	}
	if _, err = expression.evaluate(resolve, bounded); !errors.Is(err, ErrEvaluationBudget) {
		t.Fatal("cumulative budget reset", err)
	}
	independent := NewEvaluationBudget(measurement.Cost())
	if _, err = expression.evaluate(resolve, independent); err != nil {
		t.Fatal("independent invocation inherited exhaustion", err)
	}
}

func TestArrayProjectionsShareEvaluationBudget(t *testing.T) {
	schema := Schema{Type: "array", Items: &Schema{Type: "integer"}}
	projection, err := compileProjection(Projection{From: "items", Items: &Projection{Expression: &Expression{Code: "n+1", Inputs: map[string]ExpressionInput{"n": {Ref: "n", Schema: Schema{Type: "integer"}}}}}}, schema, true)
	if err != nil {
		t.Fatal(err)
	}
	source := map[string]any{"items": []any{map[string]any{"n": json.Number("1")}, map[string]any{"n": json.Number("2")}}}
	generous := NewEvaluationBudget(10000)
	nodes := 100
	if _, _, err = projection.apply(source, &nodes, generous); err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationBudget(generous.Cost() - 1)
	nodes = 100
	if _, _, err = projection.apply(source, &nodes, limited); !errors.Is(err, ErrEvaluationBudget) {
		t.Fatal("array items did not share aggregate budget", err)
	}
}
