package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sonaops/sonaops-connect/internal/contract"
	managementmcp "github.com/sonaops/sonaops-connect/internal/mcp"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
	"github.com/sonaops/sonaops-connect/internal/webhook"
)

type openAPIOperation struct {
	status   string
	request  any
	response any
}

var serviceReferencesSchema = func() *jsonschema.Schema {
	item, err := jsonschema.For[serviceReference](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[serviceReferenceStatus](): {Type: "string", Enum: []any{
			serviceReferencePublished, serviceReferenceUnpublished,
			serviceReferencePendingAttach, serviceReferencePendingSwitch,
		}},
	}})
	if err != nil {
		panic(err)
	}
	return &jsonschema.Schema{Type: "array", Items: item}
}()

func managementSchema[T any]() *jsonschema.Schema {
	overrides := map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[time.Time]():         {Type: "string", Format: "date-time"},
		reflect.TypeFor[serviceReferences](): serviceReferencesSchema,
		reflect.TypeFor[parameterValues](): {Type: "object", AdditionalProperties: &jsonschema.Schema{
			AnyOf: []*jsonschema.Schema{{Type: "string"}, {Type: "array", Items: &jsonschema.Schema{Type: "string"}}},
		}},
	}
	for _, enum := range contract.ManagementEnums() {
		values := make([]any, len(enum.Values))
		for i, value := range enum.Values {
			values[i] = value
		}
		overrides[enum.Type] = &jsonschema.Schema{Type: "string", Enum: values}
	}
	schema, err := managementmcp.SchemaFor[T](overrides)
	if err != nil {
		panic(err)
	}
	return schema
}

type managementCapabilities struct {
	Scopes []string `json:"scopes"`
}

func nonNullArray(schema *jsonschema.Schema) {
	schema.Type, schema.Types = "array", nil
}

func managementVersionsSchema() *jsonschema.Schema {
	schema := managementSchema[[]version]()
	nonNullArray(schema)
	properties := schema.Items.Properties
	for _, actor := range contract.ManagementActorTypes() {
		properties["actor_type"].Enum = append(properties["actor_type"].Enum, actor)
	}
	for _, key := range []string{"deployment", "current_deployment"} {
		deployment := properties[key].Properties
		deployment["status"].Enum = []any{
			deploymentSubmitted, deploymentDeploying, deploymentEffective,
			deploymentPartiallyFailed, deploymentOffline, deploymentSuperseded,
		}
		nonNullArray(deployment["instances"])
	}
	return schema
}

func managementShapes() map[string]openAPIOperation {
	apiSchema := managementSchema[api]()
	draft := managementSchema[apiDraftForm]()
	delete(draft.Properties, "consumer_version")
	draft.Properties["path"].Description = businessPathInputHelp
	draft.Properties["path"].Pattern = `^[^/]`
	createDraft := managementSchema[apiCreateForm]()
	delete(createDraft.Properties, "consumer_version")
	createDraft.Properties["path"] = draft.Properties["path"]
	createDraft.Properties["copy_source"].Description = "Source selection from the optional read-only API copy preview. Checked again at creation."
	release := managementSchema[releaseResult]()
	enabled := managementSchema[enabledInput]()
	policy := managementSchema[contract.RuntimePolicy]()
	bundle := managementSchema[contract.APIBundle]()
	plan := managementSchema[bundleImportPlan]()
	groupSchema := managementSchema[group]()
	groupForm := managementSchema[groupCreateInput]()
	apiPage := managementSchema[catalog.Page]()
	nonNullArray(apiPage.Properties["items"])
	lifecycle := managementSchema[apiLifecycleView]()
	nonNullArray(lifecycle.Properties["replacements"])
	serviceProbeSchema := managementSchema[serviceProbe]()
	nonNullArray(serviceProbeSchema.Properties["results"])
	performanceSchema := managementSchema[releasePerformance]()
	nonNullArray(performanceSchema.Properties["apis"])
	nonNullArray(performanceSchema.Properties["applications"])
	return map[string]openAPIOperation{
		"GET /grant-inventory": {"200", nil, managementSchema[inventoryReport]()},
		"GET /dependencies":    {"200", nil, managementSchema[dependencyReport]()},
		"GET /schemas":         {"200", nil, managementSchema[[]sharedSchemaView]()},
		"POST /schemas":        {"201", managementSchema[sharedSchemaInput](), managementSchema[sharedSchemaView]()},
		"PUT /schemas/{id}":    {"200", managementSchema[sharedSchemaInput](), managementSchema[sharedSchemaView]()},
		"POST /schemas/{id}/publish": {"200", managementSchema[struct {
			Generation int64 `json:"generation"`
		}](), managementSchema[contract.SchemaRevision]()},
		"GET /schemas/{id}/versions":                        {"200", nil, managementSchema[[]contract.SchemaRevision]()},
		"GET /schemas/{id}/impact":                          {"200", nil, managementSchema[schemaImpactView]()},
		"GET /overview":                                     {"200", nil, managementSchema[dashboard]()},
		"POST /developers/api-choices":                      {"200", managementSchema[grantChoiceQuery](), managementSchema[grantChoicePage]()},
		"POST /developers/{id}/api-choices":                 {"200", managementSchema[grantChoiceQuery](), managementSchema[grantChoicePage]()},
		"POST /applications/{id}/api-choices":               {"200", managementSchema[grantChoiceQuery](), managementSchema[grantChoicePage]()},
		"GET /developers":                                   {"200", nil, managementSchema[[]developer]()},
		"POST /developers":                                  {"201", managementSchema[contract.DeveloperCreate](), managementSchema[contract.DeveloperProvisionResult]()},
		"GET /developers/{id}":                              {"200", nil, managementSchema[developerDetailsResponse]()},
		"PUT /developers/{id}":                              {"204", managementSchema[developerProfile](), nil},
		"PATCH /developers/{id}":                            {"204", enabled, nil},
		"POST /developers/{id}/apis/preview":                {"201", managementSchema[grantPreviewInput](), managementSchema[grantPreview]()},
		"PUT /developers/{id}/apis":                         {"204", managementSchema[developerGrantForm](), nil},
		"POST /developers/{id}/account":                     {"200", managementSchema[developerAccountForm](), managementSchema[contract.DeveloperProvisionResult]()},
		"GET /applications/{id}/access/{apiID}":             {"200", nil, managementSchema[accessDiagnostic]()},
		"GET /applications":                                 {"200", nil, managementSchema[[]application]()},
		"PATCH /applications/{id}":                          {"200", managementSchema[applicationInput](), managementSchema[application]()},
		"GET /products":                                     {"200", nil, managementSchema[[]product]()},
		"POST /products":                                    {"201", managementSchema[productCreateInput](), managementSchema[product]()},
		"GET /products/{id}":                                {"200", nil, managementSchema[product]()},
		"PUT /products/{id}":                                {"200", managementSchema[productUpdateInput](), managementSchema[product]()},
		"DELETE /products/{id}":                             {"204", nil, nil},
		"GET /products/{id}/services":                       {"200", nil, managementSchema[[]productService]()},
		"PUT /products/{id}/services/{serviceID}":           {"204", nil, nil},
		"DELETE /products/{id}/services/{serviceID}":        {"204", nil, nil},
		"GET /api-groups":                                   {"200", nil, managementSchema[[]group]()},
		"POST /api-groups":                                  {"201", groupForm, groupSchema},
		"PUT /api-groups/{id}":                              {"200", managementSchema[groupUpdateInput](), groupSchema},
		"GET /services":                                     {"200", nil, managementSchema[[]serviceView]()},
		"GET /service-choices":                              {"200", nil, managementSchema[[]serviceChoice]()},
		"POST /services":                                    {"201", managementSchema[serviceCreateInput](), managementSchema[serviceRegistration]()},
		"GET /services/{id}":                                {"200", nil, managementSchema[serviceView]()},
		"PUT /services/{id}":                                {"200", managementSchema[serviceUpdateInput](), managementSchema[contract.Service]()},
		"PATCH /services/{id}":                              {"204", enabled, nil},
		"POST /services/{id}/test":                          {"200", managementSchema[struct{}](), serviceProbeSchema},
		"POST /services/{id}/preview":                       {"201", managementSchema[serviceDraftInput](), managementSchema[apiChangePreview]()},
		"POST /services/{id}/apply":                         {"200", managementSchema[serviceApplyInput](), release},
		"POST /services/{id}/restore":                       {"200", managementSchema[serviceRestoreInput](), managementSchema[struct{}]()},
		"GET /services/{id}/deployment":                     {"200", nil, managementSchema[serviceDeploymentView]()},
		"GET /services/{id}/history":                        {"200", nil, managementSchema[[]serviceHistoryRecord]()},
		"GET /services/{id}/auth-profiles":                  {"200", nil, managementSchema[[]authProfileView]()},
		"GET /webhooks/inbound-endpoints/{id}/bundle":       {"200", nil, managementSchema[contract.InboundBundle]()},
		"POST /webhooks/inbound-endpoints/bundle/preview":   {"200", managementSchema[contract.InboundBundle](), managementSchema[inboundPreview]()},
		"POST /webhooks/inbound-endpoints/bundle/import":    {"201", managementSchema[contract.InboundBundle](), managementSchema[inboundID]()},
		"GET /webhooks/inbound-endpoints":                   {"200", nil, managementSchema[[]inboundView]()},
		"POST /webhooks/inbound-endpoints":                  {"201", managementSchema[contract.InboundEndpoint](), managementSchema[inboundID]()},
		"PUT /webhooks/inbound-endpoints/{id}":              {"204", managementSchema[inboundDraft](), nil},
		"PATCH /webhooks/inbound-endpoints/{id}":            {"204", managementSchema[enabledInput](), nil},
		"POST /webhooks/inbound-endpoints/{id}/publish":     {"200", managementSchema[inboundGeneration](), managementSchema[releaseResult]()},
		"GET /webhooks/inbound-endpoints/{id}/receipts":     {"200", nil, managementSchema[[]inboundReceipt]()},
		"POST /webhooks/inbound-endpoints/{id}/credentials": {"201", managementSchema[webhookCredentialInput](), managementSchema[inboundID]()},
		"POST /webhooks/inbound-endpoints/{id}/credentials/{credentialID}/activate": {"204", managementSchema[webhookCredentialActivation](), nil},
		"POST /webhooks/inbound-endpoints/{id}/credentials/{credentialID}/revoke":   {"204", managementSchema[struct{}](), nil},
		"GET /event-types":                     {"200", nil, managementSchema[[]webhook.EventType]()},
		"POST /event-types/{id}/publish":       {"200", managementSchema[struct{}](), managementSchema[webhook.EventType]()},
		"POST /events":                         {"202", managementSchema[webhook.EventInput](), managementSchema[webhook.EventReceipt]()},
		"GET /event-endpoints":                 {"200", nil, managementSchema[[]webhook.Endpoint]()},
		"GET /event-endpoints/{id}/deliveries": {"200", nil, managementSchema[webhook.DeliveryPage]()},
		"GET /event-deliveries/{id}/attempts":  {"200", nil, managementSchema[[]webhook.Attempt]()},
		"POST /event-deliveries/{id}/replay":   {"202", managementSchema[struct{}](), managementSchema[webhook.Delivery]()},
		"PATCH /services/{id}/auth-profiles/{profileID}": {"204", managementSchema[struct {
			Enabled bool `json:"enabled"`
		}](), nil},
		"POST /services/{id}/auth-profiles": {"201", managementSchema[struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		}](), managementSchema[authProfileView]()},
		"POST /services/{id}/auth-profiles/{profileID}/credentials": {"201", managementSchema[struct {
			Secret contract.AuthSecret `json:"secret"`
		}](), managementSchema[struct {
			ID string `json:"id"`
		}]()},
		"POST /services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/activate": {"204", managementSchema[struct{}](), nil},
		"POST /services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/revoke":   {"204", managementSchema[struct{}](), nil},
		"POST /services/{id}/credentials":                                                   {"201", nil, managementSchema[issuedServiceKey]()},
		"POST /services/{id}/credentials/{credentialID}/activate":                           {"204", nil, nil},
		"POST /services/{id}/credentials/{credentialID}/discard":                            {"204", nil, nil},
		"GET /gateway-status":                              {"200", nil, managementSchema[gatewayStatusView]()},
		"GET /apis":                                        {"200", nil, apiPage},
		"GET /apis/{id}":                                   {"200", nil, apiSchema},
		"GET /apis/{id}/copy-preview":                      {"200", nil, managementSchema[apiCopyPreview]()},
		"POST /apis":                                       {"201", createDraft, apiSchema},
		"PUT /apis/{id}":                                   {"200", draft, apiSchema},
		"POST /apis/expression-check":                      {"200", managementSchema[expressionCheckInput](), managementSchema[expressionCheckResult]()},
		"POST /apis/preview":                               {"200", managementSchema[apiPreviewInput](), managementSchema[apiPreviewResult]()},
		"POST /apis/limits":                                {"200", managementSchema[apiLimitInput](), managementSchema[apiLimitPreview]()},
		"POST /apis/{id}/test/stream":                      {"200", managementSchema[draftTestForm](), nil},
		"POST /apis/{id}/test":                             {"200", managementSchema[draftTestForm](), managementSchema[draftTestResult]()},
		"PATCH /apis/{id}":                                 {"204", enabled, nil},
		"GET /apis/{id}/lifecycle":                         {"200", nil, lifecycle},
		"PATCH /apis/{id}/lifecycle":                       {"200", managementSchema[apiLifecycleInput](), release},
		"POST /task-templates/plan":                        {"200", managementSchema[taskTemplateInput](), managementSchema[taskTemplatePlan]()},
		"POST /task-templates":                             {"201", managementSchema[taskTemplateApply](), managementSchema[[]api]()},
		"POST /import":                                     {"200", managementSchema[importInput](), managementSchema[analyzeResponse]()},
		"POST /import/plan":                                {"200", managementSchema[apiImportPlanInput](), managementSchema[apiImportPlan]()},
		"POST /import/apply":                               {"201", managementSchema[apiImportApply](), managementSchema[[]api]()},
		"POST /publish/plan":                               {"201", managementSchema[apiPlanInput](), managementSchema[apiChangePreview]()},
		"GET /versions":                                    {"200", nil, managementVersionsSchema()},
		"GET /versions/{id}/apis":                          {"200", nil, managementSchema[[]releasedAPI]()},
		"GET /versions/{id}/performance":                   {"200", nil, performanceSchema},
		"GET /versions/{id}/diff":                          {"200", nil, managementSchema[releaseComparison]()},
		"POST /versions/{id}/plan":                         {"201", nil, managementSchema[apiChangePreview]()},
		"GET /logs/analysis":                               {"200", nil, managementSchema[callAnalysis]()},
		"GET /logs":                                        {"200", nil, managementSchema[[]call]()},
		"GET /audit":                                       {"200", nil, managementSchema[[]event]()},
		"GET /settings":                                    {"200", nil, policy},
		"PATCH /settings":                                  {"200", policy, policy},
		"POST /bundles/manifest":                           {"200", bundle, managementSchema[portableManifest]()},
		"POST /bundles/export":                             {"200", managementSchema[bundleExportInput](), bundle},
		"POST /bundles/plan":                               {"201", managementSchema[bundlePlanInput](), plan},
		"GET /change-sets":                                 {"200", nil, managementSchema[changeSetPage]()},
		"GET /change-sets/{id}":                            {"200", nil, plan},
		"GET /apis/{id}/quality":                           {"200", nil, managementSchema[qualityReport]()},
		"PUT /apis/{id}/quality":                           {"200", managementSchema[qualityTarget](), managementSchema[qualityTarget]()},
		"GET /apis/{id}/migration-impact":                  {"200", nil, managementSchema[migrationImpact]()},
		"GET /apis/{id}/test-cases/{key}/history":          {"200", nil, managementSchema[caseHistory]()},
		"GET /apis/{id}/test-cases":                        {"200", nil, managementSchema[[]caseView]()},
		"GET /apis/{id}/test-cases/{key}":                  {"200", nil, managementSchema[caseView]()},
		"PUT /apis/{id}/test-cases/{key}":                  {"200", managementSchema[caseUpdate](), managementSchema[caseView]()},
		"DELETE /apis/{id}/test-cases/{key}":               {"200", managementSchema[caseArchive](), managementSchema[caseView]()},
		"POST /change-sets/{id}/regressions":               {"200", managementSchema[startRegressionInput](), managementSchema[regressionReport]()},
		"GET /change-sets/{id}/regressions/{run}":          {"200", nil, managementSchema[regressionReport]()},
		"DELETE /change-sets/{id}/regressions/{run}":       {"200", nil, managementSchema[regressionReport]()},
		"POST /change-sets/{id}/regressions/{run}/batches": {"200", managementSchema[regressionBatch](), managementSchema[regressionReport]()},
		"GET /change-sets/{id}/coverage/{apiID}":           {"200", nil, managementSchema[[]coverageCell]()},
		"POST /change-sets/{id}/test":                      {"200", managementSchema[caseRequest](), managementSchema[candidateTestResult]()},
		"POST /change-sets/{id}/review":                    {"201", managementSchema[candidateReviewInput](), managementSchema[candidateReview]()},
		"POST /change-sets/{id}/mock":                      {"201", managementSchema[mockIssueInput](), managementSchema[mockCredential]()},
		"POST /change-sets/{id}/publish":                   {"200", managementSchema[bundlePublishInput](), release},
		"GET /capabilities":                                {"200", nil, managementSchema[managementCapabilities]()},
	}
}

var managementPathParam = regexp.MustCompile(`\{([a-zA-Z]+)\}`)

func (s *service) managementOpenAPI() http.HandlerFunc {
	payload, err := ManagementOpenAPISpec(s.managementOrigin)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		platform.JSON(w, http.StatusOK, payload)
	}
}

// ManagementOpenAPISpec builds the management contract without a deployment.
func ManagementOpenAPISpec(origin string) (json.RawMessage, error) {
	paths := map[string]map[string]any{}
	schemas := map[string]*jsonschema.Schema{}
	operations := managementShapes()
	routes := append((&service{}).managementRoutes(), managementRoute{method: "GET", path: "/capabilities"})
	oauthScopes := map[string]string{}
	for _, scope := range contract.ManagementScopes() {
		oauthScopes[scope] = scope
	}
	catalog := map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]string{"title": "Sonaops Connect Management API", "version": "1.0.0"},
		"servers": []map[string]string{{"url": origin + "/v1"}},
		"paths":   paths,
		"components": map[string]any{
			"schemas": schemas,
			"securitySchemes": map[string]any{
				"ManagementOAuth": map[string]any{
					"type": "oauth2",
					"flows": map[string]any{"clientCredentials": map[string]any{
						"tokenUrl": origin + "/oauth/management/token", "scopes": oauthScopes,
					}},
				},
			},
		},
	}
	for _, route := range routes {
		shape, ok := operations[route.method+" "+route.path]
		if !ok {
			return nil, fmt.Errorf("missing management OpenAPI contract for %s %s", route.method, route.path)
		}
		id := strings.NewReplacer("/", "_", "-", "_", "{", "", "}", "").Replace(strings.ToLower(route.method) + route.path)
		scopes := []string{}
		if route.scope != "" {
			scopes = append(scopes, route.scope)
		}
		responses := map[string]any{
			shape.status: managementResponse(http.StatusText(parseStatus(shape.status)), shape.response, schemas),
			"400":        map[string]string{"description": "Invalid input"},
			"401":        map[string]string{"description": "Authentication required"},
			"403":        map[string]string{"description": "Permission denied"},
			"404":        map[string]string{"description": "Resource missing"},
			"409":        map[string]string{"description": "Configuration conflict"},
			"429":        map[string]string{"description": "Rate limited"},
			"503":        map[string]string{"description": "Service temporarily unavailable"},
		}
		if route.path == "/bundles/plan" {
			responses["422"] = managementResponse("Target dependencies or candidate could not be resolved", managementSchema[bundleReport](), schemas)
		}
		if route.path == "/developers/{id}/account" {
			responses["204"] = map[string]string{"description": "Account updated"}
		}
		if route.path == "/services/{id}/preview" {
			responses["200"] = managementResponse("Connection check failed; no preview was created", shape.response, schemas)
		}
		if route.path == "/logs" {
			responses["200"].(map[string]any)["headers"] = map[string]any{
				callRetentionHeader: map[string]any{
					"description": "Start of the continuous retained call history",
					"schema":      map[string]string{"type": "string", "format": "date-time"},
				},
			}
		}
		operation := map[string]any{
			"operationId": id, "responses": responses,
			"security": []map[string][]string{{"ManagementOAuth": scopes}},
		}
		if shape.request != nil {
			operation["requestBody"] = map[string]any{"required": true, "content": managementContent(shape.request, schemas)}
		}
		if parameters := managementParameters(route.path); len(parameters) > 0 {
			operation["parameters"] = parameters
		}
		if route.path == "/grant-inventory" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": inventoryScopes}}
		}
		if route.path == "/applications/{id}/access/{apiID}" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": diagnosticScopes}}
		}
		if route.path == "/apis/{id}/quality" {
			required := qualityRead
			if route.method == http.MethodPut {
				required = qualityWrite
			}
			operation["security"] = []map[string][]string{{"ManagementOAuth": required}}
		}
		if route.path == "/apis/{id}/migration-impact" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": migrationScopes}}
		}
		if strings.Contains(route.path, "/regressions") {
			operation["security"] = []map[string][]string{{"ManagementOAuth": {"services:apply", "apis:read", "apis:simulate"}}}
		}
		if route.path == "/apis/{id}/test-cases/{key}/history" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": {"apis:read", "apis:simulate"}}}
		}
		if route.path == "/change-sets/{id}/coverage/{apiID}" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": coverageScopes}}
		}
		if route.path == "/versions/{id}/performance" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": performanceScopes}}
		}
		if route.path == "/apis/{id}/test" {
			operation["security"] = []map[string][]string{{"ManagementOAuth": {"apis:simulate"}}, {"ManagementOAuth": {"apis:test"}}}
		}
		if paths[route.path] == nil {
			paths[route.path] = map[string]any{}
		}
		paths[route.path][strings.ToLower(route.method)] = operation
	}
	payload, err := json.Marshal(catalog)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(strings.ReplaceAll(string(payload), "#/$defs/", "#/components/schemas/")), nil
}

func parseStatus(status string) int {
	return int(status[0]-'0')*100 + int(status[1]-'0')*10 + int(status[2]-'0')
}

func managementResponse(description string, schema any, components map[string]*jsonschema.Schema) map[string]any {
	out := map[string]any{"description": description}
	if schema != nil {
		out["content"] = managementContent(schema, components)
	}
	return out
}

func managementContent(value any, components map[string]*jsonschema.Schema) map[string]any {
	schema := *value.(*jsonschema.Schema)
	for name, item := range schema.Defs {
		components[name] = item
	}
	schema.Defs = nil
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

func managementParameters(path string) []map[string]any {
	var parameters []map[string]any
	for _, match := range managementPathParam.FindAllStringSubmatch(path, -1) {
		schema := map[string]string{"type": "string", "format": "uuid"}
		if match[1] == "key" {
			schema = map[string]string{"type": "string", "pattern": "^[a-z][a-z0-9._-]{0,79}$"}
		}
		if strings.HasPrefix(path, "/versions/") {
			schema = map[string]string{"type": "integer", "format": "int64"}
		}
		parameters = append(parameters, map[string]any{"name": match[1], "in": "path", "required": true, "schema": schema})
	}
	if path == "/event-endpoints/{id}/deliveries" || path == "/change-sets" {
		parameters = append(parameters, map[string]any{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "maximum": 1_000_000, "default": 1}})
		parameters = append(parameters, map[string]any{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 10}})
	}
	if path == "/change-sets/{id}/regressions/{run}" {
		parameters = append(parameters, map[string]any{"name": "offset", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 0}})
	}
	if path == "/apis" {
		parameters = append(parameters, map[string]any{
			"name": "selected_ids", "in": "query", "style": "form", "explode": false,
			"description": "Resolve selected APIs without other filters. Results retain normal read permissions.",
			"schema": map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true,
				"items": map[string]string{"type": "string", "format": "uuid"}},
		})
		for _, key := range []string{"cursor", "search", "product_id", "group_id", "service_id", "method", "publication_status", "limit"} {
			schema := map[string]any{"type": "string"}
			switch key {
			case "product_id", "group_id", "service_id":
				schema["format"] = "uuid"
			case "limit":
				schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 25}
			case "method":
				schema["enum"] = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
			case "publication_status":
				schema["enum"] = contract.APIPublicationStatuses()
			}
			parameters = append(parameters, map[string]any{"name": key, "in": "query", "schema": schema})
		}
	}
	if path == "/grant-inventory" {
		for _, key := range []string{"days", "search", "reason", "after", "limit"} {
			schema := map[string]any{"type": "string"}
			switch key {
			case "days":
				schema = map[string]any{"type": "integer", "enum": []int{7, 30, 60, 90}, "default": 30}
			case "limit":
				schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 25}
			case "reason":
				schema["enum"] = inventoryReasons
			}
			parameters = append(parameters, map[string]any{"name": key, "in": "query", "schema": schema})
		}
		parameters = append(parameters, map[string]any{
			"name": "product_id", "in": "query", "description": "Filter by product. Requires products:read for this product.",
			"schema": map[string]any{"type": "string", "format": "uuid"},
		})
	}
	if path == "/dependencies" {
		for _, key := range []string{"kind", "id", "revision", "search", "after", "base_version", "limit"} {
			schema := map[string]any{"type": "string"}
			switch key {
			case "kind":
				schema["enum"] = []string{"api", "service", "schema", "global"}
			case "id", "after":
				schema["format"] = "uuid"
			case "limit":
				schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 10}
			case "base_version":
				schema = map[string]any{"type": "integer", "minimum": 1}
			}
			parameters = append(parameters, map[string]any{"name": key, "in": "query", "required": key == "kind", "schema": schema})
		}
	}
	if path == "/change-sets" {
		parameters = append(parameters, map[string]any{"name": "kind", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"selected", "bundle", "rollback", "service"}}})
	}
	if path == "/apis/{id}/migration-impact" {
		for _, key := range []string{"from", "to"} {
			parameters = append(parameters, map[string]any{"name": key, "in": "query", "schema": map[string]string{"type": "string", "format": "date-time"}})
		}
		parameters = append(parameters, map[string]any{"name": "limit", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 50}},
			map[string]any{"name": "cursor", "in": "query", "schema": map[string]string{"type": "string"}})
	}
	if path == "/apis/{id}/test-cases/{key}/history" {
		parameters = append(parameters, map[string]any{"name": "against", "in": "query", "schema": map[string]string{"type": "string"}})
	}
	if path == "/versions/{id}/performance" {
		parameters = append(parameters, map[string]any{"name": "minutes", "in": "query", "schema": map[string]any{"type": "integer", "enum": []int{15, 30, 60}, "default": 30}})
		for _, key := range []string{"api_id", "application_id"} {
			parameters = append(parameters, map[string]any{"name": key, "in": "query", "schema": map[string]string{"type": "string", "format": "uuid"}})
		}
	}
	if path == "/audit" || path == "/logs" || path == "/logs/analysis" {
		parameters = append(parameters, map[string]any{"name": "limit", "in": "query", "schema": map[string]any{"type": "integer", "maximum": 200}})
	}
	if path == "/logs/analysis" {
		parameters = append(parameters, map[string]any{"name": "service_id", "in": "query", "schema": map[string]string{"type": "string", "format": "uuid"}}, map[string]any{"name": "deviations", "in": "query", "schema": map[string]any{"type": "boolean", "enum": []bool{true}}})
	}
	if path == "/logs" || path == "/logs/analysis" {
		parameters = append(parameters, map[string]any{"name": "version_id", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1}})
		for _, filter := range []string{"application", "api", "request_id", "trace_id", "before"} {
			if filter == "before" && path != "/logs" {
				continue
			}
			parameters = append(parameters, map[string]any{"name": filter, "in": "query", "schema": map[string]string{"type": "string"}})
		}
		for _, filter := range []string{"application_id", "api_id"} {
			parameters = append(parameters, map[string]any{"name": filter, "in": "query", "schema": map[string]string{"type": "string", "format": "uuid"}})
		}
		for _, filter := range []string{"from", "to"} {
			parameters = append(parameters, map[string]any{"name": filter, "in": "query", "schema": map[string]string{"type": "string", "format": "date-time"}})
		}
		for _, filter := range callLogFilters {
			parameters = append(parameters, map[string]any{"name": filter.name, "in": "query", "schema": map[string]any{"type": "string", "enum": filter.values}})
		}
		parameters = append(parameters,
			map[string]any{"name": "status", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 100, "maximum": 599}},
			map[string]any{"name": "min_latency_ms", "in": "query", "description": "Minimum elapsed milliseconds. Streams use time to first event and exclude streams without events.", "schema": map[string]any{"type": "integer", "minimum": 0, "maximum": 2147483647}},
		)
	}
	return parameters
}
