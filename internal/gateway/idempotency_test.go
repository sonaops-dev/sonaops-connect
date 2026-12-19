package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDurableRequestDigestExcludesCredentialsAndOrder(t *testing.T) {
	item := streamFixture(t, "finite", func(http.ResponseWriter, *http.Request) {})
	item.spec.CallPolicy = &contract.CallPolicy{PublicSemantics: "idempotent", UpstreamSemantics: "idempotent", Idempotency: &contract.IdempotencyPolicy{Required: true, RetentionSeconds: 3600, ResultPath: "/api/tasks/{key}"}}
	request := httptest.NewRequest("POST", "/", nil)
	request.Header.Set("Idempotency-Key", "stable-key-123")
	request.Header.Set("Authorization", "Bearer private")
	input := contract.RequestValues{Body: map[string]any{"b": 2, "a": 1}, HasBody: true, Headers: request.Header}
	var first, second contract.BuiltRequest
	if err := bindIdempotency(request, item, input, &first); err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer changed")
	request.Header.Set("X-Request-ID", "untrusted")
	input.Body = map[string]any{"a": 1, "b": 2}
	if err := bindIdempotency(request, item, input, &second); err != nil {
		t.Fatal(err)
	}
	if first.RequestDigest != second.RequestDigest || first.IdempotencyKey != "stable-key-123" {
		t.Fatal(first, second)
	}
	input.Body = map[string]any{"a": 2}
	_ = bindIdempotency(request, item, input, &second)
	if first.RequestDigest == second.RequestDigest {
		t.Fatal("different payload reused digest")
	}
	request.Header.Add("Idempotency-Key", "other-key-456")
	if bindIdempotency(request, item, input, &second) == nil {
		t.Fatal("duplicate idempotency keys accepted")
	}
}
func TestRetryOnlyReplaysSafeOperationsOrUnsentWrites(t *testing.T) {
	for _, test := range []struct {
		name              string
		retry, safe, sent bool
		want              int
	}{
		{name: "opt-in required", safe: true, sent: true, want: 1},
		{name: "safe read", retry: true, safe: true, sent: true, want: 2},
		{name: "confirmed unsent write", retry: true, want: 2},
		{name: "unconfirmed write", retry: true, sent: true, want: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			item := &route{upstream: &upstream{pools: outboundPools{short: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 && (r.URL.Host != "second.invalid" || r.Host != r.URL.Host) {
					t.Fatal("retry did not switch nodes")
				}
				if test.sent || calls > 1 {
					httptrace.ContextClientTrace(r.Context()).WroteHeaders()
					if !test.safe {
						body, _ := io.ReadAll(r.Body)
						if string(body) != "payload" || r.Header.Get("Idempotency-Key") != "same-key" {
							t.Error("mutated replay")
						}
					}
				}
				if calls == 1 {
					return nil, errors.New("lost response")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
			})}}}}
			method := http.MethodPost
			semantics := "idempotent"
			var body io.Reader = strings.NewReader("payload")
			if test.safe {
				method, semantics, body = http.MethodGet, "safe", nil
			}
			item.spec.Method, item.spec.UpstreamMethod = method, method
			if test.retry {
				item.spec.CallPolicy = &contract.CallPolicy{
					PublicSemantics: semantics, UpstreamSemantics: semantics,
					Retry: &contract.RetryPolicy{MaxAttempts: 2, BackoffMS: 10, BudgetMS: 1000},
				}
			}
			request, _ := http.NewRequest(method, "http://upstream.invalid", body)
			request.Header.Set("Idempotency-Key", "same-key")
			request, wrote := attachWriteTrace(request)
			pool := fixtureNodes(*request.URL)
			pool.nodes = append(pool.nodes, &backendNode{origin: *request.URL, weight: 1, breaker: &circuit{threshold: 3}})
			pool.nodes[1].origin.Host = "second.invalid"
			record := &callRecord{clock: timeline{start: time.Now()}, sample: pool.take(nil)}
			clock := &record.clock
			response, err := retryCall(context.Background(), item, request, wrote, record)
			if len(clock.attempts) != test.want || clock.attempts[0].FirstByte != nil || clock.attempts[0].Headers != nil || clock.attempts[0].Result != "transport_error" {
				t.Fatalf("unexpected attempts %+v", clock.attempts)
			}
			if test.want == 2 {
				first, second := clock.attempts[0], clock.attempts[1]
				if first.RetryWait == nil || *first.RetryWait <= 0 || second.Offset <= first.Offset || second.Status == nil || *second.Status != 200 {
					t.Fatalf("bad retry %+v", clock.attempts)
				}
			}
			if response != nil {
				response.Body.Close()
			}
			if calls != test.want || (err == nil) != (test.want == 2) {
				t.Fatal(calls, err)
			}
		})
	}
}

func TestWriteOutcomeDistinguishesDialFailureFromLostResponse(t *testing.T) {
	for _, sent := range []bool{false, true} {
		target := streamFixture(t, "finite", func(http.ResponseWriter, *http.Request) {})
		target.spec.Method = "POST"
		target.spec.UpstreamMethod = "POST"
		target.upstream.pools.short.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
			if sent {
				trace := httptrace.ContextClientTrace(request.Context())
				trace.WroteHeaders()
				trace.WroteRequest(httptrace.WroteRequestInfo{})
			}
			return nil, errors.New("connection lost")
		})
		result := target.send(context.Background(), contract.BuiltRequest{}, "request", "identity")
		if sent {
			if result.Code != "OUTCOME_UNKNOWN" || result.Status != 504 {
				t.Fatal(result)
			}
		} else if result.Code != "UPSTREAM_UNAVAILABLE" || result.Status != 503 {
			t.Fatal(result)
		}
	}
}

func TestLostCancellationRequiresStatusLookupWithoutAutomaticReplay(t *testing.T) {
	target := streamFixture(t, "finite", func(http.ResponseWriter, *http.Request) {})
	target.spec.Method = "DELETE"
	target.spec.UpstreamMethod = "DELETE"
	target.spec.Task = &contract.TaskOperation{
		Family: "jobs", Version: "v1", Role: "cancel", BasePath: "/api/jobs", ResultMode: "none",
		RetryAfterSeconds: 2, StatusRetentionSeconds: 86400,
	}
	target.spec.CallPolicy = &contract.CallPolicy{PublicSemantics: "idempotent", UpstreamSemantics: "idempotent"}
	calls := 0
	target.upstream.pools.short.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		trace := httptrace.ContextClientTrace(request.Context())
		trace.WroteHeaders()
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		return nil, errors.New("lost cancellation response")
	})
	output := target.send(context.Background(), contract.BuiltRequest{}, "request", "identity")
	if output.Status != 504 || output.Code != "OUTCOME_UNKNOWN" || calls != 1 ||
		!strings.Contains(output.Message, "same task status") || strings.Contains(output.Message, "idempotency key") {
		t.Fatalf("unsafe cancellation recovery: calls=%d result=%+v", calls, output)
	}
}

func TestLostTaskSubmissionOnlyAdvertisesDeclaredRecovery(t *testing.T) {
	for _, lookup := range []bool{false, true} {
		target := streamFixture(t, "finite", func(http.ResponseWriter, *http.Request) {})
		target.spec.Method, target.spec.UpstreamMethod = http.MethodPost, http.MethodPost
		target.spec.Task = &contract.TaskOperation{
			Family: "jobs", Version: "v1", Role: "submit", BasePath: "/api/jobs", ResultMode: "none",
			RetryAfterSeconds: 2, StatusRetentionSeconds: 86400,
		}
		target.spec.CallPolicy = &contract.CallPolicy{
			PublicSemantics: "idempotent", UpstreamSemantics: "idempotent",
			Idempotency: &contract.IdempotencyPolicy{Required: true, RetentionSeconds: 600},
		}
		if lookup {
			_, target.spec.CallPolicy.Idempotency.ResultPath = contract.TaskPath(target.spec.Task.BasePath, "lookup")
		}
		calls := 0
		target.upstream.pools.short.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
			calls++
			httptrace.ContextClientTrace(request.Context()).WroteHeaders()
			return nil, errors.New("lost submission response")
		})
		output := target.send(context.Background(), contract.BuiltRequest{}, "request", "identity")
		if output.Status != 504 || output.Code != "OUTCOME_UNKNOWN" || calls != 1 ||
			strings.Contains(output.Message, "original idempotency key") != lookup {
			t.Fatalf("lookup=%t calls=%d result=%+v", lookup, calls, output)
		}
	}
}
