package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestJSONCredentialRedactionCannotViolatePublicSchema(t *testing.T) {
	secret := strings.Repeat("s", 80)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"result":{"safe":%q}}`, secret)
	}))
	defer server.Close()
	spec := wireRoute(t)
	minimum := 40
	field := spec.PublicResponse.Schema.Properties["value"]
	field.MinLength = &minimum
	spec.PublicResponse.Schema.Properties["value"] = field
	plan, err := contract.Compile(spec)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse(server.URL)
	item := &route{spec: spec, plan: plan, upstream: &upstream{breaker: &circuit{}, origin: *origin, pools: outboundPools{short: server.Client(), continuous: server.Client()}}}
	record := callRecord{}
	result := item.sendWithDiagnostics(context.Background(), contract.BuiltRequest{Path: map[string]string{"identifier": "safe"}}, platform.UUID(), secret, nil, &record)
	record.settle()
	if result.Status != 504 || result.Code != "OUTCOME_UNKNOWN" || result.Data != nil ||
		record.execution.reason != reasonInvalidResponse || !record.execution.writeUnknown {
		t.Fatalf("invalid post-redaction public result %+v", result)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), secret) {
		t.Fatal("credential leaked")
	}
}

func TestSSECredentialRedactionRejectsInvalidEventBeforeEmission(t *testing.T) {
	secret := strings.Repeat("s", 80)
	item := streamFixture(t, "finite", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: token\ndata: {\"content\":%q}\n\n", secret)
	})
	minimum := 40
	event := item.spec.PublicResponse.Events["delta"]
	field := event.Schema.Properties["text"]
	field.MinLength = &minimum
	event.Schema.Properties["text"] = field
	item.spec.PublicResponse.Events["delta"] = event
	item.spec.StreamPolicy.ErrorEvent = "stream_error"
	plan, err := contract.Compile(item.spec)
	if err != nil {
		t.Fatal(err)
	}
	item.plan = plan
	record := &callRecord{requestID: platform.UUID()}
	response := httptest.NewRecorder()
	item.sendStream(response, httptest.NewRequest("GET", "/", nil), record, contract.BuiltRequest{}, secret, nil)
	output := response.Body.String()
	if record.code != "UPSTREAM_RESPONSE_INVALID" || !strings.Contains(output, "event: stream_error") {
		t.Fatalf("missing controlled stream error %s %s", record.code, output)
	}
	if strings.Contains(output, secret) || strings.Contains(output, "event: delta") {
		t.Fatal("invalid or private event was emitted")
	}
}
