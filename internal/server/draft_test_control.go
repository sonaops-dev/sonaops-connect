package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type parameterValues map[string][]string

func (values *parameterValues) UnmarshalJSON(raw []byte) error {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	out := make(parameterValues, len(input))
	for key, value := range input {
		var single string
		if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &single) == nil {
			out[key] = []string{single}
			continue
		}
		var list []string
		if err := json.Unmarshal(value, &list); err != nil {
			return err
		}
		out[key] = list
	}
	*values = out
	return nil
}

type draftTestForm struct {
	Raw             *contract.RawSample `json:"raw,omitempty"`
	UpstreamRaw     *contract.RawSample `json:"upstream_raw,omitempty"`
	UpstreamTarget  string              `json:"upstream_target,omitempty"`
	UpstreamEvents  []draftTestEvent    `json:"upstream_events,omitempty"`
	UpstreamRecords *[]json.RawMessage  `json:"upstream_records,omitempty"`
	IdempotencyKey  string              `json:"idempotency_key,omitempty"`
	Mode            string              `json:"mode"`
	ConfirmLive     bool                `json:"confirm_live"`
	Path            map[string]string   `json:"path"`
	Query           parameterValues     `json:"query"`
	Headers         parameterValues     `json:"headers"`
	Body            json.RawMessage     `json:"body"`
	UpstreamStatus  int                 `json:"upstream_status"`
	UpstreamBody    json.RawMessage     `json:"upstream_body"`
}

type draftTestInput struct {
	Raw     *contract.RawSample `json:"raw,omitempty"`
	Path    map[string]string   `json:"path,omitempty"`
	Query   parameterValues     `json:"query,omitempty"`
	Headers parameterValues     `json:"headers,omitempty"`
	Body    json.RawMessage     `json:"body,omitempty"`
}

type draftTestEvent struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
	ID    string          `json:"id,omitempty"`
}

type draftTestFixture struct {
	Raw     *contract.RawSample `json:"raw,omitempty"`
	Events  []draftTestEvent    `json:"events,omitempty"`
	Records *[]json.RawMessage  `json:"records,omitempty"`
	Status  int                 `json:"status"`
	Body    json.RawMessage     `json:"body,omitempty"`
}

type gatewayDraftTest struct {
	Schemas        []contract.SchemaRevision `json:"schemas"`
	IdempotencyKey string                    `json:"idempotency_key,omitempty"`
	Mode           string                    `json:"mode"`
	Route          contract.Route            `json:"route"`
	Upstream       contract.Upstream         `json:"upstream"`
	Input          draftTestInput            `json:"input"`
	Fixture        *draftTestFixture         `json:"fixture,omitempty"`
	ActorID        string                    `json:"actor_id"`
	ClientIP       string                    `json:"client_ip,omitempty"`
	ConfirmLive    bool                      `json:"confirm_live,omitempty"`
}

type testTargetInfo struct {
	Kind            string `json:"kind"`
	UpstreamID      string `json:"upstream_id"`
	Revision        string `json:"revision,omitempty"`
	Digest          string `json:"digest"`
	DraftGeneration int64  `json:"draft_generation,omitempty"`
}

type draftTestResult struct {
	Execution        string            `json:"execution"`
	DurationMS       int64             `json:"duration_ms"`
	Target           *testTargetInfo   `json:"target"`
	PolicyDigest     string            `json:"policy_digest"`
	Evidence         *testEvidenceView `json:"evidence,omitempty"`
	Mode             string            `json:"mode"`
	RequestID        string            `json:"request_id"`
	UpstreamRequest  *json.RawMessage  `json:"upstream_request,omitempty"`
	UpstreamResponse *json.RawMessage  `json:"upstream_response,omitempty"`
	Response         *json.RawMessage  `json:"response,omitempty"`
	Validation       *json.RawMessage  `json:"validation,omitempty"`
}

func (s *service) testAPI(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var form draftTestForm
	if !decode(w, r, &form, 1<<20) {
		return
	}
	if form.Mode == "live" && !form.ConfirmLive {
		platform.Problem(w, 400, "Confirm the live test before execution")
		return
	}
	scope := "apis:simulate"
	if form.Mode == "live" {
		scope = "apis:test"
	} else if form.Mode != "simulate" {
		platform.Problem(w, 400, "Select simulate or live test mode")
		return
	}
	if actor(r.Context()).Role != "admin" && !hasManagementScopes(r.Context(), scope) {
		platform.Problem(w, 403, "The selected test mode requires "+scope)
		return
	}

	result, err := s.runDraftTest(r.Context(), draftTestTarget{id: id}, platform.RemoteIP(r), form)
	var problem draftTestProblem
	if errors.As(err, &problem) {
		platform.Problem(w, problem.status, problem.message)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, result)
}

type draftTestProblem struct {
	status  int
	message string
}

func (p draftTestProblem) Error() string { return p.message }

type draftTestTarget struct {
	id          string
	key         string
	liveGETOnly bool
}

func (s *service) runDraftTest(ctx context.Context, target draftTestTarget, clientIP string, form draftTestForm) (draftTestResult, error) {
	var result draftTestResult
	switch form.Mode {
	case "simulate":
		if form.UpstreamTarget != "" || form.ConfirmLive {
			return result, draftTestProblem{400, "Simulation selects its configuration automatically"}
		}
		if form.UpstreamStatus != 0 && (form.UpstreamStatus < 200 || form.UpstreamStatus > 599) {
			return result, draftTestProblem{400, "Select an upstream fixture status between 200 and 599"}
		}
	case "live":
		if !validLiveTestTarget(form.UpstreamTarget) {
			return result, draftTestProblem{400, "Select the applied or pending upstream configuration"}
		}
		if !form.ConfirmLive || form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0 || len(form.UpstreamEvents) > 0 || form.UpstreamRaw != nil || form.UpstreamRecords != nil {
			return result, draftTestProblem{400, "Confirm the live test and remove any simulated upstream response"}
		}
	default:
		return result, draftTestProblem{400, "Select simulate or live test mode"}
	}
	filter, lookup := " WHERE a.id=$1", target.id
	if target.key != "" {
		filter, lookup = " WHERE a.key=$1", target.key
	}
	rows, err := s.DB.Query(ctx, draftRows+filter, lookup)
	if err != nil {
		return result, err
	}
	drafts, err := collectDrafts(rows)
	if err == nil && len(drafts) != 1 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return result, err
	}
	route := drafts[0].Route
	route, err = s.schemaRoute(ctx, route)
	if err != nil {
		return result, err
	}
	scope := "apis:simulate"
	if form.Mode == "live" {
		scope = "apis:test"
	}
	if err := s.requireResource(ctx, scope, "api", route.ID); err != nil {
		return result, err
	}
	if form.Mode == "live" && target.liveGETOnly &&
		(route.Method != http.MethodGet || route.UpstreamMethod != http.MethodGet) {
		return result, draftTestProblem{http.StatusUnprocessableEntity, "MCP live tests require both the public and upstream methods to be GET"}
	}
	if err := validateDraft(route); err != nil {
		return result, draftTestProblem{400, err.Error()}
	}
	upstream, testTarget, err := s.resolveTestUpstream(ctx, route, form.Mode, form.UpstreamTarget)
	if err != nil {
		return result, err
	}
	if err = contract.ValidateRouteUpstream(route, upstream); err != nil {
		return result, draftTestProblem{400, err.Error()}
	}
	input := gatewayDraftTest{
		Schemas:        route.SchemaCatalog,
		IdempotencyKey: form.IdempotencyKey, Mode: form.Mode, Route: route, Upstream: upstream, ActorID: actor(ctx).ID, ClientIP: clientIP, ConfirmLive: form.ConfirmLive,
		Input: draftTestInput{Raw: form.Raw, Path: form.Path, Query: form.Query, Headers: form.Headers, Body: form.Body},
	}
	if form.Mode == "simulate" && (form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0 || len(form.UpstreamEvents) > 0 || form.UpstreamRaw != nil || form.UpstreamRecords != nil) {
		status := form.UpstreamStatus
		if status == 0 {
			status = 200
		}
		input.Fixture = &draftTestFixture{Raw: form.UpstreamRaw, Events: form.UpstreamEvents, Records: form.UpstreamRecords, Status: status, Body: form.UpstreamBody}
	}
	if form.Mode == "live" {
		if err := s.writeManagementAudit(ctx, "api.test.live", route.ID); err != nil {
			return result, err
		}
	}
	status, err := s.requestWithLimit(ctx, http.MethodPost, "/internal/apis/test", &input, &result, 1<<20)
	if err == nil && status == http.StatusTooManyRequests {
		return result, draftTestProblem{status, "Gateway test capacity is busy"}
	}
	if err == nil && status == http.StatusUnprocessableEntity {
		return result, draftTestProblem{status, "Gateway rejected the API contract or upstream destination"}
	}
	if err != nil || status != http.StatusOK || result.Mode != form.Mode || !platform.IsUUID(strings.TrimSpace(result.RequestID)) {
		return result, draftTestProblem{503, "Gateway draft test is unavailable"}
	}
	result.Target = testTarget
	evidence, err := s.recordTestEvidence(ctx, route, form, result)
	if err != nil {
		return result, err
	}
	result.Evidence = evidence
	return result, nil
}

func (s *service) writeManagementAudit(ctx context.Context, action, subject string) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := audit(ctx, tx, action, subject); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validLiveTestTarget(target string) bool {
	return target == "" || target == "applied" || target == "pending"
}

func (s *service) resolveTestUpstream(ctx context.Context, route contract.Route, mode, requested string) (contract.Upstream, *testTargetInfo, error) {
	var pending contract.Upstream
	var applied *contract.Upstream
	var enabled, pendingChanges bool
	var generation int64
	var revision string
	err := s.DB.QueryRow(ctx, `SELECT u.draft,u.draft_generation,u.enabled,r.definition,coalesce(r.id::text,''),
 u.draft IS DISTINCT FROM r.definition
 FROM management.upstreams u LEFT JOIN management.upstream_revisions r ON r.id=u.published_revision_id
 WHERE u.id=$1`, route.UpstreamID).Scan(&pending, &generation, &enabled, &applied, &revision, &pendingChanges)
	if err != nil {
		return pending, nil, err
	}
	if mode == "live" && !enabled {
		return pending, nil, draftTestProblem{409, "Enable the upstream service before running a real test"}
	}
	usePending := mode == "simulate" && applied == nil || mode == "live" && requested == "pending"
	var config contract.Upstream
	info := &testTargetInfo{Kind: "applied", UpstreamID: route.UpstreamID}
	if usePending {
		if mode == "live" {
			if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "upstreams:test") {
				return pending, nil, draftTestProblem{403, "Testing a pending upstream configuration requires upstreams:test"}
			}
			if err := s.requireResource(ctx, "upstreams:test", "upstream", route.UpstreamID); err != nil {
				return pending, nil, err
			}
			if !pendingChanges {
				return pending, nil, draftTestProblem{409, "There is no pending upstream configuration to test"}
			}
		}
		config = pending
		info.Kind, info.DraftGeneration = "pending", generation
	} else {
		if applied == nil {
			return pending, nil, draftTestProblem{409, "Apply the upstream configuration or explicitly select a pending configuration"}
		}
		config, info.Revision = *applied, revision
	}
	info.Digest, err = configDigest(config)
	return config, info, err
}
