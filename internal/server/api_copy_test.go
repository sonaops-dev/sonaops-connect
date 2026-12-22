package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestCopyProjectsOnlyReusableDefinition(t *testing.T) {
	secret := json.RawMessage(`"fixture-credential-literal"`)
	source := contract.Route{
		ID: "source", Name: "Source", Path: "/api/v7/operations", GroupID: "group",
		ConsumerVersion: &contract.ConsumerVersion{Version: "v7"},
		Task:            &contract.TaskOperation{},
		Method:          http.MethodPost, ServiceID: "service", ServicePath: "/upstream",
		Governance: &contract.GovernanceLimits{TimeoutMS: 800},
		CallPolicy: &contract.CallPolicy{Idempotency: &contract.IdempotencyPolicy{
			Required: true, RetentionSeconds: 60, ResultPath: "/api/v7/operations/{key}",
		}},
		PublicRequest: contract.RequestSpec{Query: map[string]contract.Parameter{
			"value": {Default: secret, Schema: contract.Schema{Type: "string", Enum: []json.RawMessage{secret}}},
		}},
		Bindings: []contract.Binding{
			{Target: "query.value", Source: contract.Source{Kind: "public", Ref: "query.value"}},
			{Target: "header.secret", Source: contract.Source{Kind: "fixed", Value: secret}},
			{Target: "header.identity", Source: contract.Source{Kind: "credential", Ref: "service_identity"}},
			{Target: "header.nested", Source: contract.Source{Kind: "concat", Parts: []contract.Source{{Kind: "fixed", Value: secret}}}},
		},
		PublicResponse: contract.ResponseSpec{Mapping: &contract.Projection{Properties: map[string]contract.Projection{
			"value":  {From: "value"},
			"hidden": {From: "private", When: &contract.Predicate{Path: "secret", Equals: secret}},
		}}},
		Outcome: contract.Outcome{Success: &contract.Predicate{Path: "secret", Equals: secret}, SuccessStatuses: []int{200}},
	}
	draft, review := reusableAPIDefinition(source)
	raw, err := json.Marshal(draft)
	if err != nil || bytes.Contains(raw, []byte("fixture-credential-literal")) ||
		bytes.Contains(raw, []byte("service_identity")) || bytes.Contains(raw, []byte("/api/v7/")) {
		t.Fatalf("copy carried source values: %s, %v", raw, err)
	}
	if !review || draft.ID != "" || draft.ConsumerVersion != nil || draft.Task != nil || draft.Path != "/api/v1/" ||
		draft.Method != source.Method || draft.ServiceID != source.ServiceID || draft.ServicePath != source.ServicePath ||
		draft.GroupID != source.GroupID || draft.Governance.TimeoutMS != 800 ||
		!draft.CallPolicy.Idempotency.Required || draft.CallPolicy.Idempotency.ResultPath != "" ||
		len(draft.Bindings) != 1 || draft.Bindings[0].Source.Ref != "query.value" ||
		draft.PublicResponse.Mapping.Properties["value"].From != "value" {
		t.Fatalf("copy projection did not preserve reusable configuration: %s", raw)
	}
}

func verifyAPICopy(t *testing.T, ctx context.Context, s *service, source, earlier api) {
	t.Helper()
	router := chi.NewRouter()
	router.Get("/apis/{id}/copy-preview", s.previewAPICopy)
	router.Post("/apis", s.createAPI)
	request := func(ctx context.Context, method, path string, body any, status int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, bytes.NewReader(data)).WithContext(ctx))
		if response.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, status, response.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	apiCount := func() int {
		t.Helper()
		var count int
		if err := s.DB.QueryRow(ctx, "SELECT count(*) FROM management.apis").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	pending := source.Route
	pending.Name = "Unpublished source edit"
	edited, err := s.persistAPIDraft(ctx, pending, source.ID, source.Key, source.Revision, source.Generation)
	if err != nil {
		t.Fatal(err)
	}
	before := apiCount()
	sourcePath := "/apis/" + source.ID + "/copy-preview"
	var preview apiCopyPreview
	request(ctx, http.MethodGet, sourcePath, nil, http.StatusOK, &preview)
	request(ctx, http.MethodGet, sourcePath, nil, http.StatusOK, nil)
	if apiCount() != before || preview.Source.APIID != source.ID || preview.Source.Kind != "published" ||
		preview.Source.Version != "v2" || preview.Source.Name != source.Name ||
		preview.Source.Revision == edited.Revision || preview.Draft.Path != "/api/v1/" {
		t.Fatalf("copy preview did not use the selected published revision: %+v", preview.Source)
	}

	form := apiCreateForm{apiDraftForm: apiDraftForm{Route: preview.Draft}, CopySource: &preview.Source.apiCopySelection}
	form.Name = "Independent copy"
	request(ctx, http.MethodPost, "/apis", form, http.StatusBadRequest, nil)
	_, form.Path, err = contract.ParseBusinessAPIPath(earlier.Path)
	if err != nil {
		t.Fatal(err)
	}
	request(ctx, http.MethodPost, "/apis", form, http.StatusConflict, nil)
	form.Path = "version-lifecycle-copy"
	selection := *form.CopySource
	form.CopySource.Revision = edited.Revision
	request(ctx, http.MethodPost, "/apis", form, http.StatusConflict, nil)
	form.CopySource = &selection
	recovery := form
	recovery.CallPolicy = &contract.CallPolicy{Idempotency: &contract.IdempotencyPolicy{
		ResultPath: source.Path,
	}}
	for _, change := range []struct {
		query string
		id    string
	}{
		{"UPDATE management.apis SET enabled=$1 WHERE id=$2", source.ID},
		{"UPDATE management.services SET enabled=$1 WHERE id=$2", source.ServiceID},
	} {
		if _, err := s.DB.Exec(ctx, change.query, false, change.id); err != nil {
			t.Fatal(err)
		}
		_, err := s.createAPICopy(ctx, recovery)
		var problem apiCopyProblem
		if !errors.As(err, &problem) || problem.code != "API_COPY_RECOVERY_UNAVAILABLE" {
			t.Fatalf("disabled recovery target produced %v", err)
		}
		if _, err := s.DB.Exec(ctx, change.query, true, change.id); err != nil {
			t.Fatal(err)
		}
	}

	operatorID := platform.UUID()
	operator := context.WithValue(ctx, identityKey{}, identity{ID: operatorID, Role: "management"})
	operator = context.WithValue(operator, managementIdentityKey{}, contract.ManagementAccess{
		CredentialID: platform.UUID(), Scopes: []string{"apis:read", "apis:write", "schemas:read"},
	})
	grant := func(scope, kind, id string) {
		t.Helper()
		if _, err := s.DB.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ('management_client',$1,$2,$3,$4,$5)`, operatorID, scope, kind, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	request(operator, http.MethodGet, sourcePath, nil, http.StatusForbidden, nil)
	grant("apis:read", "api", source.ID)
	request(operator, http.MethodGet, sourcePath, nil, http.StatusOK, nil)
	request(operator, http.MethodPost, "/apis", form, http.StatusForbidden, nil)
	grant("apis:write", "api_group", form.GroupID)
	grant("apis:write", "service", form.ServiceID)
	schema, err := s.createSharedSchema(ctx, sharedSchemaInput{
		Key: "copy-contract-schema", Name: "Copy contract schema", Definition: contract.Schema{Type: "string"},
	})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := s.publishSharedSchema(ctx, schema.ID, schema.Generation)
	if err != nil {
		t.Fatal(err)
	}
	form.PublicRequest.Query = map[string]contract.Parameter{
		"label": {Schema: contract.Schema{Reference: &contract.SchemaReference{Key: revision.Key, Revision: revision.Revision}}},
	}
	request(operator, http.MethodPost, "/apis", form, http.StatusForbidden, nil)
	grant("schemas:read", "schema", schema.ID)
	if _, err := s.DB.Exec(ctx, "DELETE FROM management.resource_permissions WHERE actor_key=$1 AND scope='apis:read'", operatorID); err != nil {
		t.Fatal(err)
	}
	request(operator, http.MethodPost, "/apis", form, http.StatusForbidden, nil)
	grant("apis:read", "api", source.ID)

	product, err := s.saveProduct(ctx, "", productInput{Key: "copy-inaccessible-service", Name: "Copy target"})
	if err != nil {
		t.Fatal(err)
	}
	groupID := form.GroupID
	if err := s.DB.QueryRow(ctx, "INSERT INTO management.api_groups(key,name,product_id) VALUES('copy-target','Copy target',$1) RETURNING id::text", product.ID).Scan(&form.GroupID); err != nil {
		t.Fatal(err)
	}
	request(ctx, http.MethodPost, "/apis", form, http.StatusConflict, nil)
	form.GroupID = groupID
	if apiCount() != before {
		t.Fatal("copy preview or rejected copy wrote an API")
	}

	var created api
	request(operator, http.MethodPost, "/apis", form, http.StatusCreated, &created)
	request(operator, http.MethodPost, "/apis", form, http.StatusConflict, nil)
	if apiCount() != before+1 || created.ID == source.ID || created.Key == source.Key ||
		created.Path != "/api/v1/version-lifecycle-copy" || created.Published ||
		created.PublishedVersion != nil || created.TestEvidence != nil || created.Generation != 1 ||
		created.PublicationStatus != contract.APIDraft {
		t.Fatalf("copy failed to create an independent first draft: %+v", created)
	}
	request(operator, http.MethodGet, "/apis/"+created.ID+"/copy-preview", nil, http.StatusForbidden, nil)
	preserved, err := s.readAPIDraft(ctx, source.ID)
	if err != nil || preserved.Generation != edited.Generation || preserved.Revision != edited.Revision {
		t.Fatalf("copy changed the source draft: %s %v", preserved.Revision, err)
	}

	var savedDraft apiCopyPreview
	request(ctx, http.MethodGet, "/apis/"+created.ID+"/copy-preview", nil, http.StatusOK, &savedDraft)
	if savedDraft.Source.Kind != "draft" || savedDraft.Source.Revision != created.Revision ||
		savedDraft.Source.Version != "" {
		t.Fatalf("unpublished source did not use saved draft revision: %+v", savedDraft.Source)
	}
	plan, err := s.planSelectedAPIs(ctx, []string{created.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, plan)}); err != nil {
		t.Fatal(err)
	}
	live, err := s.readAPIDraft(ctx, created.ID)
	if err != nil || live.PublishedVersion == nil || live.PublishedVersion.Version != "v1" ||
		live.PublishedVersion.FamilyID != created.Key || live.PublishedVersion.FamilyID == source.PublishedVersion.FamilyID ||
		live.Path != created.Path {
		t.Fatalf("copy did not publish as an independent v1: %+v, %v", live, err)
	}

	t.Run("overlapping draft writes", func(t *testing.T) {
		normal := preview.Draft
		normal.Path, normal.Name = "copy-path-race/{id}", "Normal draft"
		copied := form
		copied.Path = "copy-path-race/fixed"
		start, results := make(chan struct{}), make(chan error, 2)
		go func() {
			<-start
			_, err := s.persistBusinessAPIDraft(ctx, normal, "", "", "", 0)
			results <- err
		}()
		go func() {
			<-start
			_, err := s.createAPICopy(ctx, copied)
			results <- err
		}()
		close(start)
		accepted, conflicts := 0, 0
		for range 2 {
			err := <-results
			var problem apiCopyProblem
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, apiPathConflict), errors.As(err, &problem) && problem.code == "API_COPY_PATH_CONFLICT":
				conflicts++
			default:
				t.Fatalf("unexpected concurrent draft error: %v", err)
			}
		}
		if accepted != 1 || conflicts != 1 {
			t.Fatalf("expected one path reservation, got %d successful writes and %d conflicts", accepted, conflicts)
		}
		copied.Method = http.MethodPost
		if _, err := s.createAPICopy(ctx, copied); err != nil {
			t.Fatalf("different HTTP methods could not share the path: %v", err)
		}
	})

	t.Run("copied outcomes and Schema defaults", func(t *testing.T) {
		const message = "fixture-source-error-message"
		const defaultValue = `"fixture-source-schema-default"`
		createSchemaRevision := func(key string, definition contract.Schema) *contract.SchemaReference {
			t.Helper()
			schema, err := s.createSharedSchema(ctx, sharedSchemaInput{Key: key, Name: key, Definition: definition})
			if err != nil {
				t.Fatal(err)
			}
			revision, err := s.publishSharedSchema(ctx, schema.ID, schema.Generation)
			if err != nil {
				t.Fatal(err)
			}
			return &contract.SchemaReference{Key: revision.Key, Revision: revision.Revision}
		}
		leaf := createSchemaRevision("copy-source-default", contract.Schema{Type: "string", Default: json.RawMessage(defaultValue)})
		parent := createSchemaRevision("copy-source-outer", contract.Schema{Type: "object", Properties: map[string]contract.Schema{
			"label": {Reference: leaf},
		}})

		route := fixtureDraftRoute(form.GroupID, form.ServiceID)
		route.Path = "/api/v1/copy-outcome-source"
		route.Method = http.MethodPost
		route.PublicRequest = contract.RequestSpec{Format: "json", Body: &contract.Schema{Reference: parent}}
		condition := &contract.Predicate{Path: "ok", Equals: json.RawMessage("true")}
		rejected := contract.ErrorRule{
			ServiceStatus: 200, Business: &contract.Predicate{Path: "ok", Equals: json.RawMessage("false")},
			Status: 422, Code: "BUSINESS_REJECTED", Message: message,
		}
		route.Outcome.Success = condition
		route.Outcome.Errors = []contract.ErrorRule{rejected, {
			ServiceStatus: 404, Status: 404, Code: "MISSING", Message: message,
		}}
		outcomeSource, err := s.persistAPIDraft(ctx, route, "", "copy.outcome.source", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		response := func(route contract.Route) contract.Result {
			t.Helper()
			compiled, err := contract.Compile(route)
			if err != nil {
				t.Fatal(err)
			}
			return compiled.Respond(200, map[string]any{"ok": false}, true, nil)
		}
		resolved, err := s.schemaRoute(ctx, route)
		if err != nil {
			t.Fatal(err)
		}
		if result := response(resolved); result.Status != 422 || result.Code != "BUSINESS_REJECTED" {
			t.Fatalf("unexpected source response: %+v", result)
		}

		var projected apiCopyPreview
		request(ctx, http.MethodGet, "/apis/"+outcomeSource.ID+"/copy-preview", nil, http.StatusOK, &projected)
		verifySanitized := func(value any) {
			t.Helper()
			raw, err := json.Marshal(value)
			if err != nil || bytes.Contains(raw, []byte(message)) || bytes.Contains(raw, []byte(defaultValue)) ||
				bytes.Contains(raw, []byte(parent.Revision)) || bytes.Contains(raw, []byte(leaf.Revision)) {
				t.Fatalf("copy retained source values: %s, %v", raw, err)
			}
		}
		verifySanitized(projected)
		if !projected.RequiresReview {
			t.Fatal("copy omissions were not flagged")
		}
		copied := apiCreateForm{apiDraftForm: apiDraftForm{Route: projected.Draft}, CopySource: &projected.Source.apiCopySelection}
		copied.Path, copied.Name = "copy-outcome-draft", "Copy outcome draft"
		copied.PublicRequest.Body = &contract.Schema{Reference: parent}
		request(ctx, http.MethodPost, "/apis", copied, http.StatusBadRequest, nil)

		// Even a client that drops the placeholders cannot silently publish
		// a successful response for this business failure.
		copied.Outcome.Success, copied.Outcome.Errors = nil, nil
		copied.PublicRequest.Body = &contract.Schema{Type: "object", Properties: map[string]contract.Schema{
			"label": {Type: "string"},
		}}
		var draft api
		request(ctx, http.MethodPost, "/apis", copied, http.StatusCreated, &draft)
		draft, err = s.readAPIDraft(ctx, draft.ID)
		if err != nil {
			t.Fatal(err)
		}
		verifySanitized(draft)
		if _, err := contract.Compile(draft.Route); err == nil {
			t.Fatal("unconfigured outcomes compiled")
		}
		if _, err := s.planSelectedAPIs(ctx, []string{draft.ID}); err == nil {
			t.Fatal("unconfigured outcomes reached publication review")
		}
		draft.Route.Outcome.Success = condition
		rejected.Message = "Business request rejected"
		draft.Route.Outcome.Errors = []contract.ErrorRule{rejected}
		if _, err := s.persistAPIDraft(ctx, draft.Route, draft.ID, draft.Key, draft.Revision, draft.Generation); err != nil {
			t.Fatal(err)
		}
		draft, err = s.readAPIDraft(ctx, draft.ID)
		if err != nil {
			t.Fatal(err)
		}
		expanded, err := contract.ResolveRouteSchemas(draft.Route, draft.SchemaCatalog)
		if err != nil {
			t.Fatal(err)
		}
		verifySanitized(expanded)
		if result := response(expanded); result.Status != 422 || result.Code != "BUSINESS_REJECTED" {
			t.Fatalf("reviewed copy changed the outcome of the same upstream response: %+v", result)
		}
		if _, err := s.planSelectedAPIs(ctx, []string{draft.ID}); err != nil {
			t.Fatalf("reviewed copy could not be planned: %v", err)
		}
	})
}
