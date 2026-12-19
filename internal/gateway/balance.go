package gateway

import (
	"net"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// A pool belongs to one upstream revision. Only the scheduler, never a
// request or a probe, holds mu during selection and accounting.
type nodePool struct {
	mu            sync.Mutex
	nodes         []*backendNode
	least         bool
	fail, recover int
}

type backendNode struct {
	scheduleMu sync.Mutex
	nextProbe  time.Time
	first      *contract.NodeProbe
	history    []contract.NodeProbe
	ejection   string

	origin                                    url.URL
	weight                                    int
	backup                                    bool
	breaker                                   *circuit
	current, active                           int
	passiveFailures, probeFailures, successes int
	down                                      bool
	generation                                uint64
}

func newNodePool(spec contract.Upstream) *nodePool {
	p := &nodePool{least: spec.Balance == "least_connections", fail: spec.UnhealthyThreshold, recover: spec.HealthyThreshold}
	for _, n := range spec.Nodes {
		if n.Role == "disabled" {
			continue
		}
		p.nodes = append(p.nodes, &backendNode{
			origin: url.URL{Scheme: spec.Scheme, Host: net.JoinHostPort(n.Host, strconv.Itoa(n.Port))},
			weight: n.Weight, backup: n.Role == "backup",
			breaker: &circuit{threshold: spec.BreakerFailures, cooldown: time.Duration(spec.BreakerCooldownMS) * time.Millisecond},
		})
	}
	return p
}

func (p *nodePool) take(avoid *backendNode) *circuitSample {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for _, backup := range []bool{false, true} {
		var candidates [32]*backendNode
		eligible := candidates[:0]
		for _, node := range p.nodes {
			if node.backup != backup || node.down || node == avoid || !node.breaker.available(now) {
				continue
			}
			if p.least && len(eligible) > 0 {
				first := eligible[0]
				delta := node.active*first.weight - first.active*node.weight
				if delta > 0 {
					continue
				}
				if delta < 0 {
					eligible = eligible[:0]
				}
			}
			eligible = append(eligible, node)
		}
		// Smooth weighted round-robin among nodes tied for minimum load.
		var best *backendNode
		total := 0
		for _, node := range eligible {
			node.current += node.weight
			total += node.weight
			if best == nil || node.current > best.current {
				best = node
			}
		}
		if best != nil {
			epoch, ok := best.breaker.allow(now)
			if !ok {
				continue
			}
			best.current -= total
			best.active++
			return &circuitSample{pool: p, node: best, epoch: epoch, generation: best.generation}
		}
	}
	return nil
}

func (c *circuit) available(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.probe && !now.Before(c.openUntil)
}

func (sample *circuitSample) finish(observation circuitObservation) {
	p, n := sample.pool, sample.node
	p.mu.Lock()
	defer p.mu.Unlock()
	n.active--
	if n.generation != sample.generation {
		return
	}
	n.breaker.record(sample.epoch, time.Now(), observation)
	switch observation {
	case circuitSuccess:
		n.passiveFailures = 0
	case circuitFailure:
		n.passiveFailures++
		if n.passiveFailures >= p.fail {
			n.eject("passive_failure")
		}
	}
}

func (n *backendNode) eject(reason string) {
	n.ejection = reason
	n.down = true
	n.successes = 0
	n.current = 0
	n.generation++
}

// Passive successes cannot hide an unhealthy health endpoint. Probes never
// clear failures of business calls while a node is serving traffic.
func (p *nodePool) recordProbe(n *backendNode, generation uint64, result probeStatus) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if generation != n.generation {
		return
	}
	observation := contract.NodeProbe{At: time.Now().UTC(), Code: result.Code, LatencyMS: result.LatencyMS, Status: result.Status}
	if n.first == nil {
		n.first = &observation
	}
	if len(n.history) == 8 {
		copy(n.history, n.history[1:])
		n.history = n.history[:7]
	}
	n.history = append(n.history, observation)
	if result.Code != "credential_unavailable" {
		p.applyProbe(n, result.Code == "ok")
	}
}

func (p *nodePool) applyProbe(n *backendNode, healthy bool) {
	if !healthy {
		n.successes = 0
		if !n.down {
			n.probeFailures++
			if n.probeFailures >= p.fail {
				n.eject("probe_failure")
			}
		}
		return
	}
	n.probeFailures = 0
	if !n.down {
		return
	}
	n.successes++
	if n.successes >= p.recover {
		n.down = false
		n.generation++
		n.passiveFailures = 0
		n.successes = 0
		n.breaker.mu.Lock()
		n.breaker.probe = false
		n.breaker.mu.Unlock()
	}
}
