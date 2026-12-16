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
	Mode           string            `json:"mode"`
	ConfirmLive    bool              `json:"confirm_live"`
	Path           map[string]string `json:"path"`
	Query          parameterValues   `json:"query"`
	Headers        parameterValues   `json:"headers"`
	Body           json.RawMessage   `json:"body"`
	UpstreamStatus int               `json:"upstream_status"`
	UpstreamBody   json.RawMessage   `json:"upstream_body"`
}

type draftTestInput struct {
	Path    map[string]string `json:"path,omitempty"`
	Query   parameterValues   `json:"query,omitempty"`
	Headers parameterValues   `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
}

type draftTestFixture struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body,omitempty"`
}

type gatewayDraftTest struct {
	Mode        string            `json:"mode"`
	Route       contract.Route    `json:"route"`
	Upstream    contract.Upstream `json:"upstream"`
	Input       draftTestInput    `json:"input"`
	Fixture     *draftTestFixture `json:"fixture,omitempty"`
	ActorID     string            `json:"actor_id"`
	ClientIP    string            `json:"client_ip,omitempty"`
	ConfirmLive bool              `json:"confirm_live,omitempty"`
}

type draftTestResult struct {
	Mode             string           `json:"mode"`
	RequestID        string           `json:"request_id"`
	UpstreamRequest  *json.RawMessage `json:"upstream_request,omitempty"`
	UpstreamResponse *json.RawMessage `json:"upstream_response,omitempty"`
	Response         *json.RawMessage `json:"response,omitempty"`
	Validation       *json.RawMessage `json:"validation,omitempty"`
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
	if form.Mode == "live" && form.ConfirmLive && !canRunLiveTest(r) {
		platform.Problem(w, http.StatusForbidden, "Live tests require the apis:test permission")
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
		if form.UpstreamStatus != 0 && (form.UpstreamStatus < 200 || form.UpstreamStatus > 599) {
			return result, draftTestProblem{400, "Select an upstream fixture status between 200 and 599"}
		}
	case "live":
		if !form.ConfirmLive || form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0 {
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
	if form.Mode == "live" && target.liveGETOnly &&
		(route.Method != http.MethodGet || route.UpstreamMethod != http.MethodGet) {
		return result, draftTestProblem{http.StatusUnprocessableEntity, "MCP live tests require both the public and upstream methods to be GET"}
	}
	if err := validateDraft(route); err != nil {
		return result, draftTestProblem{400, err.Error()}
	}
	upstream, err := s.testUpstreamRevision(ctx, route)
	if err != nil {
		return result, err
	}
	input := gatewayDraftTest{
		Mode: form.Mode, Route: route, Upstream: upstream, ActorID: actor(ctx).ID, ClientIP: clientIP, ConfirmLive: form.ConfirmLive,
		Input: draftTestInput{Path: form.Path, Query: form.Query, Headers: form.Headers, Body: form.Body},
	}
	if form.Mode == "simulate" && (form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0) {
		status := form.UpstreamStatus
		if status == 0 {
			status = 200
		}
		input.Fixture = &draftTestFixture{Status: status, Body: form.UpstreamBody}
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

func (s *service) testUpstreamRevision(ctx context.Context, route contract.Route) (contract.Upstream, error) {
	var upstream contract.Upstream
	if route.UpstreamRevision == "" {
		return upstream, draftTestProblem{400, "Select a published upstream revision before testing"}
	}
	err := s.DB.QueryRow(ctx, "SELECT definition FROM management.upstream_revisions WHERE upstream_id=$1 AND id=$2", route.UpstreamID, route.UpstreamRevision).Scan(&upstream)
	upstream.Revision = route.UpstreamRevision
	return upstream, err
}
