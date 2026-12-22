package server

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const mockTTL = 10 * time.Minute
const mockMaxBytes = 256 << 10

type mockIssueInput struct {
	ReviewRevision string        `json:"review_revision"`
	Samples        []caseRequest `json:"samples"`
}

type mockCredential struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	Method    string    `json:"method"`
	ExpiresAt time.Time `json:"expires_at"`
}

type mockProgram struct {
	Method string           `json:"method"`
	Format string           `json:"format"`
	Steps  []sampleResponse `json:"steps"`
}

func (s *service) issueMock(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var input mockIssueInput
	if !decodeCase(w, r, &input, mockMaxBytes) {
		return
	}
	credential, err := s.createMock(r.Context(), id, input)
	s.writeBundleResult(w, r, credential, http.StatusCreated, err)
}

func (s *service) createMock(ctx context.Context, changeID string, input mockIssueInput) (mockCredential, error) {
	var output mockCredential
	if s.managementOrigin == "" || input.ReviewRevision == "" || len(input.Samples) == 0 || len(input.Samples) > 8 {
		return output, bundleInputError("Choose a reviewed set and one to eight approved samples")
	}
	if err := s.requireResource(ctx, "releases:review", "change_set", changeID); err != nil {
		return output, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return output, err
	}
	defer tx.Rollback(ctx)
	doc, digest, err := readCandidateDocument(ctx, tx, changeID)
	if err != nil {
		return output, err
	}
	var evidence []string
	err = tx.QueryRow(ctx, `
SELECT evidence_ids FROM management.change_set_reviews
WHERE change_set_id=$1 AND plan_digest=$2 AND digest=$3 AND expires_at>now()`,
		changeID, digest, input.ReviewRevision).Scan(&evidence)
	if errors.Is(err, pgx.ErrNoRows) {
		return output, releaseFault{"Select a current review for this exact change set"}
	}
	if err != nil {
		return output, err
	}
	if err = s.verifyCandidateReview(ctx, tx, changeID, digest, input.ReviewRevision, doc); err != nil {
		return output, err
	}
	apiID := input.Samples[0].APIID
	var route contract.Route
	var sourceAPI string
	for _, candidate := range doc.Preview.Candidates {
		if candidate.APIID == apiID {
			route = candidate.Definition
			sourceAPI = candidate.SourceAPI
			route.SchemaCatalog = doc.Snapshot.Schemas
			break
		}
	}
	if route.ID == "" {
		return output, bundleInputError("Choose a reviewed API from this change set")
	}
	if sourceAPI == "" {
		sourceAPI = route.ID
	}
	if err := requireLockedResource(ctx, tx, "apis:simulate", "api", sourceAPI); err != nil {
		return output, err
	}
	if route.PublicResponse.Format == "raw" || route.WebSocketPolicy != nil ||
		len(input.Samples) > 1 && (route.Task == nil || route.Task.Role != "status") {
		return output, bundleInputError("Mocks support JSON, SSE and NDJSON, with multiple samples allowed for task status")
	}
	program := mockProgram{Method: route.Method, Format: route.PublicResponse.Format}
	for _, request := range input.Samples {
		sample, err := s.resolveCase(ctx, request)
		if err != nil {
			return output, err
		}
		if sample.APIID != apiID || sample.ExpectedValidation != nil || sample.ExpectedService == nil {
			return output, bundleInputError("Every mock sample must be an approved response for the same API")
		}
		if len(sample.Fixture.Events) > 32 || sample.Fixture.Records != nil && len(*sample.Fixture.Records) > 32 {
			return output, bundleInputError("A mock stream supports at most 32 items")
		}
		sample.normalize()
		sampleDigest, err := sample.inputDigest()
		if err != nil {
			return output, err
		}
		var approved bool
		err = tx.QueryRow(ctx, `
SELECT EXISTS(SELECT 1 FROM management.test_evidence
 WHERE id=ANY($1::text[]::uuid[]) AND change_set_id IS NOT NULL AND api_id=$2 AND input_digest=$3
 AND passed AND asserted AND mode='simulate' AND compiler_digest=$4)`,
			evidence, apiID, sampleDigest, contract.CompilerDigest()).Scan(&approved)
		if err != nil {
			return output, err
		}
		if !approved {
			return output, releaseFault{"A mock sample does not match reviewed evidence"}
		}
		actual, err := executeCandidateSample(route, sample)
		if err != nil || actual == nil || actual.Validation != nil {
			return output, releaseFault{"A reviewed mock sample could not be reproduced"}
		}
		program.Steps = append(program.Steps, actual.Response)
	}
	data, err := json.Marshal(program)
	if err != nil {
		return output, err
	}
	if len(data) > mockMaxBytes {
		return output, bundleInputError("Projected mock samples exceed the size budget")
	}
	if err := tx.Commit(ctx); err != nil {
		return output, err
	}
	allowed, err := platform.Allow(ctx, s.Redis, "sonaops:mock:issue:"+actor(ctx).ID, 10, time.Minute)
	if err != nil {
		return output, err
	}
	if !allowed {
		return output, releaseFault{"Mock credential issuance limit exceeded"}
	}
	token := platform.Secret()
	key := mockKey(token)
	_, err = s.Redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, key, "program", data, "uses", 0)
		pipe.Expire(ctx, key, mockTTL)
		return nil
	})
	if err != nil {
		return output, err
	}
	return mockCredential{
		URL: s.managementOrigin + "/mock", Token: token, Method: program.Method, ExpiresAt: time.Now().Add(mockTTL),
	}, nil
}

func mockKey(token string) string {
	return "sonaops:mock:token:" + hex.EncodeToString(platform.Digest(token))
}

// Retrieve and advance the bounded sample sequence atomically across Server instances.
var mockNext = redis.NewScript(`
local program = redis.call("HGET", KEYS[1], "program")
if not program then return nil end
local uses = tonumber(redis.call("HGET", KEYS[1], "uses"))
if uses >= 100 then return {0, ""} end
redis.call("HINCRBY", KEYS[1], "uses", 1)
return {uses + 1, program}
`)

func (s *service) callMock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || len(token) != 43 || len(r.Header.Values("Authorization")) != 1 {
		platform.Problem(w, 401, "Supply a mock credential")
		return
	}
	if r.URL.RawQuery != "" {
		platform.Problem(w, 400, "Mock input is fixed by the reviewed samples")
		return
	}
	parts, err := mockNext.Run(r.Context(), s.Redis, []string{mockKey(token)}).Slice()
	if errors.Is(err, redis.Nil) {
		platform.Problem(w, 401, "Mock credential is invalid or expired")
		return
	}
	if err != nil || len(parts) != 2 {
		platform.Problem(w, 503, "Mock unavailable")
		return
	}
	step, _ := parts[0].(int64)
	if step == 0 {
		platform.Problem(w, 429, "Mock call limit reached")
		return
	}
	var program mockProgram
	raw, _ := parts[1].(string)
	if json.Unmarshal([]byte(raw), &program) != nil || len(program.Steps) == 0 {
		platform.Problem(w, 503, "Mock unavailable")
		return
	}
	if r.Method != program.Method {
		w.Header().Set("Allow", program.Method)
		platform.Problem(w, 405, "Use the reviewed operation method")
		return
	}
	writeMock(w, r, program.Format, program.Steps[min(int(step), len(program.Steps))-1])
}

func writeMock(w http.ResponseWriter, r *http.Request, format string, step sampleResponse) {
	w.Header().Set("X-Sonaops-Mock", "true")
	requestID := platform.UUID()
	w.Header().Set("X-Request-ID", requestID)
	if step.Status != 200 || format == "json" {
		platform.JSON(w, step.Status, contract.Envelope{
			Code: step.Code, Message: "Reviewed mock response",
			Data: step.Data, Timestamp: time.Now().UTC(), RequestID: requestID,
		})
		return
	}
	var body struct {
		Events []struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
			ID    string          `json:"id,omitempty"`
		} `json:"events"`
		Records []json.RawMessage `json:"records"`
	}
	if json.Unmarshal(step.Data, &body) != nil {
		platform.Problem(w, 503, "Mock unavailable")
		return
	}
	var chunks []string
	switch format {
	case "sse":
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		for _, event := range body.Events {
			frame := fmt.Sprintf("event: %s\ndata: %s\n\n", event.Event, event.Data)
			if event.ID != "" {
				frame = "id: " + event.ID + "\n" + frame
			}
			chunks = append(chunks, frame)
		}
	case "ndjson":
		w.Header().Set("Content-Type", contract.NDJSONMediaType)
		for _, record := range body.Records {
			chunks = append(chunks, string(record)+"\n")
		}
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	controller := http.NewResponseController(w)
	for index, chunk := range chunks {
		if index > 0 && !mockDelay(r.Context()) {
			return
		}
		_ = controller.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := w.Write([]byte(chunk)); err != nil || controller.Flush() != nil {
			return
		}
	}
}

func mockDelay(ctx context.Context) bool {
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *service) mountMock(r chi.Router) {
	r.With(s.managementHostOnly).HandleFunc("/mock", s.callMock)
}
