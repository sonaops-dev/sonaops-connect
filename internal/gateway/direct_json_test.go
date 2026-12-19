package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func jsonModeRoute(t *testing.T, request, response string) *route {
	t.Helper()
	spec := wireRoute(t)
	spec.RequestMode = request
	spec.ResponseMode = response
	if request != "transform" {
		spec.UpstreamRequest = contract.RequestSpec{Format: "json"}
		spec.UpstreamMethod = "POST"
		spec.UpstreamPath = "/target/{id}"
		spec.Bindings = nil
		if request == "passthrough" {
			spec.PublicRequest.Body = nil
		}
	}
	if response != "transform" {
		spec.Outcome = contract.Outcome{SuccessStatuses: []int{200, 201, 204, 205}, ErrorStatuses: []int{422, 503}}
		spec.PublicResponse.Mapping = nil
		if response == "passthrough" {
			spec.PublicResponse.Schema = nil
		}
	}
	plan, err := contract.Compile(spec)
	if err != nil {
		t.Fatal(err)
	}
	return &route{spec: spec, plan: plan, evaluation: contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit), upstream: &upstream{pool: fixtureNodes(url.URL{Scheme: "https", Host: "business.example"}), spec: fixtureUpstream(spec.UpstreamID)}}
}

func jsonModeInput(t *testing.T, item *route, body string) (contract.BuiltRequest, error) {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/fixture/42?count=12", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer public")
	r.Header.Set("Cookie", "secret=bad")
	r.Header.Set("X-Api-Param-Name", "Alice")
	r.Header.Set("Content-Type", "application/vendor+json; charset=utf-8")
	input, invalid := readAPIRequest(httptest.NewRecorder(), r, map[string]string{"id": "42"}, item)
	if invalid != nil {
		t.Fatal(invalid)
	}
	return item.plan.BuildWithBudget(input, contract.Invocation{}, item.evaluation)
}

func TestJSONProcessingModes(t *testing.T) {
	for _, request := range []string{"passthrough", "validate", "transform"} {
		for _, response := range []string{"passthrough", "validate", "transform"} {
			t.Run(request+"-"+response, func(t *testing.T) {
				item := jsonModeRoute(t, request, response)
				const body = " { \"ticket\" : \"abc\" }\n"
				mapped, err := jsonModeInput(t, item, body)
				if err != nil {
					t.Fatal(err)
				}
				expected := " { \"value\" : \"ok\" }\n"
				if response == "transform" {
					expected = `{"result":{"safe":"ok","hidden":42}}`
				}
				item.upstream.pools.short = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
					raw, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}
					if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "Bearer upstream-secret" || r.URL.Host != "business.example" {
						t.Fatal("unexpected upstream authority or credentials")
					}
					if request != "transform" && (string(raw) != body || r.Header.Get("Content-Type") != "application/vendor+json; charset=utf-8" || r.Header.Get("X-Api-Param-Name") != "Alice" || r.URL.RequestURI() != "/target/42?count=12") {
						t.Fatalf("request changed %q %s", raw, r.URL)
					}
					if request == "transform" && string(raw) == body {
						t.Fatal("mapping bypassed")
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/vendor+json"}, "Set-Cookie": {"private=yes"}, "X-Private": {"not-for-client"}}, ContentLength: int64(len(expected)), Body: io.NopCloser(strings.NewReader(expected))}, nil
				})}
				item.media = parseAccept(nil).negotiate(item)
				record := &callRecord{}
				w := httptest.NewRecorder()
				record.respondResult(w, item.sendWithDiagnostics(t.Context(), mapped, "id", "upstream-secret", nil, record))
				record.settle()
				if w.Code != 200 || w.Header().Get("Set-Cookie") != "" || w.Header().Get("X-Private") != "" || record.execution.reason != reasonCompleted {
					t.Fatal(w.Code, w.Body.String())
				}
				if response != "transform" {
					if w.Body.String() != expected || w.Header().Get("Content-Type") != "application/vendor+json" || w.Header().Get("Content-Length") != strconv.Itoa(len(expected)) {
						t.Fatal("invalid framing or JSON bytes")
					}
				} else if !strings.Contains(w.Body.String(), `"value":"ok"`) || strings.Contains(w.Body.String(), "hidden") {
					t.Fatal(w.Body.String())
				}
			})
		}
	}
}

func TestDirectJSONLimitsAndDisclosure(t *testing.T) {
	for _, tc := range []struct {
		status     int
		mode, body string
		direct     bool
	}{
		{201, "passthrough", `{"unmapped":9007199254740993}`, true},
		{204, "validate", "", true}, {205, "passthrough", "", true}, {205, "passthrough", "{}", false},
		{422, "validate", `{"value":"error"}`, true},
		{503, "passthrough", `{"error":42}`, true},
		{500, "passthrough", `{"private":42}`, false},
		{200, "validate", `{"value":123}`, false},
		{200, "validate", `{"value":"ok","extra":true}`, false},
		{200, "passthrough", `{"value":"upstream-\u0073ecret"}`, false},
		{200, "passthrough", `{"value":`, false},
		{200, "passthrough", strings.Repeat(" ", maxPayload) + "0", false},
	} {
		item := jsonModeRoute(t, "passthrough", tc.mode)
		response := &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), ContentLength: -1, Header: http.Header{"Content-Type": {"application/json"}}}
		record := &callRecord{}
		result := item.directJSONResult(t.Context(), response, nil, record, "upstream-secret")
		w := httptest.NewRecorder()
		record.respondResult(w, result)
		if result.Direct != tc.direct {
			t.Errorf("status %d mode %s bytes %d unexpected %s", tc.status, tc.mode, len(tc.body), result.Code)
		}
		if result.Direct && (w.Code != tc.status || w.Body.String() != tc.body) {
			t.Error("status or body changed")
		}
		if !result.Direct && (!json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), `"code"`) || strings.Contains(w.Body.String(), "private")) {
			t.Error("unsafe platform error")
		}
		if tc.status == 200 && !tc.direct && result.Code != "OUTCOME_UNKNOWN" {
			t.Errorf("unconfirmed write classified %s", result.Code)
		}
	}
}

func TestDirectRequestBoundaries(t *testing.T) {
	item := jsonModeRoute(t, "validate", "passthrough")
	for _, bad := range []string{`{"ticket":"ok","extra":true}`, `{"ticket":false}`, `{"ticket":"a"}{}`} {
		if _, err := jsonModeInput(t, item, bad); err == nil {
			t.Error("invalid request accepted")
		}
	}
	for _, tc := range []struct {
		header, value, body string
		status              int
	}{
		{"Connection", "keep-alive, X-API-Param-Name", "{}", 400},
		{"Content-Encoding", "gzip", "{}", 415},
		{"Content-Type", "application/json; charset=latin1", "{}", 415},
		{"Content-Type", "application/json", strings.Repeat(" ", maxPayload) + "0", 413},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(tc.header, tc.value)
		if _, e := readAPIRequest(httptest.NewRecorder(), req, nil, item); e == nil || e.status != tc.status {
			t.Errorf("%s not rejected with %d", tc.header, tc.status)
		}
	}
}

func TestDirectJSONMediaAndFrameValidation(t *testing.T) {
	item := jsonModeRoute(t, "passthrough", "passthrough")
	item.spec.Method, item.spec.UpstreamMethod = "GET", "GET"
	item.media = parseAccept([]string{"application/custom+json, application/json;q=0"}).negotiate(item)
	if item.media.header() == "" || parseAccept([]string{"image/png"}).negotiate(item).header() != "" {
		t.Fatal("invalid direct media negotiation")
	}
	for _, tc := range []struct {
		kind, encoding string
		length         int64
		ok             bool
	}{
		{"application/custom+json", "", 2, true},
		{"application/custom+json", "", 3, false},
		{"application/custom+json", "gzip", 2, false},
		{"application/json", "", 2, false},
		{"application/custom+json; charset=iso-8859-1", "", 2, false},
	} {
		headers := http.Header{"Content-Type": {tc.kind}}
		if tc.encoding != "" {
			headers.Set("Content-Encoding", tc.encoding)
		}
		r := &http.Response{StatusCode: 200, Header: headers, ContentLength: tc.length, Body: io.NopCloser(strings.NewReader("{}"))}
		result := item.directJSONResult(t.Context(), r, nil, &callRecord{}, "")
		if result.Direct != tc.ok || !tc.ok && result.Status != 502 {
			t.Errorf("%+v: unexpected result %d", tc, result.Status)
		}
	}
}
