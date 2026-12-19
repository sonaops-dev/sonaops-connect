package contract

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestStandardWebhookBindsExactBytesAndMetadata(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	body := []byte("{\n  \"event\": \"ready\"\n}\n")
	current := bytes.Repeat([]byte{0x37}, 32)
	previous := bytes.Repeat([]byte{0x21}, 32)
	header := http.Header{}
	header.Set(WebhookIDHeader, "event_1")
	header.Set(WebhookTimestampHeader, strconv.FormatInt(now.Unix(), 10))
	header.Set(WebhookSignatureHeader, SignStandardWebhook(current, "event_1", now, body)+" "+SignStandardWebhook(previous, "event_1", now, body))
	proof, err := ParseStandardWebhookProof(header, now, time.Minute)
	if err != nil || !proof.Verify(current, body) || !proof.Verify(previous, body) {
		t.Fatalf("rotation verification failed: %v", err)
	}
	if proof.Verify(current, []byte(`{"event":"ready"}`)) {
		t.Fatal("alternate serialization verified")
	}
	for name, alter := range map[string]func(http.Header){
		"duplicate header": func(h http.Header) { h.Add(WebhookIDHeader, "event_1") },
		"ambiguous event":  func(h http.Header) { h.Set(WebhookIDHeader, "event.1") },
		"unsupported alg":  func(h http.Header) { h.Set(WebhookSignatureHeader, "v2a,AAAA") },
		"future timestamp": func(h http.Header) {
			h.Set(WebhookTimestampHeader, strconv.FormatInt(now.Add(61*time.Second).Unix(), 10))
		},
		"stale timestamp": func(h http.Header) {
			h.Set(WebhookTimestampHeader, strconv.FormatInt(now.Add(-61*time.Second).Unix(), 10))
		},
	} {
		t.Run(name, func(t *testing.T) {
			copy := header.Clone()
			alter(copy)
			if _, err := ParseStandardWebhookProof(copy, now, time.Minute); err == nil {
				t.Fatal("invalid metadata accepted")
			}
		})
	}
	secret, err := ParseStandardWebhookSecret("whsec_" + base64.StdEncoding.EncodeToString(current))
	if err != nil || !bytes.Equal(secret, current) {
		t.Fatal("Standard Webhooks signing secret did not round trip")
	}
}

func TestInboundRevisionIsolatedFromAPIAndResponse(t *testing.T) {
	snapshot := snapshotFixture()
	endpoint := InboundEndpoint{
		UpstreamID: snapshot.Upstreams[0].ID,
		InboundDefinition: InboundDefinition{
			Key: "alerts", Name: "Alerts", Path: "/api/webhooks/alerts", UpstreamPath: "/consume",
			RequestMode: "passthrough", PublicRequest: RequestSpec{Format: "json", BodyRequired: true},
			UpstreamRequest: RequestSpec{Format: "json"}, Bindings: []Binding{},
			ToleranceSeconds: 300, RetentionSeconds: 3600, MaxBodyBytes: 4096,
		},
	}
	revision := InboundRevision{ID: "00000000-0000-4000-8000-000000000004", Revision: "00000000-0000-4000-8000-000000000005", Definition: endpoint}
	snapshot.Inbound = []InboundRevision{revision}
	raw, err := EncodeSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	restored, plans, err := DecodeCompiledSnapshot(raw)
	if err != nil || len(restored.Routes) != 1 || len(restored.Inbound) != 1 || len(plans) != 2 {
		t.Fatalf("invalid endpoint snapshot: %v", err)
	}
	for _, item := range plans {
		if item.Route.ID != revision.ID {
			continue
		}
		if item.Inbound == nil || item.Inbound.Revision != revision.Revision {
			t.Fatal("lost endpoint revision")
		}
		if _, err := Compile(item.Route); err == nil {
			t.Fatal("ordinary API claimed an inbound path")
		}
		for _, status := range []int{200, 201, 202, 204, 205, 299, 206, 301, 400, 503} {
			result := item.Plan.Respond(status, map[string]any{"secret": "hidden"}, true, nil)
			if result.Data != nil || item.Plan.NeedsResponseBody(status) || (result.Status == 204) != (status >= 200 && status < 300 && status != 206) {
				t.Fatalf("invalid webhook response %d: %+v", status, result)
			}
		}
	}
	snapshot.Inbound = append(snapshot.Inbound, revision)
	if _, err := EncodeSnapshot(snapshot); err == nil {
		t.Fatal("duplicate inbound route accepted")
	}
	for name, mutate := range map[string]func(*InboundEndpoint){
		"outside":      func(e *InboundEndpoint) { e.Path = "/api/alerts" },
		"variable":     func(e *InboundEndpoint) { e.Path += "/{id}" },
		"unsigned":     func(e *InboundEndpoint) { e.PublicRequest.Query = map[string]Parameter{"a": {}} },
		"missing mode": func(e *InboundEndpoint) { e.RequestMode = "" },
		"missing body": func(e *InboundEndpoint) { e.PublicRequest.BodyRequired = false },
		"oversized":    func(e *InboundEndpoint) { e.MaxBodyBytes = 1<<20 + 1 },
		"clock":        func(e *InboundEndpoint) { e.ToleranceSeconds = 301 },
		"retention":    func(e *InboundEndpoint) { e.RetentionSeconds = 3599 },
	} {
		draft := endpoint
		mutate(&draft)
		if _, _, err := draft.Compile(revision.ID); err == nil {
			t.Errorf("accepted malformed endpoint: %s", name)
		}
	}
}
