package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestStreamTokenExpiryIsDistinctFromClientCancellation(t *testing.T) {
	for _, kind := range []string{"token", "client", "authorization-race"} {
		t.Run(kind, func(t *testing.T) {
			target := streamFixture(t, "subscription", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			})
			target.spec.StreamPolicy.ErrorEvent = "stream_error"
			plan, err := contract.Compile(target.spec)
			if err != nil {
				t.Fatal(err)
			}
			target.plan = plan
			var ctx context.Context
			var cancel context.CancelFunc
			if kind == "client" {
				ctx, cancel = context.WithCancel(context.Background())
				timer := time.AfterFunc(30*time.Millisecond, cancel)
				defer timer.Stop()
			} else {
				ctx, cancel = context.WithDeadlineCause(context.Background(), time.Now().Add(30*time.Millisecond), errStreamTokenExpired)
			}
			defer cancel()
			var check func(context.Context) error
			updates := make(chan struct{}, 1)
			if kind == "authorization-race" {
				updates <- struct{}{}
				check = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
			}
			record := &callRecord{requestID: platform.UUID()}
			response := httptest.NewRecorder()
			target.sendStream(response, httptest.NewRequest("GET", "/", nil).WithContext(ctx), record, contract.BuiltRequest{}, "credential", check, updates)
			want, reason := "STREAM_TOKEN_EXPIRED", reasonExpired
			if kind == "client" {
				want, reason = "CLIENT_CANCELLED", reasonCancelled
			}
			if record.code != want {
				t.Fatalf("got %s want %s", record.code, want)
			}
			if kind != "client" && !strings.Contains(response.Body.String(), `"code":"STREAM_TOKEN_EXPIRED"`) {
				t.Fatal(response.Body.String())
			}
			if kind == "client" && strings.Contains(response.Body.String(), "STREAM_TOKEN_EXPIRED") {
				t.Fatal("client cancellation mislabeled as token expiry")
			}
			if target.upstream.pool.nodes[0].breaker.failures != 0 {
				t.Fatal("authorization expiry counted as upstream circuit failure")
			}
			if record.execution.reason != reason {
				t.Fatalf("got metric reason %q want %q", record.execution.reason, reason)
			}
		})
	}
}

func TestTokenExpiryBeforeHandshakeProducesControlledUnauthorized(t *testing.T) {
	for _, pending := range []bool{false, true} {
		target := streamFixture(t, "subscription", func(w http.ResponseWriter, r *http.Request) {
			if !pending {
				t.Error("expired token reached upstream")
			}
			<-r.Context().Done()
		})
		deadline := time.Now().Add(-time.Second)
		if pending {
			deadline = time.Now().Add(30 * time.Millisecond)
		}
		ctx, cancel := context.WithDeadlineCause(context.Background(), deadline, errStreamTokenExpired)
		record := &callRecord{requestID: platform.UUID()}
		response := httptest.NewRecorder()
		target.sendStream(response, httptest.NewRequest("GET", "/", nil).WithContext(ctx), record, contract.BuiltRequest{}, "credential", nil)
		cancel()
		if response.Code != 401 || record.code != "STREAM_TOKEN_EXPIRED" || record.streamHandshake || record.execution.reason != reasonExpired {
			t.Fatalf("invalid expired handshake %d %+v", response.Code, record)
		}
		if target.upstream.pool.nodes[0].breaker.failures != 0 {
			t.Fatal("expired handshake counted as upstream failure")
		}
	}
}

func TestExpiryAfterUnsafeRequestWritePreservesUnknownOutcome(t *testing.T) {
	target := streamFixture(t, "subscription", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	target.spec.Method = "POST"
	target.spec.UpstreamMethod = "POST"
	ctx, cancel := context.WithDeadlineCause(context.Background(), time.Now().Add(30*time.Millisecond), errStreamTokenExpired)
	defer cancel()
	record := &callRecord{requestID: platform.UUID()}
	response := httptest.NewRecorder()
	target.sendStream(response, httptest.NewRequest("POST", "/", nil).WithContext(ctx), record, contract.BuiltRequest{}, "credential", nil)
	if response.Code != 504 || record.code != "OUTCOME_UNKNOWN" || !record.execution.writeUnknown || record.execution.reason != reasonExpired {
		t.Fatalf("written operation falsely classified as rejected %d %+v", response.Code, record)
	}
	if target.upstream.pool.nodes[0].breaker.failures != 0 {
		t.Fatal("expired authorization counted as upstream failure")
	}
}
