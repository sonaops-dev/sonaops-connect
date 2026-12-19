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

func webhookRoute() Route {
	body := &Schema{
		Type: "object", Properties: map[string]Schema{"event": {Type: "string"}}, Required: []string{"event"},
	}
	req := RequestSpec{Format: "json", Body: body, BodyRequired: true}
	return Route{
		ID: "route", Name: "Webhook", Method: "POST", UpstreamMethod: "POST",
		Path: "/api/webhooks/shape", UpstreamPath: "/events",
		UpstreamID: "first", RequestMode: "transform", ResponseMode: "transform",
		PublicRequest: req, UpstreamRequest: req,
		Bindings:       []Binding{{Target: "body.event", Source: Source{Kind: "public", Ref: "body.event"}}},
		PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: 204},
		Outcome:        Outcome{SuccessStatuses: []int{204}},
		InboundWebhook: &InboundWebhookPolicy{
			Protocol: StandardWebhooksProtocol, ProfileKey: "provider", ToleranceSeconds: 60,
			RetentionSeconds: 3600, MaxBodyBytes: 2048,
		},
	}
}

func TestInboundWebhookContractProtectsUnsignedFieldsAndProfileScope(t *testing.T) {
	route := webhookRoute()
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	if output := plan.Respond(204, nil, false, nil); !output.Successful() || output.Status != 204 {
		t.Fatalf("unexpected acknowledgement: %+v", output)
	}
	public, err := route.PublicAPI()
	if err != nil || public.InboundWebhook.Protocol != StandardWebhooksProtocol {
		t.Fatalf("public webhook contract missing: %+v %v", public, err)
	}
	plain := route
	plain.InboundWebhook = nil
	if _, err := Compile(plain); err == nil {
		t.Fatal("regular OAuth operation used reserved webhook path")
	}
	query := route
	query.PublicRequest.Query = map[string]Parameter{"extra": {Schema: Schema{Type: "string"}}}
	if _, err := Compile(query); err == nil {
		t.Fatal("accepted input outside the signed body")
	}
	second := route
	second.Path = "/api/webhooks/another"
	if err := ValidateInboundWebhookRoutes([]Route{route, second}); err == nil {
		t.Fatal("signing profile allowed replay to sibling route")
	}
	second.UpstreamID = "second"
	if err := ValidateInboundWebhookRoutes([]Route{route, second}); err != nil {
		t.Fatal(err)
	}
}
