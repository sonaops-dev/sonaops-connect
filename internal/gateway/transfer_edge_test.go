package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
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
				budget:     byteBudget{remaining: 1024, exceeded: errUploadLimit, transfer: state},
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
	item.spec.RequestMode = "passthrough"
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

func TestRawToSSETimingStartsEachPhaseIndependently(t *testing.T) {
	for _, test := range []struct {
		name                      string
		headerDelay, eventDelay   time.Duration
		lifetime, expiry          time.Duration
		status                    int
		reason                    executionReason
		writeUnknown              bool
		firstEventAfterSlowUpload bool
	}{
		{name: "upload and headers do not spend first event budget", headerDelay: 40 * time.Millisecond, eventDelay: 30 * time.Millisecond, status: 200, reason: reasonCompleted, firstEventAfterSlowUpload: true},
		{name: "response headers have a separate deadline", headerDelay: time.Second, status: 504, reason: reasonUpstreamTimeout, writeUnknown: true},
		{name: "heartbeats do not satisfy first event deadline", eventDelay: time.Second, status: 200, reason: reasonFirstEvent, writeUnknown: true},
		{name: "total lifetime still spans upload and streaming", eventDelay: time.Second, lifetime: 310 * time.Millisecond, status: 200, reason: reasonLifetime, writeUnknown: true},
		{name: "token can expire before the first event", eventDelay: time.Second, expiry: 310 * time.Millisecond, status: 200, reason: reasonExpired, writeUnknown: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			wait := func(ctx context.Context, duration time.Duration) bool {
				select {
				case <-ctx.Done():
					return false
				case <-time.After(duration):
					return true
				}
			}
			item := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != "xxxxx" {
					t.Errorf("upload = %q, %v", body, err)
					return
				}
				if !wait(r.Context(), test.headerDelay) {
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, ": alive\n\n")
				w.(http.Flusher).Flush()
				if wait(r.Context(), test.eventDelay) {
					_, _ = io.WriteString(w, "event: finish\ndata: {\"content\":\"complete\"}\n\n")
				}
			})
			item.spec.Method, item.spec.UpstreamMethod = "POST", "POST"
			item.spec.TimeoutMS = 150
			item.spec.StreamPolicy.FirstEventTimeoutMS = 200
			raw := contract.RequestSpec{Format: "raw", BodyRequired: true, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 100}}
			item.spec.RequestMode = "passthrough"
			item.spec.PublicRequest, item.spec.UpstreamRequest = raw, raw
			item.spec.TransferPolicy = &contract.TransferPolicy{MaxDurationMS: 2000, IdleTimeoutMS: 250, WriteTimeoutMS: 1000}
			if test.lifetime > 0 {
				item.spec.TransferPolicy.MaxDurationMS = int(test.lifetime.Milliseconds())
			}
			var err error
			item.plan, err = contract.Compile(item.spec)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest("POST", "/", &delayedUpload{remaining: 5})
			request.ContentLength = -1
			request.Header.Set("Content-Type", "application/pdf")
			if test.expiry > 0 {
				ctx, stop := context.WithTimeoutCause(request.Context(), test.expiry, errStreamTokenExpired)
				defer stop()
				request = request.WithContext(ctx)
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
			if err := requireRawByte(request, item, mapped); err != nil {
				t.Fatal(err)
			}
			var record callRecord
			item.sendStream(response, request, &record, mapped, "trusted", nil)
			record.settle()
			if response.Code != test.status || record.execution.reason != test.reason || record.execution.writeUnknown != test.writeUnknown {
				t.Fatalf("HTTP %d, code %s, execution %+v, body %q", response.Code, record.code, record.execution, response.Body.String())
			}
			if test.firstEventAfterSlowUpload && record.firstEventMS < 250 {
				t.Fatalf("end-to-end first event timing = %d ms", record.firstEventMS)
			}
		})
	}
}

func TestRawWriteConfirmationUsesUpstreamContractBeforeDeliveryLimits(t *testing.T) {
	for _, test := range []struct {
		name     string
		declared string
		payload  string
		truncate bool
		limit    int64
		status   int
		reason   executionReason
		health   circuitObservation
		unknown  bool
	}{
		{"declared length violates contract", "15", strings.Repeat("x", 15), false, 8, 504, reasonResponseLimit, circuitFailure, true},
		{"valid headers exceed remaining governance", "6", strings.Repeat("x", 6), false, 8, 413, reasonTransferBudget, circuitIgnore, false},
		{"chunked response truncated after confirmation", "", "data", true, 32, 200, reasonUpstreamTransport, circuitFailure, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int64
			item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/pdf")
				if test.declared != "" {
					w.Header().Set("Content-Length", test.declared)
				}
				_, _ = io.WriteString(w, test.payload)
				if test.truncate {
					w.(http.Flusher).Flush()
					time.Sleep(30 * time.Millisecond)
					panic(http.ErrAbortHandler)
				}
			}, true)
			item.spec.PublicResponse.Raw.MaxBytes = 10
			item.governance.MaxStreamBytes = test.limit
			var err error
			item.plan, err = contract.Compile(item.spec)
			if err != nil {
				t.Fatal(err)
			}
			response, record := runRawRegression(t, item, "test", true)
			if response.Code != test.status || record.execution.reason != test.reason ||
				record.execution.upstream != test.health || record.execution.writeUnknown != test.unknown {
				t.Fatalf("HTTP %d, code %s, execution %+v, body %q", response.Code, record.code, record.execution, response.Body.String())
			}
			if test.unknown && record.code != "OUTCOME_UNKNOWN" {
				t.Fatalf("uncertain result code = %q", record.code)
			}
			if test.truncate && response.Body.String() != test.payload {
				t.Fatalf("downstream received %q", response.Body.String())
			}
			if calls.Load() != 1 {
				t.Fatalf("upstream called %d times", calls.Load())
			}
		})
	}
}

type boundedTestSource struct {
	length int
	chunk  func() int
}

func (r *boundedTestSource) Read(p []byte) (int, error) {
	if r.length == 0 {
		return 0, io.EOF
	}
	n := min(len(p), r.length, r.chunk())
	r.length -= n
	clear(p[:n])
	return n, nil
}

func TestTransferByteBudgetSelectsFirstBoundaryForAnyChunking(t *testing.T) {
	for _, localError := range []error{errUploadLimit, errUpstreamResponseLimit, errStreamByteBudget} {
		for _, test := range []struct {
			local, shared int64
			length        int
			overflow      bool
		}{
			{100, 50, 150, true}, {50, 100, 150, true}, {50, 50, 150, true},
			{100, 50, 50, false}, {50, 100, 50, false}, {50, 50, 50, false},
		} {
			for _, seed := range []int64{0, 1, 2, 3, 4} {
				name := fmt.Sprintf("%v/local-%d/shared-%d/length-%d/seed-%d", localError, test.local, test.shared, test.length, seed)
				t.Run(name, func(t *testing.T) {
					rng := rand.New(rand.NewSource(seed))
					source := &boundedTestSource{length: test.length, chunk: func() int { return 1 + rng.Intn(67) }}
					if seed == 0 {
						source.chunk = func() int { return test.length }
					}
					const uploaded int64 = 4
					state := &transferState{maxBytes: uploaded + test.shared}
					state.bytes.Store(uploaded)
					budget := byteBudget{remaining: test.local, exceeded: localError, transfer: state}
					want := io.EOF
					if test.overflow {
						want = localError
						if test.shared < test.local {
							want = errRawTooLarge
						}
					}
					var result int64
					for {
						n, err := budget.read(source, make([]byte, test.length))
						result += int64(n)
						if err != nil {
							if !errors.Is(err, want) {
								t.Fatalf("returned %v, want %v", err, want)
							}
							break
						}
					}
					delivered := min(test.local, test.shared, int64(test.length))
					unread := test.length - int(delivered)
					if test.overflow {
						unread--
					}
					if result != delivered || state.bytes.Load() != uploaded+delivered || source.length != unread {
						t.Fatalf("delivered=%d, charged=%d, unread=%d", result, state.bytes.Load()-uploaded, source.length)
					}
				})
			}
		}
	}
}
