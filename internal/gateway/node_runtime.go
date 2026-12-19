package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// Called with releaseMu held. Acquisitions are fenced at retirement.
func (s *Service) drainingSnapshots() []*snapshot {
	s.retired = slices.DeleteFunc(s.retired, func(old *snapshot) bool {
		old.mu.Lock()
		defer old.mu.Unlock()
		return old.inUse == 0
	})
	return slices.Clone(s.retired)
}

// A shared pool can span several snapshots. Report each superseded pool once,
// without copying old revision IDs, network locations or credentials.
func drainingRequests(id string, current *nodePool, retired []*snapshot) int {
	seen := map[*nodePool]bool{current: true}
	active := 0
	for _, old := range retired {
		u := old.upstreams[id]
		if u == nil || seen[u.pool] {
			continue
		}
		seen[u.pool] = true
		u.pool.mu.Lock()
		for _, n := range u.pool.nodes {
			active += n.active
		}
		u.pool.mu.Unlock()
	}
	return active
}

func (u *upstream) runtime(now time.Time) contract.UpstreamRuntime {
	out := contract.UpstreamRuntime{ObservedAt: now, ExpiresAt: now.Add(contract.NodeRuntimeTTL), Nodes: make([]contract.NodeRuntime, len(u.spec.Nodes))}
	p := u.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	primary := false
	index := 0
	for i, spec := range u.spec.Nodes {
		row := &out.Nodes[i]
		row.Role = spec.Role
		row.History = []contract.NodeProbe{}
		if spec.Role == "disabled" {
			row.State = "disabled"
			continue
		}
		n := p.nodes[index]
		index++
		row.First = n.first
		row.History = append(row.History, n.history...)
		row.Active = n.active
		switch {
		case n.down:
			row.State = n.ejection
		case !n.breaker.available(now):
			row.State = "circuit_open"
		case n.backup:
			row.State = "standby"
		default:
			row.State = "primary"
			primary = true
		}
	}
	if !primary {
		for i := range out.Nodes {
			if out.Nodes[i].State == "standby" {
				out.Nodes[i].State = "failover"
			}
		}
	}
	return out
}

// Transient observations are isolated from the durable release acknowledgement.
// Only publish for upstreams in this loaded snapshot. A failed write expires.
func (s *Service) publishRuntime(parent context.Context, instance string, current *snapshot, retired []*snapshot) {
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	pipe := s.resources.Redis.Pipeline()
	for id, u := range current.upstreams {
		if ctx.Err() != nil {
			return
		}
		view := u.runtime(time.Now().UTC())
		view.Draining = drainingRequests(id, u.pool, retired)
		data, err := json.Marshal(view)
		if err != nil {
			continue
		}
		pipe.Set(ctx, contract.NodeRuntimeKey(instance, current.generation, id), data, contract.NodeRuntimeTTL)
		if pipe.Len() >= 64 {
			if _, err := pipe.Exec(ctx); err != nil {
				slog.Warn("gateway runtime publication failed")
				return
			}
		}
	}
	if _, err := pipe.Exec(ctx); err != nil && parent.Err() == nil {
		slog.Warn("gateway runtime publication failed")
	}
}
