package contract

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/interpreter"
)

const ExpressionCostLimit uint64 = 10000
const ExpressionMaxBytes = 4096

type ExpressionInput struct {
	Ref    string `json:"ref"`
	Schema Schema `json:"schema"`
}
type Expression struct {
	Code   string                     `json:"code"`
	Inputs map[string]ExpressionInput `json:"inputs"`
}
type expressionPlan struct {
	program cel.Program
	inputs  map[string]ExpressionInput
	target  Schema
}

type expressionProvider struct {
	*types.Registry
	schemas map[string]Schema
}

func (p *expressionProvider) schemaType(s Schema) (*cel.Type, error) {
	if s.Nullable {
		return nil, errors.New("expression inputs must have non-null types")
	}
	switch s.Type {
	case "string":
		return cel.StringType, nil
	case "integer":
		return cel.IntType, nil
	case "number":
		return cel.DoubleType, nil
	case "boolean":
		return cel.BoolType, nil
	case "array":
		if s.Items == nil {
			return nil, errors.New("array expression needs items")
		}
		t, err := p.schemaType(*s.Items)
		return cel.ListType(t), err
	case "object":
		for _, v := range s.Properties {
			if _, err := p.schemaType(v); err != nil {
				return nil, err
			}
		}
		data, _ := CanonicalConfigJSON(s)
		sum := sha256.Sum256(data)
		name := fmt.Sprintf("sonaops.Expression_%x", sum[:12])
		p.schemas[name] = s
		return cel.ObjectType(name), nil
	}
	return nil, errors.New("unsupported expression type")
}
func (p *expressionProvider) FindStructType(name string) (*types.Type, bool) {
	if _, ok := p.schemas[name]; ok {
		return types.NewTypeTypeWithParam(cel.ObjectType(name)), true
	}
	return p.Registry.FindStructType(name)
}
func (p *expressionProvider) FindStructFieldNames(name string) ([]string, bool) {
	if s, ok := p.schemas[name]; ok {
		names := []string{}
		for name := range s.Properties {
			names = append(names, name)
		}
		return names, true
	}
	return p.Registry.FindStructFieldNames(name)
}
func (p *expressionProvider) FindStructFieldType(name, field string) (*types.FieldType, bool) {
	if s, ok := p.schemas[name]; ok {
		child, ok := s.Properties[field]
		if !ok {
			return nil, false
		}
		t, err := p.schemaType(child)
		if err != nil {
			return nil, false
		}
		return &types.FieldType{Type: t, IsSet: func(value any) bool {
			m, ok := value.(map[string]any)
			if !ok {
				return false
			}
			_, ok = m[field]
			return ok
		},
			GetFrom: func(value any) (any, error) {
				m, ok := value.(map[string]any)
				if !ok {
					return nil, errors.New("expected expression object")
				}
				v, ok := m[field]
				if !ok {
					return nil, errors.New("expression field is absent")
				}
				return v, nil
			}}, true
	}
	return p.Registry.FindStructFieldType(name, field)
}
func (p *expressionProvider) NewValue(name string, fields map[string]ref.Val) ref.Val {
	return types.NewErr("expression object construction is forbidden")
}

type expressionCheck struct {
	env      *cel.Env
	ast      *cel.Ast
	provider *expressionProvider
}

// InspectExpression checks the same bounded CEL dialect as compilation without evaluating input.
func InspectExpression(spec *Expression, condition bool) (string, []ExpressionReference, error) {
	checked, err := checkExpression(spec)
	if err != nil {
		return "", nil, err
	}
	typ := checked.ast.OutputType()
	if condition && !typ.IsExactType(cel.BoolType) {
		return "", nil, errors.New("condition must return bool")
	}
	return typ.String(), expressionReferences(spec, checked), nil
}

func checkExpression(spec *Expression) (*expressionCheck, error) {
	if spec == nil {
		return nil, errors.New("expression is required")
	}
	if len(spec.Code) == 0 || len(spec.Code) > ExpressionMaxBytes || len(spec.Inputs) > 32 {
		return nil, errors.New("expression exceeds configuration budget")
	}
	registry, _ := types.NewRegistry()
	provider := &expressionProvider{Registry: registry, schemas: map[string]Schema{}}
	options := []cel.EnvOption{cel.CustomTypeProvider(provider), cel.ParserRecursionLimit(32), cel.ParserExpressionSizeLimit(ExpressionMaxBytes)}
	for name, input := range spec.Inputs {
		if !Identifier(name) {
			return nil, errors.New("invalid expression input alias")
		}
		if _, err := valuePath(input.Ref); err != nil {
			return nil, err
		}
		budget := maxSchemaNodes
		if err := checkSchema(input.Schema, 0, &budget); err != nil {
			return nil, err
		}
		t, err := provider.schemaType(input.Schema)
		if err != nil {
			return nil, err
		}
		options = append(options, cel.Variable(name, t))
	}
	env, err := cel.NewEnv(options...)
	if err != nil {
		return nil, err
	}
	ast, issues := env.Compile(spec.Code)
	if issues.Err() != nil {
		return nil, fmt.Errorf("expression: %w", issues.Err())
	}
	return &expressionCheck{env, ast, provider}, nil
}

func compileExpression(spec *Expression, target Schema) (*expressionPlan, error) {
	checked, err := checkExpression(spec)
	if err != nil {
		return nil, err
	}
	env, ast, provider := checked.env, checked.ast, checked.provider
	t, err := provider.schemaType(target)
	if err != nil {
		return nil, err
	}
	if !ast.OutputType().IsExactType(t) {
		return nil, errors.New("expression output type does not match target")
	}
	program, err := env.Program(ast, cel.CostLimit(ExpressionCostLimit), cel.EvalOptions(cel.OptTrackCost), cel.InterruptCheckFrequency(16))
	if err != nil {
		return nil, err
	}
	return &expressionPlan{program, spec.Inputs, target}, nil
}

// expressionValue constructs an allowlisted activation. Object properties that
// are absent from the declared schema never enter the expression runtime.
func expressionValue(s Schema, value any) (any, error) {
	switch s.Type {
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return nil, errors.New("expected JSON integer")
		}
		return n.Int64()
	case "number":
		n, ok := value.(json.Number)
		if !ok {
			return nil, errors.New("expected JSON number")
		}
		return n.Float64()
	case "array":
		a, ok := value.([]any)
		if !ok || len(a) > maxArrayItems {
			return nil, errors.New("expected bounded array")
		}
		out := make([]any, len(a))
		for i, v := range a {
			next, err := expressionValue(*s.Items, v)
			if err != nil {
				return nil, err
			}
			out[i] = next
		}
		return out, nil
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("expected object")
		}
		out := map[string]any{}
		for k, schema := range s.Properties {
			v, ok := obj[k]
			if !ok {
				continue
			}
			next, err := expressionValue(schema, v)
			if err != nil {
				return nil, err
			}
			out[k] = next
		}
		return out, nil
	default:
		if err := validateValue(s, value); err != nil {
			return nil, err
		}
		return value, nil
	}
}
func (p *expressionPlan) evaluate(resolve func(string) (any, bool), budgets ...*EvaluationBudget) (out any, outErr error) {
	budget := evaluationBudget(budgets)
	if budget.exhausted || budget.remaining == 0 || budget.elapsed >= budget.maxTime {
		return nil, ErrEvaluationBudget
	}
	started := time.Now()
	cost := uint64(1)
	defer func() {
		if err := budget.charge(cost, time.Since(started)); err != nil {
			out = nil
			outErr = err
		}
	}()
	activation := map[string]any{}
	for alias, input := range p.inputs {
		value, ok := resolve(input.Ref)
		if !ok {
			return nil, errors.New("expression input is unavailable")
		}
		value, err := expressionValue(input.Schema, value)
		if err != nil {
			return nil, err
		}
		activation[alias] = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result, details, err := p.program.ContextEval(ctx, activation)
	if details != nil && details.ActualCost() != nil {
		cost = max(1, *details.ActualCost())
	}
	if err != nil {
		var cancelled interpreter.EvalCancelledError
		if errors.As(err, &cancelled) {
			return nil, ErrEvaluationBudget
		}
		return nil, errors.New("expression evaluation failed")
	}
	native, err := result.ConvertToNative(reflect.TypeFor[any]())
	if err != nil {
		return nil, errors.New("expression output cannot be represented as JSON")
	}
	value := expressionNative(native)
	// JSON re-decoding also normalizes integers and nested CEL containers.
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 1<<20 {
		return nil, errors.New("expression output exceeds budget")
	}
	output, err := DecodeJSON(raw)
	if err != nil || validateValue(p.target, output) != nil {
		return nil, errors.New("expression output violates target schema")
	}
	return output, nil
}
func expressionNative(value any) any {
	switch v := value.(type) {
	case int64:
		return json.Number(strconv.FormatInt(v, 10))
	case float64:
		return json.Number(strconv.FormatFloat(v, 'g', -1, 64))
	default:
		return v
	}
}
