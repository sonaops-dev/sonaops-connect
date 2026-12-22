package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
)

func TestSelectionPreservesUnselectedRoutes(t *testing.T) {
	a := contract.Route{ID: "a", Name: "before"}
	b := contract.Route{ID: "b", Name: "keep"}
	changed := a
	changed.Name = "after"
	out := mergeSelectedAPIs([]contract.Route{a, b}, []apiSelection{{APIID: "a", Route: changed}})
	if len(out) != 2 || out[0].Name != "after" || out[1].Name != "keep" {
		t.Fatalf("selection changed unrelated route: %+v", out)
	}
	if a.Name != "before" {
		t.Fatal("selection mutated source")
	}
}

func TestWorkingDraftAllowsIncompleteContract(t *testing.T) {
	route := contract.Route{Path: "/api/v1/working-draft", RequestMode: "transform", ResponseMode: "transform", GroupID: platform.UUID(), ServiceID: platform.UUID()}
	if err := validateWorkingDraft(route); err != nil {
		t.Fatal(err)
	}
	if err := validateDraft(route); err == nil {
		t.Fatal("incomplete draft became publishable")
	}
}

func TestDraftWirePathIsOnlyBusinessPath(t *testing.T) {
	result, err := routeAtVersion(contract.Route{Path: "orders/{id}"}, "v2")
	if err != nil || result.Path != "/api/v2/orders/{id}" {
		t.Fatalf("unexpected assigned path: %q, %v", result.Path, err)
	}
	for _, path := range []string{"", "/orders", "/api/v1/orders", "api/orders", "v1/orders", "orders/v2/items"} {
		if _, err := routeAtVersion(contract.Route{Path: path}, "v1"); err == nil {
			t.Errorf("accepted non-business path %q", path)
		}
	}
}

func TestFirstPublicationCannotClaimAnImportedFamily(t *testing.T) {
	imported := contract.Route{ID: platform.UUID(), ConsumerVersion: &contract.ConsumerVersion{
		FamilyID: "imported-family", Version: "v2", State: contract.ConsumerActive,
	}}
	planner := newAPIVersionPlanner([]contract.Route{imported})
	draft := api{Route: contract.Route{ID: platform.UUID()}, Key: "imported-family"}
	var conflict releaseFault
	if _, _, err := planner.selectDraft(draft, draft.Route); !errors.As(err, &conflict) {
		t.Fatalf("unpublished API claimed an imported family: %v", err)
	}
}

func TestSelectedReleaseLifecycle(t *testing.T) {
	url := os.Getenv("SONAOPS_TEST_LIFECYCLE_DB")
	if url == "" {
		t.Skip("requires dedicated freshly initialized database")
	}
	ctx := context.WithValue(context.Background(), identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	bus := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer bus.Close()
	s := &service{store: store.New(pool), Resources: &platform.Resources{DB: pool, Redis: bus}}
	product, err := s.saveProduct(ctx, "", productInput{Key: "unicode-test", Name: strings.Repeat("测", 120)})
	if err != nil || product.Generation != 1 {
		t.Fatalf("creating a Unicode product: %+v (%v)", product, err)
	}
	product, err = s.saveProduct(ctx, product.ID, productInput{Generation: product.Generation, Name: "修改后的产品"})
	if err != nil || product.Generation != 2 {
		t.Fatalf("editing a Unicode product: %+v (%v)", product, err)
	}
	if _, err := s.saveProduct(ctx, product.ID, productInput{Generation: 1, Name: "过时的编辑"}); err == nil {
		t.Fatal("stale product edit overwrote a newer version")
	}
	groupRouter := chi.NewRouter()
	groupRouter.Post("/groups", s.createGroup)
	groupRouter.Put("/groups/{id}", s.updateGroup)
	groupRequest := func(method, path, body string, expected int) []byte {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		groupRouter.ServeHTTP(response, request)
		if response.Code != expected {
			t.Fatalf("group %s %s returned %d: %s", method, path, response.Code, response.Body.String())
		}
		return response.Body.Bytes()
	}
	var createdGroup group
	groupBody, err := json.Marshal(groupCreateInput{ProductID: product.ID, Key: "unicode-group", Name: strings.Repeat("分", 120)})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(groupRequest("POST", "/groups", string(groupBody), http.StatusCreated), &createdGroup); err != nil || createdGroup.Generation != 1 {
		t.Fatalf("group generation was not returned: %+v (%v)", createdGroup, err)
	}
	updateGroup := `{"name":"编辑后的分组","description":"","generation":1}`
	groupRequest("PUT", "/groups/"+createdGroup.ID, updateGroup, http.StatusOK)
	groupRequest("PUT", "/groups/"+createdGroup.ID, updateGroup, http.StatusConflict)
	up, group := seedBundleDeployment(t, ctx, s, "orders.test", "orders", "orders")
	verifyAPIImportLifecycle(t, ctx, s, up, group)
	route := fixtureDraftRoute(group, up.ID)

	a, err := s.persistAPIDraft(ctx, route, "", "orders.a", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	route.Path = "/api/v1/orders/b"
	b, err := s.persistAPIDraft(ctx, route, "", "orders.b", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	partial := route
	partial.Path = "/api/v1/orders/unfinished"
	partial.ServicePath = ""
	partial.Path = "orders/unfinished"
	savedPartial, err := s.applyMCPDraft(ctx, mcpDraftInput{Key: "orders.partial", Route: partial})
	if err != nil {
		t.Fatalf("MCP could not save working draft: %v", err)
	}
	if err := validateDraft(savedPartial.Route); err == nil {
		t.Fatal("unfinished MCP draft became executable")
	}
	plan, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: plan.Revision}); err == nil {
		t.Fatal("untested configuration published")
	}
	if _, err = s.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("missing samples were reviewed")
	}
	checkCoverage := func(expected string) {
		t.Helper()
		cells, e := s.readCoverage(ctx, coverageQuery{Plan: plan.ID, API: a.ID})
		if e != nil || len(cells) < 2 || cells[0].Status != expected || cells[1].Status != "not_applicable" {
			t.Fatalf("coverage %s: %+v %v", expected, cells, e)
		}
	}
	checkCoverage("unwritten")
	if _, err = s.readCoverage(context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "management"}), coverageQuery{Plan: plan.ID, API: a.ID}); err == nil {
		t.Fatal("unscoped coverage allowed")
	}
	failed, err := s.runCandidateSample(ctx, plan.ID, candidateSample{CaseKey: "success", APIID: a.ID, ExpectedService: &sampleService{}, Fixture: candidateFixture{Status: 200}, Expected: sampleResponse{Status: 200, Code: "OK", Data: []byte(`"wrong"`)}})
	if err != nil || failed.Passed {
		t.Fatalf("incorrect assertion passed: %+v %v", failed, err)
	}
	if _, err = s.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
		t.Fatal("failed sample was reviewed")
	}
	checkCoverage("failed")
	{
		definition := caseDefinition{Input: &caseInput{}, Fixture: &candidateFixture{Status: 200}, Expectation: caseExpectation{Kind: "exchange", Service: &sampleService{}, Response: &sampleResponse{Status: 200, Code: "OK", Data: []byte("null")}}}
		dataset := definition
		dataset.Expectation.Response = &sampleResponse{Status: 200, Code: "OK", Data: json.RawMessage(`"{{result}}"`)}
		dataset.Dataset = []caseParameters{{Key: "one", Values: map[string]json.RawMessage{"result": []byte("null")}}, {Key: "two", Values: map[string]json.RawMessage{"result": []byte("42")}}}
		run := func() candidateTestResult {
			result, e := s.runCase(ctx, plan.ID, caseRequest{APIID: a.ID, CaseKey: "series", Source: caseSource{Kind: "inline", Definition: &dataset}})
			if e != nil || len(result.Rows) != 2 || !result.Rows[0].Passed {
				t.Fatalf("dataset failed: %+v %v", result, e)
			}
			return result
		}
		if bad := run(); bad.Passed || bad.Rows[1].Passed || len(bad.Mismatches) == 0 {
			t.Fatal("failed row did not block dataset")
		}
		dataset.Dataset[1].Values["result"] = []byte("null")
		if fixed := run(); !fixed.Passed || !fixed.Rows[1].Passed {
			t.Fatal("fixed dataset did not pass")
		}
		saved, err := s.changeCase(ctx, a.ID, "success", 0, &definition)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.changeCase(ctx, a.ID, "success", 0, &definition); err == nil {
			t.Fatal("duplicate create")
		}
		fresh, err := s.planSelectedAPIs(ctx, []string{a.ID})
		if err != nil {
			t.Fatal(err)
		}
		unrun, err := s.readCoverage(ctx, coverageQuery{Plan: fresh.ID, API: a.ID})
		if err != nil || unrun[0].Status != "not_run" {
			t.Fatalf("expected unrun %+v %v", unrun, err)
		}
		request := caseRequest{APIID: a.ID, CaseKey: "success", Source: caseSource{Kind: "revision", Revision: saved.Revision}}
		if _, err = s.runCase(ctx, fresh.ID, request); err != nil {
			t.Fatal(err)
		}
		result, err := s.runCase(ctx, plan.ID, request)
		if err != nil || !result.Passed {
			t.Fatalf("library execution: %v %+v", err, result)
		}
		checkCoverage("passed")
		review, err := s.reviewCandidates(ctx, plan.ID, plan.Revision)
		if err != nil {
			t.Fatal(err)
		}
		updates := make(chan error, 2)
		for _, value := range []string{"123", "234"} {
			go func() {
				d := definition
				d.Expectation.Service = &sampleService{}
				d.Expectation.Response = &sampleResponse{Status: 200, Code: "OK", Data: []byte(value)}
				_, err := s.changeCase(ctx, a.ID, "success", saved.Generation, &d)
				updates <- err
			}()
		}
		var created int
		for range 2 {
			var conflict releaseFault
			if err := <-updates; err == nil {
				created++
			} else if !errors.As(err, &conflict) {
				t.Fatal(err)
			}
		}
		expired, err := s.readCoverage(ctx, coverageQuery{Plan: fresh.ID, API: a.ID})
		if err != nil || expired[0].Status != "expired" {
			t.Fatalf("expected expired %+v %v", expired, err)
		}
		history, herr := s.readCaseHistory(ctx, caseHistoryQuery{API: a.ID, Key: "success", Against: saved.Revision})
		if herr != nil || len(history.Prior) != 1 || len(history.Paths) == 0 || history.Current == saved.Revision {
			t.Fatalf("revision comparison %+v %v", history, herr)
		}
		if created != 1 {
			t.Fatal("expected a single update at the observed generation")
		}
		if _, err = s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: review.Revision}); err == nil {
			t.Fatal("stale revision published")
		}
		current, err := s.getCase(ctx, a.ID, "success")
		if err != nil {
			t.Fatal(err)
		}
		definition.Expectation.Response.Data = []byte("345")
		next, err := s.changeCase(ctx, a.ID, "success", current.Generation, &definition)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.changeCase(ctx, a.ID, "success", saved.Generation, nil); err == nil {
			t.Fatal("stale archive")
		}
		if _, err = s.reviewCandidates(ctx, plan.ID, plan.Revision); err == nil {
			t.Fatal("stale case passed")
		}
		if _, err = s.runCase(ctx, plan.ID, request); err == nil {
			t.Fatal("old revision accepted")
		}
		if _, err = s.changeCase(ctx, a.ID, "success", next.Generation, nil); err != nil {
			t.Fatal(err)
		}
		if rows, err := s.listCases(ctx, a.ID); err != nil || len(rows) != 0 {
			t.Fatalf("archived cases %v %v", rows, err)
		}
	}
	reviewRevision := reviewLifecyclePlan(t, s, ctx, plan)
	staleReview := reviewRevision
	reviewRevision = reviewLifecyclePlan(t, s, ctx, plan)
	if _, err = s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: staleReview}); err == nil {
		t.Fatal("replaced evidence did not invalidate review")
	}

	first, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewRevision, Note: "publish A"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.commitAPIChanges(ctx, plan.ID, bundlePublishInput{Revision: reviewRevision})
	if err != nil || second != first {
		t.Fatalf("submit not idempotent: %+v %v", second, err)
	}
	var publishedIDs []string
	err = s.DB.QueryRow(ctx, `SELECT ARRAY(SELECT api_id::text FROM management.release_api_catalog WHERE version_id=$1)`, first.VersionID).Scan(&publishedIDs)
	if err != nil || len(publishedIDs) != 1 || publishedIDs[0] != a.ID {
		t.Fatalf("unexpected APIs in published catalog: %v (%v)", publishedIDs, err)
	}
	if _, err := s.readAPISummaries(ctx, apiListFilters{Limit: 25}); err != nil {
		t.Fatal(err)
	}
	readList := func(requestContext context.Context, query string) catalog.Page {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/apis?"+query, nil).WithContext(requestContext)
		s.apis(response, request)
		var page catalog.Page
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != http.StatusOK {
			t.Fatalf("list failed: %d %s (%v)", response.Code, response.Body.String(), err)
		}
		return page
	}
	published := readList(ctx, "publication_status=published")
	if len(published.Items) != 1 || published.Items[0].ID != a.ID || published.Items[0].PublicationStatus != "published" {
		t.Fatalf("published list did not match the active release: %+v", published)
	}
	drafts := readList(ctx, "publication_status=draft")
	if !slices.ContainsFunc(drafts.Items, func(item catalog.Summary) bool { return item.ID == b.ID }) ||
		slices.ContainsFunc(drafts.Items, func(item catalog.Summary) bool { return item.ID == a.ID }) {
		t.Fatalf("draft list did not preserve the unselected API: %+v", drafts)
	}
	page := readList(ctx, "limit=1")
	if len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("first page had no continuation: %+v", page)
	}
	nextPage := readList(ctx, "limit=1&cursor="+page.NextCursor)
	if len(nextPage.Items) != 1 || nextPage.Items[0].Key <= page.Items[0].Key {
		t.Fatalf("continuation repeated or omitted APIs: %+v", nextPage)
	}
	selectedPage := readList(ctx, "selected_ids="+b.ID)
	if len(selectedPage.Items) != 1 || selectedPage.Items[0].ID != b.ID || selectedPage.NextCursor != "" {
		t.Fatalf("selected ID lookup returned unexpected results: %+v", selectedPage)
	}
	selectionActor := platform.UUID()
	selectionContext := context.WithValue(ctx, identityKey{}, identity{ID: selectionActor, Role: "management"})
	selectionContext = context.WithValue(selectionContext, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: []string{"apis:read"}})
	if _, err = s.DB.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ($1,$2,'apis:read','api',$3,$4)`, managementAccess(selectionContext).ActorType(), selectionActor, a.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	selectedPage = readList(selectionContext, "selected_ids="+a.ID+","+b.ID)
	if len(selectedPage.Items) != 1 || selectedPage.Items[0].ID != a.ID || selectedPage.NextCursor != "" {
		t.Fatalf("selected ID lookup did not respect resource permissions: %+v", selectedPage)
	}
	assertTestStatus := func(id string, status contract.TestEvidenceStatus, blocker contract.APIPublishBlocker) {
		t.Helper()
		summary := readList(ctx, "selected_ids="+id).Items[0]
		if summary.TestStatus != status || summary.PublishBlocker != blocker {
			t.Fatalf("unexpected test status or publication blocker: %+v", summary)
		}
		detail, err := s.readAPIDraft(ctx, id)
		if err != nil || (detail.TestEvidence == nil && status != "none") ||
			(detail.TestEvidence != nil && contract.TestEvidenceStatus(detail.TestEvidence.Status) != status) {
			t.Fatalf("detail and summary disagree about evidence: %+v, %v", detail.TestEvidence, err)
		}
	}
	assertTestStatus(a.ID, "candidate", "unchanged")
	assertTestStatus(b.ID, "none", "")
	recordPassingTest := func(route contract.Route, mode, serviceTarget string, expected contract.RecordedTestEvidenceStatus) {
		t.Helper()
		_, target, err := s.resolveTestService(ctx, route, mode, serviceTarget)
		if err != nil {
			t.Fatal(err)
		}
		evidence, err := s.recordTestEvidence(ctx, route, draftTestForm{Mode: mode}, draftTestResult{
			Target: target, Response: rawJSON([]byte(`{"status":200,"code":"OK"}`)),
		})
		if err != nil || evidence == nil || evidence.Status != expected || !evidence.Passed {
			t.Fatalf("unexpected test evidence: %+v (%v)", evidence, err)
		}
	}
	recordPassingTest(b.Route, "simulate", "applied", "passed")
	assertTestStatus(b.ID, "passed", "")
	changedB := b.Route
	changedB.Description = "edited since test"
	b, err = s.persistAPIDraft(ctx, changedB, b.ID, b.Key, b.Revision, b.Generation)
	if err != nil {
		t.Fatal(err)
	}
	assertTestStatus(b.ID, "api_changed", "")
	if _, err = pool.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", b.ID); err != nil {
		t.Fatal(err)
	}
	assertTestStatus(b.ID, "api_changed", "api_disabled")
	if _, err = pool.Exec(ctx, "UPDATE management.apis SET enabled=true WHERE id=$1", b.ID); err != nil {
		t.Fatal(err)
	}
	// Publish B and stage a service connection change while A has an unpublished edit.
	publishB, err := s.planSelectedAPIs(ctx, []string{b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, publishB.ID, bundlePublishInput{Revision: reviewLifecyclePlan(t, s, ctx, publishB)}); err != nil {
		t.Fatal(err)
	}
	pending := a.Route
	pending.Description = "unpublished edit"
	a, err = s.persistAPIDraft(ctx, pending, a.ID, a.Key, a.Revision, a.Generation)
	if err != nil {
		t.Fatal(err)
	}
	var probes atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(serviceProbe{Code: "ok", Status: http.StatusOK, Results: []serviceNodeProbe{{Host: "orders-v2.test", Port: 443, Code: "ok", Status: http.StatusOK}}})
	}))
	defer gateway.Close()
	s.serviceControl.controlClient = controlClient{origin: gateway.URL, http: gateway.Client()}
	config := up
	config.Revision = ""
	config.Nodes = []contract.ServiceNode{{Host: "orders-v2.test", Port: 443, Weight: 1, Role: "primary"}}
	if _, err = pool.Exec(ctx, "UPDATE management.services SET draft=$2 WHERE id=$1", up.ID, config); err != nil {
		t.Fatal(err)
	}
	recordPassingTest(a.Route, "live", "pending", "pending")
	assertTestStatus(a.ID, "pending", "")
	change, err := s.planServiceApply(ctx, up.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(change.Candidates) != 0 || len(change.Service.AffectedAPIs) != 2 || probes.Load() != 1 {
		t.Fatalf("expected one probe for every published reference, without candidates: %+v", change)
	}
	if len(change.Service.Regression.Uncovered) != 2 {
		t.Fatal("missing coverage")
	}
	empty, err := s.regression(ctx, change.ID, "", change.Revision, 0, false)
	if err != nil || empty.Status != "failed" {
		t.Fatalf("empty run: %v %v", empty, err)
	}
	if _, err = s.commitServiceApply(ctx, up.ID, serviceApplyInput{PreviewID: change.ID}); err == nil {
		t.Fatal("applied uncovered service")
	}
	seedRegressionCase(t, s, ctx, a.ID)
	seedRegressionCase(t, s, ctx, b.ID)
	if _, err = s.regression(ctx, change.ID, empty.ID, "", 0, false); err == nil {
		t.Fatal("manifest not invalidated")
	}
	modified := config
	modified.BreakerFailures = 4
	if _, err = pool.Exec(ctx, "UPDATE management.services SET draft=$2 WHERE id=$1", up.ID, modified); err != nil {
		t.Fatal(err)
	}
	assertTestStatus(a.ID, "service_changed", "")
	if _, err = s.commitServiceApply(ctx, up.ID, serviceApplyInput{PreviewID: change.ID}); err == nil {
		t.Fatal("stale reviewed configuration applied")
	}
	if _, err = pool.Exec(ctx, "UPDATE management.services SET draft=$2 WHERE id=$1", up.ID, config); err != nil {
		t.Fatal(err)
	}
	operatorID := platform.UUID()
	limited := context.WithValue(ctx, identityKey{}, identity{ID: operatorID, Role: "operator"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{
		CredentialID: platform.UUID(),
		Scopes:       []string{"services:apply", "apis:read", "apis:simulate"},
	})
	if _, err := pool.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 VALUES ('management_client',$1,'services:apply','service',$2,$4),
        ('management_client',$1,'services:apply','api',$3,$4),
        ('management_client',$1,'apis:read','api',$3,$4)`, operatorID, up.ID, a.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.planServiceApply(limited, up.ID, 4)
	var denied *pgconn.PgError
	if !errors.As(err, &denied) || denied.Code != "42501" || probes.Load() != 1 {
		t.Fatalf("hidden published reference did not block preview before the probe: %v", err)
	}

	verifyRegressionPermissions(t, s, limited, actor(ctx).ID, up.ID, a.ID, b.ID)
	s.regressionReadOnly = []string{a.ID}
	newPlan, err := s.planServiceApply(ctx, up.ID, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.reviewCandidates(ctx, newPlan.ID, newPlan.Revision); err == nil {
		t.Fatal("service preview accepted API review")
	}
	verifyServiceMetadataSave(t, ctx, s, up.ID)
	verifyRegression(t, s, ctx, newPlan)
	verifyLiveRegression(t, s, ctx, newPlan, a.ID, b.ID)
	publish := serviceApplyInput{PreviewID: newPlan.ID}
	type applyOutcome struct {
		result releaseResult
		err    error
	}
	completed := make(chan applyOutcome, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			result, err := s.commitServiceApply(ctx, up.ID, publish)
			completed <- applyOutcome{result: result, err: err}
		}()
	}
	close(start)
	firstApply, secondApply := <-completed, <-completed
	if firstApply.err != nil || secondApply.err != nil || firstApply.result != secondApply.result {
		t.Fatalf("concurrent confirmation did not return a single result: %+v %+v", firstApply, secondApply)
	}
	result := firstApply.result
	history, err := s.readServiceHistory(ctx, up.ID)
	if err != nil || len(history) != 1 || history[0].ID != result.VersionID {
		t.Fatalf("expected one application record: %+v, %v", history, err)
	}
	var raw []byte
	if err = pool.QueryRow(ctx, "SELECT snapshot FROM gateway.versions WHERE id=$1", result.VersionID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	snapshot, err := contract.DecodeSnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Services) != 1 || snapshot.Services[0].Nodes[0].Host != config.Nodes[0].Host || len(snapshot.Routes) != 2 {
		t.Fatalf("service configuration did not apply atomically: %+v", snapshot)
	}
	for _, route := range snapshot.Routes {
		if route.ServiceID != up.ID || route.Description == pending.Description {
			t.Fatalf("unexpected change to published API: %+v", route)
		}
	}
	// Seed a published fan-out without building 98 independent review fixtures.
	// Applying the same service still requires one confirmation, with local regression cases.
	// Policy-only changes run static checks without another outbound request.
	config.BreakerFailures = 5
	if _, err = pool.Exec(ctx, "UPDATE management.services SET draft=$2 WHERE id=$1", up.ID, config); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{3, 100} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "SELECT version_id FROM gateway.active FOR UPDATE"); err != nil {
			t.Fatal(err)
		}
		for i := len(snapshot.Routes); i < size; i++ {
			fanOut := route
			fanOut.Path = fmt.Sprintf("/api/v1/orders/fan-out-%d", i)
			item, err := s.persistAPIDraftTx(ctx, tx, fanOut, "", fmt.Sprintf("orders.fan-out-%d", i), "", 0)
			if err != nil {
				t.Fatal(err)
			}
			item.ConsumerVersion = initialAPIVersion(item.Key)
			snapshot.Routes = append(snapshot.Routes, item.Route)
		}
		if err = persistReleaseKind(ctx, tx, snapshot, "Test published references", "system", "fixture.seed", "", &releaseResult{}); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}

		if size == 3 {
			preview, err := s.planServiceApply(ctx, up.ID, 5)
			if err != nil {
				t.Fatal(err)
			}
			run, err := s.regression(ctx, preview.ID, "", preview.Revision, 0, false)
			if err != nil {
				t.Fatal(err)
			}
			run, err = s.runRegressionBatch(ctx, preview.ID, run.ID, regressionBatch{ID: platform.UUID()})
			if err != nil || len(run.Uncovered) != 1 || run.Passed != 2 || run.Status != "failed" {
				t.Fatalf("three-way coverage: %+v %v", run, err)
			}
			verifyLiveRegression(t, s, ctx, preview, a.ID, b.ID)
		}
	}
	for _, r := range snapshot.Routes {
		if r.ID != a.ID && r.ID != b.ID {
			seedRegressionCase(t, s, ctx, r.ID)
		}
	}
	policyPreview, err := s.planServiceApply(ctx, up.ID, 5)
	if err != nil || policyPreview.Service == nil || policyPreview.Service.Probe != nil || len(policyPreview.Service.AffectedAPIs) != 100 || probes.Load() != 2 {
		t.Fatalf("policy change unexpectedly probed: %+v %v", policyPreview, err)
	}
	verifyRegression(t, s, ctx, policyPreview)
	verifyCancelledRegression(t, s, ctx, up.ID, a.ID)
	if _, err = s.commitServiceApply(ctx, up.ID, serviceApplyInput{PreviewID: policyPreview.ID}); err != nil {
		t.Fatal(err)
	}
	verifyServiceHistoryRestorePreservesMetadata(t, ctx, s, up.ID, result.VersionID)
	updated := a.Route
	updated.Description = "changed"
	saved, err := s.persistAPIDraft(ctx, updated, a.ID, a.Key, a.Revision, a.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Generation != a.Generation+1 || !saved.Published || saved.PublicationStatus != contract.APIUnpublishedChanges {
		t.Fatalf("updated API did not return its new draft state: %+v", saved)
	}
	if _, err = s.persistAPIDraft(ctx, updated, a.ID, a.Key, a.Revision, a.Generation); err == nil {
		t.Fatal("stale draft write succeeded")
	}
	newer, err := s.planSelectedAPIs(ctx, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, newer.ID, bundlePublishInput{Revision: "wrong"}); err == nil {
		t.Fatal("unreviewed plan succeeded")
	}
	newerReview := reviewLifecyclePlan(t, s, ctx, newer)
	if _, err = pool.Exec(ctx, "UPDATE management.apis SET enabled=false WHERE id=$1", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.commitAPIChanges(ctx, newer.ID, bundlePublishInput{Revision: newerReview}); err == nil {
		t.Fatal("disabled API published")
	}
	verifySharedSchemaLifecycle(t, ctx, s)
	verifyWorkbenchTargets(t, ctx, s, up, saved)
	verifyServiceReferences(t, ctx, s, saved, b, savedPartial)
	current, err := s.readAPIDraft(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	verifyAPIDraftGroupMoveWithOneConnection(t, ctx, s, current)
	verifyManagedAPIVersions(t, ctx, s, up.ID, group)
	verifyStaleSelectedDraftPublication(t, ctx, s, up.ID, group)
}

func verifyAPIDraftGroupMoveWithOneConnection(t *testing.T, admin context.Context, s *service, draft api) {
	t.Helper()
	var target string
	if err := s.DB.QueryRow(admin, `INSERT INTO management.api_groups(key,name,product_id)
SELECT 'orders-move-target','Move target',product_id FROM management.api_groups WHERE id=$1 RETURNING id::text`, draft.GroupID).Scan(&target); err != nil {
		t.Fatal(err)
	}
	operator := platform.UUID()
	limited := context.WithValue(admin, identityKey{}, identity{ID: operator, Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{
		CredentialID: platform.UUID(),
		Scopes:       []string{"apis:write"},
	})
	grant := func(kind, id string) {
		t.Helper()
		if _, err := s.DB.Exec(admin, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES('management_client',$1,'apis:write',$2,$3,$4)`, operator, kind, id, actor(admin).ID); err != nil {
			t.Fatal(err)
		}
	}
	grant("api", draft.ID)
	grant("api_group", target)
	grant("service", draft.ServiceID)
	cfg := s.DB.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(limited, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restricted := &service{Resources: &platform.Resources{DB: pool}}
	moved := draft.Route
	moved.GroupID = target
	move := func() (api, error) {
		ctx, cancel := context.WithTimeout(limited, 2*time.Second)
		defer cancel()
		return restricted.persistAPIDraft(ctx, moved, draft.ID, draft.Key, draft.Revision, draft.Generation)
	}
	var denied *pgconn.PgError
	if _, err := move(); !errors.As(err, &denied) || denied.Code != "42501" {
		t.Fatalf("moving an API without its old group grant returned %v", err)
	}
	grant("api_group", draft.GroupID)
	result, err := move()
	if err != nil || result.GroupID != target || result.Generation != draft.Generation+1 ||
		!result.Published || result.PublicationStatus != contract.APIUnpublishedChanges || result.PublishedGroupID != "" {
		t.Fatalf("moving the API with one connection returned %+v, %v", result, err)
	}
}
