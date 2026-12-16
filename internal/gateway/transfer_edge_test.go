package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type terminalEventDisconnect struct {
	*httptest.ResponseRecorder
	attempted bool
}

func (w *terminalEventDisconnect) Write(p []byte) (int, error) {
	if bytes.HasPrefix(p, []byte("event: done\n")) {
		w.attempted = true
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(p)
}

func TestFiniteWriteResultConfirmedBeforeTerminalEventDelivery(t *testing.T) {
	item := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("upstream method = %q", r.Method)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: finish\ndata: {\"content\":\"complete\"}\n\n")
	})
	item.spec.Method, item.spec.UpstreamMethod = http.MethodPost, http.MethodPost
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	downstream := &terminalEventDisconnect{ResponseRecorder: httptest.NewRecorder()}
	writer := &metricResponseWriter{ResponseWriter: downstream}
	var record callRecord
	item.sendStream(writer, request, &record, contract.BuiltRequest{}, "credential", nil)
	record.finish(request.Context(), writer)
	if !downstream.attempted || !record.streamHandshake || record.execution.reason != reasonDisconnected ||
		record.execution.upstream != circuitIgnore || record.execution.writeUnknown {
		t.Fatalf("a confirmed upstream result was lost when downstream delivery failed: %+v", record)
	}
}

// Simulate a socket deadline that fires before the context timer and whose read
// cancellation reaches the HTTP request context first.
type pendingDeadlineContext struct {
	context.Context
	deadline time.Time
}

func (ctx pendingDeadlineContext) Deadline() (time.Time, bool) { return ctx.deadline, true }

type socketDeadlineBody struct{ cancel context.CancelFunc }

func (b socketDeadlineBody) Read([]byte) (int, error) {
	b.cancel()
	return 0, os.ErrDeadlineExceeded
}

func (socketDeadlineBody) Close() error { return nil }

func TestRawUploadPreservesCauseWhenSocketDeadlineWins(t *testing.T) {
	for _, test := range []struct {
		name         string
		lifetimeLead time.Duration
		want         error
	}{
		{"token expires first", time.Second, errStreamTokenExpired},
		{"transfer lifetime expires first", 0, errTransferLifetime},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent, cancelParent := context.WithCancel(context.Background())
			defer cancelParent()
			deadline := time.Now().Add(-time.Millisecond)
			ctx, cancel := context.WithCancelCause(pendingDeadlineContext{parent, deadline})
			defer cancel(nil)
			state := &transferState{cancel: cancel, maxBytes: 1024}
			reader := &rawUploadReader{
				ReadCloser: socketDeadlineBody{cancelParent},
				ctx:        context.WithValue(ctx, transferContextKey{}, state),
				controller: http.NewResponseController(httptest.NewRecorder()),
				state:      state,
				idle:       time.Second,
				lifetime:   deadline.Add(test.lifetimeLead),
				limit:      1024,
				length:     -1,
				done:       make(chan struct{}),
			}
			var buf [8]byte
			if n, err := reader.Read(buf[:]); n != 0 || !errors.Is(err, test.want) {
				t.Fatalf("socket timeout returned %d, %v, want %v", n, err, test.want)
			}
			if cause := executionCause(reader.ctx); !errors.Is(cause, test.want) {
				t.Fatalf("execution cause = %v, want %v", cause, test.want)
			}
		})
	}
}

func TestRawToSSEErrorMappingSharesTransferBudget(t *testing.T) {
	item := streamFixture(t, "finite", func(w http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"reason":"conflict"}`)
	})
	item.spec.Method, item.spec.UpstreamMethod = "POST", "POST"
	raw := contract.RequestSpec{
		Format: "raw", BodyRequired: true,
		Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 65536},
	}
	item.spec.PublicRequest, item.spec.UpstreamRequest = raw, raw
	item.spec.TransferPolicy = &contract.TransferPolicy{MaxDurationMS: 10000, IdleTimeoutMS: 1000, WriteTimeoutMS: 1000}
	item.spec.Outcome.Errors = []contract.ErrorRule{{
		UpstreamStatus: 409,
		Business:       &contract.Predicate{Path: "reason", Equals: []byte(`"conflict"`)},
		Status:         409,
		Code:           "BUSINESS_CONFLICT",
		Message:        "Conflict",
	}}
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	item.governance.MaxStreamBytes = 8
	request := httptest.NewRequest("POST", "/", strings.NewReader("upload"))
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
	defer finish()
	record := callRecord{}
	item.sendStream(response, request, &record, mapped, "trusted", nil)
	record.settle()
	if response.Code != 504 || record.code != "OUTCOME_UNKNOWN" || !record.execution.writeUnknown ||
		record.execution.reason != reasonTransferBudget || record.execution.upstream != circuitIgnore {
		t.Fatal(response.Code, record, response.Body)
	}
}
