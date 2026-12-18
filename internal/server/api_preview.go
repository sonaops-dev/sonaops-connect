package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiPreviewInput struct {
	Route contract.Route `json:"route"`
	Input struct {
		Path    map[string]string `json:"path,omitempty"`
		Query   parameterValues   `json:"query,omitempty"`
		Headers parameterValues   `json:"headers,omitempty"`
		Body    json.RawMessage   `json:"body,omitempty"`
	} `json:"input"`
	Fixture *struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body,omitempty"`
	} `json:"fixture,omitempty"`
}

type apiPreviewResult struct {
	Upstream struct {
		Path    map[string]string `json:"path"`
		Query   url.Values        `json:"query"`
		Headers http.Header       `json:"headers"`
		Body    *any              `json:"body,omitempty"`
	} `json:"upstream_request"`
	Response *contract.Result `json:"response,omitempty"`
}

// previewAPI evaluates the editor document, never a stored route or an upstream configuration.
func (s *service) previewAPI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "apis:simulate", "apis:write") {
		platform.Problem(w, 403, "Preview requires apis:write and apis:simulate")
		return
	}
	var in apiPreviewInput
	if !decode(w, r, &in, 1<<20) {
		return
	}
	route := in.Route
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.UpstreamID) || (route.ID != "" && !platform.IsUUID(route.ID)) {
		platform.Problem(w, 400, "Select a valid API group and upstream")
		return
	}
	if route.ID != "" {
		for _, scope := range []string{"apis:simulate", "apis:write"} {
			if err := s.requireResource(ctx, scope, "api", route.ID); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	if err := s.requireResource(ctx, "apis:write", "api_group", route.GroupID); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.requireResource(ctx, "apis:write", "upstream", route.UpstreamID); err != nil {
		s.fail(w, r, err)
		return
	}
	var err error
	in.Route, err = s.schemaRoute(ctx, route)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := evaluatePreview(in)
	if err != nil {
		platform.Problem(w, 422, err.Error())
		return
	}
	data, err := json.Marshal(result)
	if err != nil || len(data) > 1<<20 {
		platform.Problem(w, 422, "Preview output exceeds the JSON response budget")
		return
	}
	platform.JSON(w, 200, json.RawMessage(data))
}

func evaluatePreview(in apiPreviewInput) (apiPreviewResult, error) {
	var out apiPreviewResult
	route := in.Route
	if route.PublicResponse.Format != "json" || route.PublicRequest.Format == "raw" || route.InboundWebhook != nil {
		return out, errors.New("Preview requires a JSON API with a JSON or empty request body")
	}
	plan, err := contract.Compile(route)
	if err != nil {
		return out, err
	}
	sample := in.Input
	values := contract.RequestValues{Path: sample.Path, Query: url.Values(sample.Query), Headers: http.Header(sample.Headers), HasBody: len(sample.Body) > 0}
	if values.HasBody {
		values.Body, err = contract.DecodeJSON(sample.Body)
		if err != nil {
			return out, err
		}
	}
	budget := contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)
	built, err := plan.BuildWithBudget(values, contract.Invocation{
		ApplicationID: "00000000-0000-4000-8000-000000000001",
		DeveloperID:   "00000000-0000-4000-8000-000000000002",
		RequestID:     "00000000-0000-4000-8000-000000000003",
		APIID:         "00000000-0000-4000-8000-000000000004",
		ClientIP:      "192.0.2.1",
		Credential:    func(string) (string, error) { return "[credential]", nil },
	}, budget)
	if err != nil {
		return out, err
	}
	out.Upstream.Path = built.Path
	out.Upstream.Query = built.Query
	out.Upstream.Headers = make(http.Header)
	for key, value := range built.Headers {
		if strings.HasPrefix(strings.ToLower(key), "x-api-param-") {
			out.Upstream.Headers[key] = value
		}
	}
	if built.HasBody {
		out.Upstream.Body = &built.Body
	}
	if f := in.Fixture; f != nil {
		if f.Status < 200 || f.Status > 599 {
			return out, errors.New("Select an upstream fixture status between 200 and 599")
		}
		var body any
		if len(f.Body) > 0 {
			body, err = contract.DecodeJSON(f.Body)
			if err != nil {
				return out, err
			}
		}
		response := plan.RespondWithBudget(f.Status, body, len(f.Body) > 0, budget, values.Path)
		out.Response = &response
	}
	return out, nil
}
