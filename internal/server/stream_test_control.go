package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

// testAPIStream forwards only public events produced by Gateway's test executor.
func (s *service) testAPIStream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var form draftTestForm
	if !decode(w, r, &form, 1<<20) {
		return
	}
	if form.Mode != "live" || !form.ConfirmLive || !canRunLiveTest(r) {
		platform.Problem(w, 403, "Live stream tests require confirmation and apis:test permission")
		return
	}
	if !validLiveTestTarget(form.UpstreamTarget) {
		platform.Problem(w, 400, "Select the applied or pending upstream configuration")
		return
	}
	if form.UpstreamStatus != 0 || len(form.UpstreamBody) > 0 || len(form.UpstreamEvents) > 0 || form.UpstreamRecords != nil || form.UpstreamRaw != nil {
		platform.Problem(w, 400, "Remove simulated response before live testing")
		return
	}
	draft, err := s.mcpDraftByID(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	draft.Route, err = s.schemaRoute(r.Context(), draft.Route)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err = validateDraft(draft.Route); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	upstream, testTarget, err := s.resolveTestUpstream(r.Context(), draft.Route, form.Mode, form.UpstreamTarget)
	var problem draftTestProblem
	if errors.As(err, &problem) {
		platform.Problem(w, problem.status, problem.message)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err = contract.ValidateRouteUpstream(draft.Route, upstream); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	if draft.StreamPolicy == nil {
		platform.Problem(w, 400, "Select a streaming API")
		return
	}
	input := gatewayDraftTest{Schemas: draft.SchemaCatalog, IdempotencyKey: form.IdempotencyKey, Mode: "live", Route: draft.Route, Upstream: upstream, ActorID: actor(r.Context()).ID, ClientIP: platform.RemoteIP(r), ConfirmLive: true,
		Input: draftTestInput{Raw: form.Raw, Path: form.Path, Query: form.Query, Headers: form.Headers, Body: form.Body}}
	if err = s.writeManagementAudit(r.Context(), "api.test.stream.live", id); err != nil {
		s.fail(w, r, err)
		return
	}
	body, err := json.Marshal(input)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(min(draft.StreamPolicy.MaxDurationMS, 120000))*time.Millisecond)
	defer cancel()
	go s.watchOperatorTest(ctx, r, id, upstream.ID, testTarget.Kind, cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.origin+"/internal/apis/test/stream", bytes.NewReader(body))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	request.Header.Set("Authorization", "Bearer "+s.controlKey)
	request.Header.Set("Content-Type", "application/json")
	client := *s.http
	client.Timeout = 0
	response, err := client.Do(request)
	if err != nil {
		platform.Problem(w, 503, "Gateway stream test is unavailable")
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		platform.Problem(w, response.StatusCode, "Gateway could not start the stream test")
		return
	}
	expectedMedia := "text/event-stream"
	if draft.PublicResponse.Format == "ndjson" {
		expectedMedia = contract.NDJSONMediaType
	}
	contentType := response.Header.Get("Content-Type")
	media, _, mediaErr := mime.ParseMediaType(contentType)
	if mediaErr != nil || media != expectedMedia {
		platform.Problem(w, 502, "Gateway returned an invalid stream")
		return
	}
	control := http.NewResponseController(w)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Request-ID", response.Header.Get("X-Request-ID"))
	w.Header().Set("X-Sonaops-Test-Upstream-Target", testTarget.Kind)
	w.Header().Set("X-Sonaops-Test-Upstream-Digest", testTarget.Digest)
	w.Header().Set("X-Sonaops-Test-Upstream-Revision", testTarget.Revision)
	w.Header().Set("X-Sonaops-Test-Upstream-Draft-Generation", strconv.FormatInt(testTarget.DraftGeneration, 10))
	_ = control.SetWriteDeadline(time.Now().Add(15 * time.Second))
	w.WriteHeader(200)
	if control.Flush() != nil {
		return
	}
	buffer := make([]byte, 8192)
	var total int64
	hasher := sha256.New()
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			total += int64(n)
			_, _ = hasher.Write(buffer[:n])
			if total > 8<<20 {
				panic(http.ErrAbortHandler)
			}
			if control.SetWriteDeadline(time.Now().Add(15*time.Second)) != nil {
				return
			}
			if _, err = w.Write(buffer[:n]); err != nil {
				return
			}
			if control.Flush() != nil {
				return
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				panic(http.ErrAbortHandler)
			}
			passed := response.Trailer.Get("X-Sonaops-Test-Passed") == "true"
			code := "TEST_FAILED"
			status := 502
			if passed {
				code = "OK"
				status = 200
			}
			outcome, _ := json.Marshal(map[string]any{"status": status, "code": code, "stream_digest": "sha256:" + hex.EncodeToString(hasher.Sum(nil)), "outcome": response.Trailer.Get("X-Sonaops-Test-Outcome")})
			result := draftTestResult{Target: testTarget, Mode: "live", RequestID: response.Header.Get("X-Request-ID"), Response: rawJSON(outcome), PolicyDigest: response.Header.Get("X-Sonaops-Test-Policy-Digest")}
			_, _ = s.recordTestEvidence(ctx, draft.Route, form, result)
			return
		}
	}
}

func (s *service) mcpDraftByID(ctx context.Context, id string) (api, error) {
	rows, err := s.DB.Query(ctx, draftRows+" WHERE a.id=$1", id)
	if err != nil {
		return api{}, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return api{}, err
	}
	if len(drafts) != 1 {
		return api{}, pgx.ErrNoRows
	}
	return drafts[0], nil
}

func rawJSON(data []byte) *json.RawMessage { value := json.RawMessage(data); return &value }
