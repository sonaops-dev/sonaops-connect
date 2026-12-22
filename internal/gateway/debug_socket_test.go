package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestDebugFrameBoundary(t *testing.T) {
	const good = `{"type":"open","api_id":"socket","access_token":"test","path":{"id":"a"},"query":{"q":["1","2"]},"headers":{}}`
	for _, bad := range []string{
		strings.Replace(good, "api_id", "API_ID", 1),
		strings.Replace(good, `"a"`, "null", 1),
		strings.Replace(good, `["1","2"]`, `"1"`, 1),
		strings.Replace(good, `"open"`, `"open","type":"open"`, 1),
		strings.Replace(good, `"open"`, `"open","url":"https://invalid"`, 1),
		good + good,
	} {
		if decodeOpen([]byte(bad)) != nil {
			t.Fatal("invalid open accepted")
		}
	}
	open := decodeOpen([]byte(good))
	if open == nil {
		t.Fatal("valid open refused")
	}
	item := webSocketItem(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected service") })
	item.spec.ID, item.spec.Path = "socket", "/api/v1/socket/{id}"
	current := &snapshot{}
	if err := current.addRoute(item); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", debugPath, nil)
	r.Header.Set("Origin", "https://allowed.invalid")
	r.Header.Set("X-Api-Param-Hidden", "forged")
	req := open.request(r, current)
	if req == nil || req.RequestURI != "/api/v1/socket/a?q=1&q=2" || req.Header.Get("X-Api-Param-Hidden") != "" || req.Header.Get("Authorization") != "Bearer test" {
		t.Fatal("invalid reconstructed request")
	}
	open.Path["id"] = "../x"
	if open.request(r, current) != nil {
		t.Fatal("unsafe path")
	}
	open.Path["id"] = "a"
	r.Header.Set("Origin", "https://unlisted.invalid")
	if open.request(r, current) != nil {
		t.Fatal("unlisted origin")
	}
	d := debugSocket{channel: "current"}
	const frame = `{"type":"message","channel":"current","data":{"a":1}}`
	if string(d.unwrap([]byte(frame))) != `{"a":1}` {
		t.Fatal("payload changed")
	}
	for _, bad := range []string{good, frame + frame, strings.Replace(frame, "current", "old", 1), strings.Repeat(" ", envelopeLimit) + frame, strings.Replace(frame, `"a":1`, `"a":1,"a":2`, 1)} {
		if d.unwrap([]byte(bad)) != nil {
			t.Fatal("bad message accepted")
		}
	}
}

func TestDebugPendingLimits(t *testing.T) {
	var p pendingSockets
	var releases []func()
	for i := range 8 {
		release := p.reserve(fmt.Sprint(i/2), "127.0.0.1")
		if release == nil {
			t.Fatal("unexpected rejection")
		}
		releases = append(releases, release)
	}
	if p.reserve("0", "127.0.0.2") != nil || p.reserve("new", "127.0.0.1") != nil {
		t.Fatal("limit bypassed")
	}
	for _, release := range releases {
		release()
	}
	if p.total != 0 || len(p.counts) != 0 {
		t.Fatal("reservation leak")
	}
}

func TestDebugLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason executionReason
		code   string
	}{
		{"expiry", reasonExpired, "TOKEN_EXPIRED"}, {"shutdown", reasonCancelled, "GATEWAY_SHUTDOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(context.Background(), 6*time.Second)
			defer stop()
			lifetime, shutdown := context.WithCancel(ctx)
			defer shutdown()
			token, expire := context.WithCancelCause(ctx)
			defer expire(nil)
			released := make(chan struct{})
			item := webSocketItem(t, func(w http.ResponseWriter, r *http.Request) {
				defer close(released)
				peer, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer peer.CloseNow()
				_, _, _ = peer.Read(ctx)
			})
			result := make(chan callRecord, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				peer, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer peer.CloseNow()
				record := callRecord{status: 101, requestID: "fixture"}
				item.sendWebSocket(w, r.WithContext(token), &record, contract.BuiltRequest{}, "trusted", nil, nil, lifetime, &debugSocket{conn: peer})
				result <- record
			}))
			defer server.Close()
			client, _, err := websocket.Dial(ctx, server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseNow()
			read := func(kind string) map[string]string {
				t.Helper()
				_, raw, err := client.Read(ctx)
				var frame map[string]string
				if err != nil || json.Unmarshal(raw, &frame) != nil || frame["type"] != kind {
					t.Fatalf("want %s: %v %s", kind, err, raw)
				}
				return frame
			}
			if read("ready")["channel"] == "" {
				t.Fatal("missing ready channel")
			}
			if tc.reason == reasonExpired {
				expire(errStreamTokenExpired)
			} else {
				shutdown()
			}
			if read("closed")["code"] != tc.code {
				t.Fatal("wrong terminal reason")
			}
			_, _, _ = client.Read(ctx)
			select {
			case record := <-result:
				if record.execution.reason != tc.reason || record.events != 0 || record.status != 101 {
					t.Fatal("wrong execution classification")
				}
			case <-ctx.Done():
				t.Fatal("relay did not terminate")
			}
			select {
			case <-released:
			case <-ctx.Done():
				t.Fatal("service still connected")
			}
		})
	}
}
