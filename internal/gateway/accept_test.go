package gateway

import (
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptHonorsExclusionsAndMediaRanges(t *testing.T) {
	cases := []struct {
		values []string
		kind   string
		want   bool
	}{
		{nil, "application/json", true},
		{[]string{""}, "application/json", false},
		{[]string{"text/event-stream"}, "application/json", false},
		{[]string{"text/event-stream;q=0", "*/*;q=1"}, "text/event-stream", false},
		{[]string{"application/json;q=0.5", "*/*;q=0"}, "application/json", true},
		{[]string{"text/*;q=0.5"}, "text/event-stream", true},
		{[]string{"text/event-stream;charset=UTF-8"}, "text/event-stream; charset=utf-8", true},
		{[]string{"text/event-stream;charset=UTF-8"}, "text/event-stream; charset=ascii", false},
		{[]string{"application/json;q=-1"}, "application/json", false},
		{[]string{"invalid"}, "application/json", false},
	}
	for _, c := range cases {
		kind, params, _ := mime.ParseMediaType(c.kind)
		got := parseAccept(c.values).preference(kind, params).quality > 0
		if got != c.want {
			t.Errorf("%q %s=%v want %v", c.values, c.kind, got, c.want)
		}
	}
}

func TestNegotiationOrdersClientQualityAndRejectsInvalidWeights(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	item.spec.PublicResponse.Raw.MediaTypes = []string{"application/pdf", "image/png", "application/xml"}
	accepted := parseAccept([]string{"application/*;q=0.4, application/pdf;q=0, image/png;q=0.9, */*;q=1"}).negotiate(item)
	if got := accepted.header(); got != "image/png;q=0.9, application/xml;q=0.4" {
		t.Fatal(got)
	}
	for _, weight := range []string{"NaN", "Inf", "1.01", "0.9999", "0e0", ".25", "0", `"0.5"`} {
		if media := parseAccept([]string{"application/pdf;q=" + weight}).negotiate(item); media.header() != "" {
			t.Fatalf("unacceptable weight %s was admitted", weight)
		}
	}
}

func TestR21NegotiationUsesEveryFieldLineAndPreservesQuotedParameters(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	item.spec.PublicResponse.Raw.MediaTypes = []string{"application/pdf", "image/png", "application/xml"}
	header := http.Header{}
	header.Add("Accept", `application/*;q=0, image/png;q=0.250`)
	header.Add("Accept", `application/pdf;profile="reports,a\"b";q=0.90, application/xml;q=0.5`)
	accepted := parseAccept(header.Values("Accept")).negotiate(item)
	const expected = `application/pdf; profile="reports,a\"b";q=0.9, application/xml;q=0.5, image/png;q=0.25`
	if got := accepted.header(); got != expected {
		t.Fatalf("forwarded %q, want %q", got, expected)
	}
	if !accepted.accepts(`application/pdf;profile="reports,a\"b"`) || accepted.accepts("application/pdf") ||
		accepted.accepts("application/pdf;profile=other") || accepted.accepts("application/json") {
		t.Fatal("response did not preserve the negotiated media boundary")
	}
}

func TestNegotiationRechecksExcludedVariantOfAnAllowedType(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	accepted := parseAccept([]string{`application/pdf;q=1, application/pdf;profile="unwanted,a";q=0`}).negotiate(item)
	if got := accepted.header(); got != `application/pdf, application/pdf; profile="unwanted,a";q=0` {
		t.Fatal(got)
	}
	if !accepted.accepts("application/pdf") || accepted.accepts(`application/pdf;profile="unwanted,a"`) {
		t.Fatal("more specific exclusion did not override general acceptance")
	}
}

func TestNegotiationUsesFinalWeightForEquivalentParameters(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	item.spec.PublicResponse.Raw.MediaTypes = []string{"application/xml", "image/png"}
	accepted := parseAccept([]string{
		`application/xml;charset=UTF-8;q=0.9, application/xml;q=0.4, image/png;q=0.5`,
		`application/xml;charset=utf-8;q=0`,
	}).negotiate(item)
	const expected = "image/png;q=0.5, application/xml;q=0.4, application/xml; charset=utf-8;q=0"
	if got := accepted.header(); got != expected {
		t.Fatalf("forwarded %q, want %q", got, expected)
	}
	if accepted.accepts("application/xml; charset=UTF-8") || !accepted.accepts("application/xml") {
		t.Fatal("response did not honor the effective exclusion")
	}

	accepted = parseAccept([]string{
		`application/xml;profile=Reports;q=0.9, application/xml;profile=reports;q=0`,
	}).negotiate(item)
	if got := accepted.header(); got != "application/xml; profile=Reports;q=0.9, application/xml; profile=reports;q=0" {
		t.Fatalf("case-sensitive profiles changed: %q", got)
	}
}

func TestNegotiationPreservesPrecedenceAcrossOverlappingVariants(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	accepted := parseAccept([]string{
		`*/*;profile=private;q=0.9, application/*;edition=nightly;q=0.8, application/pdf;mode=draft;q=0`,
	}).negotiate(item)
	forwarded := parseAccept([]string{accepted.header()})
	for _, value := range []string{
		"application/pdf; profile=private",
		"application/pdf; edition=nightly",
		"application/pdf; profile=private; edition=nightly",
		"application/pdf; profile=private; mode=draft",
		"application/pdf; profile=private; edition=nightly; mode=draft",
	} {
		kind, params, _ := mime.ParseMediaType(value)
		if got, want := forwarded.preference(kind, params).quality, accepted.client.preference(kind, params).quality; got != want {
			t.Errorf("projected %q to q=%v, want q=%v (Accept: %q)", value, got, want, accepted.header())
		}
	}
}

func TestNegotiationRejectsBoundsAtIngress(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	for range 15 {
		item.spec.PublicResponse.Raw.MediaTypes = append(item.spec.PublicResponse.Raw.MediaTypes,
			fmt.Sprintf("application/x-fixture%d", len(item.spec.PublicResponse.Raw.MediaTypes)))
	}

	const singleMedia = "application/pdf"
	atBytes := singleMedia + strings.Repeat(" ", maxAcceptBytes-len(singleMedia))
	atCandidates := strings.Repeat(singleMedia+",", maxAcceptCandidates-1) + singleMedia
	atParameters := singleMedia + strings.Repeat(";x=value", maxAcceptParameters)
	for _, tc := range []struct {
		name   string
		values []string
		status int
	}{
		{"bytes at limit", []string{atBytes}, http.StatusOK},
		{"bytes over limit", []string{strings.Repeat(" ", maxAcceptBytes/2), strings.Repeat(" ", maxAcceptBytes/2)}, http.StatusRequestHeaderFieldsTooLarge},
		{"candidates at limit", []string{atCandidates}, http.StatusOK},
		{"candidates over limit", []string{atCandidates, singleMedia}, http.StatusRequestHeaderFieldsTooLarge},
		{"parameters at limit", []string{atParameters}, http.StatusOK},
		{"parameters over limit", []string{atParameters + ";x=value"}, http.StatusRequestHeaderFieldsTooLarge},
		{"output candidates at limit", []string{"*/*;version=one,*/*;version=two,*/*;version=three,*/*;version=four"}, http.StatusOK},
		{"output candidates over limit", []string{"*/*;version=one,*/*;version=two,*/*;version=three,*/*;version=four,*/*;version=five"}, http.StatusRequestHeaderFieldsTooLarge},
		{"output bytes over limit", []string{"*/*;profile=" + strings.Repeat("x", 600)}, http.StatusRequestHeaderFieldsTooLarge},
		{"equal specificity excluded on all lines", []string{"application/pdf;q=0.9", "application/pdf;q=0"}, http.StatusNotAcceptable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.Header["Accept"] = tc.values
			response := httptest.NewRecorder()
			if admitted := item.negotiateResponse(response, request, &callRecord{}); admitted != (tc.status == http.StatusOK) || response.Code != tc.status {
				t.Fatalf("admitted=%t status=%d, want status=%d", admitted, response.Code, tc.status)
			}
			if tc.status == http.StatusRequestHeaderFieldsTooLarge && !strings.Contains(response.Body.String(), "ACCEPT_LIMIT_EXCEEDED") {
				t.Fatalf("missing limit error: %s", response.Body.String())
			}
		})
	}
}
