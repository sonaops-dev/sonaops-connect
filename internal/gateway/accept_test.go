package gateway

import "testing"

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
