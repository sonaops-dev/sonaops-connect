package contract

import (
	"strconv"
	"time"
)

const NodeRuntimeTTL = 12 * time.Second

// A stale observation must never be paired with a newer node configuration.
func NodeRuntimeKey(instance string, generation int64, upstream string) string {
	return "sonaops:node-runtime:" + instance + ":" + strconv.FormatInt(generation, 10) + ":" + upstream
}

type NodeProbe struct {
	At        time.Time `json:"at"`
	Code      string    `json:"code"`
	LatencyMS int64     `json:"latency_ms"`
	Status    int       `json:"status,omitempty"`
}

type NodeRuntime struct {
	Role    string      `json:"role"`
	State   string      `json:"state"`
	Active  int         `json:"active"`
	First   *NodeProbe  `json:"first,omitempty"`
	History []NodeProbe `json:"history"`
}

type UpstreamRuntime struct {
	ObservedAt time.Time     `json:"observed_at"`
	ExpiresAt  time.Time     `json:"expires_at"`
	Draining   int           `json:"draining"`
	Nodes      []NodeRuntime `json:"nodes"`
}
