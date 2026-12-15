package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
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
	switch form.Mode {
	case "simulate":
		if form.UpstreamStatus != 0 && (form.UpstreamStatus < 200 || form.UpstreamStatus > 599) {
			platform.Problem(w, 400, "Select an upstream fixture status between 200 and 599")
			return
		}
	case "live":
		if !form.ConfirmLive || form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0 {
			platform.Problem(w, 400, "Confirm the live test and remove any simulated upstream response")
			return
		}
	default:
		platform.Problem(w, 400, "Select simulate or live test mode")
		return
	}
	ctx := r.Context()
	rows, err := s.DB.Query(ctx, draftRows+" WHERE a.id=$1", id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	drafts, err := collectDrafts(rows)
	if err == nil && len(drafts) != 1 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	route := drafts[0].Route
	if err := validateDraft(route); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	upstream, err := loadUpstreamDraft(ctx, s.DB, route.UpstreamID, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	input := gatewayDraftTest{
		Mode: form.Mode, Route: route, Upstream: upstream, ActorID: actor(ctx).ID, ClientIP: platform.RemoteIP(r), ConfirmLive: form.ConfirmLive,
		Input: draftTestInput{Path: form.Path, Query: form.Query, Headers: form.Headers, Body: form.Body},
	}
	if form.Mode == "simulate" && (form.UpstreamStatus != 0 || len(form.UpstreamBody) != 0) {
		status := form.UpstreamStatus
		if status == 0 {
			status = 200
		}
		input.Fixture = &draftTestFixture{Status: status, Body: form.UpstreamBody}
	}
	if form.Mode == "live" && !s.change(w, r, func(tx pgx.Tx) error {
		return audit(ctx, tx, "api.test.live", id)
	}) {
		return
	}
	var result draftTestResult
	status, err := s.requestWithLimit(ctx, http.MethodPost, "/internal/apis/test", &input, &result, 1<<20)
	if err == nil && status == http.StatusTooManyRequests {
		platform.Problem(w, status, "Gateway test capacity is busy")
		return
	}
	if err == nil && status == http.StatusUnprocessableEntity {
		platform.Problem(w, status, "Gateway rejected the API contract or upstream destination")
		return
	}
	if err != nil || status != http.StatusOK || result.Mode != form.Mode || !platform.IsUUID(strings.TrimSpace(result.RequestID)) {
		platform.Problem(w, 503, "Gateway draft test is unavailable")
		return
	}
	platform.JSON(w, 200, result)
}
