package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Plan struct {
	webSocket   *webSocketPlan
	task        *TaskOperation
	rawResponse *RawBodySpec
	transfer    *TransferPolicy
	request     requestPlan
	response    responsePlan
	events      *eventPlan
	records     *recordPlan
}

func Compile(route Route) (*Plan, error) {
	expanded, err := ResolveRouteSchemas(route, route.SchemaCatalog)
	if err != nil {
		return nil, err
	}
	return compileResolvedRoute(expanded, false)
}

func compileResolvedRoute(route Route, inbound bool) (*Plan, error) {
	if err := route.checkModes(); err != nil {
		return nil, err
	}
	if err := validateRoute(route, inbound); err != nil {
		return nil, err
	}
	if err := validateRawTransfer(route); err != nil {
		return nil, err
	}
	request, err := compileRequest(route)
	if err != nil {
		return nil, err
	}
	socket, err := compileWebSocket(route)
	if err != nil {
		return nil, err
	}
	if socket != nil {
		handshakeOutcome := route.Outcome
		handshakeOutcome.SuccessStatuses = []int{200}
		handshake, err := compileResponse(ResponseSpec{Mode: "single", Format: "json", Status: 200}, handshakeOutcome)
		if err != nil {
			return nil, err
		}
		return &Plan{webSocket: socket, request: request, response: handshake}, nil
	}
	events, err := compileEvents(route)
	if err != nil {
		return nil, err
	}
	records, err := compileNDJSON(route)
	if err != nil {
		return nil, err
	}
	if events != nil || records != nil {
		handshake, err := compileResponse(ResponseSpec{Mode: "single", Format: "json", Status: 200}, route.Outcome)
		if err != nil {
			return nil, err
		}
		return &Plan{task: route.Task, request: request, events: events, records: records, response: handshake, transfer: route.TransferPolicy}, nil
	}
	if route.directResponse() {
		response, err := route.compileDirectResponse()
		if err != nil {
			return nil, err
		}
		return &Plan{request: request, response: response}, nil
	}
	if inbound {
		return &Plan{request: request, response: responsePlan{acknowledge: true, status: 204}}, nil
	}
	response, err := compileResponse(route.PublicResponse, route.Outcome)
	if err != nil {
		return nil, err
	}
	return &Plan{task: route.Task, request: request, response: response, rawResponse: route.PublicResponse.Raw, transfer: route.TransferPolicy}, nil
}

type conversionPlan struct {
	kind  string
	items map[string]any
}

func conversionType(conversion *Conversion, fallback string) string {
	switch conversion.Kind {
	case "date", "mask":
		return "string"
	case "string", "integer", "number", "boolean":
		return conversion.Kind
	default:
		return fallback
	}
}

func compileConversion(conversion *Conversion, target Schema) (conversionPlan, error) {
	if conversion == nil {
		return conversionPlan{}, nil
	}
	if conversion.Kind == "enum" {
		if len(conversion.Values) == 0 || len(conversion.Values) > 64 ||
			target.Type == "object" || target.Type == "array" {
			return conversionPlan{}, errors.New("enum conversion requires a scalar target and 1–64 entries")
		}
		items := make(map[string]any, len(conversion.Values))
		for key, raw := range conversion.Values {
			value, err := DecodeJSON(raw)
			if len(key) > 256 || err != nil || validateValue(target, value) != nil {
				return conversionPlan{}, errors.New("invalid enum conversion entry")
			}
			items[key] = value
		}
		return conversionPlan{"enum", items}, nil
	}
	kind := conversionType(conversion, "")
	if len(conversion.Values) != 0 || kind == "" || kind != target.Type && !(kind == "integer" && target.Type == "number") {
		return conversionPlan{}, errors.New("conversion does not match its target type")
	}
	return conversionPlan{kind: conversion.Kind}, nil
}

func scalarText(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		canonical, ok := canonicalNumber(typed)
		return string(canonical), ok
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

func (plan conversionPlan) apply(value any) (any, error) {
	if plan.kind == "" || value == nil {
		return value, nil
	}
	text, scalar := scalarText(value)
	if !scalar {
		return nil, errors.New("conversion requires a scalar value")
	}
	switch plan.kind {
	case "string":
		return text, nil
	case "integer", "number":
		number := json.Number(text)
		rat, valid := rational(number)
		if valid && (plan.kind == "number" || rat.IsInt()) {
			return number, nil
		}
	case "boolean":
		if text == "true" || text == "false" {
			return text == "true", nil
		}
	case "date":
		if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return t.UTC().Format(time.DateOnly), nil
		}
		if _, err := time.Parse(time.DateOnly, text); err == nil {
			return text, nil
		}
	case "enum":
		if mapped, exists := plan.items[text]; exists {
			return mapped, nil
		}
	case "mask":
		return "***", nil
	}
	return nil, errors.New("value does not satisfy its conversion")
}

type predicatePlan struct {
	expression *expressionPlan
	path       []string
	value      any
}

func compilePredicate(predicate *Predicate, optional bool) (*predicatePlan, error) {
	if predicate == nil && optional {
		return nil, nil
	}
	if predicate != nil && predicate.Expression != nil {
		if predicate.Path != "" || len(predicate.Equals) > 0 {
			return nil, errors.New("predicate expression is mutually exclusive with comparison")
		}
		expression, err := compileExpression(predicate.Expression, Schema{Type: "boolean"})
		return &predicatePlan{expression: expression}, err
	}
	if predicate == nil || predicate.Path == "" {
		return nil, errors.New("predicate requires an explicit path")
	}
	path, err := valuePath(predicate.Path)
	if err != nil {
		return nil, err
	}
	value, err := DecodeJSON(predicate.Equals)
	if err != nil {
		return nil, errors.New("predicate requires a scalar comparison value")
	}
	switch value.(type) {
	case json.Number, string, bool:
		return &predicatePlan{path: path, value: value}, nil
	default:
		return nil, errors.New("predicate accepts a number, string or Boolean")
	}
}

func (p *predicatePlan) matches(value any, budgets ...*EvaluationBudget) (bool, error) {
	evaluation := evaluationBudget(budgets)
	if p.expression != nil {
		result, err := p.expression.evaluate(func(ref string) (any, bool) { parts, _ := valuePath(ref); return lookupValue(value, parts) }, evaluation)
		return result == true, err
	}
	found, exists := lookupValue(value, p.path)
	return exists && equalScalar(found, p.value), nil
}

type projectionPlan struct {
	expression *expressionPlan
	from       []string
	schema     Schema
	properties map[string]projectionPlan
	items      *projectionPlan
	conversion conversionPlan
	when       *predicatePlan
}

func compileProjection(spec Projection, schema Schema, required bool) (projectionPlan, error) {
	if spec.Expression != nil {
		if spec.From != "" || spec.Conversion != nil || spec.Items != nil || len(spec.Properties) > 0 || spec.When != nil {
			return projectionPlan{}, errors.New("expression projection cannot mix other mapping options")
		}
		expression, err := compileExpression(spec.Expression, schema)
		return projectionPlan{expression: expression, schema: schema}, err
	}
	from, err := valuePath(spec.From)
	if err != nil {
		return projectionPlan{}, err
	}
	when, err := compilePredicate(spec.When, true)
	if err != nil || when != nil && required {
		return projectionPlan{}, errors.New("conditional response fields must be optional")
	}
	result := projectionPlan{from: from, schema: schema, when: when}
	switch schema.Type {
	case "object":
		if spec.Items != nil || spec.Conversion != nil || len(spec.Properties) != len(schema.Properties) {
			return projectionPlan{}, errors.New("every declared object output requires an explicit child mapping")
		}
		result.properties = make(map[string]projectionPlan, len(spec.Properties))
		for key, output := range schema.Properties {
			child, exists := spec.Properties[key]
			if !exists {
				return projectionPlan{}, fmt.Errorf("missing mapping for %s", key)
			}
			compiled, err := compileProjection(child, output, slices.Contains(schema.Required, key))
			if err != nil {
				return projectionPlan{}, fmt.Errorf("%s: %w", key, err)
			}
			result.properties[key] = compiled
		}
	case "array":
		if spec.Items == nil || len(spec.Properties) != 0 || spec.Conversion != nil {
			return projectionPlan{}, errors.New("array output requires an explicit per-item mapping")
		}
		element, err := compileProjection(*spec.Items, *schema.Items, true)
		if err != nil {
			return projectionPlan{}, err
		}
		result.items = &element
	default:
		if len(spec.Properties) > 0 || spec.Items != nil {
			return projectionPlan{}, errors.New("scalar output cannot declare children")
		}
		result.conversion, err = compileConversion(spec.Conversion, schema)
		if err != nil {
			return projectionPlan{}, err
		}
	}
	return result, nil
}

func (p projectionPlan) apply(parent any, budget *int, budgets ...*EvaluationBudget) (any, bool, error) {
	evaluation := evaluationBudget(budgets)
	*budget--
	if *budget < 0 {
		return nil, false, errors.New("response projection exceeds its resource budget")
	}
	if p.expression != nil {
		value, err := p.expression.evaluate(func(ref string) (any, bool) { parts, _ := valuePath(ref); return lookupValue(parent, parts) }, evaluation)
		return value, err == nil, err
	}
	if p.when != nil {
		matches, err := p.when.matches(parent, evaluation)
		if err != nil {
			return nil, false, err
		}
		if !matches {
			return nil, false, nil
		}
	}
	value := parent
	for _, key := range p.from {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false, errors.New("response field selector expected an object")
		}
		value, ok = object[key]
		if !ok {
			return nil, false, nil
		}
	}
	if value == nil && p.schema.Nullable {
		return nil, true, nil
	}
	switch p.schema.Type {
	case "object":
		if _, valid := value.(map[string]any); !valid {
			return nil, false, errors.New("response mapping expected an object")
		}
		out := make(map[string]any, len(p.properties))
		for key, prop := range p.properties {
			child, exists, err := prop.apply(value, budget, evaluation)
			if err != nil {
				return nil, false, err
			}
			if exists {
				out[key] = child
			}
		}
		return out, true, nil
	case "array":
		items, ok := value.([]any)
		if !ok || !withinBounds(len(items), p.schema.MinItems, p.schema.MaxItems, maxArrayItems) {
			return nil, false, errors.New("response mapping expected a bounded array")
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			child, exists, err := p.items.apply(item, budget, evaluation)
			if err != nil {
				return nil, false, err
			}
			if !exists {
				return nil, false, errors.New("response is missing an array item mapping")
			}
			out = append(out, child)
		}
		return out, true, nil
	default:
		mapped, err := p.conversion.apply(value)
		return mapped, err == nil, err
	}
}

type Result struct {
	JSONBytes       []byte `json:"-"`
	JSONContentType string `json:"-"`
	Direct          bool   `json:"-"`
	Status          int    `json:"status"`
	Code            string `json:"code"`
	Message         string `json:"message"`
	Data            any    `json:"data"`

	responseError error
}

var ErrInvalidUpstreamResponse = errors.New("upstream response does not match the API contract")

// ResponseError reports a failure to evaluate or apply the response contract.
// It is nil for a valid mapped response, including a declared business error.
func (r Result) ResponseError() error { return r.responseError }

func (r Result) Successful() bool { return r.Status >= 200 && r.Status < 300 }

func responseFailure(err error) Result {
	if errors.Is(err, ErrEvaluationBudget) {
		return Result{
			Status: 503, Code: "EVALUATION_BUDGET_EXCEEDED", Message: "Expression evaluation budget exceeded",
			responseError: ErrEvaluationBudget,
		}
	}
	return Result{
		Status: 502, Code: "UPSTREAM_RESPONSE_INVALID", Message: "Upstream response does not match the API contract",
		responseError: ErrInvalidUpstreamResponse,
	}
}

type errorPlan struct {
	predicate *predicatePlan
	result    Result
}

type responsePlan struct {
	acknowledge    bool
	direct         bool
	schema         *Schema
	business       map[int]bool
	status         int
	projection     *projectionPlan
	success        map[int]bool
	predicate      *predicatePlan
	conditionalErr map[int][]errorPlan
	fallbackErr    map[int]Result
}

func compileResponse(spec ResponseSpec, outcome Outcome) (responsePlan, error) {
	if spec.Status < 200 || spec.Status > 299 || spec.Status == 204 || spec.Status == 205 || spec.Status == 206 ||
		(spec.Schema == nil) != (spec.Mapping == nil) {
		return responsePlan{}, errors.New("public response needs a success status that supports the JSON envelope and a matching schema/mapping pair")
	}
	if len(outcome.SuccessStatuses) == 0 || len(outcome.SuccessStatuses) > 16 || len(outcome.Errors) > 64 {
		return responsePlan{}, errors.New("outcome requires one to sixteen success statuses and at most 64 error rules")
	}
	result := responsePlan{status: spec.Status, success: map[int]bool{},
		conditionalErr: map[int][]errorPlan{}, fallbackErr: map[int]Result{}}
	var err error
	result.predicate, err = compilePredicate(outcome.Success, true)
	if err != nil {
		return responsePlan{}, err
	}
	for _, status := range outcome.SuccessStatuses {
		if status < 200 || status > 299 || result.success[status] || ((status == 204 || status == 205) && (spec.Schema != nil || result.predicate != nil)) {
			return responsePlan{}, errors.New("invalid or repeated upstream success status")
		}
		result.success[status] = true
	}
	if spec.Schema != nil {
		budget := maxSchemaNodes
		if err := checkSchema(*spec.Schema, 0, &budget); err != nil {
			return responsePlan{}, fmt.Errorf("public response schema: %w", err)
		}
		if err := checkBodyDefaults(*spec.Schema, false, true); err != nil {
			return responsePlan{}, err
		}
		projection, err := compileProjection(*spec.Mapping, *spec.Schema, true)
		if err != nil {
			return responsePlan{}, err
		}
		result.projection = &projection
	}
	for _, rule := range outcome.Errors {
		if rule.Code == "OK" || rule.Code == "STREAM_CLOSED" {
			return responsePlan{}, fmt.Errorf("public error code %q is reserved for success", rule.Code)
		}
		if rule.UpstreamStatus < 200 || rule.UpstreamStatus > 599 || rule.Status < 400 || rule.Status > 599 ||
			!code.MatchString(rule.Code) || strings.TrimSpace(rule.Message) == "" || len(rule.Message) > 200 {
			return responsePlan{}, errors.New("invalid public error rule")
		}
		output := Result{Status: rule.Status, Code: rule.Code, Message: rule.Message}
		if rule.Business == nil {
			if _, duplicate := result.fallbackErr[rule.UpstreamStatus]; duplicate ||
				result.success[rule.UpstreamStatus] && result.predicate == nil {
				return responsePlan{}, errors.New("duplicate or unreachable status-only error rule")
			}
			result.fallbackErr[rule.UpstreamStatus] = output
			continue
		}
		predicate, err := compilePredicate(rule.Business, false)
		if err != nil {
			return responsePlan{}, err
		}
		for _, previous := range result.conditionalErr[rule.UpstreamStatus] {
			if previous.predicate.expression == nil && predicate.expression == nil && slices.Equal(previous.predicate.path, predicate.path) && equalScalar(previous.predicate.value, predicate.value) {
				return responsePlan{}, errors.New("duplicate business error predicate")
			}
		}
		if result.success[rule.UpstreamStatus] && result.predicate != nil && result.predicate.expression == nil && predicate.expression == nil &&
			slices.Equal(result.predicate.path, predicate.path) && equalScalar(result.predicate.value, predicate.value) {
			return responsePlan{}, errors.New("business success and error use the same predicate")
		}
		result.conditionalErr[rule.UpstreamStatus] = append(result.conditionalErr[rule.UpstreamStatus], errorPlan{predicate, output})
	}
	return result, nil
}

func (plan *Plan) NeedsResponseBody(status int) bool {
	p := plan.response
	if p.direct {
		return status != 204 && status != 205 && (p.success[status] || p.business[status])
	}
	return len(p.conditionalErr[status]) > 0 || p.success[status] && (p.predicate != nil || p.projection != nil)
}

func (plan *Plan) Respond(status int, body any, hasBody bool, publicPath map[string]string) Result {
	return plan.RespondWithBudget(status, body, hasBody, NewEvaluationBudget(RequestEvaluationCostLimit), publicPath)
}

func (plan *Plan) RespondWithBudget(status int, body any, hasBody bool, evaluation *EvaluationBudget, publicPath map[string]string) Result {
	evaluation = evaluationBudget([]*EvaluationBudget{evaluation})
	p := plan.response
	if p.acknowledge {
		if status >= 200 && status < 300 && status != 206 {
			return Result{Status: 204, Code: "OK"}
		}
		// An explicit rejection is retryable. Do not disclose the upstream body or status.
		return Result{Status: 502, Code: "WEBHOOK_NOT_ACCEPTED", Message: "Upstream did not accept the event"}
	}
	if p.direct {
		return plan.directResult(status, body, hasBody)
	}
	failure := responseFailure(nil)
	if hasBody {
		var match *Result
		for _, rule := range p.conditionalErr[status] {
			matches, err := rule.predicate.matches(body, evaluation)
			if err != nil {
				return responseFailure(err)
			}
			if matches {
				if match != nil {
					return failure
				}
				output := rule.result
				match = &output
			}
		}
		if match != nil {
			return *match
		}
	}
	matches := true
	if p.predicate != nil {
		var err error
		matches, err = p.predicate.matches(body, evaluation)
		if err != nil {
			return responseFailure(err)
		}
		matches = matches && hasBody
	}
	if !p.success[status] || !matches {
		if output, exists := p.fallbackErr[status]; exists {
			return output
		}
		return failure
	}
	output := Result{Status: p.status, Code: "OK", Message: "Success"}
	if p.projection != nil {
		if !hasBody {
			return failure
		}
		budget := maxValueNodes
		value, found, err := p.projection.apply(body, &budget, evaluation)
		if err != nil {
			return responseFailure(err)
		}
		if !found || !withinJSONSize(value) || validateValue(p.projection.schema, value) != nil {
			return failure
		}
		output.Data = value
	}
	if err := ValidateTaskIdentity(plan.task, output.Data, publicPath); err != nil {
		return failure
	}
	return output
}
