package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type testInput struct {
	Raw     *contract.RawSample `json:"raw,omitempty"`
	Path    map[string]string   `json:"path"`
	Query   url.Values          `json:"query"`
	Headers http.Header         `json:"headers"`
	Body    json.RawMessage     `json:"body"`
}

type fixtureEvent struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
	ID    string          `json:"id,omitempty"`
}

type fixtureResponse struct {
	Raw     *contract.RawSample `json:"raw,omitempty"`
	Events  []fixtureEvent      `json:"events,omitempty"`
	Records []json.RawMessage   `json:"records,omitempty"`
	Status  int                 `json:"status"`
	Body    json.RawMessage     `json:"body"`
}

type apiTest struct {
	Schemas        []contract.SchemaRevision `json:"schemas"`
	IdempotencyKey string                    `json:"idempotency_key"`
	Mode           string                    `json:"mode"`
	Route          contract.Route            `json:"route"`
	Upstream       contract.Upstream         `json:"upstream"`
	Input          testInput                 `json:"input"`
	Fixture        *fixtureResponse          `json:"fixture"`
	ActorID        string                    `json:"actor_id"`
	ConfirmLive    bool                      `json:"confirm_live"`
	ClientIP       string                    `json:"client_ip"`
}

type apiTestResult struct {
	started      time.Time
	Execution    string              `json:"execution"`
	DurationMS   int64               `json:"duration_ms"`
	PolicyDigest string              `json:"policy_digest"`
	Mode         string              `json:"mode"`
	RequestID    string              `json:"request_id"`
	Upstream     *testPreview        `json:"upstream_request,omitempty"`
	Diagnostic   *upstreamDiagnostic `json:"upstream_response,omitempty"`
	Response     *testResult         `json:"response,omitempty"`
	Validation   *testProblem        `json:"validation,omitempty"`
}

type testPreview struct {
	Raw     *contract.RawSummary `json:"raw,omitempty"`
	Method  string               `json:"method"`
	Path    string               `json:"path"`
	Query   url.Values           `json:"query"`
	Headers http.Header          `json:"headers"`
	Body    *any                 `json:"body,omitempty"`
}

type testResult struct {
	Headers http.Header `json:"headers,omitempty"`
	Status  int         `json:"status"`
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Data    any         `json:"data"`
}

type testProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// Private control requests include an authored route and its bounded 4 MiB Schema closure.
const maxAPITestControlBytes = 8 << 20

const hiddenCredential = "[redacted]"
const testCredential = "test-credential-placeholder"
const testApplicationID = "00000000-0000-4000-8000-000000000001"
const testDeveloperID = "00000000-0000-4000-8000-000000000002"
const testAPIID = "00000000-0000-4000-8000-000000000003"
const testClientIP = "192.0.2.1"

func (s *Service) testAPI(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	var request apiTest
	if err := platform.ReadJSON(w, r, &request, maxAPITestControlBytes); err != nil {
		platform.Problem(w, http.StatusBadRequest, "Invalid API test request")
		return
	}
	expanded, resolveErr := contract.ResolveRouteSchemas(request.Route, request.Schemas)
	if resolveErr != nil {
		platform.Problem(w, 422, "Invalid API schema references")
		return
	}
	request.Route = expanded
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
	if err := contract.ValidateRouteUpstream(request.Route, request.Upstream); err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Invalid API upstream authentication binding")
		return
	}
	plan, err := contract.Compile(request.Route)
	if err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Invalid API contract")
		return
	}
	input, inputErr := request.Input.values(request.Route.PublicRequest, request.Route.Task.UsesRawFile())
	if plan.DirectRequest() && input.HasBody {
		input.JSONBytes = request.Input.Body
		input.JSONContentType = "application/json"
	}
	policy := s.testPolicy()
	result := apiTestResult{started: started, Mode: request.Mode, RequestID: platform.RequestID(r), PolicyDigest: testPolicyDigest(policy)}
	w.Header().Set("X-Request-ID", result.RequestID)
	if inputErr != nil {
		result.setProblem(inputErr)
		writeTestResult(w, result)
		return
	}
	item := &route{spec: request.Route, id: routeID, upstreamID: upstreamID, plan: plan, evaluation: contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)}
	if plan.IsStream() {
		item.evaluation = contract.NewStreamEvaluationBudget()
	}
	clientIP := request.ClientIP
	if clientIP == "" {
		clientIP = testClientIP
	}
	invocation := contract.Invocation{
		ApplicationID: testApplicationID, DeveloperID: testDeveloperID, APIID: request.Route.ID,
		RequestID: result.RequestID, ClientIP: clientIP,
	}

	if !live {
		result.simulate(item, input, invocation, request.Fixture, request.IdempotencyKey)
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
	item.upstream, err = newUpstream(request.Upstream, s.egress, policy)
	if err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Gateway rejected the upstream destination")
		return
	}
	effective, err := contract.ResolveGovernance(policy, request.Upstream, request.Route, nil)
	if err != nil {
		platform.Problem(w, 422, "Invalid effective policy")
		return
	}
	item.governance = effective.Limits
	item.spec.TimeoutMS = effective.Limits.TimeoutMS
	defer item.upstream.closeIdle()
	token := s.identityFor(r.Context(), item, invocation, request.ActorID)
	invocation.Credential = credentialResolver(token)
	mapped, err := plan.BuildWithBudget(input, invocation, item.evaluation)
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
	idempotencyRequest := &http.Request{Header: make(http.Header)}
	if request.IdempotencyKey != "" {
		idempotencyRequest.Header.Set("Idempotency-Key", request.IdempotencyKey)
	}
	if err := bindIdempotency(idempotencyRequest, item, input, &mapped); err != nil {
		platform.Problem(w, 400, "Invalid idempotency key for live test")
		return
	}
	if err := s.prepareBackendAuth(r.Context(), item, credential); err != nil {
		result.setProblem(mappingError(err))
		writeTestResult(w, result)
		return
	}
	result.Upstream = mappedPreview(item, mapped, credential)
	if item.plan.IsTransfer() && !item.plan.IsStream() {
		s.captureTransferTest(w, r, &result, item, mapped, credential)
		return
	}
	diagnostic := &upstreamDiagnostic{}
	result.setTaskResponse(item.spec.Task, item.sendWithDiagnostics(r.Context(), mapped, result.RequestID, credential, diagnostic, nil), mapped.PublicPath)
	if diagnostic.Status != 0 {
		result.Diagnostic = diagnostic
	}
	writeTestResult(w, result)
}

func writeTestResult(w http.ResponseWriter, result apiTestResult) {
	result.DurationMS = time.Since(result.started).Milliseconds()
	switch {
	case result.Validation != nil:
		result.Execution = "rejected"
	case result.Response != nil:
		result.Execution = "responded"
	default:
		result.Execution = "prepared"
	}
	payload, err := json.Marshal(result)
	if err != nil {
		platform.Problem(w, http.StatusInternalServerError, "Could not encode API test result")
		return
	}
	if len(payload) > maxPayload-1 {
		result.Upstream, result.Response = nil, nil
		result.setProblem(&inputError{413, "TEST_OUTPUT_TOO_LARGE", "API test result exceeds the response limit", ""})
		result.Diagnostic = nil
		result.Execution = "rejected"
		platform.JSON(w, http.StatusOK, result)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(payload, '\n'))
}

func (input testInput) values(spec contract.RequestSpec, taskContentDigest bool) (contract.RequestValues, *inputError) {
	result := contract.RequestValues{
		Path: input.Path, Query: input.Query, Headers: http.Header{}, HasBody: len(input.Body) > 0,
	}
	if len(result.Query.Encode()) > maxQuery {
		return result, &inputError{400, "INVALID_QUERY", "Invalid request query", ""}
	}
	for name, values := range input.Headers {
		if !businessHeader(name) && !(taskContentDigest && strings.EqualFold(name, "Content-Digest")) {
			return result, &inputError{400, "INVALID_FIELD", "Only API parameter headers are accepted", "header." + name}
		}
		key := http.CanonicalHeaderKey(name)
		if _, exists := result.Headers[key]; exists {
			return result, &inputError{400, "INVALID_FIELD", "Duplicate API parameter header", "header." + name}
		}
		result.Headers[key] = values
	}
	if input.Raw != nil {
		if result.HasBody {
			return result, &inputError{400, "INVALID_BODY", "Raw and JSON samples are mutually exclusive", "body"}
		}
		raw, err := input.Raw.Decode(spec.Raw)
		if err != nil {
			return result, &inputError{400, "INVALID_BODY", err.Error(), "body"}
		}
		summary := contract.SummarizeRaw(input.Raw.ContentType, raw)
		result.Raw = &contract.RawPayload{Reader: io.NopCloser(bytes.NewReader(raw)), ContentType: input.Raw.ContentType, Length: int64(len(raw)), Summary: &summary}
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

func (response *apiTestResult) simulate(item *route, input contract.RequestValues, invocation contract.Invocation, fixture *fixtureResponse, keys ...string) {
	invocation.Credential = credentialResolver(func() (string, error) { return testCredential, nil })
	mapped, err := item.plan.BuildWithBudget(input, invocation, item.evaluation)
	if err != nil {
		response.setProblem(mappingError(err))
		return
	}
	keyRequest := &http.Request{Header: make(http.Header)}
	if len(keys) > 0 && keys[0] != "" {
		keyRequest.Header.Set("Idempotency-Key", keys[0])
	}
	if err := bindIdempotency(keyRequest, item, input, &mapped); err != nil {
		response.setProblem(&inputError{400, "INVALID_IDEMPOTENCY_KEY", err.Error(), ""})
		return
	}
	response.Upstream = mappedPreview(item, mapped, testCredential)
	if item.plan.IsNDJSON() && fixture != nil && fixture.Status == 200 {
		response.simulateRecords(item, fixture)
		return
	}
	if item.plan.IsStream() && !item.plan.IsNDJSON() {
		response.simulateEvents(item, fixture, input.Path)
		return
	}
	if fixture == nil {
		return
	}
	if item.plan.IsRawResponse() {
		if len(fixture.Body) > 0 || len(fixture.Events) > 0 || fixture.Records != nil {
			response.setProblem(&inputError{400, "INVALID_FIXTURE", "Raw response fixtures cannot contain JSON or events", ""})
			return
		}
		output, err := item.plan.RawSampleResult(fixture.Status, fixture.Raw)
		if err != nil {
			response.setProblem(&inputError{400, "INVALID_FIXTURE", err.Error(), ""})
			return
		}
		response.setResponse(output)
		return
	}
	if fixture.Raw != nil {
		response.setProblem(&inputError{400, "INVALID_FIXTURE", "Raw fixture requires a raw response", ""})
		return
	}
	if len(fixture.Events) > 0 || fixture.Records != nil {
		response.setProblem(&inputError{400, "INVALID_FIXTURE", "Single-response fixtures cannot contain events", ""})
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
	public := item.plan.RespondWithBudget(fixture.Status, body, hasBody, item.evaluation, input.Path)
	diagnostic := &upstreamDiagnostic{Status: fixture.Status}
	diagnostic.observe(body, hasBody)
	response.Diagnostic = diagnostic
	public.Data = redactValue(public.Data, testCredential)
	if !public.Direct && public.Code == "OK" && item.plan.ValidatePublicData(public.Data) != nil {
		public = invalidUpstreamResponse()
	}
	response.setTaskResponse(item.spec.Task, public, input.Path)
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
	if mapped.Raw != nil {
		result.Raw = mapped.Raw.Summary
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
	if err := platform.ReadJSON(w, r, &request, maxAPITestControlBytes); err != nil ||
		request.Mode != "live" || !request.ConfirmLive || request.Fixture != nil ||
		!platform.IsUUID(request.ActorID) || request.Upstream.Validate() != nil ||
		request.Route.UpstreamID != request.Upstream.ID {
		platform.Problem(w, 400, "Confirmed live stream test configuration required")
		return
	}
	expanded, resolveErr := contract.ResolveRouteSchemas(request.Route, request.Schemas)
	if resolveErr != nil {
		platform.Problem(w, 422, "Invalid API schema references")
		return
	}
	request.Route = expanded
	if err := contract.ValidateRouteUpstream(request.Route, request.Upstream); err != nil {
		platform.Problem(w, http.StatusUnprocessableEntity, "Invalid API upstream authentication binding")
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
	input, inputErr := request.Input.values(request.Route.PublicRequest, request.Route.Task.UsesRawFile())
	if inputErr != nil {
		platform.Problem(w, 400, "Invalid public input")
		return
	}
	policy := s.testPolicy()
	target, err := newUpstream(request.Upstream, s.egress, policy)
	if err != nil {
		platform.Problem(w, 422, "Invalid upstream destination")
		return
	}
	defer target.closeIdle()
	item := &route{spec: request.Route, upstream: target, plan: plan, evaluation: contract.NewStreamEvaluationBudget()}
	item.id, _ = platform.ParseUUID(request.Route.ID)
	item.upstreamID, _ = platform.ParseUUID(request.Upstream.ID)
	effective, err := contract.ResolveGovernance(policy, request.Upstream, request.Route, nil)
	if err != nil {
		platform.Problem(w, 422, "Invalid effective policy")
		return
	}
	item.governance = effective.Limits
	item.spec.TimeoutMS = effective.Limits.TimeoutMS
	invocation := contract.Invocation{ApplicationID: testApplicationID, DeveloperID: testDeveloperID, APIID: request.Route.ID, RequestID: platform.RequestID(r), ClientIP: testClientIP}
	identity := s.identityFor(r.Context(), item, invocation, request.ActorID)
	invocation.Credential = credentialResolver(identity)
	mapped, err := plan.BuildWithBudget(input, invocation, item.evaluation)
	if err != nil {
		platform.Problem(w, 400, "Request mapping failed")
		return
	}
	token, err := identity()
	if err != nil {
		platform.Problem(w, 503, "Upstream authentication unavailable")
		return
	}
	idempotencyRequest := &http.Request{Header: make(http.Header)}
	if request.IdempotencyKey != "" {
		idempotencyRequest.Header.Set("Idempotency-Key", request.IdempotencyKey)
	}
	if err := bindIdempotency(idempotencyRequest, item, input, &mapped); err != nil {
		platform.Problem(w, 400, "Invalid idempotency key for live test")
		return
	}
	if err := s.prepareBackendAuth(r.Context(), item, token); err != nil {
		platform.ProblemCode(w, 503, "UPSTREAM_AUTH_UNAVAILABLE", "Upstream authentication unavailable")
		return
	}
	record := callRecord{requestID: invocation.RequestID}
	w.Header().Set("X-Request-ID", record.requestID)
	bounded := plan.StreamPolicy()
	limit := time.Duration(min(bounded.MaxDurationMS, 120000)) * time.Millisecond
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	w.Header().Set("X-Sonaops-Test-Policy-Digest", testPolicyDigest(policy))
	w.Header().Add("Trailer", "X-Sonaops-Test-Passed")
	w.Header().Add("Trailer", "X-Sonaops-Test-Outcome")
	streamRequest := r.WithContext(ctx)
	if plan.IsTransfer() {
		var finish func()
		streamRequest, finish = beginTransfer(w, streamRequest, item, &mapped, func(ctx context.Context) error {
			if item.auth != nil {
				return item.auth.check(ctx)
			}
			return nil
		}, nil)
		defer finish()
	}
	item.sendStream(w, streamRequest, &record, mapped, token, nil)
	record.settle()
	passed := record.execution.reason == reasonCompleted
	outcome := record.code
	if bounded.Kind == "subscription" && record.events > 0 && (record.execution.reason == reasonStreamClosed || (ctx.Err() == context.DeadlineExceeded && r.Context().Err() == nil)) {
		passed = true
		outcome = "SAMPLE_COMPLETED"
	}
	w.Header().Set("X-Sonaops-Test-Passed", strconv.FormatBool(passed))
	w.Header().Set("X-Sonaops-Test-Outcome", outcome)
}

func (s *Service) testPolicy() contract.RuntimePolicy {
	policy := contract.DefaultRuntimePolicy()
	if current := s.release.Load(); current != nil {
		policy = current.policy
	}
	return policy
}

func testPolicyDigest(policy contract.RuntimePolicy) string {
	raw, err := contract.CanonicalConfigJSON(policy)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (response *apiTestResult) simulateEvents(item *route, fixture *fixtureResponse, publicPath map[string]string) {
	invalid := func() {
		response.setProblem(&inputError{400, "INVALID_EVENT_FIXTURE", "Event fixture violates stream contract", ""})
	}
	if fixture == nil || fixture.Status != 200 || fixture.Raw != nil || fixture.Records != nil || len(fixture.Body) > 0 || len(fixture.Events) == 0 || len(fixture.Events) > 256 {
		invalid()
		return
	}
	policy := item.plan.StreamPolicy()
	var bytes int64
	evaluation := item.evaluation
	if evaluation == nil {
		evaluation = contract.NewStreamEvaluationBudget()
	}
	projected := make([]map[string]any, 0, len(fixture.Events))
	completed := false
	for i, event := range fixture.Events {
		if !item.plan.ValidateEventCursor(event.ID) {
			invalid()
			return
		}
		bytes += int64(len(event.Data))
		if bytes > policy.MaxBytes || i >= policy.MaxEvents {
			invalid()
			return
		}
		name, data, done, err := item.plan.ProjectEventWithBudget(event.Event, event.Data, evaluation, publicPath)
		if err != nil || completed {
			invalid()
			return
		}
		data = redactValue(data, testCredential)
		if item.plan.ValidatePublicEvent(name, data) != nil {
			invalid()
			return
		}
		encoded, encodeErr := json.Marshal(data)
		bytes += int64(len(encoded))
		if encodeErr != nil || bytes > min(policy.MaxBytes, int64(maxPayload/2)) {
			invalid()
			return
		}
		completed = done
		representation := map[string]any{"event": name, "data": data}
		if event.ID != "" {
			representation["id"] = event.ID
		}
		projected = append(projected, representation)
	}
	if policy.Kind == "finite" && !completed {
		invalid()
		return
	}
	response.Response = &testResult{Status: 200, Code: "OK", Message: "Event simulation completed", Data: map[string]any{"events": projected}}
}

func (response *apiTestResult) simulateRecords(item *route, fixture *fixtureResponse) {
	if fixture.Raw != nil || len(fixture.Body) > 0 || len(fixture.Events) > 0 {
		response.setProblem(&inputError{400, "INVALID_RECORD_FIXTURE", "NDJSON fixture requires records only", ""})
		return
	}
	projected, err := item.plan.ProjectRecordSample(fixture.Records, item.evaluation, func(value any) any {
		return redactValue(value, testCredential)
	}, maxPayload/2)
	if err != nil {
		response.setProblem(&inputError{400, "INVALID_RECORD_FIXTURE", err.Error(), ""})
		return
	}
	response.setResponse(contract.Result{Status: 200, Code: "OK", Message: "Record simulation completed", Data: map[string]any{"records": projected}})
}

// Raw live tests return only bounded byte metadata, never an upstream file body.
func (s *Service) captureTransferTest(w http.ResponseWriter, r *http.Request, result *apiTestResult, item *route, mapped contract.BuiltRequest, identity string) {
	capture := httptest.NewRecorder()
	item.media = parseAccept(nil).negotiate(item)
	item.governance.MaxStreamBytes = min(item.governance.MaxStreamBytes, int64(contract.MaxRawSampleBytes))
	if item.governance.MaxStreamBytes <= 0 {
		item.governance.MaxStreamBytes = contract.MaxRawSampleBytes
	}
	checks := make(chan struct{}, 1)
	s.activeChecks.Store(result.RequestID, checks)
	defer s.activeChecks.Delete(result.RequestID)
	request, finish := beginTransfer(capture, r, item, &mapped, func(ctx context.Context) error {
		if item.auth != nil {
			return item.auth.check(ctx)
		}
		return nil
	}, checks)
	defer finish()
	record := callRecord{occurred: time.Now().UTC(), requestID: result.RequestID, status: 500, code: "INTERNAL_ERROR"}
	aborted := false
	func() {
		defer func() {
			if err := recover(); err != nil {
				if err == http.ErrAbortHandler {
					aborted = true
				} else {
					panic(err)
				}
			}
		}()
		item.sendTransfer(capture, request, &record, mapped, identity)
	}()
	record.settle()
	if aborted {
		result.setProblem(&inputError{502, record.code, "Raw live test did not complete within its response budget", ""})
	} else if item.plan.IsRawResponse() && record.execution.reason == reasonCompleted {
		result.setResponse(contract.Result{Status: record.status, Code: "OK", Message: "Success", Data: contract.SummarizeRaw(capture.Header().Get("Content-Type"), capture.Body.Bytes())})
	} else {
		var envelope contract.Envelope
		if err := json.Unmarshal(capture.Body.Bytes(), &envelope); err != nil {
			result.setProblem(&inputError{502, "INVALID_TEST_RESULT", "Could not read live result", ""})
		} else {
			result.setResponse(contract.Result{Status: capture.Code, Code: envelope.Code, Message: envelope.Message, Data: envelope.Data})
		}
	}
	writeTestResult(w, *result)
}

func (response *apiTestResult) setTaskResponse(task *contract.TaskOperation, result contract.Result, publicPath map[string]string) {
	headers, err := contract.TaskHeaders(task, result, publicPath)
	if err != nil {
		result = invalidUpstreamResponse()
	}
	response.setResponse(result)
	response.Response.Headers = headers
}
