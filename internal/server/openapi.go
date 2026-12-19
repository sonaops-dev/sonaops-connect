package server

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) openAPI(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		platform.Problem(w, http.StatusBadRequest, "Invalid API catalog filter")
		return
	}
	for key, values := range query {
		if (key != "product_id" && key != "group_id") || len(values) != 1 || !platform.IsUUID(values[0]) {
			platform.Problem(w, http.StatusBadRequest, "Invalid API catalog filter")
			return
		}
	}
	routes, err := s.publicRoutes(r.Context(), actor(r.Context()).DeveloperID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	id, productID, groupID := chi.URLParam(r, "id"), query.Get("product_id"), query.Get("group_id")
	routes = slices.DeleteFunc(routes, func(route contract.PublicAPI) bool {
		return id != "" && route.ID != id || productID != "" && route.ProductID != productID ||
			groupID != "" && route.GroupID != groupID
	})
	if id != "" && len(routes) == 0 {
		platform.Problem(w, http.StatusNotFound, "API not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, publicDocument(routes, s.issuer))
}

type jsonObject = map[string]any

func publicDocument(routes []contract.PublicAPI, issuer string) jsonObject {
	paths := make(map[string]jsonObject)
	documentPath := map[string]string{}
	for _, route := range routes {
		shape := contract.Shape(contract.Route{Path: route.Path})
		path, exists := documentPath[shape]
		if !exists {
			path = route.Path
			documentPath[shape] = path
			paths[path] = jsonObject{}
		}
		operation := publicOperation(route, path)
		if route.Task != nil {
			links := map[string]string{}
			for _, peer := range routes {
				if peer.Task != nil && peer.Task.Family == route.Task.Family && peer.Task.Version == route.Task.Version {
					links[peer.Task.Role] = peer.Path
				}
			}
			taskExtension := jsonObject{
				"family":                   route.Task.Family,
				"version":                  route.Task.Version,
				"role":                     route.Task.Role,
				"result_mode":              route.Task.ResultMode,
				"status_retention_seconds": route.Task.StatusRetentionSeconds,
				"result_retention_seconds": route.Task.ResultRetentionSeconds,
				"retry_after_seconds":      route.Task.RetryAfterSeconds,
				"operations":               links,
				"states":                   contract.TaskStates,
				"ownership":                "service validates trusted developer and application identity",
			}
			if route.Task.FileInput != "" {
				taskExtension["file_input"] = route.Task.FileInput
			}
			operation["x-sonaops-task"] = taskExtension
		}
		paths[path][strings.ToLower(route.Method)] = operation
	}
	return jsonObject{
		"openapi": "3.2.0", "info": jsonObject{"title": "Sonaops Connect", "version": "1.0.0"},
		"servers": []jsonObject{{"url": issuer}}, "paths": paths,
		"security": []jsonObject{{"clientCredentials": []string{}}},
		"components": jsonObject{"securitySchemes": jsonObject{"clientCredentials": jsonObject{
			"type": "oauth2", "flows": jsonObject{"clientCredentials": jsonObject{
				"tokenUrl": issuer + "/oauth/token", "scopes": jsonObject{},
			}},
		}}},
	}
}

func publicOperation(route contract.PublicAPI, path string) jsonObject {
	out := jsonObject{"summary": route.Name, "description": route.Description, "operationId": route.ID}
	if route.Group != "" {
		out["tags"] = []string{route.Group}
	}
	if v := route.ConsumerVersion; v != nil {
		out["x-sonaops-consumer-version"] = v
		out["deprecated"] = v.State == contract.ConsumerDeprecated
	}
	parameters := documentParameters(route.PublicRequest, route.Path, path)
	if task := route.Task; task != nil && task.Role == "submit" && task.FileInput == contract.TaskFileRaw {
		parameters = append(parameters, jsonObject{
			"name": "Content-Digest", "in": "header", "required": true,
			"description": "RFC 9530 SHA-256 digest of the exact uploaded bytes, including multipart framing when used.",
			"schema":      jsonObject{"type": "string", "pattern": "^sha-256=:[A-Za-z0-9+/]{43}=:$"},
		})
	}
	if p := route.StreamPolicy; p != nil && p.Resume == contract.StreamResumeService {
		parameters = append(parameters, jsonObject{
			"name": "Last-Event-ID", "in": "header", "required": false,
			"description": "Last processed event ID. The service can replay events within the declared retention window. Event IDs may be received more than once.",
			"schema":      jsonObject{"type": "string", "minLength": 1, "maxLength": contract.MaxStreamCursorBytes, "pattern": "^[!-+--~]+$"},
		})
	}
	if route.CallPolicy != nil && route.CallPolicy.Idempotency != nil {
		description := "Durable key bound to the caller and operation. Keep the original key until the outcome is known."
		if route.CallPolicy.Idempotency.ResultPath != "" {
			description = "Durable key bound to the caller and operation. After an unknown outcome, query the declared recovery operation with the original key."
		}
		parameters = append(parameters, jsonObject{
			"name": "Idempotency-Key", "in": "header", "required": true,
			"description": description,
			"schema":      jsonObject{"type": "string", "minLength": 8, "maxLength": 128},
		})
		out["x-sonaops-idempotency"] = route.CallPolicy.Idempotency
	}
	if len(parameters) > 0 {
		out["parameters"] = parameters
	}
	out["x-sonaops-request-mode"] = route.RequestMode
	out["x-sonaops-response-mode"] = route.ResponseMode
	if len(route.SuccessStatuses) > 0 {
		out["x-sonaops-success-statuses"] = route.SuccessStatuses
	}
	if len(route.ErrorStatuses) > 0 {
		out["x-sonaops-error-statuses"] = route.ErrorStatuses
	}
	if route.PublicRequest.Format == "json" && route.RequestMode == "passthrough" {
		out["requestBody"] = jsonObject{"required": route.PublicRequest.BodyRequired, "content": jsonContent(jsonObject{})}
	}
	if body := route.PublicRequest.Body; body != nil {
		out["requestBody"] = jsonObject{"required": route.PublicRequest.BodyRequired, "content": jsonContent(body)}
	}
	if route.PublicRequest.Raw != nil {
		out["requestBody"] = jsonObject{"required": route.PublicRequest.BodyRequired, "content": rawContent(route.PublicRequest.Raw)}
	}
	if route.TransferPolicy != nil {
		out["x-sonaops-transfer-policy"] = route.TransferPolicy
	}
	if route.StreamPolicy != nil {
		out["x-sonaops-stream"] = route.StreamPolicy
	}
	if route.WebSocketPolicy != nil {
		out["x-sonaops-websocket"] = route.WebSocketPolicy
	}
	out["responses"] = documentResponses(route)
	return out
}

func documentParameters(request contract.RequestSpec, routePath, documentPath string) []jsonObject {
	var parameters []jsonObject
	original := strings.Split(routePath, "/")
	canonical := strings.Split(documentPath, "/")
	for i, segment := range original {
		if strings.HasPrefix(segment, "{") {
			name := segment[1 : len(segment)-1]
			parameter := request.Path[name]
			parameters = append(parameters, documentParameter(canonical[i][1:len(canonical[i])-1], "path", parameter))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(request.Query)) {
		parameters = append(parameters, documentParameter(name, "query", request.Query[name]))
	}
	for _, name := range slices.Sorted(maps.Keys(request.Headers)) {
		parameters = append(parameters, documentParameter(name, "header", request.Headers[name]))
	}
	return parameters
}

func documentParameter(name, location string, parameter contract.Parameter) jsonObject {
	schema := parameter.Schema
	if len(parameter.Default) != 0 {
		schema.Default = parameter.Default
	}
	out := jsonObject{"name": name, "in": location, "required": parameter.Required || location == "path", "schema": schema}
	if parameter.Schema.Type == "array" && location == "query" {
		out["style"], out["explode"] = "form", true
	}
	return out
}

func documentResponses(route contract.PublicAPI) jsonObject {
	if len(route.SuccessStatuses) > 0 {
		platformError := documentResponse("Gateway error", jsonObject{"type": "null"}, nil)
		responses := jsonObject{"default": platformError}
		var schema any = jsonObject{}
		if route.PublicResponse.Schema != nil {
			schema = route.PublicResponse.Schema
		}
		for _, status := range slices.Concat(route.SuccessStatuses, route.ErrorStatuses) {
			response := jsonObject{"description": "Complete service response without an envelope", "headers": platformError["headers"]}
			if status != 204 && status != 205 {
				data := schema
				if status >= 400 {
					response["description"] = "Service business response or gateway error"
					data = jsonObject{"anyOf": []any{schema, platformError["content"].(jsonObject)["application/json"].(jsonObject)["schema"]}}
				}
				response["content"] = jsonContent(data)
			}
			responses[strconv.Itoa(status)] = response
		}
		return responses
	}
	successStatus := route.PublicResponse.Status
	successData := any(jsonObject{"type": "null"})
	if route.PublicResponse.Schema != nil {
		successData = route.PublicResponse.Schema
	}
	responses := jsonObject{
		strconv.Itoa(successStatus): documentResponse("Successful response", successData, []string{"OK"}),
		"default":                   documentResponse("Error response", jsonObject{"type": "null"}, nil),
	}
	if route.Task != nil && route.Task.Role != "events" && route.Task.Role != "result" {
		success := responses[strconv.Itoa(successStatus)].(jsonObject)
		headers := success["headers"].(jsonObject)
		headers["Location"] = jsonObject{
			"description": "Local public task status URL",
			"schema":      jsonObject{"type": "string", "format": "uri-reference"},
		}
		headers["Retry-After"] = jsonObject{
			"description": "Polling delay in seconds, present only while queued or running",
			"schema":      jsonObject{"type": "integer", "minimum": 1, "maximum": 300},
		}
		headers["Cache-Control"] = jsonObject{"schema": jsonObject{"type": "string", "const": "no-store"}}
	}
	if route.PublicResponse.Raw != nil {
		responses[strconv.Itoa(successStatus)] = jsonObject{"description": "Opaque streamed body; service defines its public data boundary", "content": rawContent(route.PublicResponse.Raw), "headers": jsonObject{
			"Content-Disposition": jsonObject{"schema": jsonObject{"type": "string"}},
			"X-Request-ID":        jsonObject{"schema": jsonObject{"type": "string"}},
		}}
	}
	if route.WebSocketPolicy != nil {
		responses["101"] = jsonObject{
			"description": "WebSocket session. Authenticate the HTTP upgrade with a Bearer token and send JSON text messages.",
			"headers":     jsonObject{"Upgrade": jsonObject{"schema": jsonObject{"type": "string", "const": "websocket"}}},
		}
	}
	if route.PublicResponse.Mode == "events" {
		events := make([]jsonObject, 0, len(route.PublicResponse.Events))
		for _, name := range slices.Sorted(maps.Keys(route.PublicResponse.Events)) {
			event := route.PublicResponse.Events[name]
			properties := jsonObject{
				"event": jsonObject{"type": "string", "const": name},
				"data": jsonObject{
					"type":             "string",
					"contentMediaType": "application/json",
					"contentSchema":    event.Schema,
				},
			}
			required := []string{"event", "data"}
			if p := route.StreamPolicy; p != nil && p.Resume == contract.StreamResumeService && p.ErrorEvent != name {
				properties["id"] = jsonObject{"type": "string", "minLength": 1, "maxLength": contract.MaxStreamCursorBytes, "pattern": "^[!-+--~]+$"}
				required = append(required, "id")
			}
			events = append(events, jsonObject{
				"type":                 "object",
				"required":             required,
				"additionalProperties": false,
				"properties":           properties,
			})
		}
		responses[strconv.Itoa(successStatus)] = jsonObject{"description": "Server-sent event stream", "content": jsonObject{"text/event-stream": jsonObject{"itemSchema": jsonObject{"oneOf": events}}}}
	}
	if route.PublicResponse.Mode == "records" && route.PublicResponse.Format == "ndjson" {
		var itemSchema any = route.PublicResponse.Schema
		if route.StreamPolicy != nil && route.StreamPolicy.EmitErrorRecord {
			itemSchema = jsonObject{"oneOf": []any{itemSchema, contract.NDJSONErrorSchema()}}
		}
		responses[strconv.Itoa(successStatus)] = jsonObject{
			"description": "Incremental newline-delimited JSON records",
			"content":     jsonObject{contract.NDJSONMediaType: jsonObject{"itemSchema": itemSchema}},
		}
	}
	errors := map[int][]contract.PublicError{}
	for _, e := range route.ErrorResponses {
		errors[e.Status] = append(errors[e.Status], e)
	}
	for status, rules := range errors {
		codes := make([]string, 0, len(rules))
		messages := make([]string, 0, len(rules))
		for _, rule := range rules {
			if !slices.Contains(codes, rule.Code) {
				codes = append(codes, rule.Code)
			}
			if !slices.Contains(messages, rule.Message) {
				messages = append(messages, rule.Message)
			}
		}
		responses[strconv.Itoa(status)] = documentResponse(strings.Join(messages, " / "), jsonObject{"type": "null"}, codes)
	}
	return responses
}

func documentResponse(description string, data any, codes []string) jsonObject {
	code := jsonObject{"type": "string"}
	if len(codes) > 0 {
		code["enum"] = codes
	}
	schema := jsonObject{
		"type":     "object",
		"required": []string{"code", "message", "timestamp", "request_id", "data"},
		"properties": jsonObject{
			"code": code, "message": jsonObject{"type": "string"},
			"timestamp":  jsonObject{"type": "string", "format": "date-time"},
			"request_id": jsonObject{"type": "string"},
			"data":       data, "details": jsonObject{},
		},
	}
	return jsonObject{
		"description": description, "content": jsonContent(schema),
		"headers": jsonObject{"X-Request-ID": jsonObject{"schema": jsonObject{"type": "string"}}},
	}
}

func jsonContent(schema any) jsonObject {
	return jsonObject{"application/json": jsonObject{"schema": schema}}
}

func rawContent(spec *contract.RawBodySpec) jsonObject {
	content := jsonObject{}
	for _, media := range spec.MediaTypes {
		content[media] = jsonObject{"schema": jsonObject{"type": "string", "format": "binary"}, "x-sonaops-max-bytes": spec.MaxBytes}
	}
	return content
}
