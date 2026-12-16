package contract

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestExpressionTypedAliasesAndIsolation(t *testing.T) {
	spec := &Expression{Code: "names.filter(x, x != 'private')", Inputs: map[string]ExpressionInput{"names": {Ref: "names", Schema: Schema{Type: "array", Items: &Schema{Type: "string"}}}}}
	target := Schema{Type: "array", Items: &Schema{Type: "string"}}
	plan, err := compileExpression(spec, target)
	if err != nil {
		t.Fatal(err)
	}
	value, err := plan.evaluate(func(ref string) (any, bool) { return []any{"public", "private"}, true })
	if err != nil || len(value.([]any)) != 1 || value.([]any)[0] != "public" {
		t.Fatalf("%#v %v", value, err)
	}
	spec.Code = "undeclared.secret"
	if _, err := compileExpression(spec, target); err == nil {
		t.Fatal("undeclared variable accepted")
	}
	spec.Code = "names.size()"
	if _, err := compileExpression(spec, target); err == nil {
		t.Fatal("incompatible output accepted")
	}
}
func TestExpressionRequestBindingAndOutput(t *testing.T) {
	route := snapshotFixture().Routes[0]
	route.Method = "POST"
	route.UpstreamMethod = "POST"
	body := &Schema{Type: "object", Properties: map[string]Schema{"a": {Type: "integer"}, "b": {Type: "integer"}}, Required: []string{"a", "b"}}
	route.PublicRequest = RequestSpec{Format: "json", Body: body, BodyRequired: true}
	route.UpstreamRequest = RequestSpec{Format: "json", Body: &Schema{Type: "object", Properties: map[string]Schema{"sum": {Type: "integer"}}, Required: []string{"sum"}}, BodyRequired: true}
	expr := &Expression{Code: "a+b", Inputs: map[string]ExpressionInput{"a": {Ref: "body.a", Schema: Schema{Type: "integer"}}, "b": {Ref: "body.b", Schema: Schema{Type: "integer"}}}}
	route.Bindings = []Binding{{Target: "body.sum", Source: Source{Kind: "expression", Expression: expr}}}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	input := RequestValues{HasBody: true, Body: map[string]any{"a": json.Number("2"), "b": json.Number("3")}}
	built, err := plan.Build(input, Invocation{})
	if err != nil || built.Body.(map[string]any)["sum"] != json.Number("5") {
		t.Fatalf("%#v %v", built, err)
	}
	if _, err := plan.BuildWithBudget(input, Invocation{}, NewEvaluationBudget(0)); !errors.Is(err, ErrEvaluationBudget) {
		t.Fatalf("request binding lost its budget error: %v", err)
	}
	expr.Inputs["a"] = ExpressionInput{Ref: "body.secret", Schema: Schema{Type: "integer"}}
	if _, err := Compile(route); err == nil {
		t.Fatal("unlisted input accepted")
	}
}
func TestExpressionPredicateFailureCannotBecomeSuccess(t *testing.T) {
	route := snapshotFixture().Routes[0]
	route.Outcome.Success = &Predicate{Expression: &Expression{Code: "n > 0", Inputs: map[string]ExpressionInput{"n": {Ref: "number", Schema: Schema{Type: "integer"}}}}}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	if r := plan.Respond(200, map[string]any{"number": "wrong"}, true, nil); r.Status != 502 {
		t.Fatalf("%#v", r)
	}
	if r := plan.Respond(200, map[string]any{"number": json.Number("1")}, true, nil); r.Status != 200 {
		t.Fatalf("%#v", r)
	}
	route.Outcome.Success = nil
	route.PublicResponse.Schema = &Schema{Type: "string"}
	route.PublicResponse.Mapping = &Projection{Expression: &Expression{Code: "name + '!'", Inputs: map[string]ExpressionInput{"name": {Ref: "public_name", Schema: Schema{Type: "string"}}}}}
	plan, err = Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	if r := plan.Respond(200, map[string]any{"public_name": "Alice", "secret": "hidden"}, true, nil); r.Data != "Alice!" {
		t.Fatalf("%#v", r)
	}
}
func TestExpressionObjectProjectionPrunesUnknownFields(t *testing.T) {
	spec := &Expression{Code: "items.map(x,x.name)", Inputs: map[string]ExpressionInput{"items": {Ref: "items", Schema: Schema{Type: "array", Items: &Schema{Type: "object", Properties: map[string]Schema{"name": {Type: "string"}}}}}}}
	target := Schema{Type: "array", Items: &Schema{Type: "string"}}
	plan, err := compileExpression(spec, target)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(string) (any, bool) { return []any{map[string]any{"name": "Alice", "secret": "value"}}, true }
	if _, err := plan.evaluate(resolve); err != nil {
		t.Fatal(err)
	}
	spec.Code = "items.map(x,x.secret)"
	plan, err = compileExpression(spec, target)
	if err == nil {
		if _, err = plan.evaluate(resolve); err == nil {
			t.Fatal("secret escaped allowlist")
		}
	}
}
func TestExpressionRejectsCostAndInvalidRuntimeTypes(t *testing.T) {
	spec := &Expression{Code: "xs.map(x, xs.map(y, x + y)).size()", Inputs: map[string]ExpressionInput{"xs": {Ref: "xs", Schema: Schema{Type: "array", Items: &Schema{Type: "integer"}}}}}
	p, err := compileExpression(spec, Schema{Type: "integer"})
	if err != nil {
		t.Fatal(err)
	}
	list := make([]any, 256)
	for i := range list {
		list[i] = json.Number("1")
	}
	if _, err := p.evaluate(func(string) (any, bool) { return list, true }); !errors.Is(err, ErrEvaluationBudget) {
		t.Fatalf("cost limit returned wrong error: %v", err)
	}
	spec.Code = "xs[0]"
	p, err = compileExpression(spec, Schema{Type: "integer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.evaluate(func(string) (any, bool) { return []any{true}, true }); err == nil {
		t.Fatal("invalid input type accepted")
	}
}
func TestExpressionHeterogeneousObjectsAreStaticallyChecked(t *testing.T) {
	item := Schema{Type: "object", Properties: map[string]Schema{"name": {Type: "string"}, "visible": {Type: "boolean"}}}
	spec := &Expression{Code: "items.filter(x,x.visible).map(x,x.name)", Inputs: map[string]ExpressionInput{"items": {Ref: "items", Schema: Schema{Type: "array", Items: &item}}}}
	p, err := compileExpression(spec, Schema{Type: "array", Items: &Schema{Type: "string"}})
	if err != nil {
		t.Fatal(err)
	}
	value, err := p.evaluate(func(string) (any, bool) {
		return []any{map[string]any{"visible": true, "name": "Alice", "secret": "hidden"}, map[string]any{"visible": false, "name": "Bob"}}, true
	})
	if err != nil || len(value.([]any)) != 1 || value.([]any)[0] != "Alice" {
		t.Fatal(value, err)
	}
	spec.Code = "items.map(x,x.secret)"
	if _, err := compileExpression(spec, Schema{Type: "array", Items: &Schema{Type: "string"}}); err == nil {
		t.Fatal("unknown object property accepted at compile time")
	}
}
