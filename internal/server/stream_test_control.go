package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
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
	if form.UpstreamStatus != 0 || len(form.UpstreamBody) > 0 {
		platform.Problem(w, 400, "Remove simulated response before live testing")
		return
	}
	draft, err := s.mcpDraftByID(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err = validateDraft(draft.Route); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	upstream, err := s.testUpstreamRevision(r.Context(), draft.Route)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if draft.StreamPolicy == nil {
		platform.Problem(w, 400, "Select an SSE API")
		return
	}
	input := gatewayDraftTest{Mode: "live", Route: draft.Route, Upstream: upstream, ActorID: actor(r.Context()).ID, ClientIP: platform.RemoteIP(r), ConfirmLive: true,
		Input: draftTestInput{Path: form.Path, Query: form.Query, Headers: form.Headers, Body: form.Body}}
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
	if response.Header.Get("Content-Type") != "text/event-stream" && response.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" {
		platform.Problem(w, 502, "Gateway returned an invalid stream")
		return
	}
	control := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Request-ID", response.Header.Get("X-Request-ID"))
	_ = control.SetWriteDeadline(time.Now().Add(15 * time.Second))
	w.WriteHeader(200)
	if control.Flush() != nil {
		return
	}
	buffer := make([]byte, 8192)
	var total int64
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			total += int64(n)
			if total > 8<<20 {
				return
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
				return
			}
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
