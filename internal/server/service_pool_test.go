package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestServicePoolRejectsAddressFields(t *testing.T) {
	for _, body := range []string{`{"address":"https://example.test"}`, `{"host":"example.test","port":443}`, `{"nodes":[{"address":"https://example.test"}]}`} {
		req := httptest.NewRequest("PUT", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if decode(w, req, &serviceInput{}) || w.Code != 400 {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestProbeRequiresExactEnabledPool(t *testing.T) {
	nodes := []contract.ServiceNode{
		{Host: "a.test", Port: 443, Role: "primary"},
		{Host: "b.test", Port: 443, Role: "disabled"},
		{Host: "c.test", Port: 8443, Role: "backup"},
	}
	first := serviceNodeProbe{Host: "a.test", Port: 443, Code: "ok"}
	last := serviceNodeProbe{Host: "c.test", Port: 8443, Code: "ok"}
	failed := last
	failed.Code = "timeout"
	for _, tc := range []struct {
		summary string
		results []serviceNodeProbe
		want    bool
	}{
		{"ok", nil, false},
		{"ok", []serviceNodeProbe{first}, false},
		{"ok", []serviceNodeProbe{first, last}, true},
		{"ok", []serviceNodeProbe{first, failed}, false},
		{"timeout", []serviceNodeProbe{first, failed}, true},
		{"ok", []serviceNodeProbe{last, first}, false},
		{"ok", []serviceNodeProbe{first, first}, false},
		{"ok", []serviceNodeProbe{first, last, last}, false},
		{"credential_unavailable", nil, true},
	} {
		p := serviceProbe{Code: tc.summary, Results: tc.results}
		if p.valid(nodes) != tc.want {
			t.Errorf("unexpected probe validation: %+v", p)
		}
	}
}

func TestPoolPolicyChangesInvalidateConnectionProof(t *testing.T) {
	original := contract.Service{
		Nodes:           []contract.ServiceNode{{Host: "a.test", Port: 443, Weight: 1, Role: "primary"}},
		Balance:         "weighted_round_robin",
		HealthTimeoutMS: 2000,
	}
	for name, change := range map[string]func(*contract.Service){
		"weight": func(u *contract.Service) { u.Nodes[0].Weight++ },
		"backup": func(u *contract.Service) {
			u.Nodes = append(u.Nodes, contract.ServiceNode{Host: "b.test", Port: 443, Weight: 1, Role: "backup"})
		},
		"strategy": func(u *contract.Service) { u.Balance = "least_connections" },
		"probe":    func(u *contract.Service) { u.HealthTimeoutMS++ },
	} {
		t.Run(name, func(t *testing.T) {
			next := original
			next.Nodes = append([]contract.ServiceNode(nil), original.Nodes...)
			change(&next)
			changed, err := connectionChanged(serviceChange{Current: &original, Proposed: next})
			if err != nil || !changed {
				t.Fatalf("pool change failed to invalidate probe: %v", err)
			}
		})
	}
}
