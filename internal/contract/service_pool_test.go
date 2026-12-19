package contract

import (
	"fmt"
	"testing"
)

func TestServicePoolValidation(t *testing.T) {
	for name, change := range map[string]func(*Service){
		"missing strategy":   func(u *Service) { u.Balance = "" },
		"unknown strategy":   func(u *Service) { u.Balance = "random" },
		"no nodes":           func(u *Service) { u.Nodes = nil },
		"no primary":         func(u *Service) { u.Nodes[0].Role = "backup" },
		"malformed host":     func(u *Service) { u.Nodes[0].Host = "example.test/path" },
		"invalid port":       func(u *Service) { u.Nodes[0].Port = 65536 },
		"invalid role":       func(u *Service) { u.Nodes[0].Role = "active" },
		"no weight":          func(u *Service) { u.Nodes[0].Weight = 0 },
		"weight limit":       func(u *Service) { u.Nodes[0].Weight = 101 },
		"duplicate endpoint": func(u *Service) { n := u.Nodes[0]; n.Role = "disabled"; u.Nodes = append(u.Nodes, n) },
		"interval":           func(u *Service) { u.HealthIntervalMS = 999 },
		"timeout":            func(u *Service) { u.HealthTimeoutMS = 99 },
		"overlap":            func(u *Service) { u.HealthIntervalMS = 1000; u.HealthTimeoutMS = 1001 },
		"failure threshold":  func(u *Service) { u.UnhealthyThreshold = 0 },
		"recovery threshold": func(u *Service) { u.HealthyThreshold = 101 },
	} {
		t.Run(name, func(t *testing.T) {
			u := snapshotFixture().Services[0]
			change(&u)
			if err := u.Validate(); err == nil {
				t.Fatal("invalid pool accepted")
			}
		})
	}
}

func TestServicePoolCapacity(t *testing.T) {
	u := snapshotFixture().Services[0]
	u.Balance = "least_connections"
	for i := 1; i <= 32; i++ {
		u.Nodes = append(u.Nodes, ServiceNode{Host: fmt.Sprintf("node%d.example.test", i), Port: 443, Weight: 100, Role: "backup"})
		if len(u.Nodes) == 32 {
			u.Nodes[1].Role = "disabled"
			if err := u.Validate(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := u.Validate(); err == nil {
		t.Fatal("accepted 33 nodes")
	}
}
