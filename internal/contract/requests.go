package contract

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const maxBindings = 128

type RequestValues struct {
	JSONBytes       []byte `json:"-"`
	JSONContentType string `json:"-"`
	Raw             *RawPayload
	Path            map[string]string
	Query           url.Values
	Headers         http.Header
	Body            any
	HasBody         bool
}

type Invocation struct {
	WebhookEventID string
	ApplicationID  string
	DeveloperID    string
	APIID          string
	RequestID      string
	ClientIP       string
	Credential     func(ref string) (string, error)
}

type BuiltRequest struct {
	JSONBytes       []byte `json:"-"`
	JSONContentType string `json:"-"`
	WebhookEventID  string
	PublicPath      map[string]string
	Raw             *RawPayload
	IdempotencyKey  string
	RequestDigest   string
	ContentDigest   *[sha256.Size]byte
	ResumeCursor    string
	Path            map[string]string
	Query           url.Values
	Headers         http.Header
	Body            any
	HasBody         bool
}

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

type fieldSpec struct {
	schema    Schema
	guarantee bool
}

type sourcePlan struct {
	expression *expressionPlan
	kind, ref  string
	publicRef  string
	fixed      any
	parts      []sourcePlan
	conversion conversionPlan
	result     fieldSpec
}

type boundTarget struct {
	location, name string
	bodyPath       []string
	field          fieldSpec
	source         sourcePlan
}

type requestPlan struct {
	direct           bool
	public, upstream RequestSpec
	bindings         []boundTarget
}

func wireParameters(spec RequestSpec) map[string]map[string]Parameter {
	return map[string]map[string]Parameter{"path": spec.Path, "query": spec.Query, "header": spec.Headers}
}

func businessHeader(name string) bool {
	rest, found := strings.CutPrefix(strings.ToLower(name), "x-api-param-")
	if !found || rest == "" || len(rest) > 64 {
		return false
	}
	for _, c := range rest {
		if c != '-' && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func checkRequest(spec RequestSpec, segments []string, public, direct bool) error {
	if spec.Format == "raw" {
		if spec.Body != nil {
			return errors.New("raw request cannot declare a JSON body")
		}
		if err := spec.Raw.Validate(true); err != nil {
			return err
		}
	} else if spec.Raw != nil {
		return errors.New("raw request configuration requires raw format")
	}
	if spec.Format != "none" && spec.Format != "json" && spec.Format != "raw" {
		return errors.New("explicit request format none or json required")
	}
	if spec.Format == "none" && (spec.Body != nil || spec.BodyRequired) {
		return errors.New("none request cannot declare a body")
	}
	if spec.Format == "json" && spec.Body == nil && !direct {
		return errors.New("json request requires a declared body schema")
	}
	budget := maxSchemaNodes
	for location, params := range wireParameters(spec) {
		if len(params) > 64 {
			return errors.New("too many request parameters")
		}
		for key, param := range params {
			if location == "header" {
				if !businessHeader(key) || http.CanonicalHeaderKey(key) != key {
					return errors.New("header name must be canonical and use X-Api-Param-*")
				}
			} else if !propertyName(key) || location == "path" && !slices.Contains(segments, "{"+key+"}") {
				return errors.New("invalid query or path parameter")
			}
			if err := checkSchema(param.Schema, 0, &budget); err != nil {
				return fmt.Errorf("%s.%s: %w", location, key, err)
			}
			schema := param.Schema
			if schema.Type == "array" && location == "query" && schema.Items != nil {
				schema = *schema.Items
			}
			if schema.Nullable || !slices.Contains([]string{"string", "integer", "number", "boolean"}, schema.Type) || param.Schema.Nullable {
				return errors.New("header/path parameters and query items must be non-null scalars")
			}
			if err := checkBodyDefaults(param.Schema, false, true); err != nil {
				return errors.New("use parameter default outside its schema")
			}
			if location == "path" && !param.Required {
				return errors.New("path parameters must be required")
			}
			if err := checkDefault(param.Default, param.Schema, public && !param.Required); err != nil {
				return fmt.Errorf("%s.%s: %w", location, key, err)
			}
		}
	}
	for _, part := range segments {
		if strings.HasPrefix(part, "{") {
			if _, exists := spec.Path[part[1:len(part)-1]]; !exists {
				return errors.New("path placeholder missing its parameter declaration")
			}
		}
	}
	if spec.Body == nil {
		if spec.BodyRequired && spec.Format != "raw" && !direct {
			return errors.New("required request body must have a schema")
		}
		return nil
	}
	if err := checkSchema(*spec.Body, 0, &budget); err != nil {
		return err
	}
	return checkBodyDefaults(*spec.Body, public && !direct, spec.BodyRequired)
}

func checkDefault(raw json.RawMessage, schema Schema, allowed bool) error {
	if len(raw) == 0 {
		return nil
	}
	if !allowed {
		return errors.New("defaults are only allowed on optional public inputs")
	}
	value, err := DecodeJSON(raw)
	if err != nil || validateValue(schema, value) != nil {
		return errors.New("default does not satisfy its schema")
	}
	return nil
}

func checkBodyDefaults(schema Schema, public, required bool) error {
	if err := checkDefault(schema.Default, schema, public && !required); err != nil {
		return err
	}
	for key, property := range schema.Properties {
		if err := checkBodyDefaults(property, public, slices.Contains(schema.Required, key)); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	if schema.Items != nil {
		return checkBodyDefaults(*schema.Items, public, true)
	}
	return nil
}

func resolveField(spec RequestSpec, field string) (fieldSpec, bool) {
	location, name, _ := strings.Cut(field, ".")
	if location == "body" && spec.Body != nil && !strings.HasSuffix(field, ".") {
		schema := *spec.Body
		guarantee := spec.BodyRequired || len(schema.Default) != 0
		parts, err := valuePath(name)
		if err != nil || name == "$" {
			return fieldSpec{}, false
		}
		for _, part := range parts {
			child, exists := schema.Properties[part]
			if !exists {
				return fieldSpec{}, false
			}
			guarantee = guarantee && !schema.Nullable && (slices.Contains(schema.Required, part) || len(child.Default) > 0)
			schema = child
		}
		return fieldSpec{schema, guarantee}, true
	}
	param, ok := wireParameters(spec)[location][name]
	return fieldSpec{param.Schema, param.Required || len(param.Default) > 0}, ok
}

func compileRequest(route Route) (requestPlan, error) {
	publicSegments, _ := pattern(route.Path)
	upstreamSegments, _ := pattern(route.UpstreamPath)
	direct := route.RequestMode != "transform" && route.PublicRequest.Format != "raw"
	if direct {
		if err := route.inheritParameters(); err != nil {
			return requestPlan{}, err
		}
	}
	if err := checkRequest(route.PublicRequest, publicSegments, true, direct); err != nil {
		return requestPlan{}, fmt.Errorf("public request: %w", err)
	}
	if err := checkRequest(route.UpstreamRequest, upstreamSegments, false, direct); err != nil {
		return requestPlan{}, fmt.Errorf("upstream request: %w", err)
	}
	if len(route.Bindings) > maxBindings {
		return requestPlan{}, errors.New("too many bindings")
	}
	plan := requestPlan{direct: direct && route.PublicRequest.Format == "json", public: route.PublicRequest, upstream: route.UpstreamRequest}
	assigned := map[string]bool{}
	for _, binding := range route.Bindings {
		target := binding.Target
		field, found := resolveField(route.UpstreamRequest, target)
		location, name, _ := strings.Cut(target, ".")
		if !found || strings.HasSuffix(target, ".") || field.schema.Type == "object" {
			return requestPlan{}, fmt.Errorf("binding target %q must name a declared leaf or typed array", target)
		}
		for previous := range assigned {
			if previous == target || strings.HasPrefix(previous, target+".") || strings.HasPrefix(target, previous+".") {
				return requestPlan{}, fmt.Errorf("overlapping binding target %q", target)
			}
		}
		source, err := compileSource(route.PublicRequest, binding.Source, field.schema, location == "header", 0)
		if err != nil {
			return requestPlan{}, fmt.Errorf("binding %s: %w", target, err)
		}
		if field.guarantee && !source.result.guarantee {
			return requestPlan{}, fmt.Errorf("required binding %s needs a guaranteed source", target)
		}
		assigned[target] = true
		parts, _ := valuePath(name)
		plan.bindings = append(plan.bindings, boundTarget{location, name, parts, field, source})
	}
	for location, params := range wireParameters(route.UpstreamRequest) {
		for name, parameter := range params {
			if parameter.Required && !assigned[location+"."+name] {
				return requestPlan{}, fmt.Errorf("missing required binding %s.%s", location, name)
			}
		}
	}
	if body := route.UpstreamRequest.Body; body != nil {
		if err := requiredBodyBindings(*body, route.UpstreamRequest.BodyRequired, "body", assigned); err != nil {
			return requestPlan{}, err
		}
	}
	return plan, nil
}

func requiredBodyBindings(schema Schema, required bool, path string, assigned map[string]bool) error {
	active := required
	for binding := range assigned {
		active = active || binding == path || strings.HasPrefix(binding, path+".")
	}
	if !active {
		return nil
	}
	if schema.Type != "object" {
		if required && !assigned[path] {
			return fmt.Errorf("missing required binding %s", path)
		}
		return nil
	}
	for key, child := range schema.Properties {
		next := path + "." + key
		childRequired := slices.Contains(schema.Required, key)
		if childRequired {
			found := false
			for binding := range assigned {
				found = found || binding == next || strings.HasPrefix(binding, next+".")
			}
			if !found {
				return fmt.Errorf("missing required binding %s", next)
			}
		}
		if err := requiredBodyBindings(child, childRequired, next, assigned); err != nil {
			return err
		}
	}
	return nil
}

func compileSource(public RequestSpec, source Source, target Schema, header bool, depth int) (sourcePlan, error) {
	if (source.Expression != nil && source.Kind != "expression") || depth > 3 || (source.Kind != "fixed" && len(source.Value) != 0) ||
		(source.Kind != "concat" && len(source.Parts) != 0) ||
		((source.Kind == "concat" || source.Kind == "fixed") && source.Ref != "") {
		return sourcePlan{}, errors.New("invalid binding source")
	}
	plan := sourcePlan{kind: source.Kind, ref: source.Ref, result: fieldSpec{Schema{Type: "string"}, true}}
	switch source.Kind {
	case "expression":
		if source.Ref != "" || source.Conversion != nil {
			return sourcePlan{}, errors.New("expression source cannot mix selectors or conversions")
		}
		if source.Expression == nil {
			return sourcePlan{}, errors.New("expression source requires expression")
		}
		for _, input := range source.Expression.Inputs {
			field, ok := resolveField(public, input.Ref)
			if !ok || !field.guarantee || !compatible(field.schema, input.Schema) || !compatible(input.Schema, field.schema) {
				return sourcePlan{}, errors.New("expression input must match a guaranteed public field")
			}
		}
		var err error
		plan.expression, err = compileExpression(source.Expression, target)
		if err != nil {
			return sourcePlan{}, err
		}
		plan.result.schema = target
	case "public":
		field, exists := resolveField(public, source.Ref)
		if !exists || field.schema.Type == "object" {
			return sourcePlan{}, errors.New("public source must refer to a declared leaf or typed array")
		}
		plan.result, plan.publicRef = field, source.Ref
	case "fixed":
		value, err := DecodeJSON(source.Value)
		if err != nil {
			return sourcePlan{}, errors.New("fixed source requires a JSON value")
		}
		plan.fixed = value
		if source.Conversion == nil {
			if err := validateValue(target, value); err != nil {
				return sourcePlan{}, fmt.Errorf("fixed value: %w", err)
			}
		}
		plan.result.schema = target
	case "context":
		if !slices.Contains([]string{"application_id", "developer_id", "api_id", "request_id", "client_ip"}, source.Ref) {
			return sourcePlan{}, errors.New("unknown trusted context source")
		}
	case "credential":
		if !header || source.Ref != "upstream_identity" || depth != 0 || source.Conversion != nil {
			return sourcePlan{}, errors.New("credential reference requires an upstream X-Api-Param-* header")
		}
	case "concat":
		if len(source.Parts) == 0 || len(source.Parts) > 8 {
			return sourcePlan{}, errors.New("concat requires one to eight scalar parts")
		}
		for _, part := range source.Parts {
			// A concat part has no target constraints. It must produce a scalar.
			kind := "string"
			if part.Kind == "fixed" {
				fixed, _ := DecodeJSON(part.Value)
				switch fixed.(type) {
				case bool:
					kind = "boolean"
				case json.Number:
					kind = "number"
				}
			} else if part.Kind == "public" {
				field, _ := resolveField(public, part.Ref)
				kind = field.schema.Type
			}
			if part.Conversion != nil {
				kind = conversionType(part.Conversion, kind)
			}
			if !slices.Contains([]string{"string", "number", "integer", "boolean"}, kind) {
				return sourcePlan{}, errors.New("concat cannot consume a structured or null value")
			}
			compiled, err := compileSource(public, part, Schema{Type: kind}, false, depth+1)
			if err != nil {
				return sourcePlan{}, err
			}
			plan.parts = append(plan.parts, compiled)
			if plan.publicRef == "" {
				plan.publicRef = compiled.publicRef
			}
			plan.result.guarantee = plan.result.guarantee && compiled.result.guarantee
		}
	default:
		return sourcePlan{}, errors.New("unknown binding source kind")
	}
	conversion, err := compileConversion(source.Conversion, target)
	if err != nil {
		return sourcePlan{}, err
	}
	if source.Kind == "fixed" && source.Conversion != nil {
		converted, err := conversion.apply(plan.fixed)
		if err != nil || validateValue(target, converted) != nil {
			return sourcePlan{}, errors.New("converted fixed value does not satisfy its target")
		}
	}
	if source.Conversion == nil && !compatible(plan.result.schema, target) {
		return sourcePlan{}, errors.New("binding source and target types are incompatible")
	}
	if source.Conversion != nil && source.Kind != "fixed" &&
		(!slices.Contains([]string{"string", "integer", "number", "boolean"}, plan.result.schema.Type) ||
			plan.result.schema.Nullable && !target.Nullable) {
		return sourcePlan{}, errors.New("conversion requires a compatible scalar source")
	}
	plan.conversion = conversion
	return plan, nil
}

func compatible(source, target Schema) bool {
	if source.Type == "null" {
		return target.Nullable || target.Type == "null"
	}
	if source.Nullable && !target.Nullable || source.Type != target.Type && !(source.Type == "integer" && target.Type == "number") {
		return false
	}
	if source.Items != nil {
		return target.Items != nil && compatible(*source.Items, *target.Items)
	}
	for name, property := range source.Properties {
		expected, ok := target.Properties[name]
		if !ok || !compatible(property, expected) {
			return false
		}
	}
	for _, name := range target.Required {
		if !slices.Contains(source.Required, name) {
			return false
		}
	}
	return true
}

func parseWire(schema Schema, values []string) (any, error) {
	if schema.Items != nil {
		items := make([]any, 0, len(values))
		if len(values) > maxArrayItems {
			return nil, errors.New("too many query items")
		}
		for _, text := range values {
			item, err := parseWire(*schema.Items, []string{text})
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, validateValue(schema, items)
	}
	if len(values) != 1 {
		return nil, errors.New("parameter must occur exactly once")
	}
	var value any = values[0]
	switch schema.Type {
	case "integer", "number":
		value = json.Number(values[0])
	case "boolean":
		if values[0] != "true" && values[0] != "false" {
			return nil, errors.New("expected true or false")
		}
		value = values[0] == "true"
	}
	return value, validateValue(schema, value)
}

func applyBodyDefaults(schema Schema, value any, exists bool) (any, bool) {
	if !exists && len(schema.Default) != 0 {
		value, _ = DecodeJSON(schema.Default)
		exists = true
	}
	switch item := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(item))
		for key, child := range item {
			copy[key] = child
		}
		for key, property := range schema.Properties {
			child, present := item[key]
			if expanded, present := applyBodyDefaults(property, child, present); present {
				copy[key] = expanded
			}
		}
		value = copy
	case []any:
		if schema.Items != nil {
			copy := make([]any, len(item))
			for index, child := range item {
				copy[index], _ = applyBodyDefaults(*schema.Items, child, true)
			}
			value = copy
		}
	}
	return value, exists
}

func (plan requestPlan) read(input RequestValues) (map[string]any, error) {
	inputs := map[string]any{}
	path := make(map[string][]string, len(input.Path))
	for key, value := range input.Path {
		path[key] = []string{value}
	}
	headers := map[string][]string{}
	for key, values := range input.Headers {
		if businessHeader(key) {
			name := http.CanonicalHeaderKey(key)
			headers[name] = append(headers[name], values...)
		}
	}
	wire := map[string]map[string][]string{"path": path, "query": input.Query, "header": headers}
	for location, parameters := range wireParameters(plan.public) {
		for key, values := range wire[location] {
			param, exists := parameters[key]
			if !exists {
				return nil, &ValidationError{location, "unknown request parameter"}
			}
			value, err := parseWire(param.Schema, values)
			if err != nil {
				return nil, &ValidationError{location + "." + key, err.Error()}
			}
			if location == "path" && !Segment(values[0]) {
				return nil, &ValidationError{location + "." + key, "invalid path segment"}
			}
			inputs[location+"."+key] = value
		}
		for key, parameter := range parameters {
			if _, exists := inputs[location+"."+key]; !exists {
				if parameter.Required {
					return nil, &ValidationError{location + "." + key, "required parameter is missing"}
				}
				if len(parameter.Default) != 0 {
					inputs[location+"."+key], _ = DecodeJSON(parameter.Default)
				}
			}
		}
	}
	if plan.public.Format == "raw" {
		if input.HasBody {
			return nil, &ValidationError{"body", "raw request cannot contain a JSON value"}
		}
		if plan.public.BodyRequired && (input.Raw == nil || input.Raw.Length == 0) {
			return nil, &ValidationError{"body", "required raw body is missing"}
		}
		if input.Raw != nil {
			if err := plan.public.Raw.Accepts(input.Raw.ContentType, input.Raw.Length); err != nil {
				return nil, &ValidationError{"body", err.Error()}
			}
		}
		return inputs, nil
	}
	if input.Raw != nil {
		return nil, &ValidationError{"body", "raw body is not declared"}
	}
	if plan.direct {
		if err := plan.checkDirectInput(input); err != nil {
			return nil, err
		}
		return inputs, nil
	}
	if plan.public.Body == nil {
		if input.HasBody {
			return nil, &ValidationError{"body", "request body is not declared"}
		}
		return inputs, nil
	}
	value, present := applyBodyDefaults(*plan.public.Body, input.Body, input.HasBody)
	if present {
		if err := validateValue(*plan.public.Body, value); err != nil {
			return nil, &ValidationError{"body", err.Error()}
		}
		inputs["body"] = value
	} else if plan.public.BodyRequired {
		return nil, &ValidationError{"body", "required request body is missing"}
	}
	return inputs, nil
}

func (source sourcePlan) value(inputs map[string]any, invocation Invocation, budgets ...*EvaluationBudget) (any, bool, error) {
	evaluation := evaluationBudget(budgets)
	var value any
	switch source.kind {
	case "expression":
		value, err := source.expression.evaluate(func(ref string) (any, bool) {
			location, rest, _ := strings.Cut(ref, ".")
			if location == "body" && rest != "" {
				body, ok := inputs["body"]
				if !ok {
					return nil, false
				}
				parts, _ := valuePath(rest)
				return lookupValue(body, parts)
			}
			value, ok := inputs[ref]
			return value, ok
		}, evaluation)
		return value, err == nil, err
	case "fixed":
		value = source.fixed
	case "public":
		location, rest, _ := strings.Cut(source.ref, ".")
		var exists bool
		if location == "body" && rest != "" {
			value, exists = inputs["body"]
			if exists {
				parts, _ := valuePath(rest)
				value, exists = lookupValue(value, parts)
			}
		} else {
			value, exists = inputs[source.ref]
		}
		if !exists {
			return nil, false, nil
		}
	case "context":
		value = map[string]string{"application_id": invocation.ApplicationID, "developer_id": invocation.DeveloperID,
			"api_id": invocation.APIID, "request_id": invocation.RequestID, "client_ip": invocation.ClientIP}[source.ref]
		if value == "" {
			return nil, false, errors.New("trusted invocation context is unavailable")
		}
	case "credential":
		if invocation.Credential == nil {
			return nil, false, errors.New("upstream credential is unavailable")
		}
		credential, err := invocation.Credential(source.ref)
		if err != nil {
			return nil, false, err
		}
		if credential == "" {
			return nil, false, errors.New("upstream credential is unavailable")
		}
		value = credential
	case "concat":
		var joined strings.Builder
		for _, part := range source.parts {
			item, present, err := part.value(inputs, invocation, evaluation)
			if err != nil || !present {
				return nil, false, err
			}
			text, valid := scalarText(item)
			if !valid || joined.Len()+len(text) > 65536 {
				return nil, false, source.invalid("concat value exceeds supported bounds")
			}
			joined.WriteString(text)
		}
		value = joined.String()
	}
	mapped, err := source.conversion.apply(value)
	if err != nil {
		return nil, false, source.invalid("value does not satisfy the configured conversion")
	}
	return mapped, true, nil
}

func (source sourcePlan) invalid(message string) error {
	if source.publicRef != "" {
		return &ValidationError{source.publicRef, message}
	}
	return errors.New(message)
}

func setBody(root map[string]any, path []string, value any) {
	for _, key := range path[:len(path)-1] {
		child, ok := root[key].(map[string]any)
		if !ok {
			child = map[string]any{}
			root[key] = child
		}
		root = child
	}
	root[path[len(path)-1]] = value
}

func (plan *Plan) Build(input RequestValues, invocation Invocation) (BuiltRequest, error) {
	return plan.BuildWithBudget(input, invocation, NewEvaluationBudget(RequestEvaluationCostLimit))
}
func (plan *Plan) BuildWithBudget(input RequestValues, invocation Invocation, evaluation *EvaluationBudget) (BuiltRequest, error) {
	evaluation = evaluationBudget([]*EvaluationBudget{evaluation})
	out := BuiltRequest{PublicPath: input.Path, Raw: input.Raw, Path: map[string]string{}, Query: url.Values{}, Headers: http.Header{}}
	inputs, err := plan.request.read(input)
	if err != nil {
		return out, err
	}
	if plan.task != nil && plan.task.Role == "lookup" && !ValidIdempotencyKey(input.Path["key"]) {
		return out, &ValidationError{"path.key", "invalid task recovery key"}
	}
	out.ContentDigest, err = plan.task.fileInputDigest(input)
	if err != nil {
		return out, err
	}
	out.ResumeCursor, err = plan.StreamCursor(input.Headers)
	if err != nil {
		return out, err
	}
	if plan.DirectRequest() {
		out.Body, out.HasBody = input.Body, input.HasBody
		out.JSONBytes, out.JSONContentType = input.JSONBytes, input.JSONContentType
	}
	var body map[string]any
	for _, target := range plan.request.bindings {
		value, exists, err := target.source.value(inputs, invocation, evaluation)
		if err != nil {
			return out, err
		}
		if target.field.guarantee && !exists {
			return out, target.source.invalid("binding could not produce its required target")
		}
		if !exists {
			continue
		}
		if err := validateValue(target.field.schema, value); err != nil {
			return out, target.source.invalid("value does not satisfy the upstream field constraints")
		}
		switch target.location {
		case "body":
			out.HasBody = true
			if len(target.bodyPath) == 0 {
				out.Body = value
			} else {
				if body == nil {
					body = map[string]any{}
				}
				setBody(body, target.bodyPath, value)
				out.Body = body
			}
		case "query":
			if items, ok := value.([]any); ok {
				for _, item := range items {
					text, _ := scalarText(item)
					out.Query.Add(target.name, text)
				}
			} else {
				text, _ := scalarText(value)
				out.Query.Set(target.name, text)
			}
		case "path":
			text, _ := scalarText(value)
			if !Segment(text) {
				return out, target.source.invalid("value cannot be used as an upstream path segment")
			}
			out.Path[target.name] = text
		case "header":
			text, _ := scalarText(value)
			if strings.ContainsAny(text, "\r\n\x00") {
				return out, target.source.invalid("value cannot be used as an upstream header")
			}
			out.Headers.Set(target.name, text)
		}
	}
	if schema := plan.request.upstream.Body; schema != nil {
		if !out.HasBody && plan.request.upstream.BodyRequired && schema.Type == "object" {
			out.Body, out.HasBody = map[string]any{}, true
		}
		if out.HasBody && (!withinJSONSize(out.Body) || validateValue(*schema, out.Body) != nil) {
			return out, errors.New("mapped body does not satisfy upstream contract")
		}
	}
	if len(out.Query.Encode()) > 8192 || len(out.Headers) > 32 {
		return out, errors.New("mapped parameters exceed size limits")
	}
	headerSize := 0
	for name, values := range out.Headers {
		headerSize += len(name) + len(values[0])
	}
	if headerSize > 16384 {
		return out, errors.New("mapped headers exceed size limits")
	}
	return out, nil
}
