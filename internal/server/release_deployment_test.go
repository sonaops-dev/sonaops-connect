package server

import (
	"testing"
	"time"
)

func TestDeploymentRequiresEveryLiveInstance(t *testing.T) {
	now := time.Now()
	fresh := now.Add(-time.Second)
	good := deploymentInstance{SnapshotDigest: "sha256:test", ExpectedDigest: "sha256:test", ID: "one", Ready: true, LoadedGeneration: 4, RequiredGeneration: 4, LastSeen: &fresh, Deadline: now.Add(time.Second)}
	wrong := good
	wrong.SnapshotDigest = "sha256:wrong"
	if classifyDeployment([]deploymentInstance{wrong}, now) == "effective" {
		t.Fatal("wrong digest accepted")
	}
	pending := good
	pending.ID = "two"
	pending.LoadedGeneration = 3
	pending.Ready = false
	if got := classifyDeployment(nil, now); got != "submitted" {
		t.Fatal(got)
	}
	if got := classifyDeployment([]deploymentInstance{good, pending}, now); got != "deploying" {
		t.Fatal(got)
	}
	pending.Deadline = now.Add(-time.Second)
	if got := classifyDeployment([]deploymentInstance{good, pending}, now); got != "partially_failed" {
		t.Fatal(got)
	}
	if got := classifyDeployment([]deploymentInstance{good}, now); got != "effective" {
		t.Fatal(got)
	}
}
