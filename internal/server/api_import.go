package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type importInput struct {
	GroupID   string `json:"group_id"`
	ServiceID string `json:"service_id"`
	Format    string `json:"format"`
	Document  string `json:"document"`
}

type importCandidate struct {
	ID          string             `json:"id"`
	Source      importSource       `json:"source"`
	Status      string             `json:"status"`
	Route       contract.Route     `json:"route,omitzero"`
	Diagnostics []importDiagnostic `json:"diagnostics"`

	warnings                       []string
	extensions                     importExtensions
	requiresBody, requiresResponse bool
}

type importSource struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Pointer     string `json:"pointer"`
	OperationID string `json:"operation_id,omitempty"`
}

type importDiagnostic struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Pointer    string `json:"pointer"`
	Suggestion string `json:"suggestion"`
}

var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

type analyzeResponse struct {
	Candidates []importCandidate `json:"candidates"`
}

func (s *service) importAPIs(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !decode(w, r, &in, 2<<20) {
		return
	}
	candidates, err := analyzeAPIDocument(in)
	if err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	platform.JSON(w, 200, analyzeResponse{Candidates: candidates})
}

func analyzeAPIDocument(in importInput) ([]importCandidate, error) {
	if !platform.IsUUID(in.GroupID) || !platform.IsUUID(in.ServiceID) {
		return nil, errors.New("Invalid group or service")
	}
	if len(in.Document) > 512<<10 {
		return nil, errors.New("Import file must be 512 KiB or smaller")
	}
	switch in.Format {
	case "openapi":
		return convertOpenAPI(in)
	case "json":
		candidate, err := inferCandidate(in)
		return []importCandidate{candidate}, err
	default:
		return nil, errors.New("Select OpenAPI or a JSON example")
	}
}

func convertOpenAPI(in importInput) ([]importCandidate, error) {
	if err := validateOpenAPIInput(in.Document); err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	doc, err := loader.LoadFromData([]byte(in.Document))
	if err != nil || doc == nil || doc.Paths == nil || !strings.HasPrefix(doc.OpenAPI, "3.") {
		return nil, errors.New("Could not read the OpenAPI 3.x file. Use JSON or YAML with internal references.")
	}
	candidates := make([]importCandidate, 0)
	operationIDs, serviceShapes, publicShapes := map[string]int{}, map[string]int{}, map[string]int{}
	for _, path := range slices.Sorted(maps.Keys(doc.Paths.Map())) {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		operations := item.Operations()
		for _, method := range slices.Sorted(maps.Keys(operations)) {
			op := operations[method]
			if op == nil {
				continue
			}
			source := importSource{Method: method, Path: path, OperationID: op.OperationID, Pointer: "#/paths/" + escapeImportPointer(path) + "/" + strings.ToLower(method)}
			if op.OperationID != "" {
				operationIDs[op.OperationID]++
			}
			if !slices.Contains(methods, method) {
				candidate := importCandidate{ID: method + " " + path, Source: source, Status: "unsupported"}
				candidate.diagnose("UNSUPPORTED_METHOD", "This HTTP method cannot be imported.", "Define the operation with a supported method before selecting it.")
				candidates = append(candidates, candidate)
			} else {
				candidate := operationCandidate(in, item, op, source)
				if candidate.Status != "unsupported" {
					serviceShapes[contract.Shape(contract.Route{Method: method, Path: path})]++
					if _, _, err := contract.ParseBusinessAPIPath(candidate.Route.Path); err == nil {
						publicShapes[contract.Shape(candidate.Route)]++
					}
					annotateCandidate(&candidate)
				}
				candidates = append(candidates, candidate)
			}
			if len(candidates) > 100 {
				return nil, errors.New("Import up to 100 operations at a time. Split the file by API group.")
			}
		}
	}
	if len(candidates) == 0 {
		return nil, errors.New("No operations to import")
	}
	for i := range candidates {
		candidate := &candidates[i]
		source := candidate.Source
		if candidate.Status == "unsupported" {
			continue
		}
		serviceShape := contract.Shape(contract.Route{Method: source.Method, Path: source.Path})
		if (source.OperationID != "" && operationIDs[source.OperationID] > 1) || serviceShapes[serviceShape] > 1 {
			candidate.Status = "conflict"
			candidate.diagnose("DUPLICATE_OPERATION", "The operation ID or service route shape occurs more than once.", "Assign unique operation IDs and route shapes in the source document.")
		} else if publicShapes[contract.Shape(candidate.Route)] > 1 {
			candidate.Status = "needs_review"
			candidate.diagnose("PUBLIC_PATH_CONFLICT", "Multiple operations propose the same public route.", "Choose distinct business paths for the drafts you want to import.")
		}
	}
	return candidates, nil
}

func baseCandidate(in importInput, name, servicePath, method string) importCandidate {
	return importCandidate{
		Route: contract.Route{
			Name: name, GroupID: in.GroupID, ServiceID: in.ServiceID,
			Method: method, ServicePath: servicePath, ServiceMethod: method,
			RequestMode: "transform", ResponseMode: "transform",
			PublicRequest: contract.RequestSpec{Format: "none"}, ServiceRequest: contract.RequestSpec{Format: "none"}, Bindings: []contract.Binding{}, PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: http.StatusOK},
			Outcome: contract.Outcome{SuccessStatuses: []int{http.StatusOK}},
		},
		Status:      "ready",
		Diagnostics: []importDiagnostic{},
	}
}

var importSourceVersion = regexp.MustCompile(`^[vV][0-9]+$`)

// proposeImportPath derives a new v1 public route from a source URL. The service route
// retains the original path, including any namespace used by the upstream API.
func proposeImportPath(source string) (string, error) {
	business := strings.TrimPrefix(source, "/")
	segment, rest, _ := strings.Cut(business, "/")
	if strings.EqualFold(segment, "api") {
		business = rest
		segment, rest, _ = strings.Cut(business, "/")
	}
	if importSourceVersion.MatchString(segment) {
		business = rest
	}
	if business == "" {
		business = "root"
	}
	return contract.BuildBusinessAPIPath(initialAPIMajor, business)
}

func (c *importCandidate) proposePublicPath() {
	path, err := proposeImportPath(c.Source.Path)
	if err != nil {
		c.Route.Path = contract.PublicRoutePrefix + initialAPIMajor + "/"
		c.Status = "needs_review"
		c.diagnose("INVALID_PUBLIC_PATH", "The source path needs a separate public business path.", "Enter a business path for the new v1 API.")
		return
	}
	c.Route.Path = path
}

func operationCandidate(in importInput, item *openapi3.PathItem, op *openapi3.Operation, source importSource) importCandidate {
	method, path := source.Method, source.Path
	name := strings.TrimSpace(op.Summary)
	if name == "" {
		name = strings.TrimSpace(op.OperationID)
	}
	if name == "" {
		name = method + " " + path
	}
	candidate := baseCandidate(in, name, path, method)
	candidate.ID, candidate.Source = method+" "+path, source
	if err := contract.ValidateServicePath(path); err != nil {
		candidate.Status = "unsupported"
		candidate.diagnose("INVALID_SERVICE_PATH", "The source path is not a supported service route template.", "Correct the path in the source operation.")
		return candidate
	}
	candidate.Route.Description = op.Description
	candidate.readExtensions(op)
	if candidate.extensions.task == nil && candidate.Status != "unsupported" {
		candidate.proposePublicPath()
	}
	importParameters(&candidate, item.Parameters, op.Parameters)
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		body := op.RequestBody.Value
		if schema, ok := importedSchema(jsonSchema(body.Content), true, 0, &candidate.warnings); ok && len(body.Content) == 1 {
			candidate.setBody(schema, body.Required)
		} else if media := importedRawMedia(body.Content); len(media) > 0 && len(media) == len(body.Content) {
			spec := &contract.RawBodySpec{MediaTypes: media, MaxBytes: 16 << 20}
			candidate.Route.RequestMode = "passthrough"
			candidate.Route.PublicRequest.Format, candidate.Route.ServiceRequest.Format = "raw", "raw"
			candidate.Route.PublicRequest.Raw, candidate.Route.ServiceRequest.Raw = spec, spec
			candidate.Route.PublicRequest.BodyRequired, candidate.Route.ServiceRequest.BodyRequired = body.Required, body.Required
			candidate.Route.TransferPolicy = defaultTransferPolicy()
			candidate.diagnose("OPAQUE_REQUEST", "The service validates opaque request bodies.", "Review allowed media types and the proposed 16 MiB body limit.")
		} else {
			candidate.warn("The request body needs a supported application/json schema.")
			candidate.requiresBody = true
		}
	}
	importSuccessfulResponse(&candidate, op.Responses)
	candidate.applyExtensions()
	candidate.applyProcessingModes(op)
	return candidate
}

func importParameters(c *importCandidate, lists ...openapi3.Parameters) {
	parameters := map[string]*openapi3.Parameter{}
	for _, list := range lists {
		for _, ref := range list {
			if ref == nil || ref.Value == nil {
				c.warn("An unresolved parameter needs review.")
				continue
			}
			p := ref.Value
			name := p.Name
			if p.In == "header" {
				name = strings.ToLower(name)
			}
			parameters[p.In+"."+name] = p
		}
	}
	for _, key := range slices.Sorted(maps.Keys(parameters)) {
		param := parameters[key]
		if param.In == "header" && strings.EqualFold(param.Name, "Idempotency-Key") && c.extensions.idempotency != nil {
			if !param.Required {
				c.warn("A declared idempotency key must be a required header.")
			}
			continue
		}
		if param.In == "header" && strings.EqualFold(param.Name, "Content-Digest") && c.extensions.task != nil &&
			c.extensions.task.Role == "submit" && c.extensions.task.FileInput == contract.TaskFileRaw {
			if !param.Required {
				c.warn("An atomic Raw task requires the Content-Digest header.")
			}
			continue
		}
		if !contract.Identifier(param.Name) || (param.In != "path" && param.In != "query" && param.In != "header") ||
			(param.In == "header" && !strings.HasPrefix(strings.ToLower(param.Name), "x-api-param-")) {
			c.warn("A parameter location or header is not supported. Review the original contract.")
			continue
		}
		schema, ok := importedSchema(param.Schema, true, 0, &c.warnings)
		if !ok || schema.Type == "object" || (schema.Type == "array" && param.In != "query") || len(param.Content) > 0 {
			c.warn("Parameter " + param.Name + " needs a supported schema and serialization style.")
			continue
		}
		if (param.In == "query" && param.Style != "" && param.Style != "form") ||
			(param.In != "query" && param.Style != "" && param.Style != "simple") ||
			(param.In == "query" && schema.Type == "array" && param.Explode != nil && !*param.Explode) {
			c.warn("Parameter " + param.Name + " uses unsupported serialization.")
			continue
		}
		value := contract.Parameter{Schema: schema, Required: param.Required || param.In == "path"}
		if !value.Required && param.Schema.Value.Default != nil {
			value.Default, _ = json.Marshal(param.Schema.Value.Default)
		}
		c.setParameter(param.In, param.Name, value)
	}
	for _, segment := range strings.Split(c.Route.ServicePath, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			name := segment[1 : len(segment)-1]
			if _, exists := c.Route.PublicRequest.Path[name]; !exists {
				c.setParameter("path", name, contract.Parameter{Schema: contract.Schema{Type: "string"}, Required: true})
				c.warn("Path parameter " + name + " needs a reviewed definition.")
			}
		}
	}
}

func (c *importCandidate) warn(message string) {
	if len(c.warnings) < 24 && !slices.Contains(c.warnings, message) {
		c.warnings = append(c.warnings, message)
	}
}

func (c *importCandidate) diagnose(code, message, suggestion string) {
	c.Diagnostics = append(c.Diagnostics, importDiagnostic{code, message, c.Source.Pointer, suggestion})
}

func (c *importCandidate) setParameter(location, name string, parameter contract.Parameter) {
	route := &c.Route
	var public, service *map[string]contract.Parameter
	switch location {
	case "path":
		public, service = &route.PublicRequest.Path, &route.ServiceRequest.Path
	case "query":
		public, service = &route.PublicRequest.Query, &route.ServiceRequest.Query
	case "header":
		name = http.CanonicalHeaderKey(name)
		public, service = &route.PublicRequest.Headers, &route.ServiceRequest.Headers
	}
	if *public == nil {
		*public, *service = map[string]contract.Parameter{}, map[string]contract.Parameter{}
	}
	(*public)[name] = parameter
	parameter.Default = nil
	(*service)[name] = parameter
	c.copyBinding(location + "." + name)
}

func (c *importCandidate) copyBinding(ref string) {
	c.Route.Bindings = append(c.Route.Bindings, contract.Binding{Target: ref, Source: contract.Source{Kind: "public", Ref: ref}})
}

func (c *importCandidate) setBody(schema contract.Schema, required bool) {
	c.Route.PublicRequest.Format = "json"
	c.Route.ServiceRequest.Format = "json"
	c.Route.PublicRequest.Body = &schema
	c.Route.ServiceRequest.Body = &schema
	c.Route.PublicRequest.BodyRequired = required
	c.Route.ServiceRequest.BodyRequired = required
	c.copyBodyBindings(schema, "body")
}

func (c *importCandidate) copyBodyBindings(schema contract.Schema, path string) {
	if schema.Type == "object" {
		for _, key := range slices.Sorted(maps.Keys(schema.Properties)) {
			c.copyBodyBindings(schema.Properties[key], path+"."+key)
		}
		return
	}
	c.copyBinding(path)
}

func jsonSchema(content openapi3.Content) *openapi3.SchemaRef {
	if mediaType := content["application/json"]; mediaType != nil {
		return mediaType.Schema
	}
	return nil
}

func importedSchema(ref *openapi3.SchemaRef, request bool, depth int, warnings *[]string) (contract.Schema, bool) {
	if ref == nil || ref.Value == nil || depth > 8 {
		return contract.Schema{}, false
	}
	in := ref.Value
	if len(in.AllOf)+len(in.AnyOf)+len(in.OneOf) != 0 || in.Not != nil || in.Type == nil {
		return contract.Schema{}, false
	}
	var kind string
	nullable := in.Nullable
	for _, name := range in.Type.Slice() {
		if name == "null" && len(in.Type.Slice()) > 1 {
			nullable = true
		} else if kind == "" {
			kind = name
		} else {
			return contract.Schema{}, false
		}
	}
	out := contract.Schema{Type: kind, Nullable: nullable, Description: in.Description}
	// Unhandled constraints require manual review. Fields remain closed even when
	// the service document omitted or allowed additional object properties.
	if in.Pattern != "" || in.ExclusiveMin.IsSet() || in.ExclusiveMax.IsSet() || in.MultipleOf != nil ||
		in.Format == "binary" || in.AdditionalProperties.Schema != nil || (in.AdditionalProperties.Has != nil && *in.AdditionalProperties.Has) {
		const warning = "Unsupported schema constraints or additional properties were omitted. Review inferred definitions."
		if !slices.Contains(*warnings, warning) {
			*warnings = append(*warnings, warning)
		}
	}
	for _, value := range in.Enum {
		raw, err := json.Marshal(value)
		if err != nil {
			return contract.Schema{}, false
		}
		out.Enum = append(out.Enum, raw)
	}
	switch kind {
	case "object":
		if len(in.Properties) == 0 && (in.AdditionalProperties.Schema != nil || (in.AdditionalProperties.Has != nil && *in.AdditionalProperties.Has)) {
			return contract.Schema{}, false
		}
		out.Properties = map[string]contract.Schema{}
		keys := slices.Sorted(maps.Keys(in.Properties))
		for _, key := range keys {
			child := in.Properties[key]
			if child == nil || child.Value == nil || (request && child.Value.ReadOnly) || (!request && child.Value.WriteOnly) {
				continue
			}
			if !contract.Identifier(key) || slices.Contains([]string{"__proto__", "constructor", "prototype"}, key) {
				continue
			}
			field, ok := importedSchema(child, request, depth+1, warnings)
			if !ok {
				const warning = "A field with an unsupported schema was omitted. Review the candidate before saving."
				if !slices.Contains(*warnings, warning) {
					*warnings = append(*warnings, warning)
				}
				continue
			}
			out.Properties[key] = field
			if slices.Contains(in.Required, key) {
				out.Required = append(out.Required, key)
			}
		}
	case "array":
		item, ok := importedSchema(in.Items, request, depth+1, warnings)
		if !ok {
			return contract.Schema{}, false
		}
		out.Items = &item
		out.MinItems, out.MaxItems = schemaBounds(in.MinItems, in.MaxItems)
	case "number", "integer":
		out.Minimum, out.Maximum = schemaNumber(in.Min), schemaNumber(in.Max)
	case "string":
		out.MinLength, out.MaxLength = schemaBounds(in.MinLength, in.MaxLength)
		if slices.Contains([]string{"date", "date-time", "email", "uuid"}, in.Format) {
			out.Format = in.Format
		}
	case "boolean", "null":
	default:
		return contract.Schema{}, false
	}
	return out, true
}

func schemaNumber(value *float64) *json.Number {
	if value == nil {
		return nil
	}
	number := json.Number(strconv.FormatFloat(*value, 'g', -1, 64))
	return &number
}

func schemaBounds(min uint64, max *uint64) (lower, upper *int) {
	if min > 0 && min <= 1<<30 {
		value := int(min)
		lower = &value
	}
	if max != nil && *max <= 1<<30 {
		value := int(*max)
		upper = &value
	}
	return lower, upper
}

func importSuccessfulResponse(c *importCandidate, responses *openapi3.Responses) {
	if responses == nil {
		c.warn("Define successful service statuses and review the response projection.")
		return
	}
	statuses := responses.Keys()
	slices.Sort(statuses)
	var accepted []int
	var mapped bool
	for _, status := range statuses {
		if strings.EqualFold(status, "2xx") {
			c.warn("A success status range requires explicit success statuses.")
		}
		code, err := strconv.Atoi(status)
		if err != nil || code < 200 || code > 299 {
			continue
		}
		accepted = append(accepted, code)
		success := responses.Value(status)
		if !mapped && code != 204 && code != 205 && success != nil && success.Value != nil {
			content := success.Value.Content
			if content["text/event-stream"] != nil {
				c.Route.PublicResponse.Mode, c.Route.PublicResponse.Format = "events", "sse"
				c.Route.PublicResponse.Events = importEventSchemas(content["text/event-stream"], c.extensions.stream, &c.warnings)
				c.warn("SSE requires explicit service event mappings and lifecycle settings.")
				mapped = true
			} else if media := content[contract.NDJSONMediaType]; media != nil && len(content) == 1 && media.ItemSchema != nil {
				item := media.ItemSchema
				if c.extensions.stream != nil && c.extensions.stream.EmitErrorRecord && item.Value != nil && len(item.Value.OneOf) == 2 {
					for _, variant := range item.Value.OneOf {
						if variant != nil && variant.Value != nil && variant.Value.Properties[contract.NDJSONErrorField] == nil {
							item = variant
						}
					}
				}
				if schema, ok := importedSchema(item, false, 0, &c.warnings); ok {
					c.Route.PublicResponse.Mode, c.Route.PublicResponse.Format = "records", "ndjson"
					c.setResponse(schema)
					c.warn("Review the NDJSON record projection and explicitly define the completion contract.")
					mapped = true
				} else {
					c.requiresResponse = true
					c.warn("The NDJSON response requires a supported record itemSchema.")
				}
			} else if content[contract.NDJSONMediaType] != nil || content["application/jsonl"] != nil {
				c.Status = "unsupported"
				c.diagnose("UNSUPPORTED_MEDIA", "This record stream lacks a supported NDJSON item schema.", "Declare application/x-ndjson with an explicit record itemSchema.")
			} else if schema, ok := importedSchema(jsonSchema(content), false, 0, &c.warnings); ok && len(content) == 1 {
				c.setResponse(schema)
				mapped = true
			} else if media := importedRawMedia(content); len(media) > 0 && len(media) == len(content) {
				c.Route.ResponseMode = "passthrough"
				c.Route.PublicResponse.Format = "raw"
				c.Route.PublicResponse.Raw = &contract.RawBodySpec{MediaTypes: media, MaxBytes: 16 << 20}
				c.Route.TransferPolicy = defaultTransferPolicy()
				c.diagnose("OPAQUE_RESPONSE", "The whole opaque response body will be public.", "Review the service boundary, allowed media types and proposed 16 MiB body limit.")
				mapped = true
			} else if len(content) > 0 {
				c.warn("The successful response uses unsupported or mixed media or schema.")
				c.requiresResponse = true
			}
		}
	}
	if len(accepted) > 0 {
		if mapped {
			accepted = slices.DeleteFunc(accepted, func(code int) bool {
				return code == 204 || code == 205 || c.Route.PublicResponse.Raw != nil && code == 206
			})
		}
		if len(accepted) == 0 {
			c.warn("No complete-body success status was imported. Configure the service outcome explicitly.")
			return
		}
		primary := accepted[0]
		if primary != 204 && primary != 205 && primary != 206 {
			c.Route.PublicResponse.Status = primary
		}
		c.Route.Outcome.SuccessStatuses = accepted
	}
	if len(accepted) != 1 || (!mapped && accepted[0] != 204 && accepted[0] != 205) {
		c.warn("Review the success statuses and projection. Configure application-level errors explicitly.")
	}
}

func (c *importCandidate) setResponse(schema contract.Schema) {
	projection := projectionFor(schema, "")
	c.Route.PublicResponse.Schema = &schema
	c.Route.PublicResponse.Mapping = &projection
}

func projectionFor(schema contract.Schema, from string) contract.Projection {
	p := contract.Projection{From: from}
	if schema.Type == "object" {
		p.Properties = make(map[string]contract.Projection, len(schema.Properties))
		for name, property := range schema.Properties {
			p.Properties[name] = projectionFor(property, name)
		}
	}
	if schema.Type == "array" && schema.Items != nil {
		item := projectionFor(*schema.Items, "")
		p.Items = &item
	}
	return p
}

type exampleImport struct {
	Name     string          `json:"name"`
	Method   string          `json:"method"`
	Path     string          `json:"path"`
	Request  json.RawMessage `json:"request"`
	Response json.RawMessage `json:"response"`
}

func inferCandidate(in importInput) (importCandidate, error) {
	var example exampleImport
	if _, err := contract.DecodeJSON([]byte(in.Document)); err != nil {
		return importCandidate{}, errors.New("Submit one valid JSON example with unique field names")
	}
	if err := contract.DecodeDocument([]byte(in.Document), &example); err != nil ||
		(len(example.Request) == 0 && len(example.Response) == 0) {
		return importCandidate{}, errors.New("Submit a JSON object with a request or response sample")
	}
	name := strings.TrimSpace(example.Name)
	if name == "" {
		name = "JSON example"
	}
	method := strings.ToUpper(strings.TrimSpace(example.Method))
	if method == "" {
		method = "POST"
	}
	path := strings.TrimSpace(example.Path)
	if path == "" {
		path = "/example"
	}
	if err := contract.ValidateServicePath(path); err != nil {
		return importCandidate{}, err
	}
	candidate := baseCandidate(in, name, path, method)
	candidate.ID = method + " " + path
	candidate.Source = importSource{Method: method, Path: path, Pointer: "#"}
	candidate.proposePublicPath()
	candidate.diagnose("INFERRED_SAMPLE", "Sample values only infer field types.", "Review required fields, limits and business outcomes.")
	importParameters(&candidate)
	for _, direction := range []struct {
		name string
		raw  json.RawMessage
	}{{"request", example.Request}, {"response", example.Response}} {
		if len(direction.raw) == 0 {
			continue
		}
		value, err := contract.DecodeJSON(direction.raw)
		if err != nil {
			return importCandidate{}, fmt.Errorf("Invalid %s JSON sample", direction.name)
		}
		object, ok := value.(map[string]any)
		if !ok {
			return importCandidate{}, fmt.Errorf("The %s sample must be a JSON object", direction.name)
		}
		schema, ok := exampleSchema(object, 0)
		if !ok {
			return importCandidate{}, fmt.Errorf("The %s sample contains unsupported keys, nested data or inconsistent arrays", direction.name)
		}
		if direction.name == "request" {
			candidate.setBody(schema, false)
		} else {
			candidate.setResponse(schema)
		}
	}
	annotateCandidate(&candidate)
	return candidate, nil
}

func exampleSchema(value any, depth int) (contract.Schema, bool) {
	if depth > 8 {
		return contract.Schema{}, false
	}
	switch v := value.(type) {
	case map[string]any:
		schema := contract.Schema{Type: "object", Properties: map[string]contract.Schema{}}
		for key, child := range v {
			if !contract.Identifier(key) || slices.Contains([]string{"__proto__", "constructor", "prototype"}, key) {
				return contract.Schema{}, false
			}
			field, ok := exampleSchema(child, depth+1)
			if !ok {
				return contract.Schema{}, false
			}
			schema.Properties[key] = field
		}
		return schema, true
	case []any:
		if len(v) == 0 {
			return contract.Schema{}, false
		}
		first, ok := exampleSchema(v[0], depth+1)
		if !ok {
			return contract.Schema{}, false
		}
		canonical, _ := json.Marshal(first)
		for _, item := range v[1:] {
			next, valid := exampleSchema(item, depth+1)
			raw, _ := json.Marshal(next)
			if !valid || string(canonical) != string(raw) {
				return contract.Schema{}, false
			}
		}
		return contract.Schema{Type: "array", Items: &first}, true
	case json.Number:
		kind := "number"
		if !strings.ContainsAny(v.String(), ".eE") {
			kind = "integer"
		}
		return contract.Schema{Type: kind}, true
	case string:
		return contract.Schema{Type: "string"}, true
	case bool:
		return contract.Schema{Type: "boolean"}, true
	case nil:
		return contract.Schema{Type: "null"}, true
	default:
		return contract.Schema{}, false
	}
}

func annotateCandidate(c *importCandidate) {
	if err := validateDraft(c.Route); err != nil {
		c.warn("Adjust this candidate before saving. " + err.Error())
	}
	for _, warning := range c.warnings {
		c.diagnose("REQUIRES_EXPLICIT_CONTRACT", warning, "Supply the complete reviewed contract for this operation.")
	}
	if len(c.warnings) > 0 && c.Status == "ready" {
		c.Status = "needs_review"
	}
	c.warnings = nil
}

func defaultTransferPolicy() *contract.TransferPolicy {
	return &contract.TransferPolicy{MaxDurationMS: 300000, IdleTimeoutMS: 30000, WriteTimeoutMS: 15000}
}

func importedRawMedia(content openapi3.Content) []string {
	media := []string{}
	for _, kind := range slices.Sorted(maps.Keys(content)) {
		if kind == "application/json" || strings.HasSuffix(kind, "+json") || kind == "text/event-stream" {
			continue
		}
		spec := &contract.RawBodySpec{MediaTypes: []string{kind}, MaxBytes: 16 << 20}
		if spec.Validate(false) == nil {
			media = append(media, kind)
		}
		if len(media) == 16 {
			break
		}
	}
	return media
}
