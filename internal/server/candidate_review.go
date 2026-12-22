package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type changeCandidate struct {
	Synthetic  []syntheticCase `json:"synthetic_cases,omitempty"`
	SourceAPI  string          `json:"source_api_id,omitempty"`
	APIID      string          `json:"api_id"`
	Name       string          `json:"name"`
	Definition contract.Route  `json:"definition"`
}

type sampleEvent struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
	ID    string          `json:"id,omitempty"`
}

type candidateFixture struct {
	Messages []webSocketSampleMessage `json:"messages,omitempty"`
	Raw      *contract.RawSample      `json:"raw,omitempty"`
	Status   int                      `json:"status"`
	Body     json.RawMessage          `json:"body,omitempty"`
	Events   []sampleEvent            `json:"events,omitempty"`
	Records  *[]json.RawMessage       `json:"records,omitempty"`
}

type webSocketSampleMessage struct {
	Direction string          `json:"direction"`
	Data      json.RawMessage `json:"data"`
}

type sampleResponse struct {
	Headers http.Header     `json:"headers,omitempty"`
	Status  int             `json:"status"`
	Code    string          `json:"code"`
	Data    json.RawMessage `json:"data"`
}

type sampleService struct {
	Raw     *contract.RawSummary `json:"raw,omitempty"`
	Path    map[string]string    `json:"path"`
	Query   map[string][]string  `json:"query"`
	Headers map[string][]string  `json:"headers"`
	Body    json.RawMessage      `json:"body,omitempty"`
	HasBody bool                 `json:"has_body"`
}

type sampleValidation struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type candidateSample struct {
	datasetKey         string
	datasetDigest      string
	dataset            []candidateSample
	revision           string
	ExpectedValidation *sampleValidation `json:"expected_validation,omitempty"`
	CaseKey            string            `json:"case_key,omitempty"`
	APIID              string            `json:"api_id"`
	Input              draftTestInput    `json:"input"`
	Fixture            candidateFixture  `json:"fixture"`
	Expected           sampleResponse    `json:"expected"`
	ExpectedService    *sampleService    `json:"expected_service"`
}

type sampleActual struct {
	Validation *sampleValidation `json:"validation,omitempty"`
	Service    sampleService     `json:"service"`
	Response   sampleResponse    `json:"response"`
}

type candidateTestResult struct {
	Rows       []caseRowResult   `json:"rows,omitempty"`
	Mismatches []string          `json:"mismatches,omitempty"`
	Passed     bool              `json:"passed"`
	Evidence   *testEvidenceView `json:"evidence,omitempty"`
	Actual     *sampleActual     `json:"actual,omitempty"`
	Validation string            `json:"validation,omitempty"`
}

type candidateReviewInput struct {
	Revision string `json:"revision"`
}

type candidateReview struct {
	ID          string    `json:"id"`
	ChangeSetID string    `json:"change_set_id"`
	Revision    string    `json:"revision"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func changeCandidates(current, desired contract.Snapshot, bundle *bundleChangeDocument) ([]changeCandidate, error) {
	priorServices := map[string]string{}
	for _, service := range current.Services {
		priorServices[service.ID] = service.Revision
	}
	requestServices := map[string]string{}
	for _, service := range desired.Services {
		requestServices[service.ID] = service.Revision
	}
	before := map[string]string{}
	for _, route := range current.Routes {
		digest, err := draftRevision(route)
		if err != nil {
			return nil, err
		}
		before[route.ID] = digest
	}
	routes := desired.Routes
	if bundle != nil {
		routes = []contract.Route{}
		for _, item := range bundle.resolved {
			if item.Change.Action != "unchanged" {
				routes = append(routes, item.Route)
			}
		}
	}
	out := []changeCandidate{}
	for _, route := range routes {
		digest, err := draftRevision(route)
		if err != nil {
			return nil, err
		}
		if bundle == nil && before[route.ID] == digest && priorServices[route.ServiceID] == requestServices[route.ServiceID] {
			continue
		}
		out = append(out, changeCandidate{APIID: route.ID, Name: route.Name, Definition: route})
	}
	slices.SortFunc(out, func(a, b changeCandidate) int {
		if a.APIID < b.APIID {
			return -1
		}
		if a.APIID > b.APIID {
			return 1
		}
		return 0
	})
	return out, nil
}

func readCandidateDocument(ctx context.Context, tx pgx.Tx, id string) (apiChangeDocument, string, error) {
	var doc apiChangeDocument
	var digest string
	var available bool
	err := tx.QueryRow(ctx, "SELECT preview,digest,status='planned' AND expires_at>now() FROM management.change_sets WHERE id=$1 FOR UPDATE", id).Scan(&doc, &digest, &available)
	if err != nil {
		return doc, digest, err
	}
	if doc.Kind == "service" {
		return doc, digest, releaseFault{"Service configuration previews use automatic checks"}
	}
	if !available {
		return doc, digest, releaseFault{"Change set is published or expired"}
	}
	return doc, digest, nil
}

func (s *service) testChangeCandidate(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in caseRequest
	if !decodeCase(w, r, &in, 3<<20) {
		return
	}
	out, err := s.runCase(r.Context(), id, in)
	s.writeBundleResult(w, r, out, 200, err)
}

func (in *candidateSample) normalize() {

	if in.ExpectedService != nil {
		normalizeSampleService(in.ExpectedService)
	}
}

func (s *service) runCandidateSample(ctx context.Context, id string, in candidateSample) (candidateTestResult, error) {
	var out candidateTestResult
	in.normalize()
	if !contract.ResourceKey(in.CaseKey) {
		return out, bundleInputError("Invalid sample case key")
	}
	if err := s.requireResource(ctx, "apis:simulate", "change_set", id); err != nil {
		return out, err
	}
	validStatus := in.Expected.Status == http.StatusSwitchingProtocols || in.Expected.Status >= 200 && in.Expected.Status <= 599
	if !platform.IsUUID(in.APIID) || (in.ExpectedValidation == nil && (in.ExpectedService == nil || !validStatus || in.Expected.Code == "" || len(in.Expected.Data) == 0)) || (in.ExpectedValidation != nil && in.ExpectedService != nil) {
		return out, bundleInputError("Supply candidate, expected service request and complete expected public result")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	doc, _, err := readCandidateDocument(ctx, tx, id)
	if err != nil {
		return out, err
	}
	var route contract.Route
	var sourceAPI string
	for _, candidate := range doc.Preview.Candidates {
		if candidate.APIID == in.APIID {
			route = candidate.Definition
			sourceAPI = candidate.SourceAPI
			route.SchemaCatalog = doc.Snapshot.Schemas
			break
		}
	}
	if route.ID == "" {
		return out, bundleInputError("Select a changed candidate in this preview")
	}
	if in.Expected.Status == http.StatusSwitchingProtocols && route.WebSocketPolicy == nil {
		return out, bundleInputError("HTTP 101 is reserved for WebSocket fixtures")
	}
	var exists bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM management.apis WHERE id=$1)", route.ID).Scan(&exists); err != nil {
		return out, err
	}
	if exists {
		sourceAPI = route.ID
	}
	if sourceAPI != "" {
		if err = requireLockedResource(ctx, tx, "apis:simulate", "api", sourceAPI); err != nil {
			return out, err
		}
	}
	if err = s.requireResource(ctx, "apis:simulate", "service", route.ServiceID); err != nil {
		return out, err
	}
	if err = s.requireResource(ctx, "apis:simulate", "api_group", route.GroupID); err != nil {
		return out, err
	}
	inputDigest, err := in.inputDigest()
	if err != nil {
		return out, err
	}
	var attempt int64
	err = tx.QueryRow(ctx, `INSERT INTO management.candidate_attempts(change_set_id,api_id,case_key,case_id,revision,input_digest,scenarios,expires_at)
 SELECT $1,$2,$3,c.id,c.revision,$5,$6,least(now()+interval '1 minute',p.expires_at)
 FROM management.change_sets p LEFT JOIN management.api_test_cases c
 ON c.api_id=$2 AND c.case_key=$3 AND c.revision=$4 AND c.archived_at IS NULL
 WHERE p.id=$1 AND ($4='' OR c.id IS NOT NULL) RETURNING id`, id, in.APIID, in.CaseKey, in.revision, inputDigest, caseScenarios(route, in)).Scan(&attempt)
	if err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	out = assessCase(route, in)
	digest, err := draftRevision(route)
	if err != nil {
		return out, err
	}
	policy, err := configDigest(doc.Snapshot.Policy)
	if err != nil {
		return out, err
	}

	resultDigest, err := configDigest(out)
	if err != nil {
		return out, err
	}
	service, serviceDigest, err := candidateService(doc.Snapshot, route.ServiceID)
	if err != nil {
		return out, err
	}
	successful := successfulSample(route, in)
	evidence := &testEvidenceView{Status: contract.EvidenceCandidate, ServiceTarget: "applied", ServiceDigest: serviceDigest, Asserted: true, CaseKey: in.CaseKey, ChangeSetID: id, SuccessfulCase: successful, APIDigest: digest, ServiceRevisionID: service.Revision, CompilerDigest: contract.CompilerDigest(), PolicyDigest: policy, Mode: "simulate", Passed: out.Passed}
	tx, err = s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var valid bool
	err = tx.QueryRow(ctx, `SELECT p.status='planned' AND a.expires_at>clock_timestamp()
 FROM management.change_sets p JOIN management.candidate_attempts a ON a.change_set_id=p.id
 WHERE p.id=$1 AND a.id=$2 FOR UPDATE OF p`, id, attempt).Scan(&valid)
	if err != nil {
		return out, err
	}
	if !valid {
		return out, releaseFault{"Test execution expired"}
	}
	err = tx.QueryRow(ctx, `INSERT INTO management.test_evidence(attempt_id,candidate_digest,change_set_id,api_id,service_revision_id,policy_digest,compiler_digest,input_digest,result_digest,mode,passed,asserted,successful_case,actor_id,case_key,service_target,service_digest)
 VALUES($14,$1,$2,$3,$4,$5,$6,$7,$8,'simulate',$9,true,$10,$11,$12,'applied',$13) RETURNING id::text,created_at`,
		digest, id, in.APIID, service.Revision, policy, contract.CompilerDigest(), inputDigest, resultDigest, out.Passed, successful, actor(ctx).ID, in.CaseKey, serviceDigest, attempt).Scan(&evidence.ID, &evidence.CreatedAt)
	if err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	out.Evidence = evidence
	return out, nil
}

func successfulSample(route contract.Route, in candidateSample) bool {
	return in.ExpectedValidation == nil && in.Expected.Code == "OK" &&
		(in.Expected.Status >= 200 && in.Expected.Status < 300 || route.WebSocketPolicy != nil && in.Expected.Status == 101)
}

func executeCandidateSample(route contract.Route, in candidateSample) (*sampleActual, error) {
	plan, err := contract.Compile(route)
	if err != nil {
		return nil, err
	}
	values := contract.RequestValues{Path: in.Input.Path, Query: url.Values(in.Input.Query), Headers: http.Header(in.Input.Headers), HasBody: len(in.Input.Body) > 0}
	if in.Input.Raw != nil {
		if values.HasBody {
			return nil, errors.New("Raw and JSON sample bodies are mutually exclusive")
		}
		raw, e := in.Input.Raw.Decode(route.PublicRequest.Raw)
		if e != nil {
			return nil, e
		}
		summary := contract.SummarizeRaw(in.Input.Raw.ContentType, raw)
		values.Raw = &contract.RawPayload{Reader: io.NopCloser(bytes.NewReader(raw)), ContentType: in.Input.Raw.ContentType, Length: int64(len(raw)), Summary: &summary}
	}
	if values.HasBody {
		if plan.DirectRequest() {
			values.JSONBytes = in.Input.Body
		}
		values.Body, err = contract.DecodeJSON(in.Input.Body)
		if err != nil {
			return nil, err
		}
	}
	budget := contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)
	if plan.IsStream() {
		budget = contract.NewStreamEvaluationBudget()
	}
	built, err := plan.BuildWithBudget(values, contract.Invocation{ApplicationID: "00000000-0000-4000-8000-000000000001", DeveloperID: "00000000-0000-4000-8000-000000000002", APIID: route.ID, RequestID: "00000000-0000-4000-8000-000000000003", ClientIP: "192.0.2.1", Credential: func(string) (string, error) { return "[credential]", nil }}, budget)
	if err != nil {
		var invalid *contract.ValidationError
		field, message := "", err.Error()
		if errors.As(err, &invalid) {
			field, message = invalid.Field, invalid.Message
		}
		actual := &sampleActual{Validation: &sampleValidation{Field: field, Message: message}}
		if in.ExpectedValidation != nil && *actual.Validation == *in.ExpectedValidation {
			return actual, nil
		}
		return actual, err
	}
	if in.ExpectedValidation != nil {
		return &sampleActual{}, errors.New("Expected request validation failure did not occur")
	}
	actual := &sampleActual{Service: sampleService{Path: built.Path, Query: built.Query, Headers: built.Headers, HasBody: built.HasBody}}
	if built.Raw != nil {
		actual.Service.Raw = built.Raw.Summary
		actual.Service.HasBody = true
	}
	if built.HasBody {
		if plan.DirectRequest() && !bytes.Equal(in.Input.Body, built.JSONBytes) {
			return actual, errors.New("Direct request bytes changed")
		}
		actual.Service.Body, err = json.Marshal(built.Body)
		if err != nil {
			return actual, err
		}
	}
	normalizeSampleService(&actual.Service)
	normalizeSampleService(in.ExpectedService)
	got, err := configDigest(actual.Service)
	if err != nil {
		return actual, err
	}
	want, err := configDigest(in.ExpectedService)
	if err != nil {
		return actual, err
	}
	if got != want {
		return actual, errors.New("Mapped service request does not match expected request")
	}
	var result contract.Result
	if plan.IsWebSocket() {
		result, err = simulateWebSocketSample(plan, in.Fixture, budget)
		if err != nil {
			return actual, err
		}
	} else if len(in.Fixture.Messages) != 0 {
		return actual, errors.New("Messages require a WebSocket session fixture")
	} else if plan.IsRawResponse() {
		if len(in.Fixture.Body) > 0 || len(in.Fixture.Events) > 0 || in.Fixture.Records != nil {
			return actual, errors.New("Raw fixtures cannot contain JSON or events")
		}
		result, err = plan.RawSampleResult(in.Fixture.Status, in.Fixture.Raw)
		if err != nil {
			return actual, err
		}
	} else if plan.IsNDJSON() && in.Fixture.Status == 200 {
		if in.Fixture.Records == nil || len(in.Fixture.Body) > 0 || len(in.Fixture.Events) > 0 || in.Fixture.Raw != nil {
			return actual, errors.New("NDJSON fixture requires records only")
		}
		records, err := plan.ProjectRecordSample(*in.Fixture.Records, budget, nil, 512<<10)
		if err != nil {
			return actual, err
		}
		result = contract.Result{Status: 200, Code: "OK", Data: map[string]any{"records": records}}
	} else if plan.IsStream() && in.Fixture.Status == 200 {
		if in.Fixture.Records != nil || len(in.Fixture.Body) > 0 || in.Fixture.Raw != nil {
			return actual, errors.New("SSE fixture requires events only")
		}
		events := []map[string]any{}
		complete := false
		var total int64
		for _, event := range in.Fixture.Events {
			if complete {
				return actual, errors.New("Fixture contains events after completion")
			}
			if !plan.ValidateEventCursor(event.ID) {
				return actual, errors.New("Fixture event cursor does not match the stream resume contract")
			}
			total += int64(len(event.Data))
			if total > route.StreamPolicy.MaxBytes || len(events) >= route.StreamPolicy.MaxEvents {
				return actual, errors.New("Fixture exceeds stream resource budget")
			}
			name, value, done, err := plan.ProjectEventWithBudget(event.Event, event.Data, budget, values.Path)
			if err != nil {
				return actual, err
			}
			complete = done
			projected := map[string]any{"event": name, "data": value}
			if event.ID != "" {
				projected["id"] = event.ID
			}
			events = append(events, projected)
		}
		if len(events) == 0 || (route.StreamPolicy.Kind == "finite" && !complete) {
			return actual, errors.New("Fixture does not establish the declared stream completion")
		}
		result = contract.Result{Status: 200, Code: "OK", Data: map[string]any{"events": events}}
	} else {
		if in.Fixture.Raw != nil {
			return actual, errors.New("JSON fixture cannot contain raw bytes")
		}
		if len(in.Fixture.Events) > 0 || in.Fixture.Records != nil {
			return actual, errors.New("Non-stream fixture cannot contain events")
		}
		var body any
		hasBody := len(in.Fixture.Body) > 0
		if hasBody {
			body, err = contract.DecodeJSON(in.Fixture.Body)
			if err != nil {
				return actual, err
			}
		}
		if plan.DirectResponse() {
			result = plan.RespondJSON(in.Fixture.Status, in.Fixture.Body)
			if result.Direct {
				if !bytes.Equal(result.JSONBytes, in.Fixture.Body) {
					return actual, errors.New("Direct response bytes changed")
				}
				result.Data = body
			}
		} else {
			result = plan.RespondWithBudget(in.Fixture.Status, body, hasBody, budget, values.Path)
		}
	}
	data, err := json.Marshal(result.Data)
	if err != nil {
		return actual, err
	}
	headers, err := contract.TaskHeaders(route.Task, result, values.Path)
	if err != nil {
		return actual, err
	}
	actual.Response = sampleResponse{Headers: headers, Status: result.Status, Code: result.Code, Data: data}
	got, err = configDigest(actual.Response)
	if err != nil {
		return actual, err
	}
	want, err = configDigest(in.Expected)
	if err != nil {
		return actual, err
	}
	if got != want {
		return actual, errors.New("Public result does not match expected status, code or data")
	}
	return actual, nil
}

func normalizeSampleService(request *sampleService) {
	if request.Path == nil {
		request.Path = map[string]string{}
	}
	if request.Query == nil {
		request.Query = map[string][]string{}
	}
	if request.Headers == nil {
		request.Headers = map[string][]string{}
	}
}

func candidateService(snapshot contract.Snapshot, id string) (contract.Service, string, error) {
	service, ok := snapshot.ServiceByID(id)
	if !ok {
		return service, "", releaseFault{"Candidate service configuration is missing"}
	}
	config := service
	config.Revision = ""
	digest, err := configDigest(config)
	return service, digest, err
}

func candidateEvidence(ctx context.Context, tx pgx.Tx, id string, doc apiChangeDocument) ([]string, error) {
	policy, err := configDigest(doc.Snapshot.Policy)
	if err != nil {
		return nil, err
	}
	// Freeze the selected revisions until the review or publication commits.
	if _, err = tx.Exec(ctx, `SELECT c.id FROM management.api_test_cases c
 WHERE c.id IN (SELECT case_id FROM management.candidate_attempts WHERE change_set_id=$1)
 ORDER BY c.id FOR SHARE`, id); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, candidate := range doc.Preview.Candidates {
		digest, err := draftRevision(candidate.Definition)
		if err != nil {
			return nil, err
		}
		service, serviceDigest, err := candidateService(doc.Snapshot, candidate.Definition.ServiceID)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `WITH latest AS (
 SELECT DISTINCT ON(case_key) * FROM management.candidate_attempts
 WHERE change_set_id=$1 AND api_id=$2 ORDER BY case_key,id DESC
)
SELECT coalesce(e.id::text,''),coalesce(e.passed,false) AND (a.case_id IS NULL OR c.id IS NOT NULL),
 coalesce(e.successful_case,false)
 FROM latest a LEFT JOIN management.api_test_cases c
 ON c.id=a.case_id AND c.revision=a.revision AND c.archived_at IS NULL
 LEFT JOIN management.test_evidence e ON e.attempt_id=a.id AND e.candidate_digest=$3 AND e.service_revision_id=$4
 AND e.policy_digest=$5 AND e.compiler_digest=$6 AND e.service_digest=$7 AND e.asserted AND e.service_target='applied'
`, id, candidate.APIID, digest, service.Revision, policy, contract.CompilerDigest(), serviceDigest)
		if err != nil {
			return nil, err
		}
		type evidence struct {
			ID              string
			Passed, Success bool
		}
		cases, err := pgx.CollectRows(rows, pgx.RowToStructByPos[evidence])
		if err != nil {
			return nil, err
		}
		success := false
		for _, sample := range cases {
			if !sample.Passed {
				return nil, releaseFault{"A sample failed for " + candidate.Name + "; rerun the same case key after correction"}
			}
			success = success || sample.Success
			ids = append(ids, sample.ID)
		}
		if !success {
			return nil, releaseFault{"A passed success sample is required for " + candidate.Name}
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (s *service) reviewChangeSet(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in candidateReviewInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.reviewCandidates(r.Context(), id, in.Revision)
	s.writeBundleResult(w, r, out, 201, err)
}

func (s *service) reviewCandidates(ctx context.Context, id, revision string) (candidateReview, error) {
	var out candidateReview
	if err := s.requireResource(ctx, "releases:review", "change_set", id); err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	doc, planDigest, err := readCandidateDocument(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if revision != planDigest {
		return out, releaseFault{"The change set preview does not match"}
	}
	var active int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&active); err != nil {
		return out, err
	}
	if active != doc.Preview.ActiveVersion {
		return out, releaseFault{"The active configuration changed; preview again"}
	}
	// Review permission is independent of ownership and publication rights.
	// Existing APIs, including removals, require their own exact review grants;
	// a Bundle CREATE uses the target parent resources until the API exists.
	if doc.Bundle != nil {
		if _, err = recheckBundle(ctx, tx, doc.Bundle, id, active, "releases:review"); err != nil {
			return out, err
		}
	} else {
		var selections []apiSelection
		if err = tx.QueryRow(ctx, "SELECT selections FROM management.change_sets WHERE id=$1", id).Scan(&selections); err != nil {
			return out, err
		}
		for _, selection := range selections {
			if selection.SourceID != "" {
				err = authorizeVersionCreation(ctx, tx, "releases:review", selection)
			} else {
				err = requireLockedResource(ctx, tx, "releases:review", "api", selection.APIID)
			}
			if err != nil {
				return out, err
			}
		}
	}
	evidence, err := candidateEvidence(ctx, tx, id, doc)
	if err != nil {
		return out, err
	}
	out = candidateReview{ChangeSetID: id, ExpiresAt: doc.Preview.ExpiresAt}
	out.Revision, err = configDigest(struct {
		Plan            string
		Evidence        []string
		Compiler, Actor string
	}{planDigest, evidence, contract.CompilerDigest(), actor(ctx).ID})
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO management.change_set_reviews(change_set_id,digest,plan_digest,evidence_ids,actor_id,expires_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(digest) DO NOTHING RETURNING id::text`, id, out.Revision, planDigest, evidence, actor(ctx).ID, out.ExpiresAt).Scan(&out.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, "SELECT id::text FROM management.change_set_reviews WHERE digest=$1", out.Revision).Scan(&out.ID)
	}
	if err != nil {
		return out, err
	}
	if err = audit(ctx, tx, "change-set.reviewed", id+"/"+out.ID); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) verifyCandidateReview(ctx context.Context, tx pgx.Tx, id, planDigest, reviewDigest string, doc apiChangeDocument) error {
	var evidence []string
	var active bool
	var published bool
	err := tx.QueryRow(ctx, `SELECT r.evidence_ids,r.expires_at>now(),c.status='published'
 FROM management.change_set_reviews r JOIN management.change_sets c ON c.id=r.change_set_id
 WHERE r.change_set_id=$1 AND r.digest=$2 AND r.plan_digest=$3`, id, reviewDigest, planDigest).Scan(&evidence, &active, &published)
	if errors.Is(err, pgx.ErrNoRows) {
		return releaseFault{"A tested and reviewed change set is required"}
	}
	if err != nil {
		return err
	}
	if published {
		return nil
	}
	if !active {
		return releaseFault{"Review expired; preview and review again"}
	}
	current, err := candidateEvidence(ctx, tx, id, doc)
	if err != nil {
		return err
	}
	if !slices.Equal(evidence, current) {
		return releaseFault{"Sample evidence changed; review again"}
	}
	return nil
}
