package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	managementmcp "github.com/sonaops/sonaops-connect/internal/mcp"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/webhook"
)

type mcpAPIKey struct {
	Key string `json:"key" jsonschema:"Stable API resource identifier"`
}

type mcpDraftInput struct {
	Generation int64          `json:"generation" jsonschema:"Current draft generation required when updating"`
	Key        string         `json:"key" jsonschema:"Stable API resource identifier"`
	Revision   string         `json:"revision,omitempty" jsonschema:"Current draft revision, required when updating"`
	Route      contract.Route `json:"route" jsonschema:"Working API definition with local group and service IDs; incomplete configuration can be saved"`
}

type mcpSimulationInput struct {
	Key     string           `json:"key"`
	Input   draftTestInput   `json:"input"`
	Fixture draftTestFixture `json:"fixture"`
}

type mcpLiveTestInput struct {
	ServiceTarget string         `json:"service_target,omitempty"`
	Key           string         `json:"key" jsonschema:"Stable API resource identifier"`
	Input         draftTestInput `json:"input"`
}

type mcpDraftTestResult struct {
	Execution  string            `json:"execution"`
	DurationMS int64             `json:"duration_ms"`
	Target     *testTargetInfo   `json:"target"`
	Evidence   *testEvidenceView `json:"evidence,omitempty"`
	Mode       string            `json:"mode"`
	RequestID  string            `json:"request_id"`
	Response   *json.RawMessage  `json:"response,omitempty"`
	Validation *json.RawMessage  `json:"validation,omitempty"`
}

type mcpPublishChangeSetInput struct {
	ID string `json:"id" jsonschema:"Reviewed change set ID"`
	bundlePublishInput
}

type mcpResource struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type mcpAPISearch struct {
	Search string `json:"search,omitempty" jsonschema:"Case-insensitive filter on stable key, name, or path"`
	After  string `json:"after,omitempty" jsonschema:"Last stable key from the previous page"`
}

type mcpAPIListing struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

type mcpAPIPages struct {
	Items []mcpAPIListing `json:"items"`
	Next  string          `json:"next,omitempty"`
}

type mcpItems[T any] struct {
	Items []T `json:"items"`
}

type mcpScopeList struct {
	Scopes   []string `json:"scopes"`
	Resource string   `json:"resource"`
}

type mcpDraftPlan struct {
	Existing *api           `json:"existing,omitempty"`
	Proposed contract.Route `json:"proposed"`
}

func (s *service) managementMCP(resource string) http.Handler {
	planDraft := managementmcp.BuildTool("plan_api_draft", "Validate the complete proposed API definition and return the current draft for comparison.", []string{"apis:read"}, true, s.planMCPDraft)
	applyDraft := managementmcp.BuildTool("apply_api_draft", "Save a complete API draft. Pass the current revision to update an existing key.", []string{"apis:write"}, false, s.applyMCPDraft)
	draftInput := managementSchema[mcpDraftInput]()
	delete(draftInput.Properties["route"].Properties, "consumer_version")
	draftInput.Properties["route"].Properties["path"].Description = businessPathInputHelp
	draftInput.Properties["route"].Properties["path"].Pattern = `^[^/]`
	planDraft.InputSchema, applyDraft.InputSchema = draftInput, draftInput
	simulate := managementmcp.BuildTool("simulate_api", "Run a draft against the supplied response fixture, with no service connection.", []string{"apis:read", "apis:simulate"}, true, s.simulateMCPDraft)
	simulate.InputSchema = mcpTestSchema[mcpSimulationInput]()
	live := managementmcp.BuildTool("test_api_live", "Send a live GET request through the gateway. The persisted draft must use GET for both public and service methods.", []string{"apis:read", "apis:test"}, false, s.testMCPDraftLive)
	live.InputSchema = mcpTestSchema[mcpLiveTestInput]()
	serviceConfiguration := managementmcp.BuildTool("get_service_configuration", "Read applied and pending service settings, edit generation and authorized API associations.", []string{"services:read"}, true,
		func(ctx context.Context, in struct {
			ID string `json:"id"`
		}) (serviceView, error) {
			out, err := s.readService(ctx, in.ID)
			return out, mcpServiceError(err)
		})
	serviceConfiguration.OutputSchema = managementSchema[serviceView]()
	tools := []managementmcp.Tool{
		managementmcp.BuildTool("diagnose_application_access", "Explain the published application and API configuration by UUID. Does not validate a request, token or runtime availability.", diagnosticScopes, true,
			func(ctx context.Context, in diagnosticInput) (accessDiagnostic, error) {
				out, err := s.diagnoseAccess(ctx, in)
				if err != nil {
					return accessDiagnostic{}, mcpServiceError(err)
				}
				return out, nil
			}),
		managementmcp.BuildTool("get_grant_inventory", "List current developer grants and visible assignments with retained evidence. Use after to continue and days 7, 30, 60, or 90.", inventoryScopes, true,
			func(ctx context.Context, in inventoryQuery) (inventoryReport, error) {
				out, err := s.readInventory(ctx, in)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_dependencies", "Use kind global without id to search visible APIs, services, schemas and assigned apps, or use kind (api, service or schema) and UUID. Supply exact revision for schema. Search APIs or, for api, assigned and recently active apps. Continue with after and base_version.", []string{"apis:read"}, true,
			func(ctx context.Context, in dependencyQuery) (dependencyReport, error) {
				out, err := s.readDependencies(ctx, in)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_schema_impact", "Preview authorized API and schema dependents without changing their pins.", []string{"schemas:read"}, true, func(ctx context.Context, in struct {
			ID string `json:"id"`
		}) (schemaImpactView, error) {
			out, err := s.sharedSchemaImpact(ctx, in.ID)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("list_schemas", "List reusable schema working drafts within the granted resource range.", []string{"schemas:read"}, true, func(ctx context.Context, _ struct{}) ([]sharedSchemaView, error) {
			out, err := s.listSharedSchemas(ctx)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("create_schema", "Create a reusable schema draft with a stable key.", []string{"schemas:write"}, false, func(ctx context.Context, in sharedSchemaInput) (sharedSchemaView, error) {
			out, err := s.createSharedSchema(ctx, in)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("update_schema", "Save a schema draft using its current generation.", []string{"schemas:write"}, false, func(ctx context.Context, in struct {
			ID    string            `json:"id"`
			Draft sharedSchemaInput `json:"draft"`
		}) (sharedSchemaView, error) {
			out, err := s.updateSharedSchema(ctx, in.ID, in.Draft)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("publish_schema", "Freeze a reusable schema revision without changing any API pin.", []string{"schemas:publish"}, false, func(ctx context.Context, in struct {
			ID         string `json:"id"`
			Generation int64  `json:"generation"`
		}) (contract.SchemaRevision, error) {
			out, err := s.publishSharedSchema(ctx, in.ID, in.Generation)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("list_schema_versions", "List immutable revisions of an authorized reusable schema.", []string{"schemas:read"}, true, func(ctx context.Context, in struct {
			ID string `json:"id"`
		}) ([]contract.SchemaRevision, error) {
			out, err := s.sharedSchemaVersions(ctx, in.ID)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("get_capabilities", "Get the current MCP resource URL and granted scopes.", nil, true,
			func(ctx context.Context, _ struct{}) (mcpScopeList, error) {
				return mcpScopeList{Scopes: managementScopes(ctx), Resource: resource}, nil
			}),
		managementmcp.BuildTool("list_products", "List authorized products and their stable keys.", []string{"products:read"}, true,
			func(ctx context.Context, _ struct{}) ([]product, error) {
				out, err := s.listProducts(ctx)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_product", "Read an authorized product.", []string{"products:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (product, error) {
				out, err := s.readProduct(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("create_product", "Create a product with a stable key.", []string{"products:write"}, false,
			func(ctx context.Context, in productCreateInput) (product, error) {
				out, err := s.saveProduct(ctx, "", in.command())
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("update_product", "Update the name and description of a product at its current edit generation.", []string{"products:write"}, false,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
				productUpdateInput
			}) (product, error) {
				if !platform.IsUUID(in.ID) {
					return product{}, mcpServiceError(bundleInputError("Supply a valid product ID"))
				}
				out, err := s.saveProduct(ctx, in.ID, in.command())
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("delete_product", "Delete an empty product.", []string{"products:write"}, false,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (struct{}, error) {
				return struct{}{}, mcpServiceError(s.deleteProduct(ctx, in.ID))
			}),
		managementmcp.BuildTool("list_product_services", "List authorized services owned by or shared with a product.", []string{"products:read", "services:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) ([]productService, error) {
				out, err := s.productServices(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("set_product_service_sharing", "Share an owned service with another product or remove an unused reference.", []string{"products:share", "services:read"}, false,
			func(ctx context.Context, in struct {
				ProductID string `json:"product_id"`
				ServiceID string `json:"service_id"`
				Shared    *bool  `json:"shared"`
			}) (struct{}, error) {
				if in.Shared == nil {
					return struct{}{}, mcpServiceError(bundleInputError("Specify whether to share the service"))
				}
				return struct{}{}, mcpServiceError(s.setProductService(ctx, in.ProductID, in.ServiceID, *in.Shared))
			}),
		managementmcp.BuildTool("preview_developer_grants", "Preview the API IDs added and removed by explicit product, group or API selections.", []string{"grants:write"}, false,
			func(ctx context.Context, in struct {
				DeveloperID string            `json:"developer_id"`
				Change      grantPreviewInput `json:"change"`
			}) (grantPreview, error) {
				out, err := s.planDeveloperGrants(ctx, in.DeveloperID, in.Change)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("apply_developer_grants", "Apply the exact API grant revision from a recent preview.", []string{"grants:write"}, false,
			func(ctx context.Context, in struct {
				DeveloperID string `json:"developer_id"`
				Revision    string `json:"revision"`
			}) (struct{}, error) {
				return struct{}{}, mcpServiceError(s.commitDeveloperGrants(ctx, in.DeveloperID, developerGrantForm{Revision: in.Revision}))
			}),
		managementmcp.BuildTool("list_groups", "Find API groups and their local IDs.", []string{"api-groups:read"}, true,
			func(ctx context.Context, _ struct{}) (mcpItems[mcpResource], error) {
				return s.mcpResources(ctx, "SELECT id::text, key, name FROM management.api_groups ORDER BY key LIMIT 200")
			}),
		managementmcp.BuildTool("list_services", "Find registered services by identifier. Returns identifiers and labels.", []string{"services:read"}, true,
			func(ctx context.Context, _ struct{}) (mcpItems[mcpResource], error) {
				return s.mcpResources(ctx, "SELECT id::text, identifier, name FROM management.services WHERE enabled ORDER BY identifier LIMIT 200")
			}),
		serviceConfiguration,
		managementmcp.BuildTool("save_service_configuration", "Save connection settings as pending changes using the current edit generation.", []string{"services:write"}, false,
			func(ctx context.Context, in struct {
				ID            string             `json:"id"`
				Configuration serviceUpdateInput `json:"configuration"`
			}) (contract.Service, error) {
				out, err := s.saveServiceConfiguration(ctx, in.ID, in.Configuration)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("list_service_history", "Read application records for a single service.", []string{"services:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (mcpItems[serviceHistoryRecord], error) {
				items, err := s.readServiceHistory(ctx, in.ID)
				return mcpItems[serviceHistoryRecord]{Items: items}, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_service_deployment", "Check the deployment status of an applied service configuration.", []string{"services:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (serviceDeploymentView, error) {
				out, err := s.readServiceDeployment(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("test_service_connection", "Test the saved service connection and record its result.", []string{"services:test"}, false,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (serviceProbe, error) {
				out, err := s.testServiceConnection(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("plan_service_apply", "Automatically check the pending configuration and preview all published API references.", []string{"services:apply"}, false,
			func(ctx context.Context, in struct {
				ID         string `json:"id"`
				Generation int64  `json:"generation"`
			}) (apiChangePreview, error) {
				out, err := s.planServiceApply(ctx, in.ID, in.Generation)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("start_service_regression", "Start or resume the complete offline regression manifest.", []string{"services:apply", "apis:read", "apis:simulate"}, false,
			func(ctx context.Context, in struct {
				ID       string `json:"id"`
				Revision string `json:"revision"`
			}) (regressionReport, error) {
				out, err := s.regression(ctx, in.ID, "", in.Revision, 0, false)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_service_regression", "Read a page of 50 regression results.", []string{"services:apply", "apis:read", "apis:simulate"}, true,
			func(ctx context.Context, in struct {
				ID     string `json:"id"`
				Run    string `json:"run"`
				Offset int    `json:"offset,omitempty"`
			}) (regressionReport, error) {
				out, err := s.regression(ctx, in.ID, in.Run, "", in.Offset, false)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("run_service_regression", "Execute the next offline batch. Reuse the batch UUID only for a retry.", []string{"services:apply", "apis:read", "apis:simulate"}, false,
			func(ctx context.Context, in struct {
				ID      string `json:"id"`
				Run     string `json:"run"`
				BatchID string `json:"batch_id"`
			}) (regressionReport, error) {
				out, err := s.runRegressionBatch(ctx, in.ID, in.Run, regressionBatch{ID: in.BatchID})
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("cancel_service_regression", "Cancel the current service regression.", []string{"services:apply", "apis:read", "apis:simulate"}, false,
			func(ctx context.Context, in struct {
				ID  string `json:"id"`
				Run string `json:"run"`
			}) (regressionReport, error) {
				out, err := s.regression(ctx, in.ID, in.Run, "", 0, true)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("apply_service_configuration", "Confirm the exact service preview and deploy all affected published APIs.", []string{"services:apply"}, false,
			func(ctx context.Context, in struct {
				ID        string `json:"id"`
				PreviewID string `json:"preview_id"`
				Note      string `json:"note,omitempty"`
			}) (releaseResult, error) {
				out, err := s.commitServiceApply(ctx, in.ID, serviceApplyInput{PreviewID: in.PreviewID, Note: in.Note})
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("restore_service_configuration", "Copy an exact application record to the pending service configuration for testing and review.", []string{"services:restore", "services:write"}, false,
			func(ctx context.Context, in struct {
				ID         string `json:"id"`
				Generation int64  `json:"generation"`
				RecordID   int64  `json:"record_id"`
			}) (struct{}, error) {
				return struct{}{}, mcpServiceError(s.restoreServiceDraft(ctx, in.ID, serviceRestoreInput{Generation: in.Generation, RecordID: in.RecordID}))
			}),
		managementmcp.BuildTool("export_inbound_bundle", "Export a published endpoint using a stable service name only.", []string{"inbound:read", "services:read"}, true, func(ctx context.Context, in inboundID) (contract.InboundBundle, error) {
			out, err := s.inboundBundle(ctx, in.ID)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("preview_inbound_bundle", "Check the local service and endpoint conflicts.", []string{"inbound:write", "services:read"}, true, func(ctx context.Context, in contract.InboundBundle) (inboundPreview, error) {
			out, _, err := s.resolveInbound(ctx, in, false)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("import_inbound_bundle", "Create a disabled draft with no keys or assignments.", []string{"inbound:write", "services:read"}, false, func(ctx context.Context, in contract.InboundBundle) (inboundID, error) {
			_, out, err := s.resolveInbound(ctx, in, true)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("list_inbound_endpoints", "List authorized inbound webhook drafts and credential metadata.", []string{"inbound:read"}, true,
			func(ctx context.Context, _ struct{}) (mcpItems[inboundView], error) {
				out, err := s.inboundList(ctx)
				return mcpItems[inboundView]{Items: out}, mcpServiceError(err)
			}),
		managementmcp.BuildTool("list_inbound_receipts", "List the most recent receipts for one inbound endpoint.", []string{"inbound:read"}, true,
			func(ctx context.Context, in inboundID) (mcpItems[inboundReceipt], error) {
				out, err := s.receipts(ctx, in.ID)
				return mcpItems[inboundReceipt]{Items: out}, mcpServiceError(err)
			}),
		managementmcp.BuildTool("publish_inbound_endpoint", "Publish an inbound endpoint draft with its current generation.", []string{"inbound:publish", "services:read"}, false,
			func(ctx context.Context, in struct {
				ID         string `json:"id"`
				Generation int64  `json:"generation"`
			}) (releaseResult, error) {
				out, err := s.publishInboundRevision(ctx, in.ID, in.Generation)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("save_inbound_endpoint", "Create a new draft or update an endpoint using its ID and generation. Credentials stay local.", []string{"inbound:write", "services:read"}, false,
			func(ctx context.Context, in struct {
				ID    string       `json:"id,omitempty"`
				Draft inboundDraft `json:"draft"`
			}) (inboundID, error) {
				out, err := s.saveInboundDraft(ctx, in.ID, in.Draft)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("list_event_types", "List authorized event definitions.", []string{"events:read"}, true,
			func(ctx context.Context, _ struct{}) (mcpItems[webhook.EventType], error) {
				if s.webhooks == nil {
					return mcpItems[webhook.EventType]{}, mcpWebhookError(errors.New("delivery unavailable"))
				}
				out, err := s.eventTypes(ctx)
				return mcpItems[webhook.EventType]{Items: out}, mcpWebhookError(err)
			}),
		managementmcp.BuildTool("publish_event", "Publish an event to one authorized application or developer.", []string{"events:publish"}, false,
			func(ctx context.Context, in webhook.EventInput) (webhook.EventReceipt, error) {
				if s.webhooks == nil {
					return webhook.EventReceipt{}, mcpWebhookError(errors.New("delivery unavailable"))
				}
				out, err := s.stageDeliveryEvent(ctx, in)
				return out, mcpWebhookError(err)
			}),
		managementmcp.BuildTool("replay_event_delivery", "Queue an authorized failed delivery with its original event identity.", []string{"events:replay"}, false,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (webhook.Delivery, error) {
				if s.webhooks == nil {
					return webhook.Delivery{}, mcpWebhookError(errors.New("delivery unavailable"))
				}
				out, err := s.replayWebhookDelivery(ctx, in.ID)
				return out, mcpWebhookError(err)
			}),
		managementmcp.BuildTool("plan_task_template", "Preview a durable service task family before creating drafts.", []string{"apis:write"}, true, func(ctx context.Context, in taskTemplateInput) (taskTemplatePlan, error) {
			out, err := s.planTaskTemplate(ctx, in)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("create_task_template", "Atomically create the exact previewed task family as drafts. Does not publish or grant access.", []string{"apis:write"}, false, func(ctx context.Context, in taskTemplateApply) (mcpItems[api], error) {
			out, err := s.createTaskTemplate(ctx, in)
			return mcpItems[api]{Items: out}, mcpServiceError(err)
		}),
		managementmcp.BuildTool("list_apis", "List API drafts by stable key, with optional search and pagination.", []string{"apis:read"}, true, s.listMCPAPIs),
		managementmcp.BuildTool("get_api_quality", "Read the service objective and observed quality by protocol.", qualityRead, true,
			func(ctx context.Context, in mcpAPIKey) (qualityReport, error) {
				item, err := s.mcpDraft(ctx, in.Key)
				if err != nil {
					return qualityReport{}, mcpServiceError(err)
				}
				out, err := s.readQuality(ctx, item.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("set_api_quality", "Set the service objective in basis points for 1, 7 or 30 days. Generation zero creates a target.", qualityWrite, false,
			func(ctx context.Context, in struct {
				Key    string        `json:"key"`
				Target qualityTarget `json:"target"`
			}) (qualityTarget, error) {
				item, err := s.mcpDraft(ctx, in.Key)
				if err != nil {
					return qualityTarget{}, mcpServiceError(err)
				}
				out, err := s.updateQuality(ctx, item.ID, in.Target)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_api_migration_impact", "Compare visible application grants and terminal outcomes for a published consumer version. Use paired UTC from/to or a continuation cursor.", migrationScopes, true,
			func(ctx context.Context, in struct {
				Key string `json:"key"`
				migrationQuery
			}) (migrationImpact, error) {
				item, err := s.mcpDraft(ctx, in.Key)
				if err != nil {
					return migrationImpact{}, mcpServiceError(err)
				}
				out, err := s.readMigration(ctx, item.ID, in.migrationQuery)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_api", "Read the full API draft and its current revision by stable key.", []string{"apis:read"}, true,
			func(ctx context.Context, in mcpAPIKey) (api, error) {
				item, err := s.mcpDraft(ctx, in.Key)
				return item, mcpServiceError(err)
			}),
		managementmcp.BuildTool("check_api_expression", "Type check CEL with declared inputs only. Does not evaluate or resolve stored API resources.", []string{"apis:write"}, true, func(_ context.Context, in expressionCheckInput) (expressionCheckResult, error) {
			return checkExpression(in), nil
		}),
		managementmcp.BuildTool("analyze_api_document", "Extract candidate API definitions from inline OpenAPI 3.x or a JSON example. Review the public field allowlist and mapping.", []string{"apis:read"}, true,
			func(_ context.Context, in importInput) (analyzeResponse, error) {
				items, err := analyzeAPIDocument(in)
				if err != nil {
					return analyzeResponse{}, managementmcp.ToolError{Code: "INVALID_DOCUMENT", Message: err.Error(), Field: "document"}
				}
				return analyzeResponse{Candidates: items}, nil
			}),
		managementmcp.BuildTool("plan_api_import", "Preview selected operations and the approved public fields before creating drafts.", []string{"apis:write"}, true,
			func(ctx context.Context, in apiImportPlanInput) (apiImportPlan, error) {
				out, err := s.planAPIImport(ctx, in)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("apply_api_import", "Atomically create the exact previewed API drafts.", []string{"apis:write"}, false,
			func(ctx context.Context, in apiImportApply) (mcpItems[api], error) {
				out, err := s.applyAPIImport(ctx, in)
				return mcpItems[api]{Items: out}, mcpServiceError(err)
			}),
		planDraft,
		applyDraft,
		simulate,
		live,
		managementmcp.BuildTool("inspect_bundle_manifest", "Validate an offline API bundle and fingerprint its portable definitions and dependencies without creating a change set.", []string{"bundles:read"}, true, func(_ context.Context, b contract.APIBundle) (portableManifest, error) {
			out, err := inspectBundle(b)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("export_api_bundle", "Export selected published APIs as a native portable configuration bundle.", []string{"bundles:export"}, true,
			func(ctx context.Context, in bundleExportInput) (contract.APIBundle, error) {
				out, err := s.exportBundle(ctx, in)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("plan_bundle_import", "Validate a native bundle and preview the changes in this deployment.", []string{"bundles:import"}, false,
			func(ctx context.Context, in bundlePlanInput) (bundleImportPlan, error) {
				out, err := s.planBundleImport(ctx, in)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("list_api_test_cases", "List active synthetic test cases for one API.", []string{"apis:read", "apis:simulate"}, true,
			func(ctx context.Context, in struct {
				APIID string `json:"api_id"`
			}) ([]caseView, error) {
				out, err := s.listCases(ctx, in.APIID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("compare_api_test_case", "List prior test case digests or compare one against the current revision.", []string{"apis:read", "apis:simulate"}, true, func(ctx context.Context, in caseHistoryQuery) (caseHistory, error) {
			out, err := s.readCaseHistory(ctx, in)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("get_api_test_case", "Read one current synthetic test case.", []string{"apis:read", "apis:simulate"}, true,
			func(ctx context.Context, in struct {
				APIID   string `json:"api_id"`
				CaseKey string `json:"case_key"`
			}) (caseView, error) {
				out, err := s.getCase(ctx, in.APIID, in.CaseKey)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("save_api_test_case", "Save synthetic data using generation zero for creation or the observed generation for updates.", []string{"apis:read", "apis:simulate", "apis:write"}, false,
			func(ctx context.Context, in struct {
				APIID      string         `json:"api_id"`
				CaseKey    string         `json:"case_key"`
				Generation int64          `json:"generation"`
				Definition caseDefinition `json:"definition"`
			}) (caseView, error) {
				out, err := s.changeCase(ctx, in.APIID, in.CaseKey, in.Generation, &in.Definition)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("archive_api_test_case", "Archive one test case at the observed generation.", []string{"apis:read", "apis:simulate", "apis:write"}, false,
			func(ctx context.Context, in struct {
				APIID      string `json:"api_id"`
				CaseKey    string `json:"case_key"`
				Generation int64  `json:"generation"`
			}) (caseView, error) {
				out, err := s.changeCase(ctx, in.APIID, in.CaseKey, in.Generation, nil)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_candidate_coverage", "Read the changed candidate’s offline scenario coverage by change_set_id and api_id.", coverageScopes, true, func(ctx context.Context, in coverageQuery) ([]coverageCell, error) {
			out, err := s.readCoverage(ctx, in)
			return out, mcpServiceError(err)
		}),
		managementmcp.BuildTool("test_change_set_candidate", "Run an asserted offline sample against an immutable change-set candidate.", []string{"apis:simulate"}, false,
			func(ctx context.Context, in struct {
				ID     string      `json:"id"`
				Sample caseRequest `json:"sample"`
			}) (candidateTestResult, error) {
				out, err := s.runCase(ctx, in.ID, in.Sample)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("plan_api_publication", "Preview selected API drafts and their assigned public versions.", []string{"releases:publish"}, false,
			func(ctx context.Context, in apiPlanInput) (apiChangePreview, error) {
				out, err := s.planSelectedAPIs(ctx, in.APIIDs)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_api_lifecycle", "Read the published lifecycle and authorized replacement versions of an API.", []string{"apis:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (apiLifecycleView, error) {
				out, err := s.readAPILifecycle(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("change_api_lifecycle", "Deprecate or retire a published API. Retirement requires migration evidence and removal of grants.", []string{"apis:status"}, false,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
				apiLifecycleInput
			}) (releaseResult, error) {
				out, err := s.changeAPILifecycle(ctx, in.ID, in.apiLifecycleInput)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("review_change_set", "Review a tested change set and obtain its publication revision.", []string{"releases:review"}, false,
			func(ctx context.Context, in struct {
				ID       string `json:"id"`
				Revision string `json:"revision"`
			}) (candidateReview, error) {
				out, err := s.reviewCandidates(ctx, in.ID, in.Revision)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("publish_change_set", "Publish a change set at its reviewed revision.", []string{"releases:publish"}, false,
			func(ctx context.Context, in mcpPublishChangeSetInput) (releaseResult, error) {
				out, err := s.publishBundleChangeSet(ctx, in.ID, in.bundlePublishInput)
				return out, mcpServiceError(err)
			}),
		managementmcp.BuildTool("get_release_performance", "Compare terminal calls for two consecutive snapshots in matched windows of 15, 30 or 60 minutes. Only authorized API and application pairs are counted.", performanceScopes, true, func(ctx context.Context, in performanceQuery) (releasePerformance, error) {
			out, err := s.readPerformance(ctx, in)
			if err != nil {
				return releasePerformance{}, mcpServiceError(err)
			}
			return out, nil
		}),
		managementmcp.BuildTool("get_change_set", "Read the status and changes of an import plan.", []string{"releases:read"}, true,
			func(ctx context.Context, in struct {
				ID string `json:"id"`
			}) (bundleImportPlan, error) {
				out, err := s.getAPIChangeSet(ctx, in.ID)
				return out, mcpServiceError(err)
			}),
	}
	return managementmcp.New(managementmcp.Options{
		AllowedOrigin: s.managementOrigin,
		Authorize: func(ctx context.Context, scope string) bool {
			return slices.Contains(managementScopes(ctx), scope)
		},
		Tools: tools,
	})
}

func (s *service) mcpResources(ctx context.Context, query string) (mcpItems[mcpResource], error) {
	rows, err := s.DB.Query(ctx, strings.ReplaceAll(query, " LIMIT 200", ""))
	if err != nil {
		return mcpItems[mcpResource]{}, err
	}
	items, err := pgx.AppendRows([]mcpResource{}, rows, pgx.RowToStructByPos[mcpResource])
	if err != nil {
		return mcpItems[mcpResource]{}, err
	}
	kind, scope := "api_group", "api-groups:read"
	if strings.Contains(query, "management.services") {
		kind, scope = "service", "services:read"
	}
	items, err = filterResourceRows(ctx, s, scope, kind, items, func(item mcpResource) string { return item.ID })
	if len(items) > 200 {
		items = items[:200]
	}
	return mcpItems[mcpResource]{Items: items}, err
}

func (s *service) listMCPAPIs(ctx context.Context, in mcpAPISearch) (mcpAPIPages, error) {
	filter, valid := parseAPIListFilters(url.Values{"search": {in.Search}, "cursor": {in.After}, "limit": {"100"}})
	if !valid {
		return mcpAPIPages{}, managementmcp.ToolError{Code: "INVALID_FILTER", Message: "Supply a search value up to 200 characters and a valid cursor key."}
	}
	page, err := s.readAPISummaries(ctx, filter)
	if err != nil {
		return mcpAPIPages{}, err
	}
	items := make([]mcpAPIListing, 0, len(page.Items))
	for _, row := range page.Items {
		items = append(items, mcpAPIListing{Key: row.Key, Name: row.Name, Method: row.Method, Path: row.Path})
	}
	return mcpAPIPages{Items: items, Next: page.NextCursor}, nil
}

func (s *service) mcpDraft(ctx context.Context, key string) (api, error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return api{}, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, draftRows+" WHERE a.key=$1", key)
	if err != nil {
		return api{}, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return api{}, err
	}
	if len(drafts) != 1 {
		return api{}, pgx.ErrNoRows
	}
	if err = requireResourceWith(ctx, tx.QueryRow, "apis:read", "api", drafts[0].ID); err != nil {
		return api{}, err
	}
	item := drafts[0]
	if err := readAPIPublication(ctx, tx, &item, true); err != nil {
		return api{}, err
	}
	item.Route, err = schemaRouteWith(ctx, tx, item.Route)
	return item, err
}

func (s *service) planMCPDraft(ctx context.Context, in mcpDraftInput) (mcpDraftPlan, error) {
	var out mcpDraftPlan
	version := initialAPIMajor
	item, err := s.mcpDraft(ctx, in.Key)
	if err == nil {
		out.Existing = &item
		version, _, err = contract.ParseBusinessAPIPath(item.Path)
		if err != nil {
			return out, mcpServiceError(err)
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, mcpServiceError(err)
	}
	in.Route, err = routeAtVersion(in.Route, version)
	if err != nil {
		return out, mcpServiceError(err)
	}
	if err := validateWorkingDraft(in.Route); err != nil {
		return mcpDraftPlan{}, mcpServiceError(bundleInputError(err.Error()))
	}
	resolved, resolveErr := s.schemaRoute(ctx, in.Route)
	if resolveErr != nil {
		return mcpDraftPlan{}, resolveErr
	}
	in.Route = resolved
	in.Route.Name = strings.TrimSpace(in.Route.Name)
	if err := validateDraft(in.Route); err != nil {
		return mcpDraftPlan{}, managementmcp.ToolError{Code: "INVALID_API", Message: err.Error(), Field: "route"}
	}
	out.Proposed = in.Route
	return out, nil
}

func (s *service) applyMCPDraft(ctx context.Context, in mcpDraftInput) (api, error) {
	if in.Key == "" {
		return api{}, managementmcp.ToolError{Code: "REQUIRED", Message: "Supply a stable key.", Field: "key"}
	}
	rows, err := s.DB.Query(ctx, draftRows+" WHERE a.key=$1", in.Key)
	if err != nil {
		return api{}, mcpServiceError(err)
	}
	existing, err := collectDrafts(rows)
	if err != nil {
		return api{}, mcpServiceError(err)
	}
	id := ""
	if len(existing) > 0 {
		id = existing[0].ID
		if in.Revision == "" {
			return api{}, managementmcp.ToolError{Code: "REVISION_REQUIRED", Message: "Read the current draft revision before updating.", Field: "revision"}
		}
	} else if in.Revision != "" {
		return api{}, mcpServiceError(pgx.ErrNoRows)
	}
	out, err := s.persistBusinessAPIDraft(ctx, in.Route, id, in.Key, in.Revision, in.Generation)
	return out, mcpServiceError(err)
}

func mcpTestSchema[T any]() *jsonschema.Schema {
	schema, err := managementmcp.SchemaFor[T](map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[parameterValues](): {
			Type: "object",
			AdditionalProperties: &jsonschema.Schema{AnyOf: []*jsonschema.Schema{
				{Type: "string"},
				{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
			}},
		},
	})
	if err != nil {
		panic(err)
	}
	return schema
}

func (s *service) simulateMCPDraft(ctx context.Context, in mcpSimulationInput) (mcpDraftTestResult, error) {
	return s.runMCPDraftTest(ctx, draftTestTarget{key: in.Key}, draftTestForm{
		Mode: "simulate", Path: in.Input.Path, Query: in.Input.Query, Headers: in.Input.Headers,
		Body: in.Input.Body, Raw: in.Input.Raw, ServiceRaw: in.Fixture.Raw, ServiceStatus: in.Fixture.Status, ServiceBody: in.Fixture.Body, ServiceEvents: in.Fixture.Events,
		ServiceRecords: in.Fixture.Records,
	})
}

func (s *service) testMCPDraftLive(ctx context.Context, in mcpLiveTestInput) (mcpDraftTestResult, error) {
	return s.runMCPDraftTest(ctx, draftTestTarget{key: in.Key, liveGETOnly: true}, draftTestForm{
		ServiceTarget: in.ServiceTarget, Mode: "live", ConfirmLive: true, Path: in.Input.Path, Query: in.Input.Query,
		Headers: in.Input.Headers, Body: in.Input.Body, Raw: in.Input.Raw,
	})
}

func (s *service) runMCPDraftTest(ctx context.Context, target draftTestTarget, form draftTestForm) (mcpDraftTestResult, error) {
	if !contract.ResourceKey(target.key) {
		return mcpDraftTestResult{}, managementmcp.ToolError{Code: "INVALID_KEY", Message: "Supply a valid API resource key.", Field: "key"}
	}
	result, err := s.runDraftTest(ctx, target, "", form)
	return mcpDraftTestResult{Execution: result.Execution, DurationMS: result.DurationMS, Target: result.Target, Evidence: result.Evidence, Mode: result.Mode, RequestID: result.RequestID, Response: result.Response, Validation: result.Validation}, mcpServiceError(err)
}

func mcpServiceError(err error) error {
	var report *bundleReport
	if errors.As(err, &report) {
		return managementmcp.ToolError{Code: report.Code, Message: report.Message, Diagnostics: report.Diagnostics, Truncated: &report.Truncated}
	}
	var field metadataFieldError
	var inputProblem draftTestProblem
	var conflict releaseFault
	var invalid bundleInputError
	var denied *pgconn.PgError
	switch {
	case errors.As(err, &denied) && denied.Code == "42501":
		return managementmcp.ToolError{Code: "ACCESS_DENIED", Message: "Resource access denied."}
	case errors.Is(err, pgx.ErrNoRows):
		return managementmcp.ToolError{Code: "NOT_FOUND", Message: "The requested record does not exist."}
	case errors.As(err, &field):
		return managementmcp.ToolError{Code: field.Code, Message: field.Message, Field: field.Field}
	case errors.As(err, &invalid):
		return managementmcp.ToolError{Code: "INVALID_CONFIGURATION", Message: invalid.Error()}
	case errors.As(err, &inputProblem):
		return managementmcp.ToolError{Code: "TEST_ERROR", Message: inputProblem.Error()}
	case errors.As(err, &conflict):
		return managementmcp.ToolError{Code: "CONFLICT", Message: conflict.Error()}
	default:
		return err
	}
}
