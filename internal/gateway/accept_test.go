package gateway

import (
	"mime"
	"net/http"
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
	for _, weight := range []string{"NaN", "Inf", "1.01", "0.9999", "0e0", ".25", "0"} {
		if media := parseAccept([]string{"application/pdf;q=" + weight}).negotiate(item); len(media) != 0 {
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
