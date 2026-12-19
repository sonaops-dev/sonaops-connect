package server

import (
	"encoding/json"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"testing"
	"time"
)

func TestNodeRuntimeFreshness(t *testing.T) {
	now := time.Now()
	data, _ := json.Marshal(contract.UpstreamRuntime{ObservedAt: now, ExpiresAt: now.Add(contract.NodeRuntimeTTL), Nodes: []contract.NodeRuntime{{State: "disabled"}}})
	item := upstreamDeploymentInstance{}
	item.readRuntime(string(data), now)
	if item.Runtime != nil {
		t.Fatal("mismatched topology")
	}
	item.LoadedAddresses = []string{"one"}
	item.readRuntime(string(data), now.Add(contract.NodeRuntimeTTL))
	if item.Runtime != nil {
		t.Fatal("expired observation")
	}
	item.readRuntime(string(data), now)
	if item.Runtime == nil {
		t.Fatal("missing observation")
	}
	key := contract.NodeRuntimeKey("instance", 1, "upstream")
	if key == contract.NodeRuntimeKey("different", 1, "upstream") || key == contract.NodeRuntimeKey("instance", 2, "upstream") || key == contract.NodeRuntimeKey("instance", 1, "other") {
		t.Fatal("snapshot scope collision")
	}
}
