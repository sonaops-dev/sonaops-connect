package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func runRawRegression(t *testing.T, item *route, body string, unknown bool) (*httptest.ResponseRecorder, callRecord) {
	t.Helper()
	request := httptest.NewRequest("POST", "/api/files", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/pdf")
	if unknown {
		request.ContentLength = -1
	}
	response := httptest.NewRecorder()
	input, invalid := readAPIRequest(response, request, nil, item)
	if invalid != nil {
		t.Fatal(invalid)
	}
	mapped, err := item.plan.Build(input, contract.Invocation{})
	if err != nil {
		t.Fatal(err)
	}
	request, finish := beginTransfer(response, request, item, &mapped, nil, nil)
	defer finish()
	record := callRecord{}
	item.execution = &record.execution
	func() {
		defer func() {
			if failure := recover(); failure != nil && failure != http.ErrAbortHandler {
				panic(failure)
			}
		}()
		item.sendTransfer(response, request, &record, mapped, "trusted")
	}()
	return response, record
}

func TestR05R06KnownDownloadFitsRemainingSharedBudgetBeforeCommit(t *testing.T) {
	for _, upload := range []bool{false, true} {
		for _, delta := range []int64{-1, 0, 1} {
			t.Run(fmt.Sprintf("upload-%t/limit-delta-%d", upload, delta), func(t *testing.T) {
				item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					w.Header().Set("Content-Type", "application/pdf")
					w.Header().Set("Content-Length", "10")
					_, _ = w.Write([]byte("0123456789"))
				}, true)
				body := "abcd"
				if !upload {
					body = ""
					item.spec.PublicRequest = contract.RequestSpec{Format: "none"}
					item.spec.UpstreamRequest = contract.RequestSpec{Format: "none"}
					var err error
					item.plan, err = contract.Compile(item.spec)
					if err != nil {
						t.Fatal(err)
					}
				}
				item.spec.PublicResponse.Raw.MaxBytes = 10
				item.plan, _ = contract.Compile(item.spec)
				item.governance.MaxStreamBytes = int64(len(body)) + 10 + delta
				response, record := runRawRegression(t, item, body, false)
				if delta < 0 {
					if response.Code != 413 || response.Header().Get("Content-Type") == "application/pdf" || bytes.Contains(response.Body.Bytes(), []byte("0123456789")) {
						t.Fatalf("oversized success committed: %d %s", response.Code, response.Body)
					}
					if record.execution.outcome != "resource_limit" || record.execution.upstream != circuitIgnore {
						t.Fatal(record.execution)
					}
				} else if response.Code != 200 || response.Body.String() != "0123456789" || record.code != "OK" {
					t.Fatal(response.Code, response.Body, record)
				}
			})
		}
	}
}

func TestR07UnknownLengthRequiredBodyIsProbedAndChargedOnce(t *testing.T) {
	var received string
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received = string(body)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("ok"))
	}, true)
	empty := httptest.NewRequest("POST", "/api/files", io.NopCloser(strings.NewReader("")))
	empty.ContentLength = -1
	empty.Header.Set("Content-Type", "application/pdf")
	if _, invalid := readAPIRequest(httptest.NewRecorder(), empty, nil, item); invalid == nil || invalid.status != 400 {
		t.Fatal("empty chunked body accepted", invalid)
	}
	item.governance.MaxStreamBytes = 5
	response, record := runRawRegression(t, item, "abc", true)
	if response.Code != 200 || received != "abc" || response.Body.String() != "ok" || record.execution.outcome != "success" {
		t.Fatal(response.Code, received, response.Body, record)
	}
}

func TestR07RequiredBodyProbeHonorsIdleAndCancellation(t *testing.T) {
	for _, clientCancel := range []bool{false, true} {
		item := rawTarget(t, func(http.ResponseWriter, *http.Request) { t.Error("unreadable upload reached upstream") }, true)
		item.spec.TransferPolicy.IdleTimeoutMS = 100
		item.plan, _ = contract.Compile(item.spec)
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		request := httptest.NewRequest("POST", "/api/files", reader)
		request.ContentLength = -1
		request.Header.Set("Content-Type", "application/pdf")
		ctx, cancel := context.WithCancel(request.Context())
		defer cancel()
		request = request.WithContext(ctx)
		if clientCancel {
			time.AfterFunc(10*time.Millisecond, cancel)
		}
		started := time.Now()
		_, invalid := readAPIRequest(httptest.NewRecorder(), request, nil, item)
		want := 408
		if clientCancel {
			want = 499
		}
		if invalid == nil || invalid.status != want || time.Since(started) > time.Second {
			t.Fatal(invalid, time.Since(started))
		}
	}
}

func TestR08RawNegotiationFiltersBeforeUpstreamAndRechecksActualMedia(t *testing.T) {
	var calls int
	var accept string
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		accept = r.Header.Get("Accept")
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("pdf"))
	}, true)
	item.spec.PublicResponse.Raw.MediaTypes = []string{"application/pdf", "image/png"}
	item.plan, _ = contract.Compile(item.spec)
	for _, header := range []string{"application/pdf;q=0,image/png;q=0", "application/pdf;q=0,image/png;q=0.8,*/*;q=1"} {
		r := httptest.NewRequest("POST", "/api/files", strings.NewReader("x"))
		r.Header.Set("Content-Type", "application/pdf")
		r.Header.Set("Accept", header)
		response := httptest.NewRecorder()
		input, _ := readAPIRequest(response, r, nil, item)
		mapped, _ := item.plan.Build(input, contract.Invocation{})
		r, finish := beginTransfer(response, r, item, &mapped, nil, nil)
		item.sendTransfer(response, r, &callRecord{}, mapped, "trusted")
		finish()
		if response.Code != 406 {
			t.Fatal("unacceptable media exposed", response.Code)
		}
	}
	if calls != 1 || accept != "image/png" {
		t.Fatal("unfiltered negotiation", calls, accept)
	}
}

func TestR09IgnoredCircuitObservationsPreserveFailuresAndReleaseProbe(t *testing.T) {
	now := time.Now()
	c := circuit{threshold: 2, cooldown: time.Second}
	epoch, _ := c.allow(now)
	c.record(epoch, now, circuitFailure)
	for range 10 {
		epoch, ok := c.allow(now)
		if !ok {
			t.Fatal("ignored request opened circuit")
		}
		c.record(epoch, now, circuitIgnore)
	}
	if c.failures != 1 {
		t.Fatal("ignored observation healed upstream", c.failures)
	}
	epoch, _ = c.allow(now)
	c.record(epoch, now, circuitFailure)
	later := now.Add(time.Second)
	epoch, ok := c.allow(later)
	if !ok {
		t.Fatal("probe denied")
	}
	c.record(epoch, later, circuitIgnore)
	if c.failures != 2 || c.openUntil.IsZero() {
		t.Fatal("cancelled probe healed circuit")
	}
	epoch, ok = c.allow(later)
	if !ok {
		t.Fatal("cancelled probe leaked admission")
	}
	c.record(epoch, later, circuitSuccess)
	if c.failures != 0 || !c.openUntil.IsZero() {
		t.Fatal("healthy probe did not recover")
	}
}

func TestR09R10R11TransportCausesAgreeAcrossExecutionAndMetrics(t *testing.T) {
	for _, test := range []struct {
		cause       error
		outcome     string
		observation circuitObservation
	}{
		{context.Canceled, "cancelled", circuitIgnore},
		{errTransferAuthorizationLost, "revoked", circuitIgnore},
		{errStreamTokenExpired, "expired", circuitIgnore},
		{errRawTooLarge, "resource_limit", circuitIgnore},
		{errLiveDependency, "dependency_failure", circuitIgnore},
		{errTransferIdle, "upstream_failure", circuitFailure},
	} {
		execution := classifyExecution("OK", 200, circuitSuccess, test.cause)
		if execution.outcome != test.outcome || execution.upstream != test.observation {
			t.Fatal(execution)
		}
		record := callRecord{format: "raw", status: 200, code: "OK", execution: execution}
		var metrics requestMetrics
		metrics.observe(record, time.Millisecond, 3)
		var text bytes.Buffer
		metrics.write(&text)
		expected := fmt.Sprintf(`sonaops_gateway_execution_outcomes_total{format="raw",outcome=%q} 1`, test.outcome)
		if !strings.Contains(text.String(), expected) || requestFailure(record) == 0 {
			t.Fatal("committed 200 concealed terminal failure", expected)
		}
	}
}

func TestR10R11RawTerminationPreservesAuthorizationAndDependencyCause(t *testing.T) {
	for _, cause := range []error{errTransferAuthorizationLost, errLiveDependency, errStreamTokenExpired} {
		ctx, cancel := context.WithCancelCause(context.Background())
		updates := make(chan struct{}, 1)
		item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("first"))
			w.(http.Flusher).Flush()
			updates <- struct{}{}
			<-r.Context().Done()
		}, true)
		r := httptest.NewRequest("POST", "/api/files", strings.NewReader("x")).WithContext(ctx)
		r.Header.Set("Content-Type", "application/pdf")
		response := httptest.NewRecorder()
		input, _ := readAPIRequest(response, r, nil, item)
		mapped, _ := item.plan.Build(input, contract.Invocation{})
		r, finish := beginTransfer(response, r, item, &mapped, func(context.Context) error { return cause }, updates)
		record := callRecord{}
		item.execution = &record.execution
		func() {
			defer func() {
				if v := recover(); v != nil && v != http.ErrAbortHandler {
					panic(v)
				}
			}()
			item.sendTransfer(response, r, &record, mapped, "trusted")
		}()
		finish()
		cancel(nil)
		expected := classifyExecution(record.code, 200, circuitSuccess, cause)
		if record.execution != expected || record.code == "OK" {
			t.Fatal(record, expected)
		}
	}
}

func TestR04TaskStreamRejectsIdentityChangeWithoutExposingPayload(t *testing.T) {
	item := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: progress\ndata: {\"task_id\":\"requested\",\"state\":\"running\"}\n\nevent: done\ndata: {\"task_id\":\"other-private-id\",\"state\":\"succeeded\"}\n\n")
	})
	states := []json.RawMessage{}
	for _, state := range contract.TaskStates {
		states = append(states, json.RawMessage(strconvQuote(state)))
	}
	schema := contract.Schema{Type: "object", Properties: map[string]contract.Schema{"task_id": {Type: "string"}, "state": {Type: "string", Enum: states}}, Required: []string{"task_id", "state"}}
	projection := contract.Projection{Properties: map[string]contract.Projection{"task_id": {From: "task_id"}, "state": {From: "state"}}}
	item.spec.Task = &contract.TaskOperation{Family: "jobs", Role: "events", BasePath: "/api/jobs", RetryAfterSeconds: 2}
	item.spec.Path = "/api/jobs/{id}/events"
	item.spec.PublicRequest.Path = map[string]contract.Parameter{"id": {Schema: contract.Schema{Type: "string"}, Required: true}}
	item.spec.PublicResponse.Events = map[string]contract.EventSpec{"progress": {From: "progress", Schema: schema, Mapping: projection}, "done": {From: "done", Schema: schema, Mapping: projection}}
	item.spec.StreamPolicy.ErrorEvent = "stream_error"
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	record := callRecord{}
	item.sendStream(response, httptest.NewRequest("GET", "/api/jobs/requested/events", nil), &record, contract.BuiltRequest{PublicPath: map[string]string{"id": "requested"}}, "trusted", nil)
	if record.code != "UPSTREAM_RESPONSE_INVALID" || record.events != 1 || strings.Contains(response.Body.String(), "other-private-id") || !strings.Contains(response.Body.String(), "event: stream_error") {
		t.Fatal(record, response.Body)
	}
}
func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestR09ActualCancelledJSONRequestsDoNotHealCircuit(t *testing.T) {
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, false)
	item.upstream.breaker.threshold = 3
	item.upstream.breaker.failures = 1
	for range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		cancel()
		result := item.send(ctx, contract.BuiltRequest{}, "cancelled", "trusted")
		if result.Code != "CLIENT_CANCELLED" {
			t.Fatal(result)
		}
	}
	if item.upstream.breaker.failures != 1 {
		t.Fatal("client cancel altered failures", item.upstream.breaker.failures)
	}
}

func TestR06EarlyResponseWaitsForUploadAccounting(t *testing.T) {
	for _, budget := range []int64{9, 10} {
		item := rawTarget(t, func(http.ResponseWriter, *http.Request) { t.Error("fixture transport bypassed") }, true)
		item.governance.MaxStreamBytes = budget
		reader, writer := io.Pipe()
		item.upstream.http = &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			go func() { _, _ = io.Copy(io.Discard, req.Body); _ = req.Body.Close() }()
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/pdf"}}, ContentLength: 4, Body: io.NopCloser(strings.NewReader("done"))}, nil
		})}
		request := httptest.NewRequest("POST", "/api/files", reader)
		request.ContentLength = 6
		request.Header.Set("Content-Type", "application/pdf")
		response := httptest.NewRecorder()
		input, invalid := readAPIRequest(response, request, nil, item)
		if invalid != nil {
			t.Fatal(invalid)
		}
		mapped, err := item.plan.Build(input, contract.Invocation{})
		if err != nil {
			t.Fatal(err)
		}
		request, finish := beginTransfer(response, request, item, &mapped, nil, nil)
		time.AfterFunc(30*time.Millisecond, func() { _, _ = writer.Write([]byte("upload")); _ = writer.Close() })
		start := time.Now()
		item.sendTransfer(response, request, &callRecord{}, mapped, "trusted")
		finish()
		_ = reader.Close()
		want := 200
		if budget == 9 {
			want = 413
		}
		if response.Code != want || time.Since(start) < 25*time.Millisecond {
			t.Fatal("early response bypassed upload accounting", response.Code, time.Since(start))
		}
	}
}

func TestEarlyResponseCannotConcealIncompleteUpload(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) { t.Error("fixture transport bypassed") }, true)
	item.upstream.http = &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		_ = req.Body.Close()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/pdf"}}, ContentLength: 4, Body: io.NopCloser(strings.NewReader("done"))}, nil
	})}
	response, record := runRawRegression(t, item, "upload", false)
	if response.Code != 502 || record.code != "UPLOAD_INCOMPLETE" || strings.Contains(response.Body.String(), "done") {
		t.Fatal(response.Code, record, response.Body)
	}
}

func TestR09RepeatedActiveStreamCancellationPreservesCircuitHistory(t *testing.T) {
	item := streamFixture(t, "subscription", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	item.upstream.breaker.threshold = 3
	item.upstream.breaker.failures = 1
	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		timer := time.AfterFunc(30*time.Millisecond, cancel)
		record := callRecord{}
		item.sendStream(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/events", nil).WithContext(ctx), &record, contract.BuiltRequest{}, "trusted", nil)
		timer.Stop()
		cancel()
		if record.code != "CLIENT_CANCELLED" || item.upstream.breaker.failures != 1 || !item.upstream.breaker.openUntil.IsZero() {
			t.Fatal(record, item.upstream.breaker.failures)
		}
	}
}

func TestR07BodyProbeDistinguishesTotalLifetimeFromIdleTimeout(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) { t.Error("unreadable upload reached upstream") }, true)
	item.governance.MaxStreamDurationMS = 100
	item.spec.TransferPolicy.IdleTimeoutMS = 1000
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	request := httptest.NewRequest("POST", "/api/files", reader)
	request.ContentLength = -1
	request.Header.Set("Content-Type", "application/pdf")
	_, invalid := readAPIRequest(httptest.NewRecorder(), request, nil, item)
	if invalid == nil || invalid.status != 504 || invalid.code != "TRANSFER_LIFETIME_EXCEEDED" {
		t.Fatal(invalid)
	}
}

func TestR07SlowChunkedBodyReturnsBoundedHTTPTimeout(t *testing.T) {
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = io.WriteString(w, "done")
	}, true)
	item.spec.TransferPolicy.IdleTimeoutMS = 100
	item.plan, _ = contract.Compile(item.spec)
	terminal := make(chan callRecord, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		incoming := r.Context()
		writer := &metricResponseWriter{ResponseWriter: w}
		record := callRecord{}
		defer func() { record.finish(incoming, writer); terminal <- record }()
		input, invalid := readAPIRequest(writer, r, nil, item)
		if invalid != nil {
			respondInputError(writer, &record, invalid)
			return
		}
		mapped, err := item.plan.Build(input, contract.Invocation{})
		if err != nil {
			respondInputError(writer, &record, mappingError(err))
			return
		}
		request, finish := beginTransfer(writer, r, item, &mapped, nil, nil)
		defer finish()
		item.execution = &record.execution
		item.sendTransfer(writer, request, &record, mapped, "trusted")
	}))
	defer server.Close()
	for _, chunk := range []string{"", "1\r\nx\r\n"} {
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = fmt.Fprint(conn, "POST /api/files HTTP/1.1\r\nHost: fixture\r\nContent-Type: application/pdf\r\nTransfer-Encoding: chunked\r\n\r\n"+chunk)
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			conn.Close()
			t.Fatal("body timeout did not return a bounded response", err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		conn.Close()
		record := <-terminal
		if response.StatusCode != 408 || !bytes.Contains(body, []byte("UPLOAD_IDLE_TIMEOUT")) || record.execution.outcome != "resource_limit" || record.execution.upstream != circuitIgnore {
			t.Fatal(response.StatusCode, string(body), record)
		}
	}
}

func TestSSEInputByteBudgetDoesNotDamageUpstreamHealth(t *testing.T) {
	item := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Repeat(": alive\n\n", 1000))
	})
	item.governance.MaxStreamBytes = 4096
	item.upstream.breaker.threshold = 3
	item.upstream.breaker.failures = 1
	record := callRecord{}
	item.execution = &record.execution
	item.sendStream(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/events", nil), &record, contract.BuiltRequest{}, "trusted", nil)
	if record.code != "STREAM_BUDGET_EXCEEDED" || record.execution.outcome != "resource_limit" || item.upstream.breaker.failures != 1 {
		t.Fatal(record, item.upstream.breaker.failures)
	}
}
