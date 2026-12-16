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
		Name: "File review", Key: "file-review", GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		PublicBasePath: "/api/file-review", UpstreamBasePath: "/review", Version: "v1", RecoverByKey: true,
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
		Name: "Export", Key: "exports", GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		PublicBasePath: "/api/exports", UpstreamBasePath: "/jobs", Version: "v1", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", IncludeEvents: true, ResultFormat: "raw",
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

func TestTaskFamilyPinsUpstreamRevisionAndAllowsImplementationChanges(t *testing.T) {
	drafts, err := buildTaskTemplate(taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		PublicBasePath: "/api/exports", UpstreamBasePath: "/jobs", Version: "v1", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", IncludeEvents: true, ResultFormat: "raw",
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := make([]contract.Route, len(drafts))
	for i, draft := range drafts {
		routes[i] = draft.Route
		routes[i].UpstreamRevision = "revision-one"
	}
	if err := validateReleaseRoutes(routes, nil); err == nil {
		// No upstream definitions is not a valid release; family checks below isolate the invariant.
		t.Fatal("release without dependencies accepted")
	}
	routes[0].UpstreamPath = "/jobs-v2"
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		t.Fatal("independent implementation change rejected", err)
	}
	routes[0].UpstreamRevision = "revision-two"
	if err := contract.ValidateTaskFamilies(routes); err == nil {
		t.Fatal("submit-only upstream revision switch accepted")
	}
	for i := range routes {
		routes[i].UpstreamRevision = "revision-two"
	}
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		t.Fatal("atomic family revision switch rejected", err)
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
			} else if result.Code != "UPSTREAM_RESPONSE_INVALID" {
				t.Fatal("task path mismatch accepted", result)
			}
		}
	}
}

func TestR03CandidateEvidenceRejectsTaskIdentityMismatch(t *testing.T) {
	drafts, err := buildTaskTemplate(taskTemplateInput{Name: "Tasks", Key: "tasks", GroupID: platform.UUID(), UpstreamID: platform.UUID(), PublicBasePath: "/api/jobs", UpstreamBasePath: "/jobs", Version: "v1", RecoverByKey: true, IncludeCancel: true, StatusRetention: 86400, ResultRetention: 86400, KeyRetention: 86400, ResultMode: "resource", ResultFormat: "json", IncludeEvents: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, draft := range drafts {
		role := draft.Task.Role
		if role != "status" && role != "cancel" && role != "events" {
			continue
		}
		body := json.RawMessage(`{"task_id":"other","state":"running","progress":1}`)
		sample := candidateSample{Input: draftTestInput{Path: map[string]string{"id": "requested"}}, ExpectedUpstream: &sampleUpstream{Path: map[string]string{"id": "requested"}}, Fixture: candidateFixture{Status: 200, Body: body}, Expected: sampleResponse{Status: 200, Code: "OK", Data: body}}
		if role == "events" {
			sample.Fixture.Body = nil
			sample.Fixture.Events = []sampleEvent{{Event: "progress", Data: body}}
		}
		if _, err := executeCandidateSample(draft.Route, sample); err == nil {
			t.Fatal("candidate accepted unrelated task", role)
		}
	}
}
