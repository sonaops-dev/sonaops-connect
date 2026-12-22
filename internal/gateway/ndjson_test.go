package gateway

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func ndjsonFixture(t *testing.T, completion string, emitError bool, handler http.HandlerFunc) *route {
	t.Helper()
	item := streamFixture(t, "finite", handler)
	item.spec.PublicResponse = contract.ResponseSpec{
		Mode: "records", Format: "ndjson", Status: 200,
		Schema: &contract.Schema{
			Type: "object", Required: []string{"kind", "message"},
			Properties: map[string]contract.Schema{"kind": {Type: "string"}, "message": {Type: "string"}},
		},
		Mapping: &contract.Projection{Properties: map[string]contract.Projection{
			"kind": {From: "type"}, "message": {From: "text"},
		}},
	}
	policy := item.spec.StreamPolicy
	policy.CompletionEvent, policy.FirstEventTimeoutMS, policy.HeartbeatIntervalMS = "", 0, 0
	policy.Completion, policy.EmitErrorRecord = completion, emitError
	if completion == "record" {
		policy.TerminalField, policy.TerminalValue = "kind", "done"
	}
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestNDJSONFlushesProjectedRecordsBeforeServiceCompletion(t *testing.T) {
	proceed := make(chan struct{})
	item := ndjsonFixture(t, "record", false, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != contract.NDJSONMediaType {
			t.Errorf("service Accept %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", contract.NDJSONMediaType)
		first := []byte(`{"type":"entry","text":"` + "🌊" + `","private":"hidden"}` + "\r\n")
		split := bytes.IndexByte(first, 0xf0) + 1
		w.Write(first[:split])
		w.(http.Flusher).Flush()
		w.Write(first[split:])
		w.(http.Flusher).Flush()
		select {
		case <-proceed:
			fmt.Fprintln(w, `{"type":"done","text":"完"}`)
		case <-r.Context().Done():
		}
	})
	marks := make(chan callRecord, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := callRecord{}
		item.sendStream(w, r, &record, contract.BuiltRequest{}, "trusted", nil)
		marks <- record
	}))
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	first, err := reader.ReadString('\n')
	if first != "{\"kind\":\"entry\",\"message\":\"🌊\"}\n" || err != nil {
		t.Fatalf("first record %q: %v", first, err)
	}
	close(proceed)
	last, err := io.ReadAll(reader)
	if string(last) != "{\"kind\":\"done\",\"message\":\"完\"}\n" || err != nil {
		t.Fatalf("terminal record %s: %v", last, err)
	}
	execution := <-marks
	if execution.status != 200 || execution.execution.reason != reasonCompleted || execution.events != 2 {
		t.Fatalf("stream outcome: %+v", execution)
	}
}

func TestNDJSONRejectsFramingAndTruncationWithTypedOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, input, completion string
		emitError               bool
		want                    executionReason
	}{
		{"clean eof", "{\"type\":\"entry\",\"text\":\"ok\"}\n", "eof", false, reasonCompleted},
		{"unterminated record", `{"type":"entry","text":"bad"}`, "eof", false, reasonInvalidResponse},
		{"malformed json", "{\n", "eof", true, reasonInvalidResponse},
		{"empty record", "\n", "eof", true, reasonInvalidResponse},
		{"invalid UTF-8", "\xff\n", "eof", true, reasonInvalidResponse},
		{"missing completion", "{\"type\":\"entry\",\"text\":\"partial\"}\n", "record", true, reasonStreamIncomplete},
		{"record limit", strings.Repeat("x", 4096) + "\n", "eof", true, reasonStreamBudget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := ndjsonFixture(t, tc.completion, tc.emitError, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contract.NDJSONMediaType)
				_, _ = io.WriteString(w, tc.input)
			})
			response := httptest.NewRecorder()
			record := callRecord{requestID: "fixture"}
			var aborted bool
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						if recovered != http.ErrAbortHandler {
							panic(recovered)
						}
						aborted = true
					}
				}()
				item.sendStream(response, httptest.NewRequest("GET", "/api/v1/events", nil), &record, contract.BuiltRequest{}, "trusted", nil)
			}()
			if record.execution.reason != tc.want || aborted != (tc.want != reasonCompleted && !tc.emitError) {
				t.Fatalf("unexpected result %+v, aborted=%v", record, aborted)
			}
			if tc.emitError && !strings.Contains(response.Body.String(), `"_stream_error"`) {
				t.Fatalf("missing explicit NDJSON error: %s", response.Body)
			}
			if record.execution.writeUnknown {
				t.Fatal("safe operations cannot have uncertain effects")
			}
		})
	}
}

func TestNDJSONParserReadsBoundedRecordsAndStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := make(chan sseUnit)
	source := strings.NewReader("true\nfalse\n")
	go readNDJSON(ctx, source, 64, 128, make(chan struct{}, 1), stream)
	first := <-stream
	if first.err != nil || string(first.event.data) != "true" {
		t.Fatalf("first record %+v", first)
	}
	cancel()
	select {
	case _, open := <-stream:
		if open {
			// The next unit can win the simultaneous ready-channel select.
			if _, open = <-stream; open {
				t.Fatal("reader continued after cancellation")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("record reader remained active")
	}

	fail := make(chan sseUnit, 1)
	readNDJSON(context.Background(), strings.NewReader(strings.Repeat("x", 10)), 64, 8, make(chan struct{}, 1), fail)
	if actual := <-fail; !errors.Is(actual.err, errStreamByteBudget) {
		t.Fatalf("missing input budget failure: %v", actual.err)
	}
}
