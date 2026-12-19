package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestUpstreamPoolRejectsAddressFields(t *testing.T) {
	for _, body := range []string{`{"address":"https://example.test"}`, `{"host":"example.test","port":443}`, `{"nodes":[{"address":"https://example.test"}]}`} {
		req := httptest.NewRequest("PUT", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if decode(w, req, &upstreamInput{}) || w.Code != 400 {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestProbeRequiresExactEnabledPool(t *testing.T) {
	nodes := []contract.UpstreamNode{
		{Host: "a.test", Port: 443, Role: "primary"},
		{Host: "b.test", Port: 443, Role: "disabled"},
		{Host: "c.test", Port: 8443, Role: "backup"},
	}
	first := upstreamNodeProbe{Host: "a.test", Port: 443, Code: "ok"}
	last := upstreamNodeProbe{Host: "c.test", Port: 8443, Code: "ok"}
	failed := last
	failed.Code = "timeout"
	for _, tc := range []struct {
		summary string
		results []upstreamNodeProbe
		want    bool
	}{
		{"ok", nil, false},
		{"ok", []upstreamNodeProbe{first}, false},
		{"ok", []upstreamNodeProbe{first, last}, true},
		{"ok", []upstreamNodeProbe{first, failed}, false},
		{"timeout", []upstreamNodeProbe{first, failed}, true},
		{"ok", []upstreamNodeProbe{last, first}, false},
		{"ok", []upstreamNodeProbe{first, first}, false},
		{"ok", []upstreamNodeProbe{first, last, last}, false},
		{"credential_unavailable", nil, true},
	} {
		p := upstreamProbe{Code: tc.summary, Results: tc.results}
		if p.valid(nodes) != tc.want {
			t.Errorf("unexpected probe validation: %+v", p)
		}
	}
}
