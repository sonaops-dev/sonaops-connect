package gateway

import (
	"context"
	"time"
)

// Only live releases schedule probes. Keep the deadline on the shared node
// so unrelated publications cannot keep postponing a recovery check.
func (s *Service) startHealthChecks(release *snapshot) {
	ctx, cancel := context.WithCancel(s.lifecycle)
	release.stopHealth = cancel
	for _, u := range release.upstreams {
		for _, node := range u.pool.nodes {
			go s.watchNode(ctx, release, u, node)
		}
	}
}

func (s *Service) watchNode(ctx context.Context, release *snapshot, u *upstream, node *backendNode) {
	interval := time.Duration(u.spec.HealthIntervalMS) * time.Millisecond
	for ctx.Err() == nil {
		node.scheduleMu.Lock()
		if node.nextProbe.IsZero() {
			node.nextProbe = time.Now().Add(interval)
		}
		delay := time.Until(node.nextProbe)
		node.scheduleMu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		select {
		case <-ctx.Done():
			return
		case s.healthSlots <- struct{}{}:
		}
		if !release.acquire() {
			<-s.healthSlots
			return
		}
		s.checkNode(ctx, u, node, interval)
		release.release()
		<-s.healthSlots
	}
}

// Serialize only probes of the same node across a snapshot handoff. Never
// hold the scheduling pool's selection lock during network or credential I/O.
func (s *Service) checkNode(ctx context.Context, u *upstream, node *backendNode, interval time.Duration) {
	node.scheduleMu.Lock()
	defer node.scheduleMu.Unlock()
	start := time.Now()
	if ctx.Err() != nil || start.Before(node.nextProbe) {
		return
	}
	u.pool.mu.Lock()
	generation := node.generation
	u.pool.mu.Unlock()
	result := s.probeNode(ctx, u, node)
	if ctx.Err() == nil {
		node.nextProbe = start.Add(interval)
		if result.Code != "credential_unavailable" {
			u.pool.observeProbe(node, generation, result.Code == "ok")
		}
	}
}
