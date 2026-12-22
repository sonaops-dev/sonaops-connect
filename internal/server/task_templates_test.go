package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestFileTaskTemplatesRequireExplicitIntegrityContract(t *testing.T) {
	input := taskTemplateInput{
		Name: "File review", Key: "file-review", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "file-review", ServiceBasePath: "/review", RecoverByKey: true,
		StatusRetention: 86400, KeyRetention: 3600, ResultMode: "none", FileInput: contract.TaskFileReference,
	}
	drafts, err := buildTaskTemplate(input)
	if err != nil {
		t.Fatal(err)
	}
	route := drafts[0].Route
	plan, err := contract.Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("ab", 32)
	data := map[string]any{"file_id": "file-ABC", "content_sha256": digest}
	values := contract.RequestValues{Body: data, HasBody: true}
	built, err := plan.Build(values, contract.Invocation{})
	mapped, _ := built.Body.(map[string]any)
	if err != nil || mapped["file_id"] != data["file_id"] || mapped["content_sha256"] != data["content_sha256"] {
		t.Fatalf("valid reference was not mapped verbatim: %+v %v", built, err)
	}
	for _, invalid := range []string{"not a digest", strings.ToUpper(digest)} {
		data["content_sha256"] = invalid
		if _, err := plan.Build(values, contract.Invocation{}); err == nil {
			t.Fatal("accepted an invalid file reference digest")
		}
	}
	route.Bindings[0].Source.Ref = "body.content_sha256"
	if _, err := contract.Compile(route); err == nil {
		t.Fatal("file reference was allowed to change across the gateway")
	}

	input.FileInput = contract.TaskFileRaw
	if _, err := buildTaskTemplate(input); err == nil {
		t.Fatal("Raw task allowed without explicit media and upload limit")
	}
	input.RequestMedia = []string{"application/pdf"}
	input.MaxUploadBytes = 4 << 20
	drafts, err = buildTaskTemplate(input)
	if err != nil {
		t.Fatal(err)
	}
	route = drafts[0].Route
	public, err := route.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	parameters := publicOperation(public, route.Path)["parameters"].([]jsonObject)
	if parameters[0]["name"] != "Content-Digest" || parameters[0]["required"] != true {
		t.Fatal("Content-Digest is not a required public parameter", parameters)
	}
	route.Task.FileInput = ""
	if _, err := contract.Compile(route); err == nil {
		t.Fatal("Raw task compiled after removing atomic acceptance declaration")
	}
}

func TestTaskTemplateLifecycleContract(t *testing.T) {
	input := taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "exports", ServiceBasePath: "/jobs", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", IncludeEvents: true, ResultFormat: "raw",
	}
	drafts, err := buildTaskTemplate(input)
	if err != nil {
		t.Fatal(err)
	}
	routes := []contract.Route{}
	for _, draft := range drafts {
		for _, previous := range routes {
			if contract.Overlaps(previous, draft.Route) {
				t.Fatal("ambiguous task template routes")
			}
		}
		routes = append(routes, draft.Route)
	}
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		t.Fatal(err)
	}
	if err := contract.ValidateTaskFamilies(routes[1:]); err == nil {
		t.Fatal("dangling task family accepted")
	}
	if len(drafts) != 6 {
		t.Fatal("missing task operation")
	}
	public, err := drafts[0].Route.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	operation := publicOperation(public, public.Path)
	response := operation["responses"].(jsonObject)["202"].(jsonObject)
	headers := response["headers"].(jsonObject)
	if headers["Location"] == nil || headers["Retry-After"] == nil {
		t.Fatal("task response headers are undocumented")
	}
	if len(operation["parameters"].([]jsonObject)) != 1 {
		t.Fatal("durable key is undocumented")
	}
	plan, err := contract.Compile(drafts[len(drafts)-1].Route)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = plan.ProjectEvent("done", []byte(`{"task_id":"sample","state":"queued","progress":0}`), map[string]string{"id": "sample"}); err == nil {
		t.Fatal("nonterminal completion accepted")
	}
	if _, _, _, err = plan.ProjectEvent("progress", []byte(`{"task_id":"sample","state":"succeeded","progress":100}`), map[string]string{"id": "sample"}); err == nil {
		t.Fatal("terminal progress accepted")
	}
	input.PublicBasePath = "https://outside.invalid/jobs"
	if _, err := buildTaskTemplate(input); err == nil {
		t.Fatal("external task location accepted")
	}
}

func TestTaskFamilySharesServiceAndAllowsImplementationChanges(t *testing.T) {
	drafts, err := buildTaskTemplate(taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "exports", ServiceBasePath: "/jobs", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", IncludeEvents: true, ResultFormat: "raw",
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := make([]contract.Route, len(drafts))
	for i, draft := range drafts {
		routes[i] = draft.Route
	}
	if err := validateReleaseRoutes(routes, nil); err == nil {
		// No service definitions is not a valid release; family checks below isolate the invariant.
		t.Fatal("release without dependencies accepted")
	}
	routes[0].ServicePath = "/jobs-v2"
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		t.Fatal("independent implementation change rejected", err)
	}
	routes[0].ServiceID = "second-service"
	if err := contract.ValidateTaskFamilies(routes); err == nil {
		t.Fatal("submit-only service switch accepted")
	}
	for i := range routes {
		routes[i].ServiceID = "second-service"
	}
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		t.Fatal("atomic family service switch rejected", err)
	}
	for _, role := range []string{"status", "cancel", "lookup", "events"} {
		for _, route := range routes {
			if route.Task.Role != role {
				continue
			}
			plan, err := contract.Compile(route)
			if err != nil {
				t.Fatal(err)
			}
			path := map[string]string{"id": "expected", "key": "request-key"}
			data := []byte(`{"task_id":"different","state":"running","progress":1}`)
			if role == "events" {
				if _, _, _, err := plan.ProjectEvent("progress", data, path); err == nil {
					t.Fatal("event identity mismatch accepted")
				}
				continue
			}
			body, _ := contract.DecodeJSON(data)
			result := plan.Respond(200, body, true, path)
			if role == "lookup" {
				if result.Code != "OK" {
					t.Fatal("lookup incorrectly treated request key as task ID")
				}
			} else if result.Code != "SERVICE_RESPONSE_INVALID" {
				t.Fatal("task path mismatch accepted", result)
			}
		}
	}
}

func TestBreakingTaskChangeVersionsThePublishedFamily(t *testing.T) {
	forms, err := buildTaskTemplate(taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "exports", ServiceBasePath: "/jobs", RecoverByKey: true,
		StatusRetention: 172800, KeyRetention: 86400, ResultMode: "none",
	})
	if err != nil {
		t.Fatal(err)
	}
	var live []contract.Route
	for _, form := range forms {
		route := form.Route
		route.ID = platform.UUID()
		route.ConsumerVersion = initialAPIVersion(form.Key)
		live = append(live, route)
	}
	submit := live[0]
	changed := submit
	settings := *submit.Task
	settings.StatusRetentionSeconds = 86400
	changed.Task = &settings
	planner := newAPIVersionPlanner(live)
	draft := api{Route: changed, Key: forms[0].Key, Generation: 3}
	selection, decision, err := planner.selectDraft(draft, changed)
	if err != nil || !requiresAPISuccessor(decision) {
		t.Fatalf("breaking task change did not require a successor: %+v, %v", decision, err)
	}
	newFamily, decisions, err := planner.versionTaskFamilies([]apiSelection{selection}, []apiVersionDecision{decision}, []api{draft})
	if err != nil || len(newFamily) != len(live) || len(decisions) != len(live) {
		t.Fatalf("incomplete successor task family: %v, %v", decisions, err)
	}
	for i, item := range newFamily {
		if item.Route.Task.BasePath != "/api/v2/exports" || item.Route.Task.Version != "v2" ||
			item.Route.ConsumerVersion.Version != "v2" || item.APIID == item.SourceID || (i > 0 && item.SourceGeneration != 0) {
			t.Fatalf("unexpected task successor: %+v", decisions[i])
		}
	}
	if err := contract.ValidateTaskFamilies(mergeSelectedAPIs(live, newFamily)); err != nil {
		t.Fatal(err)
	}
}

func TestBreakingChangesAdvanceEachTaskCohortTogether(t *testing.T) {
	forms, err := buildTaskTemplate(taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "exports", ServiceBasePath: "/jobs", RecoverByKey: true,
		StatusRetention: 172800, KeyRetention: 86400, ResultMode: "none",
	})
	if err != nil {
		t.Fatal(err)
	}
	var live []contract.Route
	var v1Status, v2Submit api
	for _, form := range forms {
		for _, version := range []string{"v1", "v2"} {
			route := form.Route
			route.ID = platform.UUID()
			route.ConsumerVersion = &contract.ConsumerVersion{FamilyID: form.Key, Version: version, State: contract.ConsumerActive}
			setTaskVersion(&route, *route.Task, "/api/"+version+"/exports", version)
			live = append(live, route)
			switch {
			case version == "v1" && route.Task.Role == "status":
				v1Status = api{Route: route, Key: form.Key, Generation: 3}
			case version == "v2" && route.Task.Role == "submit":
				v2Submit = api{Route: route, Key: form.Key, Generation: 7}
			}
		}
	}
	// Process the newer cohort's draft first to verify that input order does not assign its major.
	drafts := []api{v2Submit, v1Status}
	planner := newAPIVersionPlanner(live)
	var selections []apiSelection
	var decisions []apiVersionDecision
	for _, draft := range drafts {
		route := draft.Route
		task := *route.Task
		task.StatusRetentionSeconds--
		route.Task = &task
		selection, decision, err := planner.selectDraft(draft, route)
		if err != nil {
			t.Fatal(err)
		}
		selections = append(selections, selection)
		decisions = append(decisions, decision)
	}
	selections, decisions, err = planner.versionTaskFamilies(selections, decisions, drafts)
	if err != nil || len(selections) != len(live) {
		t.Fatalf("both complete successor cohorts must be planned: %d, %v", len(selections), err)
	}
	versions := map[string]string{"v1": "v3", "v2": "v4"}
	generations := map[string]int64{v1Status.ID: 3, v2Submit.ID: 7}
	for i, selection := range selections {
		source, ok := planner.published[selection.SourceID]
		if !ok {
			t.Fatalf("candidate is missing a published source: %+v", selection)
		}
		wantVersion := versions[source.Task.Version]
		route := selection.Route
		if route.ConsumerVersion.Version != wantVersion || route.Task.Version != wantVersion ||
			route.Task.BasePath != "/api/"+wantVersion+"/exports" || selection.SourceGeneration != generations[source.ID] ||
			selection.APIID == selection.SourceID || decisions[i].Version != wantVersion || decisions[i].Path != route.Path {
			t.Fatalf("wrong successor for %s %s: %+v", source.Task.Version, source.Task.Role, selection)
		}
	}
	candidate := mergeSelectedAPIs(live, selections)
	if err := contract.ValidateTaskFamilies(candidate); err != nil {
		t.Fatal(err)
	}
	if err := contract.ValidateConsumerVersions(candidate, true); err != nil {
		t.Fatal(err)
	}
}

func TestBreakingTaskChangeRejectsNewMembersAtV2(t *testing.T) {
	input := taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		PublicBasePath: "exports", ServiceBasePath: "/jobs",
		StatusRetention: 86400, KeyRetention: 3600, ResultMode: "none",
	}
	original, err := buildTaskTemplate(input)
	if err != nil {
		t.Fatal(err)
	}
	var live []contract.Route
	for _, form := range original {
		route := form.Route
		route.ID = platform.UUID()
		route.ConsumerVersion = initialAPIVersion(form.Key)
		live = append(live, route)
	}
	input.RecoverByKey = true
	input.ResultMode, input.ResultFormat, input.ResultRetention = "resource", "json", 3600
	updated, err := buildTaskTemplate(input)
	if err != nil {
		t.Fatal(err)
	}
	var drafts []api
	var selections []apiSelection
	var decisions []apiVersionDecision
	planner := newAPIVersionPlanner(live)
	for _, form := range updated {
		route := form.Route
		switch route.Task.Role {
		case "status":
			continue // The already published status operation will be copied.
		case "submit":
			route.ID = live[0].ID
		default:
			route.ID = platform.UUID()
		}
		draft := api{Route: route, Key: form.Key, Generation: 3}
		selection, decision, err := planner.selectDraft(draft, route)
		if err != nil {
			t.Fatal(err)
		}
		drafts = append(drafts, draft)
		selections = append(selections, selection)
		decisions = append(decisions, decision)
	}
	if _, _, err := planner.versionTaskFamilies(selections, decisions, drafts); err == nil ||
		!strings.Contains(err.Error(), "must start at v1") {
		t.Fatalf("accepted a new task member at v2: %v", err)
	}
}

func TestR03CandidateEvidenceRejectsTaskIdentityMismatch(t *testing.T) {
	drafts, err := buildTaskTemplate(taskTemplateInput{Name: "Tasks", Key: "tasks", GroupID: platform.UUID(), ServiceID: platform.UUID(), PublicBasePath: "jobs", ServiceBasePath: "/jobs", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", ResultFormat: "json", IncludeEvents: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, draft := range drafts {
		role := draft.Task.Role
		if role != "status" && role != "cancel" && role != "events" {
			continue
		}
		body := json.RawMessage(`{"task_id":"other","state":"running","progress":1}`)
		sample := candidateSample{Input: draftTestInput{Path: map[string]string{"id": "requested"}}, ExpectedService: &sampleService{Path: map[string]string{"id": "requested"}}, Fixture: candidateFixture{Status: 200, Body: body}, Expected: sampleResponse{Status: 200, Code: "OK", Data: body}}
		if role == "events" {
			sample.Fixture.Body = nil
			sample.Fixture.Events = []sampleEvent{{Event: "progress", Data: body}}
		}
		if _, err := executeCandidateSample(draft.Route, sample); err == nil {
			t.Fatal("candidate accepted unrelated task", role)
		}
	}
}
