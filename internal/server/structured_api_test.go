package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestJSONExampleImportProducesCandidatesWithoutWritingDrafts(t *testing.T) {
	example := `{"method":"POST","path":"/fixture/{id}","request":{"nested":{"value":3}},"response":{"items":[{"name":"a"},{"name":"b"}]}}`
	input, err := json.Marshal(importInput{GroupID: platform.UUID(), ServiceID: platform.UUID(), Format: "json", Document: example})
	if err != nil {
		t.Fatal(err)
	}
	// The service carries no database. The import must succeed as a pure candidate preview.
	s := &service{}
	recorder := httptest.NewRecorder()
	s.importAPIs(recorder, httptest.NewRequest(http.MethodPost, "/manage/admin/import", bytes.NewReader(input)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("candidate response %d: %s", recorder.Code, recorder.Body)
	}
	var out struct {
		Candidates []importCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Candidates) != 1 {
		t.Fatalf("unexpected candidates: %#v", out.Candidates)
	}
	candidate := out.Candidates[0]
	route := candidate.Route
	if route.ID != "" || route.Path != "/api/v1/fixture/{id}" || len(candidate.Diagnostics) == 0 {
		t.Fatalf("unexpected import candidate: %#v", candidate)
	}
	if items := route.PublicResponse.Mapping.Properties["items"].Items; items == nil || items.Properties["name"].From != "name" {
		t.Fatalf("response arrays need an explicit allowlisted item projection: %#v", route.PublicResponse.Mapping)
	}
	if err := contract.Validate(route); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAPIImportRejectsExternalReferences(t *testing.T) {
	spec := `openapi: 3.1.0
info: {title: Protocol, version: 1.0.0}
paths:
  /fixture:
    get:
      responses:
        "200":
          description: Good
          content:
            application/json:
              schema:
                $ref: "https://fixture.invalid/schema.json"
`
	if _, err := convertOpenAPI(importInput{Document: spec}); err == nil {
		t.Fatal("accepted an external reference")
	}
}

func TestOpenAPIImportAnalyzesMixedOperationsIndependently(t *testing.T) {
	const spec = `openapi: 3.2.0
info: {title: Mixed import, version: 1.0.0}
paths:
  /basic:
    get:
      responses:
        "200":
          description: Success
          content:
            application/json: {schema: {type: string}}
  /file:
    post:
      requestBody:
        required: true
        content:
          multipart/form-data: {schema: {type: object}}
      responses:
        "200":
          description: File
          content:
            application/pdf: {schema: {type: string, format: binary}}
  /stream:
    get:
      responses:
        "200":
          description: Stream
          content:
            text/event-stream:
              itemSchema:
                type: object
                properties:
                  event: {type: string, const: delta}
                  data:
                    type: string
                    contentMediaType: application/json
                    contentSchema: {type: string}
  /records:
    get:
      responses:
        "200":
          description: Records
          content:
            application/x-ndjson: {}
  /complex:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              oneOf: [{type: boolean}, {type: string}]
      responses:
        "200":
          description: Success
          content:
            application/json: {schema: {type: string}}
  /duplicate/{a}:
    get:
      responses:
        "204": {description: No data}
  /duplicate/{b}:
    get:
      responses:
        "204": {description: No data}
`
	in := importInput{GroupID: platform.UUID(), ServiceID: platform.UUID(), Format: "openapi", Document: spec}
	operations, err := analyzeAPIDocument(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]importCandidate{}
	for _, op := range operations {
		got[op.Source.Path] = op
	}
	for path, status := range map[string]string{
		"/basic": "ready", "/file": "ready", "/stream": "needs_review", "/records": "unsupported",
		"/complex": "needs_review", "/duplicate/{a}": "conflict", "/duplicate/{b}": "conflict",
	} {
		if op := got[path]; op.Source.Pointer == "" || op.Status != status || status != "ready" && len(op.Diagnostics) == 0 {
			t.Fatalf("%s: expected %s with source, got %+v", path, status, op)
		}
	}
	file := got["/file"].Route
	if file.PublicRequest.Format != "raw" || file.PublicResponse.Format != "raw" ||
		!slices.Equal(file.PublicRequest.Raw.MediaTypes, []string{"multipart/form-data"}) ||
		!slices.Equal(file.PublicResponse.Raw.MediaTypes, []string{"application/pdf"}) {
		t.Fatalf("opaque media lost: %+v", file)
	}
	stream := got["/stream"].Route
	if stream.PublicResponse.Events["delta"].Schema.Type != "string" {
		t.Fatalf("OpenAPI SSE data string contents were lost: %+v", stream.PublicResponse)
	}
	plan := apiImportPlanInput{
		Source:     in,
		Selections: []apiImportSelection{{got["/basic"].ID, "import.basic", got["/basic"].Route, true}},
	}
	drafts, err := selectImportDrafts(plan, operations)
	if err != nil || len(drafts) != 1 || drafts[0].Route.ServiceID != plan.Source.ServiceID {
		t.Fatalf("safe operation could not be selected independently: %+v %v", drafts, err)
	}
	plan.Selections = []apiImportSelection{{got["/complex"].ID, "import.complex", got["/complex"].Route, true}}
	if _, err := selectImportDrafts(plan, operations); err == nil {
		t.Fatal("a missing service body contract passed review")
	}
}

func TestJSONImportCanReviewPublicPathSeparatelyFromUpstream(t *testing.T) {
	in := importInput{
		GroupID: platform.UUID(), ServiceID: platform.UUID(), Format: "json",
		Document: `{"path":"/groups/v1/orders","response":{"id":"123"}}`,
	}
	operations, err := analyzeAPIDocument(in)
	if err != nil {
		t.Fatal(err)
	}
	candidate := operations[0]
	if candidate.Status != "needs_review" || candidate.Route.Path != "/api/v1/" ||
		candidate.Route.ServicePath != "/groups/v1/orders" {
		t.Fatalf("expected an editable path with the upstream route intact: %+v", candidate)
	}
	plan := apiImportPlanInput{
		Source:     in,
		Selections: []apiImportSelection{{candidate.ID, "orders.import", candidate.Route, true}},
	}
	for _, path := range []string{"/api/v1/", "/api/groups/orders", "/api/v1/v1/orders", "/api/v2/groups/orders"} {
		plan.Selections[0].Route.Path = path
		if _, err := selectImportDrafts(plan, operations); err == nil {
			t.Errorf("invalid import path %q passed review", path)
		}
	}
	plan.Selections[0].Route.Path = "/api/v1/groups/orders"
	drafts, err := selectImportDrafts(plan, operations)
	if err != nil || drafts[0].Route.ServicePath != candidate.Route.ServicePath {
		t.Fatalf("a valid v1 public path could not be reviewed independently: %+v, %v", drafts, err)
	}
}

func TestTaskImportKeepsRecoveryWithReviewedPublicBase(t *testing.T) {
	const upstream = "/v2/exports"
	const lookup = upstream + "/requests/{key}/task"
	candidate := baseCandidate(importInput{}, "Export", upstream, http.MethodPost)
	candidate.Source = importSource{Method: http.MethodPost, Path: upstream}
	candidate.extensions = importExtensions{
		task: &importTaskExtension{
			PublicTaskOperation: contract.PublicTaskOperation{Family: "exports", Version: "v2", Role: "submit"},
			States:              contract.TaskStates,
			Operations:          map[string]string{"submit": upstream, "lookup": lookup},
		},
		idempotency: &contract.IdempotencyPolicy{Required: true, RetentionSeconds: 60, ResultPath: lookup},
	}
	candidate.applyExtensions()
	route := candidate.Route
	if candidate.Status == "unsupported" || route.ServicePath != upstream ||
		route.Task.Version != "v1" || route.Task.BasePath != "/api/v1/exports" ||
		route.CallPolicy.Idempotency.ResultPath != "/api/v1/exports/requests/{key}/task" {
		t.Fatalf("unexpected task import proposal: %+v", candidate)
	}
	task, policy, recovery := *route.Task, *route.CallPolicy, *route.CallPolicy.Idempotency
	task.BasePath = "/api/v1/archive-exports"
	route.Path = task.BasePath
	route.Task, route.CallPolicy, policy.Idempotency = &task, &policy, &recovery
	if err := candidate.validateExtensions(route); err == nil {
		t.Fatal("the reviewed task still targets the old recovery path")
	}
	_, recovery.ResultPath = contract.TaskPath(task.BasePath, "lookup")
	if err := candidate.validateExtensions(route); err != nil {
		t.Fatalf("an adjusted v1 task family base was rejected: %v", err)
	}
}

func TestOpenAPIImportRejectsReferenceCyclesAndAmbiguousDocuments(t *testing.T) {
	for _, document := range []string{
		`components: {schemas: {Tree: {properties: {child: {$ref: "#/components/schemas/Tree"}}}}}`,
		`components: {schemas: {Missing: {$ref: "#/components/schemas/Absent"}}}`,
		"openapi: 3.2.0\nopenapi: 3.1.0",
		"openapi: 3.2.0\n---\nopenapi: 3.1.0",
		`components: {schemas: {A: {type: string}, B: {$dynamicRef: "https://test.invalid/remote"}}}`,
	} {
		if err := validateOpenAPIInput(document); err == nil {
			t.Errorf("accepted unsafe or ambiguous OpenAPI source: %s", document)
		}
	}
}

func TestReleaseDiffDetectsChangesInStructuredFields(t *testing.T) {
	before := contract.Route{ID: "before", Name: "Same name", Method: http.MethodGet, Path: "/api/v1/before"}
	after := before
	after.PublicResponse = contract.ResponseSpec{Mode: "single", Format: "json", Status: 202, Schema: &contract.Schema{
		Type: "object", Properties: map[string]contract.Schema{
			"items": {Type: "array", Items: &contract.Schema{Type: "object", Properties: map[string]contract.Schema{"name": {Type: "string"}}}},
		},
	}}
	after.Outcome = contract.Outcome{SuccessStatuses: []int{204}}
	added := contract.Route{ID: "added", Name: "Added", Method: http.MethodGet, Path: "/api/v1/added"}
	removed := contract.Route{ID: "removed", Name: "Removed", Method: http.MethodGet, Path: "/api/v1/removed"}
	out, err := diffRoutes([]contract.Route{before, removed}, []contract.Route{added, after})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Added) != 1 || out.Added[0].ID != added.ID || len(out.Removed) != 1 || out.Removed[0].ID != removed.ID ||
		len(out.Changed) != 1 || !slices.Equal(out.Changed[0].Fields, []string{"outcome", "public_response"}) ||
		!slices.Equal(out.Changed[0].ExposedFields, []string{"data.items[].name"}) {
		t.Fatalf("unexpected release diff: %#v", out)
	}
}

func TestDraftTestRequiresExplicitLiveConfirmation(t *testing.T) {
	s := &service{}
	recorder := httptest.NewRecorder()
	router := chi.NewRouter()
	router.Post("/apis/{id}/test", s.testAPI)
	r := httptest.NewRequest(http.MethodPost, "/apis/"+platform.UUID()+"/test", strings.NewReader(`{"mode":"live"}`))
	// No database and no control client are available. The gate must reject before attempting either.
	router.ServeHTTP(recorder, r)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "Confirm the live test") {
		t.Fatalf("live test was not rejected before access: %d %s", recorder.Code, recorder.Body)
	}
}

func TestTestModeUsesItsOwnPermission(t *testing.T) {
	cases := []struct {
		mode, scope string
		want        int
	}{
		{"live", "apis:test", 400},
		{"live", "apis:simulate", 403},
		{"simulate", "apis:simulate", 400},
		{"simulate", "apis:test", 403},
	}
	for _, c := range cases {
		t.Run(c.mode+"/"+c.scope, func(t *testing.T) {
			s := &service{}
			router := chi.NewRouter()
			router.Post("/apis/{id}/test", s.testAPI)
			// Deliberately invalid fixture values stop execution after the scope
			// gate and before database access for an otherwise permitted mode.
			body := `{"mode":"` + c.mode + `","confirm_live":true,"service_status":199}`
			request := httptest.NewRequest("POST", "/apis/"+platform.UUID()+"/test", strings.NewReader(body))
			ctx := context.WithValue(request.Context(), identityKey{}, identity{ID: platform.UUID(), Role: "management"})
			ctx = context.WithValue(ctx, managementIdentityKey{}, contract.ManagementAccess{Scopes: []string{c.scope}})
			record := httptest.NewRecorder()
			router.ServeHTTP(record, request.WithContext(ctx))
			if record.Code != c.want {
				t.Fatalf("status=%d want=%d body=%s", record.Code, c.want, record.Body)
			}
		})
	}
}
