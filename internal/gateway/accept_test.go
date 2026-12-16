package gateway

import (
	"net/http"
	"strings"
	"testing"
)

func TestAcceptHonorsExclusionsAndMediaRanges(t *testing.T) {
	cases := []struct {
		header, kind string
		want         bool
	}{
		{"", "application/json", true},
		{"text/event-stream", "application/json", false},
		{"text/event-stream;q=0,*/*;q=1", "text/event-stream", false},
		{"application/json;q=0.5,*/*;q=0", "application/json", true},
		{"text/*;q=0.5", "text/event-stream", true},
		{"application/json;q=-1", "application/json", false},
		{"invalid", "application/json", false},
	}
	for _, c := range cases {
		if got := acceptsResponse(c.header, c.kind); got != c.want {
			t.Errorf("%q %s=%v want %v", c.header, c.kind, got, c.want)
		}
	}
}

func TestNegotiationOrdersClientQualityAndRejectsInvalidWeights(t *testing.T) {
	item := rawTarget(t, func(http.ResponseWriter, *http.Request) {}, true)
	item.spec.PublicResponse.Raw.MediaTypes = []string{"application/pdf", "image/png", "application/xml"}
	got := negotiateResponse(item, "application/*;q=0.4, application/pdf;q=0, image/png;q=0.9, */*;q=1")
	if strings.Join(got, ",") != "image/png,application/xml" {
		t.Fatal(got)
	}
	for _, header := range []string{"application/pdf;q=NaN", "application/pdf;q=Inf", "application/pdf;q=1.1", "application/pdf;q=0"} {
		if acceptsResponse(header, "application/pdf") {
			t.Fatal(header)
		}
	}
	if acceptsResponse("application/pdf;version=2", "application/pdf") {
		t.Fatal("unsupported media parameter accepted")
	}
	if !acceptsResponse("application/pdf;version=2", "application/pdf;version=2") {
		t.Fatal("matching media parameter excluded")
	}
}
