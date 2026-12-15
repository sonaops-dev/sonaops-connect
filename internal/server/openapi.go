package server

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type importInput struct {
	GroupID    string `json:"group_id"`
	UpstreamID string `json:"upstream_id"`
	Document   string `json:"document"`
}

func (s *service) importAPIs(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !decode(w, r, &in, 2<<20) {
		return
	}
	if !platform.IsUUID(in.GroupID) || !platform.IsUUID(in.UpstreamID) {
		platform.Problem(w, 400, "Invalid group or upstream")
		return
	}
	if len(in.Document) > 512<<10 {
		platform.Problem(w, 400, "OpenAPI file must be 512 KB or smaller")
		return
	}
	routes, err := convertOpenAPI(in)
	if err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		for i := range routes {
			if err := saveDraft(r.Context(), tx, &routes[i], ""); err != nil {
				return err
			}
			if err := audit(r.Context(), tx, "api.imported", routes[i].ID); err != nil {
				return err
			}
		}
		return nil
	}) {
		platform.JSON(w, 201, map[string]any{"imported": len(routes), "apis": routes})
	}
}

var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

func convertOpenAPI(in importInput) ([]contract.Route, error) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	doc, err := loader.LoadFromData([]byte(in.Document))
	if err != nil || doc.Paths == nil || !strings.HasPrefix(doc.OpenAPI, "3.") {
		return nil, errors.New("Could not read the OpenAPI 3.x file. Use JSON or YAML with internal references.")
	}
	routes := make([]contract.Route, 0)
	for _, path := range slices.Sorted(maps.Keys(doc.Paths.Map())) {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		for _, method := range methods {
			op := item.GetOperation(method)
			if op == nil {
				continue
			}
			route := operationDraft(in, item, op, path, method)
			if err := validateDraft(route); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			routes = append(routes, route)
			if len(routes) > 100 {
				return nil, errors.New("Import up to 100 operations at a time. Split the file by API group.")
			}
		}
	}
	if len(routes) == 0 {
		return nil, errors.New("No GET, POST, PUT, PATCH, or DELETE operations to import")
	}
	return routes, nil
}

func operationDraft(in importInput, item *openapi3.PathItem, op *openapi3.Operation, path, method string) contract.Route {
	name := strings.TrimSpace(op.Summary)
	if name == "" {
		name = op.OperationID
	}
	if name == "" {
		name = method + " " + path
	}
	publicPath := path
	if !strings.HasPrefix(path, "/openapi/") {
		publicPath = "/openapi" + path
	}
	if path == "/" {
		publicPath = "/openapi/root"
	}
	route := contract.Route{
		Name: name, Description: op.Description, GroupID: in.GroupID, UpstreamID: in.UpstreamID,
		Method: method, Path: publicPath, UpstreamMethod: method, UpstreamPath: path,
		TimeoutMS: 2000, RatePerMinute: 120, Request: []contract.Field{}, Response: []contract.Field{}, Errors: []contract.ErrorRule{},
	}
	params := map[string]*openapi3.Parameter{}
	for _, list := range []openapi3.Parameters{item.Parameters, op.Parameters} {
		for _, ref := range list {
			if ref == nil || ref.Value == nil {
				continue
			}
			p := ref.Value
			if (p.In == "path" || p.In == "query") && contract.Identifier(p.Name) {
				params[p.In+"."+p.Name] = p
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		p := params[key]
		kind := scalarKind(p.Schema)
		if kind == "" {
			kind = "string"
		}
		route.Request = append(route.Request, contract.Field{From: key, To: key, Type: kind, Required: p.Required || p.In == "path"})
	}
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		body := op.RequestBody.Value
		appendSchemaFields(&route.Request, jsonSchema(body.Content), "", body.Required, true, 0)
	}
	if op.Responses != nil {
		statuses := op.Responses.Keys()
		slices.Sort(statuses)
		for _, status := range statuses {
			code, err := strconv.Atoi(status)
			if err != nil || code < 200 || code >= 300 {
				continue
			}
			ref := op.Responses.Value(status)
			if ref != nil && ref.Value != nil {
				appendSchemaFields(&route.Response, jsonSchema(ref.Value.Content), "", false, false, 0)
				if len(route.Response) > 0 {
					break
				}
			}
		}
	}
	return route
}

func jsonSchema(content openapi3.Content) *openapi3.SchemaRef {
	if mediaType := content["application/json"]; mediaType != nil {
		return mediaType.Schema
	}
	return nil
}

func scalarKind(ref *openapi3.SchemaRef) string {
	if ref == nil || ref.Value == nil || ref.Value.Type == nil {
		return ""
	}
	for _, kind := range []string{"string", "boolean", "integer", "number"} {
		if ref.Value.Type.Is(kind) {
			return kind
		}
	}
	return ""
}

func appendSchemaFields(out *[]contract.Field, ref *openapi3.SchemaRef, path string, required, request bool, depth int) {
	if ref == nil || ref.Value == nil || depth > 8 || len(*out) > 64 {
		return
	}
	schema := ref.Value
	for _, key := range slices.Sorted(maps.Keys(schema.Properties)) {
		if !contract.Identifier(key) || key == "__proto__" || key == "constructor" || key == "prototype" {
			continue
		}
		child := schema.Properties[key]
		fieldPath := key
		if path != "" {
			fieldPath = path + "." + key
		}
		if child == nil || child.Value == nil || (request && child.Value.ReadOnly) || (!request && child.Value.WriteOnly) {
			continue
		}
		isRequired := required && slices.Contains(schema.Required, key)
		kind := scalarKind(child)
		if kind != "" {
			if request {
				target := "body." + fieldPath
				*out = append(*out, contract.Field{From: target, To: target, Type: kind, Required: isRequired})
			} else {
				*out = append(*out, contract.Field{From: fieldPath, To: fieldPath})
			}
			continue
		}
		appendSchemaFields(out, child, fieldPath, isRequired, request, depth+1)
	}
}

func (s *service) openAPI(w http.ResponseWriter, r *http.Request) {
	routes, err := s.publicRoutes(r.Context(), actor(r.Context()).DeveloperID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if id := chi.URLParam(r, "id"); id != "" {
		filtered := make([]contract.Route, 0, 1)
		for _, route := range routes {
			if route.ID == id {
				filtered = append(filtered, route)
				break
			}
		}
		if len(filtered) == 0 {
			platform.Problem(w, 404, "API not found")
			return
		}
		routes = filtered
	}
	platform.JSON(w, 200, publicDocument(routes, s.issuer))
}

type jsonObject = map[string]any

func publicDocument(routes []contract.Route, issuer string) jsonObject {
	paths := make(map[string]jsonObject)
	for _, route := range routes {
		if paths[route.Path] == nil {
			paths[route.Path] = jsonObject{}
		}
		paths[route.Path][strings.ToLower(route.Method)] = publicOperation(route)
	}
	return jsonObject{
		"openapi": "3.1.0", "info": jsonObject{"title": "Sonaops Open API", "version": "1.0.0"},
		"servers": []jsonObject{{"url": issuer}}, "paths": paths,
		"security": []jsonObject{{"clientCredentials": []string{}}},
		"components": jsonObject{"securitySchemes": jsonObject{"clientCredentials": jsonObject{
			"type": "oauth2", "flows": jsonObject{"clientCredentials": jsonObject{
				"tokenUrl": issuer + "/oauth/token", "scopes": jsonObject{},
			}},
		}}},
	}
}

func schemaObject() jsonObject {
	return jsonObject{"type": "object", "properties": jsonObject{}}
}

func fieldSchema(kind string) jsonObject {
	if kind == "" {
		return jsonObject{}
	}
	return jsonObject{"type": kind}
}

func schemaProperty(root jsonObject, path string, schema jsonObject, required bool) {
	segment, rest, nested := strings.Cut(path, ".")
	properties := root["properties"].(jsonObject)
	if nested {
		object, found := properties[segment].(jsonObject)
		if !found || object["properties"] == nil {
			object = schemaObject()
			properties[segment] = object
		}
		schemaProperty(object, rest, schema, required)
	} else {
		if object, exists := properties[segment].(jsonObject); !exists || object["properties"] == nil {
			properties[segment] = schema
		}
	}
	existing, _ := root["required"].([]string)
	if required && !slices.Contains(existing, segment) {
		root["required"] = append(existing, segment)
	}
}

func publicOperation(route contract.Route) jsonObject {
	out := jsonObject{"summary": route.Name, "description": route.Description, "tags": []string{route.Group}, "operationId": route.ID}
	body := schemaObject()
	pathFields := map[string]jsonObject{}
	queryFields := map[string]jsonObject{}
	for _, f := range route.Request {
		kind, name, _ := strings.Cut(f.From, ".")
		schema := fieldSchema(f.Type)
		switch kind {
		case "body":
			schemaProperty(body, name, schema, f.Required)
		case "path":
			pathFields[name] = schema
		case "query":
			required := f.Required || queryFields[name]["required"] == true
			queryFields[name] = jsonObject{"name": name, "in": "query", "required": required, "schema": schema}
		}
	}
	var parameters []jsonObject
	for segment := range strings.SplitSeq(route.Path, "/") {
		if strings.HasPrefix(segment, "{") {
			name := segment[1 : len(segment)-1]
			schema, found := pathFields[name]
			if !found {
				schema = fieldSchema("string")
			}
			parameters = append(parameters, jsonObject{"name": name, "in": "path", "required": true, "schema": schema})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(queryFields)) {
		parameters = append(parameters, queryFields[name])
	}
	if len(parameters) > 0 {
		out["parameters"] = parameters
	}
	if len(body["properties"].(jsonObject)) > 0 {
		_, required := body["required"]
		out["requestBody"] = jsonObject{"required": required, "content": jsonContent(body)}
	}
	data := schemaObject()
	for _, f := range route.Response {
		schemaProperty(data, f.To, fieldSchema(""), false)
	}
	responses := jsonObject{
		"2XX":     jsonObject{"description": "Successful response", "content": jsonContent(envelopeSchema(data))},
		"default": jsonObject{"description": "Error response", "content": jsonContent(envelopeSchema(jsonObject{"type": "null"}))},
	}
	for _, e := range route.Errors {
		status := strconv.Itoa(e.Status)
		if entry, exists := responses[status].(jsonObject); exists {
			entry["description"] = entry["description"].(string) + " / " + e.Message
		} else {
			responses[status] = jsonObject{"description": e.Message, "content": jsonContent(envelopeSchema(jsonObject{"type": "null"}))}
		}
	}
	out["responses"] = responses
	return out
}

func envelopeSchema(data jsonObject) jsonObject {
	schema := schemaObject()
	schemaProperty(schema, "code", fieldSchema("string"), true)
	schemaProperty(schema, "message", fieldSchema("string"), true)
	schemaProperty(schema, "timestamp", jsonObject{"type": "string", "format": "date-time"}, true)
	schemaProperty(schema, "request_id", fieldSchema("string"), true)
	schemaProperty(schema, "data", data, true)
	schemaProperty(schema, "details", fieldSchema(""), false)
	return schema
}

func jsonContent(schema jsonObject) jsonObject {
	return jsonObject{"application/json": jsonObject{"schema": schema}}
}
