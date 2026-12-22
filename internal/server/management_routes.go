package server

import (
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	managementmcp "github.com/sonaops/sonaops-connect/internal/mcp"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type managementRoute struct {
	method string
	path   string
	scope  string
	handle http.HandlerFunc
}

func (s *service) managementRoutes() []managementRoute {
	return []managementRoute{
		{"GET", "/grant-inventory", "apis:read", s.inventoryHTTP},
		{"GET", "/dependencies", "apis:read", s.dependenciesHTTP},
		{"GET", "/schemas", "schemas:read", s.schemas},
		{"POST", "/schemas", "schemas:write", s.createSchema},
		{"PUT", "/schemas/{id}", "schemas:write", s.updateSchema},
		{"POST", "/schemas/{id}/publish", "schemas:publish", s.publishSchema},
		{"GET", "/schemas/{id}/versions", "schemas:read", s.schemaVersions},
		{"GET", "/schemas/{id}/impact", "schemas:read", s.schemaImpact},
		{"GET", "/overview", "overview:read", s.overview},
		{"GET", "/developers", "developers:read", s.developers},
		{"POST", "/developers/api-choices", "apis:read", s.initialDeveloperChoices},
		{"POST", "/developers/{id}/api-choices", "developers:read", s.developerChoices},
		{"POST", "/applications/{id}/api-choices", "applications:read", s.applicationChoices},
		{"POST", "/developers", "developers:write", s.createDeveloper},
		{"GET", "/developers/{id}", "developers:read", s.developerDetails},
		{"PUT", "/developers/{id}", "developers:write", s.updateDeveloper},
		{"PATCH", "/developers/{id}", "developers:status", s.enableDeveloper},
		{"POST", "/developers/{id}/apis/preview", "grants:write", s.previewDeveloperAPIs},
		{"PUT", "/developers/{id}/apis", "grants:write", s.setDeveloperAPIs},
		{"POST", "/developers/{id}/account", "accounts:manage", s.manageDeveloperAccount},
		{"GET", "/applications/{id}/access/{apiID}", "applications:read", s.diagnoseHTTP},
		{"GET", "/applications", "applications:read", s.applications},
		{"PATCH", "/applications/{id}", "applications:write", s.updateApplication},
		{"GET", "/products", "products:read", s.products},
		{"POST", "/products", "products:write", s.createProduct},
		{"GET", "/products/{id}", "products:read", s.getProduct},
		{"PUT", "/products/{id}", "products:write", s.updateProduct},
		{"DELETE", "/products/{id}", "products:write", s.deleteProductHTTP},
		{"GET", "/products/{id}/services", "products:read", s.productServicesHTTP},
		{"PUT", "/products/{id}/services/{serviceID}", "products:share", s.setProductServiceHTTP},
		{"DELETE", "/products/{id}/services/{serviceID}", "products:share", s.setProductServiceHTTP},
		{"GET", "/api-groups", "api-groups:read", s.groups},
		{"POST", "/api-groups", "api-groups:write", s.createGroup},
		{"PUT", "/api-groups/{id}", "api-groups:write", s.updateGroup},
		{"GET", "/services", "services:read", s.services},
		{"GET", "/service-choices", "services:read", s.serviceChoices},
		{"GET", "/services/{id}/auth-profiles", "services:read", s.authProfiles},
		{"GET", "/webhooks/inbound-endpoints/{id}/bundle", "inbound:read", s.exportInboundBundle},
		{"POST", "/webhooks/inbound-endpoints/bundle/preview", "inbound:write", s.previewInboundBundle},
		{"POST", "/webhooks/inbound-endpoints/bundle/import", "inbound:write", s.importInboundBundle},
		{"GET", "/webhooks/inbound-endpoints", "inbound:read", s.listInbound},
		{"POST", "/webhooks/inbound-endpoints", "inbound:write", s.saveInbound},
		{"PUT", "/webhooks/inbound-endpoints/{id}", "inbound:write", s.saveInbound},
		{"PATCH", "/webhooks/inbound-endpoints/{id}", "inbound:write", s.setInboundEnabled},
		{"POST", "/webhooks/inbound-endpoints/{id}/publish", "inbound:publish", s.publishInbound},
		{"GET", "/webhooks/inbound-endpoints/{id}/receipts", "inbound:read", s.listReceipts},
		{"POST", "/webhooks/inbound-endpoints/{id}/credentials", "inbound:credentials", s.stageWebhookCredential},
		{"POST", "/webhooks/inbound-endpoints/{id}/credentials/{credentialID}/activate", "inbound:credentials", s.activateWebhookCredential},
		{"POST", "/webhooks/inbound-endpoints/{id}/credentials/{credentialID}/revoke", "inbound:credentials", s.revokeWebhookCredential},
		{"PATCH", "/services/{id}/auth-profiles/{profileID}", "credentials:rotate", s.updateAuthProfile},
		{"POST", "/services/{id}/auth-profiles", "credentials:rotate", s.createAuthProfile},
		{"POST", "/services/{id}/auth-profiles/{profileID}/credentials", "credentials:rotate", s.stageAuthCredential},
		{"POST", "/services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/activate", "credentials:rotate", s.activateAuthCredential},
		{"POST", "/services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/revoke", "credentials:rotate", s.revokeAuthCredential},
		{"POST", "/services", "services:write", s.createService},
		{"GET", "/services/{id}", "services:read", s.getService},
		{"PUT", "/services/{id}", "services:write", s.updateService},
		{"PATCH", "/services/{id}", "services:write", s.enableService},
		{"POST", "/services/{id}/test", "services:test", s.testService},
		{"POST", "/services/{id}/preview", "services:apply", s.previewServiceApply},
		{"POST", "/services/{id}/apply", "services:apply", s.applyService},
		{"POST", "/services/{id}/restore", "services:restore", s.restoreServiceConfig},
		{"GET", "/services/{id}/history", "services:read", s.serviceHistory},
		{"GET", "/services/{id}/deployment", "services:read", s.serviceDeployment},
		{"POST", "/services/{id}/credentials", "credentials:rotate", s.createServiceCredential},
		{"POST", "/services/{id}/credentials/{credentialID}/activate", "credentials:rotate", s.activateServiceCredential},
		{"POST", "/services/{id}/credentials/{credentialID}/discard", "credentials:rotate", s.discardServiceCredential},
		{"GET", "/gateway-status", "gateway:read", s.gatewayStatus},
		{"GET", "/apis", "apis:read", s.apis},
		{"GET", "/apis/{id}/test-cases/{key}/history", "apis:simulate", s.caseHistoryHTTP},
		{"GET", "/apis/{id}/test-cases", "apis:simulate", s.testCases},
		{"GET", "/apis/{id}/test-cases/{key}", "apis:simulate", s.testCases},
		{"PUT", "/apis/{id}/test-cases/{key}", "apis:write", s.testCases},
		{"DELETE", "/apis/{id}/test-cases/{key}", "apis:write", s.testCases},
		{"GET", "/apis/{id}/quality", "apis:read", s.qualityHTTP},
		{"PUT", "/apis/{id}/quality", "apis:write", s.qualityHTTP},
		{"GET", "/apis/{id}/migration-impact", "apis:read", s.migrationHTTP},
		{"GET", "/apis/{id}/lifecycle", "apis:read", s.apiLifecycle},
		{"GET", "/apis/{id}/copy-preview", "apis:read", s.previewAPICopy},
		{"PATCH", "/apis/{id}/lifecycle", "apis:status", s.apiLifecycle},
		{"GET", "/apis/{id}", "apis:read", s.apiDraft},
		{"POST", "/apis", "apis:write", s.createAPI},
		{"POST", "/apis/expression-check", "apis:write", s.checkExpressionHTTP},
		{"POST", "/apis/preview", "apis:simulate", s.previewAPI},
		{"POST", "/apis/limits", "apis:write", s.previewAPILimits},
		{"PUT", "/apis/{id}", "apis:write", s.updateAPI},
		{"POST", "/apis/{id}/test/stream", "apis:test", s.testAPIStream},
		{"POST", "/apis/{id}/test", "", s.testAPI},
		{"PATCH", "/apis/{id}", "apis:status", s.enableAPI},
		{"POST", "/task-templates/plan", "apis:write", s.taskTemplatePreview},
		{"POST", "/task-templates", "apis:write", s.taskTemplateCreate},
		{"POST", "/import", "apis:write", s.importAPIs},
		{"POST", "/import/plan", "apis:write", s.importAPIPlan},
		{"POST", "/import/apply", "apis:write", s.importAPIApply},
		{"POST", "/publish/plan", "releases:publish", s.planAPIChanges},
		{"GET", "/versions", "releases:read", s.versions},
		{"GET", "/versions/{id}/apis", "bundles:export", s.releaseAPIs},
		{"GET", "/versions/{id}/performance", "releases:read", s.releasePerformanceHTTP},
		{"GET", "/versions/{id}/diff", "releases:read", s.versionDiff},
		{"POST", "/versions/{id}/plan", "releases:rollback", s.planRollback},
		{"GET", "/logs/analysis", "logs:read", s.callAnalysisHTTP},
		{"GET", "/logs", "logs:read", s.calls},
		{"GET", "/audit", "audit:read", s.events},
		{"GET", "/settings", "settings:read", s.settings},
		{"PATCH", "/settings", "settings:write", s.updateSettings},
		{"POST", "/bundles/manifest", "bundles:read", s.inspectBundleHTTP},
		{"POST", "/bundles/export", "bundles:export", s.bundleExport},
		{"POST", "/bundles/plan", "bundles:import", s.bundleImportPlan},
		{"GET", "/change-sets", "releases:read", s.bundleChangeSets},
		{"GET", "/change-sets/{id}", "releases:read", s.bundleChangeSet},
		{"POST", "/change-sets/{id}/regressions", "services:apply", s.regressionHTTP},
		{"GET", "/change-sets/{id}/regressions/{run}", "services:apply", s.regressionHTTP},
		{"DELETE", "/change-sets/{id}/regressions/{run}", "services:apply", s.regressionHTTP},
		{"POST", "/change-sets/{id}/regressions/{run}/batches", "services:apply", s.regressionHTTP},
		{"GET", "/change-sets/{id}/coverage/{apiID}", "apis:simulate", s.coverageHTTP},
		{"POST", "/change-sets/{id}/test", "apis:simulate", s.testChangeCandidate},
		{"POST", "/change-sets/{id}/review", "releases:review", s.reviewChangeSet},
		{"POST", "/change-sets/{id}/mock", "releases:review", s.issueMock},
		{"POST", "/change-sets/{id}/publish", "releases:publish", s.publishAPIChanges},
		{"GET", "/event-types", "events:read", s.webhookAvailable(s.listEventTypes)},
		{"POST", "/event-types/{id}/publish", "events:manage", s.webhookAvailable(s.publishEventType)},
		{"POST", "/events", "events:publish", s.webhookAvailable(s.acceptDeliveryEvent)},
		{"GET", "/event-endpoints", "events:read", s.webhookAvailable(s.listEventEndpoints)},
		{"GET", "/event-endpoints/{id}/deliveries", "events:read", s.webhookAvailable(s.listTargetDeliveries)},
		{"GET", "/event-deliveries/{id}/attempts", "events:read", s.webhookAvailable(s.listDeliveryAttempts)},
		{"POST", "/event-deliveries/{id}/replay", "events:replay", s.webhookAvailable(s.replayDelivery)},
	}
}

func (s *service) mountManagementRoutes(r chi.Router) {
	for _, item := range s.managementRoutes() {
		target := r
		if item.scope != "" {
			target = r.With(requireManagementScopes(item.scope))
		}
		if item.scope != "" {
			target = target.With(s.resourceMiddleware(item.scope, item.path))
		}
		target.Method(item.method, item.path, item.handle)
	}
}

func (s *service) mountManagementClients(r chi.Router) {
	r.Put("/resource-permissions", s.setResourcePermissions)
	r.Get("/management-clients/{id}/resource-permissions", s.clientEventPermissions)
	r.Get("/management-scopes", s.managementScopeCatalog)
	r.Get("/management-clients", s.managementClients)
	r.Post("/management-clients", s.createManagementClient)
	r.Put("/management-clients/{id}", s.updateManagementClient)
	r.Get("/management-clients/{id}/credentials", s.managementCredentials)
	r.Post("/management-clients/{id}/credentials", s.createManagementCredential)
	r.Delete("/management-clients/{id}/credentials/{credentialID}", s.revokeManagementCredential)
	r.Get("/management-endpoints", func(w http.ResponseWriter, _ *http.Request) {
		platform.JSON(w, http.StatusOK, map[string]string{"origin": s.managementOrigin})
	})
}

func (s *service) mountExternalManagement(r chi.Router) {
	mcpResource := s.managementOrigin + contract.ManagementMCPResourcePath
	r.Group(func(r chi.Router) {
		r.Use(s.managementHostOnly)
		r.Get(contract.ManagementAPIResourcePath+"/openapi.json", s.managementOpenAPI())
		r.Route(contract.ManagementAPIResourcePath, func(r chi.Router) {
			r.Use(s.authenticateManagement(s.managementOrigin + contract.ManagementAPIResourcePath))
			r.Get("/capabilities", func(w http.ResponseWriter, r *http.Request) {
				platform.JSON(w, http.StatusOK, map[string]any{"scopes": managementScopes(r.Context())})
			})
			s.mountManagementRoutes(r)
		})
		r.With(s.authenticateManagement(mcpResource)).Handle("/mcp", s.managementMCP(mcpResource))
		r.Handle(contract.ManagementProtectedResourceMetadataPath,
			managementmcp.ProtectedResourceMetadata(mcpResource, s.managementAuthorizationServers(), nil))
	})
}

func (s *service) managementHostOnly(next http.Handler) http.Handler {
	host := platform.Origin(s.managementOrigin).Host
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func canRunLiveTest(r *http.Request) bool {
	identity := actor(r.Context())
	return identity.Role == "admin" || slices.Contains(managementScopes(r.Context()), "apis:test")
}
