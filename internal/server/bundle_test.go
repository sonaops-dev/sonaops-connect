package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func fixtureBundle() contract.APIBundle {
	return contract.APIBundle{
		APIVersion: contract.BundleVersion,
		Kind:       contract.BundleKind,
		Name:       "order-fixture",
		APIs: []contract.BundleAPI{{
			Key: "orders.get", GroupKey: "orders", UpstreamKey: "order-service",
			Definition: contract.APIDefinition{
				RequestMode: "transform", ResponseMode: "transform",
				PublicRequest: contract.RequestSpec{Format: "none"}, UpstreamRequest: contract.RequestSpec{Format: "none"},
				Name: "Orders", Method: "GET", Path: "/api/orders", UpstreamMethod: "GET", UpstreamPath: "/orders",
				PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 200}, Outcome: contract.Outcome{SuccessStatuses: []int{200}},
			},
		}},
		Groups: []contract.BundleGroup{{Key: "orders", Name: "Order APIs"}},
	}
}

func TestBundleContentDigestBindsDefinition(t *testing.T) {
	b := fixtureBundle()
	second := b.APIs[0]
	second.Key, second.Definition.Path = "orders.items", "/api/items"
	b.APIs = append(b.APIs, second)
	first, err := b.ContentDigest()
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(b.APIs)
	normalized, err := b.ContentDigest()
	if err != nil || first != normalized {
		t.Fatalf("reordered items changed the configuration digest: %v", err)
	}
	b.APIs[0].Definition.Description = "New description"
	changed, err := b.ContentDigest()
	if err != nil || changed == first {
		t.Fatalf("changed definition did not change the configuration digest: %v", err)
	}
}

func TestBundleRejectsLiteralCredentials(t *testing.T) {
	b := fixtureBundle()
	def := &b.APIs[0].Definition
	def.UpstreamRequest.Headers = map[string]contract.Parameter{"X-Api-Param-Credential": {Schema: contract.Schema{Type: "string"}}}
	def.Bindings = []contract.Binding{{
		Target: "header.X-Api-Param-Credential", Source: contract.Source{Kind: "credential", Ref: "upstream_identity"},
	}}
	if err := b.Validate(); err != nil {
		t.Fatalf("the configured upstream credential reference is portable: %v", err)
	}
	def.Bindings[0].Source = contract.Source{Kind: "fixed", Value: json.RawMessage(`"do-not-export"`)}
	if err := b.Validate(); err == nil {
		t.Fatal("literal header credential was accepted")
	}
}

func TestMergeBundleRoutesKeepsUnrelatedLiveDefinition(t *testing.T) {
	active := []contract.Route{{ID: "api-a", Method: "GET", Path: "/api/a", Name: "Active A"}, {ID: "api-b", Method: "GET", Path: "/api/b", Name: "Active B"}}
	targets := []bundleAPITarget{
		{Route: contract.Route{ID: "api-b", Method: "GET", Path: "/api/b", Name: "Updated B"}, Live: true, Change: bundleChange{Action: "update"}},
		{Route: contract.Route{ID: "api-c", Method: "GET", Path: "/api/c", Name: "Dormant C"}, Live: false, Change: bundleChange{Action: "update"}},
	}
	routes := mergeBundleRoutes(active, targets)
	if len(routes) != 2 || routes[0].Name != "Active A" || routes[1].Name != "Updated B" {
		t.Fatalf("unexpected scope of route merge: %+v", routes)
	}
}

func TestBundleDiagnosticBound(t *testing.T) {
	var report bundleReport
	for i := maxBundleDiagnostics; i >= 0; i-- {
		for range 2 {
			report.add(fmt.Sprintf("api.%03d", i), "/definition/path", "ROUTE_CONFLICT", "changeRoute")
		}
	}
	if report.failure() == nil || !report.Truncated || len(report.Diagnostics) != maxBundleDiagnostics || report.Diagnostics[0].ResourceKey != "api.000" || report.Diagnostics[99].ResourceKey != "api.099" {
		t.Fatalf("report not sorted, unique and bounded: %+v", report)
	}
}
