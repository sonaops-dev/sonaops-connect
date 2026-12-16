package server

import (
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestTaskTemplateLifecycleContract(t *testing.T) {
	input := taskTemplateInput{
		Name: "Export", Key: "exports", GroupID: platform.UUID(), UpstreamID: platform.UUID(),
		PublicBasePath: "/api/exports", UpstreamBasePath: "/jobs", IncludeEvents: true, ResultFormat: "raw",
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
	if _, _, _, err = plan.ProjectEvent("done", []byte(`{"task_id":"sample","state":"queued","progress":0}`)); err == nil {
		t.Fatal("nonterminal completion accepted")
	}
	if _, _, _, err = plan.ProjectEvent("progress", []byte(`{"task_id":"sample","state":"succeeded","progress":100}`)); err == nil {
		t.Fatal("terminal progress accepted")
	}
	input.PublicBasePath = "https://outside.invalid/jobs"
	if _, err := buildTaskTemplate(input); err == nil {
		t.Fatal("external task location accepted")
	}
}
