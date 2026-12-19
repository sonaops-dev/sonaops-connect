package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func seedRegressionCase(t *testing.T, s *service, ctx context.Context, id string) {
	t.Helper()
	d := caseDefinition{Input: &caseInput{}, Fixture: &candidateFixture{Status: 200}, Expectation: caseExpectation{Kind: "exchange", Upstream: &sampleUpstream{}, Response: &sampleResponse{Status: 200, Code: "OK", Data: []byte("null")}}}
	if _, err := s.changeCase(ctx, id, "regression", 0, &d); err != nil {
		t.Fatal(err)
	}
}

func verifyRegression(t *testing.T, s *service, ctx context.Context, p apiChangePreview) {
	t.Helper()
	if _, err := s.commitUpstreamApply(ctx, p.Upstream.ID, upstreamApplyInput{PreviewID: p.ID}); err == nil {
		t.Fatal("missing run allowed")
	}
	run, err := s.regression(ctx, p.ID, "", p.Revision, 0, false)
	if err != nil || run.Status != "running" {
		t.Fatalf("start: %+v %v", run, err)
	}
	foreign := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "admin"})
	if _, err = s.regression(foreign, p.ID, run.ID, "", 0, false); err == nil {
		t.Fatal("different actor read regression")
	}
	if _, err = s.regression(ctx, p.ID, "", "wrong", 0, false); err == nil {
		t.Fatal("stale preview digest accepted")
	}
	batch := regressionBatch{ID: platform.UUID()}
	other := &service{Resources: s.Resources, regressionReadOnly: s.regressionReadOnly}
	done := make(chan error, 2)
	for _, srv := range []*service{s, other} {
		go func() { _, err := srv.runRegressionBatch(ctx, p.ID, run.ID, batch); done <- err }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var attempts int
	if err = s.DB.QueryRow(ctx, "SELECT sum(attempt) FROM management.regression_items WHERE run_id=$1", run.ID).Scan(&attempts); err != nil || attempts != min(16, run.Total) {
		t.Fatalf("batch duplicated: %d %v", attempts, err)
	}
	batch.Live = &liveSelection{API: run.Items[0].API, Key: "regression"}
	if _, err = s.runRegressionBatch(ctx, p.ID, run.ID, batch); err == nil {
		t.Fatal("batch payload conflict accepted")
	}
	for range 10 {
		run, err = s.runRegressionBatch(ctx, p.ID, run.ID, regressionBatch{ID: platform.UUID()})
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != "running" {
			break
		}
	}
	if run.Status != "passed" || run.Passed != len(p.Upstream.AffectedAPIs) {
		t.Fatalf("unexpected regression status: %+v", run)
	}
}

func verifyLiveRegression(t *testing.T, s *service, ctx context.Context, p apiChangePreview, api, blocked string) {
	t.Helper()
	previous := s.controlClient
	defer func() { s.controlClient = previous }()
	var called atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in gatewayDraftTest
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Upstream.Nodes[0].Host != "orders-v2.test" || in.Route.ID != api || in.Mode != "live" || !in.ConfirmLive || in.Fixture != nil {
			t.Error("live target did not use published route and proposed upstream")
			http.Error(w, "invalid", 400)
			return
		}
		var value any
		if called.Add(1) == 1 {
			value = "drift"
		}
		json.NewEncoder(w).Encode(map[string]any{"request_id": platform.UUID(), "execution": "responded", "mode": "live", "response": map[string]any{"status": 200, "code": "OK", "data": value}})
	}))
	defer gateway.Close()
	s.controlClient = controlClient{origin: gateway.URL, http: gateway.Client()}
	run, err := s.regression(ctx, p.ID, "", p.Revision, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	live := func(id string) (regressionReport, error) {
		return s.runRegressionBatch(ctx, p.ID, run.ID, regressionBatch{ID: platform.UUID(), Live: &liveSelection{API: id, Key: "regression"}})
	}
	if _, err = live(blocked); err == nil || called.Load() != 0 {
		t.Fatal("unlisted live target")
	}
	failed, err := live(api)
	if err != nil || failed.Status != "failed" {
		t.Fatalf("drift was missed: %+v %v", failed, err)
	}
	for _, item := range failed.Items {
		if item.API == api && (item.Live != "failed" || len(item.LiveDifferences) != 1 || item.LiveDifferences[0] != "/response/data") {
			t.Fatalf("missing safe field path: %+v", item)
		}
	}
	if _, err = s.commitUpstreamApply(ctx, p.Upstream.ID, upstreamApplyInput{PreviewID: p.ID}); err == nil {
		t.Fatal("live failure accepted")
	}
	retry, err := live(api)
	expected := "passed"
	if len(p.Upstream.Regression.Uncovered) > 0 {
		expected = "failed"
	}
	if err != nil || retry.Status != expected || retry.Passed != 2 || called.Load() != 2 {
		t.Fatalf("live retry failed: %+v %v", retry, err)
	}
}

func verifyCancelledRegression(t *testing.T, s *service, ctx context.Context, upstream, api string) {
	t.Helper()
	p, err := s.planUpstreamApply(ctx, upstream, 5)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.regression(ctx, p.ID, "", p.Revision, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range run.Items {
		if item.Previous == nil || item.Previous.Offline != "passed" || item.Previous.RevisionChanged || item.FixtureKind != "single" || item.DatasetRows != 0 {
			t.Fatalf("missing or misattributed prior offline result: %+v", item)
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	jobs, err := claimRegression(ctx, tx, p, run.ID, regressionBatch{ID: platform.UUID()})
	if err != nil || len(jobs) != 16 {
		t.Fatalf("claim: %v", err)
	}
	if _, err = tx.Exec(ctx, "UPDATE management.regression_items SET lease_until=now()-interval '1 minute' WHERE run_id=$1 AND offline='running'", run.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 7 {
		run, err = s.runRegressionBatch(ctx, p.ID, run.ID, regressionBatch{ID: platform.UUID()})
		if err != nil {
			t.Fatal(err)
		}
	}
	if run.Status != "passed" {
		t.Fatal("expired lease not recovered")
	}
	page, err := s.regression(ctx, p.ID, run.ID, "", 50, false)
	if err != nil || len(page.Items) != 50 || page.Items[0].API == run.Items[0].API {
		t.Fatal("result pagination")
	}
	started := make(chan struct{})
	previous := s.controlClient
	defer func() { s.controlClient = previous }()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in gatewayDraftTest
		json.NewDecoder(r.Body).Decode(&in)
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			t.Error("live request was not cancelled")
		}
	}))
	defer gateway.Close()
	s.controlClient = controlClient{origin: gateway.URL, http: gateway.Client()}
	done := make(chan error, 1)
	go func() {
		_, err := s.runRegressionBatch(ctx, p.ID, run.ID, regressionBatch{ID: platform.UUID(), Live: &liveSelection{API: api, Key: "regression"}})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("no live request: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("live request timed out")
	}
	cancelled, err := s.regression(ctx, p.ID, run.ID, "", 0, true)
	if err != nil || cancelled.Status != "cancelled" {
		t.Fatalf("cancellation failed: %v", err)
	}
	if err = <-done; err == nil {
		t.Fatal("late result accepted")
	}
	if _, err = s.commitUpstreamApply(ctx, upstream, upstreamApplyInput{PreviewID: p.ID}); err == nil {
		t.Fatal("cancelled run applied")
	}
}

func TestRegressionLiveEligibility(t *testing.T) {
	r := fixtureBundle().APIs[0].Definition.Route(platform.UUID(), platform.UUID())
	r.ID = platform.UUID()
	var s service
	if s.liveEligible(r) {
		t.Fatal("live regression enabled without deployment allowlist")
	}
	s.regressionReadOnly = []string{r.ID}
	if !s.liveEligible(r) {
		t.Fatal("expected explicit read-only JSON target")
	}
	for _, change := range []func(*contract.Route){
		func(r *contract.Route) { r.Method = "POST" },
		func(r *contract.Route) { r.UpstreamMethod = "PUT" },
		func(r *contract.Route) { r.CallPolicy = &contract.CallPolicy{} },
		func(r *contract.Route) { r.Task = &contract.TaskOperation{} },
		func(r *contract.Route) { r.PublicResponse.Format = "raw" },
		func(r *contract.Route) { r.StreamPolicy = &contract.StreamPolicy{} },
		func(r *contract.Route) { r.WebSocketPolicy = &contract.WebSocketPolicy{} },
		func(r *contract.Route) { r.InboundWebhook = &contract.InboundWebhookPolicy{} },
	} {
		target := r
		change(&target)
		if s.liveEligible(target) {
			t.Fatalf("unsafe route eligible: %+v", target)
		}
	}
}

func verifyRegressionPermissions(t *testing.T, s *service, ctx context.Context, admin, upstream, a, b string) {
	t.Helper()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 VALUES ('management_client',$1,'apis:simulate','api',$2,$4),
 ('management_client',$1,'upstreams:apply','api',$3,$4),
 ('management_client',$1,'apis:read','api',$3,$4),
 ('management_client',$1,'apis:simulate','api',$3,$4)`, actor(ctx).ID, a, b, admin)
	if err != nil {
		t.Fatal(err)
	}
	refs := []routeChange{{ID: a}, {ID: b}}
	if err = authorizeUpstreamImpact(ctx, tx, upstream, refs); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM management.resource_permissions WHERE actor_key=$1 AND resource_id=$2 AND scope='apis:simulate'`, actor(ctx).ID, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = authorizeUpstreamImpact(ctx, tx, upstream, refs); err == nil {
		t.Fatal("missing simulation permission accepted")
	}
}

func TestRegressionSyntheticRawExchange(t *testing.T) {
	route := fixtureBundle().APIs[0].Definition.Route(platform.UUID(), platform.UUID())
	route.ID = platform.UUID()
	route.Method, route.UpstreamMethod = "POST", "POST"
	route.RequestMode, route.ResponseMode = "passthrough", "passthrough"
	route.PublicRequest = contract.RequestSpec{Format: "raw", BodyRequired: true, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 10}}
	route.UpstreamRequest = route.PublicRequest
	route.PublicResponse = contract.ResponseSpec{Format: "raw", Mode: "single", Status: 200, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 10}}
	route.Outcome = contract.Outcome{SuccessStatuses: []int{200}}
	route.Bindings = nil
	route.TransferPolicy = &contract.TransferPolicy{MaxDurationMS: 30000, IdleTimeoutMS: 5000, WriteTimeoutMS: 5000}
	payload := zeroPayload{"application/pdf", new(10)}
	summary := contract.SummarizeRaw(payload.ContentType, make([]byte, 10))
	data, _ := json.Marshal(summary)
	d := caseDefinition{Input: &caseInput{}, Fixture: &candidateFixture{Status: 200}, SyntheticRaw: &syntheticRaw{Request: &payload, Response: &payload}, Expectation: caseExpectation{
		Kind: "exchange", Upstream: &sampleUpstream{HasBody: true, Raw: &summary}, Response: &sampleResponse{Status: 200, Code: "OK", Data: data},
	}}
	if err := validateStoredCase(d); err != nil {
		t.Fatal(err)
	}
	var svc service
	run := func() regressionResult {
		raw, _ := json.Marshal(d)
		return svc.executeRegression(t.Context(), apiChangePreview{}, route, regressionJob{API: route.ID, Key: "file", Definition: raw}, false)
	}
	if got := run(); !got.success {
		t.Fatalf("raw exchange rejected %+v", got)
	}
	payload.Bytes = new(11)
	if got := run(); got.status != "failed" {
		t.Fatal("excess payload accepted")
	}
	payload.Bytes = new(65537)
	if _, err := d.samples(route.ID, "file"); err == nil {
		t.Fatal("unbounded fixture")
	}
}

func TestRegressionNDJSONDataset(t *testing.T) {
	route := contract.Route{ID: platform.UUID(), Name: "Export", Method: "GET", Path: "/api/export", UpstreamMethod: "GET", UpstreamPath: "/export",
		RequestMode: "transform", ResponseMode: "transform",
		PublicRequest: contract.RequestSpec{Format: "none"}, UpstreamRequest: contract.RequestSpec{Format: "none"},
		PublicResponse: contract.ResponseSpec{Mode: "records", Format: "ndjson", Status: 200,
			Schema:  &contract.Schema{Type: "object", Properties: map[string]contract.Schema{"type": {Type: "string"}}, Required: []string{"type"}},
			Mapping: &contract.Projection{Properties: map[string]contract.Projection{"type": {From: "kind"}}}},
		Outcome:      contract.Outcome{SuccessStatuses: []int{200}},
		StreamPolicy: &contract.StreamPolicy{Kind: "finite", Resume: "none", Completion: "record", TerminalField: "type", TerminalValue: "done", IdleTimeoutMS: 1000, MaxDurationMS: 3000, MaxEventBytes: 1024, MaxEvents: 5, MaxBytes: 4096, EmitErrorRecord: true}}
	job := regressionJob{API: route.ID, Key: "records", Definition: []byte(`{"input":{},"fixture":{"status":200,"records":[{"kind":"{{kind}}"}]},"expectation":{"kind":"exchange","upstream":{},"response":{"status":200,"code":"OK","data":{"records":[{"type":"done"}]}}},"dataset":[{"key":"complete","values":{"kind":"done"}},{"key":"incomplete","values":{"kind":"entry"}}]}`)}
	var svc service
	got := svc.executeRegression(t.Context(), apiChangePreview{}, route, job, false)
	if got.status != "failed" || got.success || len(got.differences) != 1 || got.differences[0] != "/dataset/incomplete/fixture" {
		t.Fatalf("missing per-row failure %+v", got)
	}
	if got = svc.executeRegression(t.Context(), apiChangePreview{}, route, job, true); got.status != "unknown" {
		t.Fatal("dataset entered live execution")
	}
}

func TestRegressionSessionAndFiniteStream(t *testing.T) {
	var svc service
	route := contract.Route{
		ID: platform.UUID(), Name: "Conversation", Method: "GET", Path: "/api/session", UpstreamMethod: "GET", UpstreamPath: "/session",
		RequestMode: "transform", ResponseMode: "transform",
		PublicRequest: contract.RequestSpec{Format: "none"}, UpstreamRequest: contract.RequestSpec{Format: "none"},
		PublicResponse: contract.ResponseSpec{Mode: "session", Format: "websocket", Status: 101},
		Outcome:        contract.Outcome{SuccessStatuses: []int{101}},
	}
	message := contract.WebSocketMessage{
		Input:  contract.Schema{Type: "object", Required: []string{"flag"}, Properties: map[string]contract.Schema{"flag": {Type: "boolean"}}},
		Output: contract.Schema{Type: "boolean"}, Mapping: contract.Projection{From: "flag"},
	}
	route.WebSocketPolicy = &contract.WebSocketPolicy{
		WebSocketLimits:  contract.WebSocketLimits{MaxMessageBytes: 128, MaxMessages: 8, MaxBytes: 512, MaxDurationMS: 5000, IdleTimeoutMS: 1500, HeartbeatIntervalMS: 200, WriteTimeoutMS: 1000},
		ClientToUpstream: message, UpstreamToClient: message,
	}
	run := func(fixture candidateFixture, want string, success bool) {
		t.Helper()
		d := caseDefinition{Input: &caseInput{}, Fixture: &fixture, Expectation: caseExpectation{
			Kind: "exchange", Upstream: &sampleUpstream{}, Response: &sampleResponse{Status: fixture.Status, Code: "OK", Data: json.RawMessage(want)},
		}}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		got := svc.executeRegression(t.Context(), apiChangePreview{}, route, regressionJob{API: route.ID, Key: "session", Definition: raw}, false)
		if got.success != success || (got.status == "passed") != success {
			t.Fatalf("wrong offline assessment: %+v", got)
		}
	}
	ws := candidateFixture{Status: 101, Messages: []webSocketSampleMessage{
		{Direction: "client_to_upstream", Data: json.RawMessage(`{"flag":false}`)},
		{Direction: "upstream_to_client", Data: json.RawMessage(`{"flag":true}`)},
	}}
	const frames = `{"messages":[{"direction":"client_to_upstream","data":false},{"direction":"upstream_to_client","data":true}]}`
	run(ws, frames, true)
	ws.Messages[1].Direction = "client_to_upstream"
	run(ws, frames, false)
	route.WebSocketPolicy = nil
	route.PublicResponse = contract.ResponseSpec{Mode: "events", Format: "sse", Status: 200, Events: map[string]contract.EventSpec{
		"done": {From: "finish", Schema: message.Output, Mapping: message.Mapping},
	}}
	route.Outcome = contract.Outcome{SuccessStatuses: []int{200}}
	route.StreamPolicy = &contract.StreamPolicy{Kind: "finite", CompletionEvent: "done", Resume: "none", FirstEventTimeoutMS: 30000, IdleTimeoutMS: 45000, HeartbeatIntervalMS: 15000, MaxDurationMS: 300000, MaxEventBytes: 262144, MaxEvents: 10000, MaxBytes: 16777216}
	stream := candidateFixture{Status: 200, Events: []sampleEvent{{Event: "finish", Data: json.RawMessage(`{"flag":true}`)}}}
	const events = `{"events":[{"event":"done","data":true}]}`
	run(stream, events, true)
	stream.Events = append(stream.Events, stream.Events[0])
	run(stream, events, false)
}
