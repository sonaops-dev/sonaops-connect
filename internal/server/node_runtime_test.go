package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestNodeRuntimeFreshness(t *testing.T) {
	now := time.Now()
	data, _ := json.Marshal(contract.ServiceRuntime{ObservedAt: now, ExpiresAt: now.Add(contract.NodeRuntimeTTL), Nodes: []contract.NodeRuntime{{State: "disabled"}}})
	item := serviceDeploymentInstance{}
	item.readRuntime(string(data), now)
	if item.Runtime != nil {
		t.Fatal("mismatched topology")
	}
	item.LoadedAddresses = []string{"one"}
	item.readRuntime(string(data), now.Add(-2*time.Second))
	if item.Runtime != nil {
		t.Fatal("future observation")
	}
	item.readRuntime(string(data), now.Add(contract.NodeRuntimeTTL))
	if item.Runtime != nil {
		t.Fatal("expired observation")
	}
	item.readRuntime(string(data), now)
	if item.Runtime == nil {
		t.Fatal("missing observation")
	}
	key := contract.NodeRuntimeKey("instance", 1, "service")
	if key == contract.NodeRuntimeKey("different", 1, "service") || key == contract.NodeRuntimeKey("instance", 2, "service") || key == contract.NodeRuntimeKey("instance", 1, "other") {
		t.Fatal("snapshot scope collision")
	}
}
