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

func TestPoolPolicyChangesInvalidateConnectionProof(t *testing.T) {
	original := contract.Upstream{
		Nodes:           []contract.UpstreamNode{{Host: "a.test", Port: 443, Weight: 1, Role: "primary"}},
		Balance:         "weighted_round_robin",
		HealthTimeoutMS: 2000,
	}
	for name, change := range map[string]func(*contract.Upstream){
		"weight": func(u *contract.Upstream) { u.Nodes[0].Weight++ },
		"backup": func(u *contract.Upstream) {
			u.Nodes = append(u.Nodes, contract.UpstreamNode{Host: "b.test", Port: 443, Weight: 1, Role: "backup"})
		},
		"strategy": func(u *contract.Upstream) { u.Balance = "least_connections" },
		"probe":    func(u *contract.Upstream) { u.HealthTimeoutMS++ },
	} {
		t.Run(name, func(t *testing.T) {
			next := original
			next.Nodes = append([]contract.UpstreamNode(nil), original.Nodes...)
			change(&next)
			changed, err := connectionChanged(upstreamChange{Current: &original, Proposed: next})
			if err != nil || !changed {
				t.Fatalf("pool change failed to invalidate probe: %v", err)
			}
		})
	}
}
