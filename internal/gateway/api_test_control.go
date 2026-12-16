package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type testInput struct {
	Path    map[string]string `json:"path"`
	Query   url.Values        `json:"query"`
	Headers http.Header       `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

type fixtureResponse struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type apiTest struct {
	Mode        string            `json:"mode"`
	Route       contract.Route    `json:"route"`
	Upstream    contract.Upstream `json:"upstream"`
	Input       testInput         `json:"input"`
	Fixture     *fixtureResponse  `json:"fixture"`
	ActorID     string            `json:"actor_id"`
	ConfirmLive bool              `json:"confirm_live"`
	ClientIP    string            `json:"client_ip"`
}

type apiTestResult struct {
	Mode       string              `json:"mode"`
	RequestID  string              `json:"request_id"`
	Upstream   *testPreview        `json:"upstream_request,omitempty"`
	Diagnostic *upstreamDiagnostic `json:"upstream_response,omitempty"`
	Response   *testResult         `json:"response,omitempty"`
	Validation *testProblem        `json:"validation,omitempty"`
}

type testPreview struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Query   url.Values  `json:"query"`
	Headers http.Header `json:"headers"`
	Body    *any        `json:"body,omitempty"`
}

type testResult struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

type testProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

const hiddenCredential = "[redacted]"
const testCredential = "test-credential-placeholder"
const testApplicationID = "00000000-0000-4000-8000-000000000001"
const testDeveloperID = "00000000-0000-4000-8000-000000000002"
const testAPIID = "00000000-0000-4000-8000-000000000003"
const testClientIP = "192.0.2.1"

func (s *Service) testAPI(w http.ResponseWriter, r *http.Request) {
	var request apiTest
	if err := platform.ReadJSON(w, r, &request, 3*maxPayload); err != nil {
		platform.Problem(w, http.StatusBadRequest, "Invalid API test request")
		return
	}
	live := request.Mode == "live"
	if !live && request.Route.ID == "" {
		request.Route.ID = testAPIID
	}
	routeID, validRoute := platform.ParseUUID(request.Route.ID)
	upstreamID, validUpstream := platform.ParseUUID(request.Upstream.ID)
	if !validRoute || !validUpstream || request.Route.UpstreamID != request.Upstream.ID ||
		!platform.IsUUID(request.ActorID) || request.Upstream.Validate() != nil ||
		(!live && request.Mode != "simulate") || (live && (!request.ConfirmLive || request.Fixture != nil)) {
		platform.Problem(w, http.StatusBadRequest, "Invalid API test mode or bound API configuration")
		return
	}
	if request.ClientIP != "" {
		addr, err := netip.ParseAddr(request.ClientIP)
		if err != nil || addr.Zone() != "" {
			platform.Problem(w, http.StatusBadRequest, "Invalid API test client address")
			return
		}
		request.ClientIP = addr.Unmap().String()
	}
	plan, err := contract.Compile(request.Route)
	if err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Invalid API contract")
		return
	}
	input, inputErr := request.Input.values()
	result := apiTestResult{Mode: request.Mode, RequestID: platform.RequestID(r)}
	w.Header().Set("X-Request-ID", result.RequestID)
	if inputErr != nil {
		result.setProblem(inputErr)
		writeTestResult(w, result)
		return
	}
	item := &route{spec: request.Route, id: routeID, upstreamID: upstreamID, plan: plan}
	clientIP := request.ClientIP
	if clientIP == "" {
		clientIP = testClientIP
	}
	invocation := contract.Invocation{
		ApplicationID: testApplicationID, DeveloperID: testDeveloperID, APIID: request.Route.ID,
		RequestID: result.RequestID, ClientIP: clientIP,
	}

	if !live {
		result.simulate(item, input, invocation, request.Fixture)
		writeTestResult(w, result)
		return
	}

	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	default:
		platform.Problem(w, http.StatusTooManyRequests, "Gateway test capacity is busy")
		return
	}
	policy := contract.DefaultRuntimePolicy()
	if current := s.release.Load(); current != nil {
		policy = current.policy
	}
	item.upstream, err = newUpstream(request.Upstream, s.egress, policy)
	if err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Gateway rejected the upstream destination")
		return
	}
	if item.spec.TimeoutMS == 0 {
		item.spec.TimeoutMS = policy.DefaultTimeoutMS
	}
	defer item.upstream.http.CloseIdleConnections()
	token := s.identityFor(r.Context(), item, invocation, request.ActorID)
	invocation.Credential = credentialResolver(token)
	mapped, err := plan.Build(input, invocation)
	if err != nil {
		result.setProblem(mappingError(err))
		writeTestResult(w, result)
		return
	}
	credential, err := token()
	if err != nil {
		result.setProblem(mappingError(err))
		writeTestResult(w, result)
		return
	}
	result.Upstream = mappedPreview(item, mapped, credential)
	diagnostic := &upstreamDiagnostic{}
	result.setResponse(item.sendWithDiagnostics(r.Context(), mapped, result.RequestID, credential, diagnostic))
	if diagnostic.Status != 0 {
		result.Diagnostic = diagnostic
	}
	writeTestResult(w, result)
}

func writeTestResult(w http.ResponseWriter, result apiTestResult) {
	payload, err := json.Marshal(result)
	if err != nil {
		platform.Problem(w, http.StatusInternalServerError, "Could not encode API test result")
		return
	}
	if len(payload) > maxPayload-1 {
		result.Upstream, result.Response = nil, nil
		result.setProblem(&inputError{413, "TEST_OUTPUT_TOO_LARGE", "API test result exceeds the response limit", ""})
		platform.JSON(w, http.StatusOK, result)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(payload, '\n'))
}

func (input testInput) values() (contract.RequestValues, *inputError) {
	result := contract.RequestValues{
		Path: input.Path, Query: input.Query, Headers: http.Header{}, HasBody: len(input.Body) > 0,
	}
	if len(result.Query.Encode()) > maxQuery {
		return result, &inputError{400, "INVALID_QUERY", "Invalid request query", ""}
	}
	for name, values := range input.Headers {
		if !businessHeader(name) {
			return result, &inputError{400, "INVALID_FIELD", "Only API parameter headers are accepted", "header." + name}
		}
		key := http.CanonicalHeaderKey(name)
		if _, exists := result.Headers[key]; exists {
			return result, &inputError{400, "INVALID_FIELD", "Duplicate API parameter header", "header." + name}
		}
		result.Headers[key] = values
	}
	if result.HasBody {
		if len(input.Body) > maxPayload {
			return result, &inputError{413, "PAYLOAD_TOO_LARGE", "Request body is too large", ""}
		}
		body, err := contract.DecodeJSON(input.Body)
		if err != nil {
			return result, &inputError{400, "INVALID_BODY", "Request body must contain one JSON value", ""}
		}
		result.Body = body
	}
	return result, nil
}

func (response *apiTestResult) simulate(item *route, input contract.RequestValues, invocation contract.Invocation, fixture *fixtureResponse) {
	invocation.Credential = credentialResolver(func() (string, error) { return testCredential, nil })
	mapped, err := item.plan.Build(input, invocation)
	if err != nil {
		response.setProblem(mappingError(err))
		return
	}
	response.Upstream = mappedPreview(item, mapped, testCredential)
	if fixture == nil {
		return
	}
	if fixture.Status < 200 || fixture.Status > 599 || len(fixture.Body) > maxPayload {
		response.setProblem(&inputError{400, "INVALID_FIXTURE", "Invalid upstream response fixture", ""})
		return
	}
	var body any
	hasBody := len(fixture.Body) > 0
	if hasBody {
		body, err = contract.DecodeJSON(fixture.Body)
		if err != nil {
			response.setProblem(&inputError{400, "INVALID_FIXTURE", "Upstream fixture must contain one JSON value", ""})
			return
		}
	}
	public := item.plan.Respond(fixture.Status, body, hasBody)
	diagnostic := &upstreamDiagnostic{Status: fixture.Status}
	diagnostic.observe(body, hasBody)
	response.Diagnostic = diagnostic
	public.Data = redactValue(public.Data, testCredential)
	response.setResponse(public)
}

func (response *apiTestResult) setProblem(err *inputError) {
	response.Validation = &testProblem{Code: err.code, Message: err.message, Field: err.field}
}

func (response *apiTestResult) setResponse(result contract.Result) {
	response.Response = &testResult{Status: result.Status, Code: result.Code, Message: result.Message, Data: result.Data}
}

func mappedPreview(item *route, mapped contract.BuiltRequest, credential string) *testPreview {
	path, _ := item.destinationPath(mapped.Path)
	result := &testPreview{
		Method: item.spec.UpstreamMethod, Path: redact(path, credential),
		Query: url.Values{}, Headers: http.Header{},
	}
	for key, values := range mapped.Query {
		for _, value := range values {
			result.Query.Add(key, redact(value, credential))
		}
	}
	for key, values := range mapped.Headers {
		if businessHeader(key) {
			for _, value := range values {
				result.Headers.Add(key, redact(value, credential))
			}
		}
	}
	if mapped.HasBody {
		body := redactValue(mapped.Body, credential)
		result.Body = &body
	}
	return result
}

func redact(value, credential string) string {
	if credential != "" {
		return strings.ReplaceAll(value, credential, hiddenCredential)
	}
	return value
}

func redactValue(value any, credential string) any {
	switch value := value.(type) {
	case string:
		return redact(value, credential)
	case []any:
		out := make([]any, len(value))
		for i, entry := range value {
			out[i] = redactValue(entry, credential)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, entry := range value {
			out[redact(key, credential)] = redactValue(entry, credential)
		}
		return out
	default:
		return value
	}
}

// testAPIStream uses the same executor as public traffic with a separate test identity.
func (s *Service) testAPIStream(w http.ResponseWriter, r *http.Request) {
	var request apiTest
	if err := platform.ReadJSON(w, r, &request, 3*maxPayload); err != nil || request.Mode != "live" || !request.ConfirmLive || request.Fixture != nil || !platform.IsUUID(request.ActorID) || request.Route.UpstreamID != request.Upstream.ID || request.Route.UpstreamRevision != request.Upstream.Revision {
		platform.Problem(w, 400, "Confirmed live stream test configuration required")
		return
	}
	plan, err := contract.Compile(request.Route)
	if err != nil || !plan.IsStream() {
		platform.Problem(w, 422, "Invalid event stream contract")
		return
	}
	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	default:
		platform.Problem(w, 429, "Gateway test capacity is busy")
		return
	}
	input, inputErr := request.Input.values()
	if inputErr != nil {
		platform.Problem(w, 400, "Invalid public input")
		return
	}
	target, err := newUpstream(request.Upstream, s.egress, contract.DefaultRuntimePolicy())
	if err != nil {
		platform.Problem(w, 422, "Invalid upstream destination")
		return
	}
	defer target.http.CloseIdleConnections()
	item := &route{spec: request.Route, upstream: target, plan: plan}
	item.id, _ = platform.ParseUUID(request.Route.ID)
	item.upstreamID, _ = platform.ParseUUID(request.Upstream.ID)
	if item.spec.TimeoutMS == 0 {
		item.spec.TimeoutMS = target.spec.TimeoutMS
	}
	invocation := contract.Invocation{ApplicationID: testApplicationID, DeveloperID: testDeveloperID, APIID: request.Route.ID, RequestID: platform.RequestID(r), ClientIP: testClientIP}
	identity := s.identityFor(r.Context(), item, invocation, request.ActorID)
	invocation.Credential = credentialResolver(identity)
	mapped, err := plan.Build(input, invocation)
	if err != nil {
		platform.Problem(w, 400, "Request mapping failed")
		return
	}
	token, err := identity()
	if err != nil {
		platform.Problem(w, 503, "Upstream identity unavailable")
		return
	}
	record := callRecord{requestID: invocation.RequestID}
	w.Header().Set("X-Request-ID", record.requestID)
	bounded := plan.StreamPolicy()
	limit := time.Duration(min(bounded.MaxDurationMS, 120000)) * time.Millisecond
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	w.Header().Add("Trailer", "X-Sonaops-Test-Passed")
	w.Header().Add("Trailer", "X-Sonaops-Test-Outcome")
	item.sendStream(w, r.WithContext(ctx), &record, mapped, token, nil)
	passed := record.code == "OK"
	outcome := record.code
	if bounded.Kind == "subscription" && record.events > 0 && (record.code == "STREAM_CLOSED" || (ctx.Err() == context.DeadlineExceeded && r.Context().Err() == nil)) {
		passed = true
		outcome = "SAMPLE_COMPLETED"
	}
	w.Header().Set("X-Sonaops-Test-Passed", strconv.FormatBool(passed))
	w.Header().Set("X-Sonaops-Test-Outcome", outcome)
}
