package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func webSocketItem(t *testing.T, backend http.HandlerFunc) *route {
	t.Helper()
	item := rawTarget(t, backend, false)
	schema := func(names ...string) contract.Schema {
		out := contract.Schema{Type: "object", Required: names, Properties: map[string]contract.Schema{}}
		for _, name := range names {
			out.Properties[name] = contract.Schema{Type: "string"}
		}
		return out
	}
	item.spec.Path, item.spec.UpstreamPath = "/api/socket", "/socket"
	item.spec.Method, item.spec.UpstreamMethod = "GET", "GET"
	item.spec.PublicRequest, item.spec.UpstreamRequest = contract.RequestSpec{Format: "none"}, contract.RequestSpec{Format: "none"}
	item.spec.PublicResponse = contract.ResponseSpec{Mode: "session", Format: "websocket", Status: 101}
	item.spec.Outcome = contract.Outcome{SuccessStatuses: []int{101}}
	item.spec.TransferPolicy = nil
	item.spec.WebSocketPolicy = &contract.WebSocketPolicy{
		WebSocketLimits: contract.WebSocketLimits{
			AllowedOrigins: []string{"https://allowed.invalid"}, MaxMessageBytes: 128,
			MaxMessages: 8, MaxBytes: 512, MaxDurationMS: 5000,
			IdleTimeoutMS: 1500, HeartbeatIntervalMS: 200, WriteTimeoutMS: 1000,
		},
		ClientToUpstream: contract.WebSocketMessage{
			Input: schema("text"), Output: schema("value"),
			Mapping: contract.Projection{Properties: map[string]contract.Projection{"value": {From: "text"}}},
		},
		UpstreamToClient: contract.WebSocketMessage{
			Input: schema("data", "private"), Output: schema("text"),
			Mapping: contract.Projection{Properties: map[string]contract.Projection{"text": {From: "data"}}},
		},
	}
	var err error
	item.plan, err = contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestWebSocketProjectionsAndLiveAuthorization(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run(map[bool]string{false: "WS", true: "WSS"}[secure], func(t *testing.T) {
			var revoked atomic.Bool
			var upstreamCalls atomic.Int64
			item := webSocketItem(t, func(w http.ResponseWriter, r *http.Request) {
				upstreamCalls.Add(1)
				if r.Header.Get("Authorization") != "Bearer trusted" || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" {
					t.Error("unsafe upstream handshake metadata")
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				for {
					_, in, err := conn.Read(r.Context())
					if err != nil {
						return
					}
					var message map[string]string
					if json.Unmarshal(in, &message) != nil || len(message) != 1 || message["value"] != "hello" {
						t.Errorf("upstream message = %s", in)
						return
					}
					if conn.Write(r.Context(), websocket.MessageText, []byte(`{"data":"hello","private":"secret"}`)) != nil {
						return
					}
				}
			})
			records := make(chan callRecord, 8)
			updates := make(chan struct{}, 1)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writer := &metricResponseWriter{ResponseWriter: w}
				record := callRecord{}
				if rejection := validateWebSocketHandshake(r, item.plan.WebSocketLimits()); rejection != nil {
					record.fail(writer, *rejection)
				} else {
					item.sendWebSocket(writer, r, &record, contract.BuiltRequest{}, "trusted", func(context.Context) error {
						if revoked.Load() {
							return errTransferAuthorizationLost
						}
						return nil
					}, updates, nil, nil)
				}
				record.finish(r.Context(), writer)
				records <- record
			})
			var server *httptest.Server
			if secure {
				server = httptest.NewTLSServer(handler)
			} else {
				server = httptest.NewServer(handler)
			}
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()

			dial := func(origin string) (*websocket.Conn, *http.Response, error) {
				return websocket.Dial(ctx, server.URL, &websocket.DialOptions{
					HTTPClient: server.Client(), HTTPHeader: http.Header{"Origin": {origin}, "Cookie": {"private=1"}},
				})
			}
			if client, response, err := dial("https://other.invalid"); err == nil || response.StatusCode != 403 {
				if client != nil {
					_ = client.CloseNow()
				}
				t.Fatal("invalid origin passed")
			}
			if upstreamCalls.Load() != 0 || (<-records).execution.reason != reasonAuthorization {
				t.Fatal("invalid origin reached the upstream")
			}
			client, _, err := dial("https://allowed.invalid")
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseNow()
			payload := []byte(`{"text":"hello"}`)
			if err := client.Write(ctx, websocket.MessageText, payload); err != nil {
				t.Fatal(err)
			}
			kind, output, err := client.Read(ctx)
			if err != nil || kind != websocket.MessageText || string(output) != string(payload) {
				t.Fatalf("WebSocket response = %s, %v", output, err)
			}
			revoked.Store(true)
			updates <- struct{}{}
			_, _, err = client.Read(ctx)
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("withdrawn access closed with %v", err)
			}
			select {
			case ended := <-records:
				if ended.status != 101 || ended.bytes != int64(len(output)) ||
					ended.execution.reason != reasonRevoked || ended.execution.upstream != circuitIgnore {
					t.Fatalf("WebSocket terminal record %+v", ended)
				}
			case <-ctx.Done():
				t.Fatal("revoked handler did not release")
			}
		})
	}
}

func TestWebSocketInvalidMessagesAreBoundedAndIsolated(t *testing.T) {
	messages := make(chan string, 4)
	item := webSocketItem(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			messages <- string(data)
			if strings.Contains(string(data), "invalid-upstream") {
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"invalid":true}`))
			}
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := callRecord{}
		item.sendWebSocket(w, r, &record, contract.BuiltRequest{}, "trusted", nil, nil, nil, nil)
		record.settle()
	}))
	defer server.Close()
	for _, test := range []struct {
		name, message string
		kind          websocket.MessageType
		want          websocket.StatusCode
	}{
		{"binary", "hello", websocket.MessageBinary, websocket.StatusUnsupportedData},
		{"invalid JSON", "{", websocket.MessageText, websocket.StatusInvalidFramePayloadData},
		{"large", strings.Repeat("x", 200), websocket.MessageText, websocket.StatusMessageTooBig},
		{"bad upstream response", `{"text":"invalid-upstream"}`, websocket.MessageText, websocket.StatusInternalError},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			conn, response, err := websocket.Dial(ctx, server.URL, nil)
			if err != nil {
				if response != nil && response.Body != nil {
					body, _ := io.ReadAll(response.Body)
					t.Log(string(body))
				}
				t.Fatal(err)
			}
			defer conn.CloseNow()
			if err := conn.Write(ctx, test.kind, []byte(test.message)); err != nil {
				t.Fatal(err)
			}
			_, _, err = conn.Read(ctx)
			if websocket.CloseStatus(err) != test.want {
				t.Fatalf("WebSocket close = %v, want %v", err, test.want)
			}
		})
	}
	if n := len(messages); n != 1 {
		t.Fatalf("upstream received %d messages, want only the valid one", n)
	}
}

func TestWebSocketOutboundSelectsHTTP1OnDualProtocolTLS(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			t.Errorf("WebSocket arrived as %s", r.Proto)
		}
		conn, err := websocket.Accept(w, r, nil)
		if err == nil {
			defer conn.CloseNow()
			_, _, _ = conn.Read(r.Context())
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	client := webSocketHTTPClient(server.Client())
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	socket, _, err := websocket.Dial(ctx, server.URL, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	_ = socket.Close(websocket.StatusNormalClosure, "")
}

func TestWebSocketInvalidOpeningHasNoUpstreamAttempt(t *testing.T) {
	var attempts atomic.Int64
	item := webSocketItem(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	for _, test := range []struct {
		name   string
		header string
		values []string
		want   int
	}{
		{"missing Connection upgrade token", "Connection", []string{"keep-alive"}, 426},
		{"ambiguous upgrade", "Upgrade", []string{"websocket, h2c"}, 426},
		{"duplicate version", "Sec-WebSocket-Version", []string{"13", "13"}, 400},
		{"invalid nonce", "Sec-WebSocket-Key", []string{"not-a-key"}, 400},
		{"subprotocol not supported", "Sec-WebSocket-Protocol", []string{"chat"}, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/socket", nil)
			request.Header.Set("Connection", "upgrade")
			request.Header.Set("Upgrade", "websocket")
			request.Header.Set("Sec-WebSocket-Version", "13")
			request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			request.Header[http.CanonicalHeaderKey(test.header)] = test.values
			record, writer := callRecord{}, httptest.NewRecorder()
			if failure := validateWebSocketHandshake(request, item.plan.WebSocketLimits()); failure != nil {
				record.fail(writer, *failure)
			} else {
				item.sendWebSocket(writer, request, &record, contract.BuiltRequest{}, "trusted", nil, nil, nil, nil)
			}
			if writer.Code != test.want || attempts.Load() != 0 {
				t.Fatalf("invalid handshake gave HTTP %d and %d upstream attempts", writer.Code, attempts.Load())
			}
		})
	}
}

func TestWebSocketRefusedUpstreamCannotRetryOrRedirect(t *testing.T) {
	var attempts atomic.Int64
	var redirects atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer target.Close()
	item := webSocketItem(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := callRecord{}
		item.sendWebSocket(w, r, &record, contract.BuiltRequest{}, "trusted", nil, nil, nil, nil)
		record.settle()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, response, err := websocket.Dial(ctx, server.URL, nil)
	if conn != nil {
		_ = conn.CloseNow()
	}
	if err == nil || response == nil || response.StatusCode == 101 || attempts.Load() != 1 || redirects.Load() != 0 {
		t.Fatalf("refusal attempts=%d redirects=%d response=%v failure=%v", attempts.Load(), redirects.Load(), response, err)
	}
}
