package contract

import (
	"strings"
	"testing"
)

func TestCanonicalBusinessAPIPath(t *testing.T) {
	const business = "demo/api/inventory/{id}"
	path, err := BuildBusinessAPIPath("v12", business)
	if err != nil || path != "/api/v12/"+business {
		t.Fatalf("unexpected public path %q: %v", path, err)
	}
	version, relative, err := ParseBusinessAPIPath(path)
	if err != nil || version != "v12" || relative != business {
		t.Fatalf("public path did not round trip: %q, %q, %v", version, relative, err)
	}
	for _, bad := range []string{"", "api/inventory", "/demo/inventory", "demo/v2/inventory", "v01/demo", "demo//inventory", "demo/{id}/{id}", "demo/inventory?foo=x"} {
		if _, err := BuildBusinessAPIPath("v1", bad); err == nil {
			t.Errorf("built path from invalid business template %q", bad)
		}
	}
	for _, bad := range []string{"/api/demo/inventory", "/api/v01/demo", "/api/v0/demo", "/api/V1/demo", "/api/v18446744073709551616/demo", "/api/v1/demo/v2", "/api/v1/api/demo", "/api/v1/"} {
		if _, _, err := ParseBusinessAPIPath(bad); err == nil {
			t.Errorf("accepted invalid public path %q", bad)
		}
	}
	const prefix = "/api/v1/"
	largeDotted := strings.Repeat("资", 85) + "."
	maxPath := prefix + strings.Repeat("a", 80) + "/" + largeDotted + "/" + strings.Repeat("b", 165) + "."
	for _, path := range []string{prefix + "demo/资料.json/{id}/{ID}", prefix + largeDotted, maxPath} {
		if _, _, err := ParseBusinessAPIPath(path); err != nil {
			t.Errorf("rejected valid public path %q: %v", path, err)
		}
	}
	for _, path := range []string{
		maxPath + "b",
		prefix + strings.Repeat("资", 86) + ".",
		prefix + "invalid?.json",
		prefix + "line\n.json",
	} {
		if _, _, err := ParseBusinessAPIPath(path); err == nil {
			t.Errorf("accepted invalid public path %q", path)
		}
	}
}

func TestPublishedBusinessPathsRequireMatchingVersionIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Route)
	}{
		{"missing", func(route *Route) { route.ConsumerVersion = nil }},
		{"mismatch", func(route *Route) { route.Path = "/api/v2/fixture" }},
		{"unversioned", func(route *Route) { route.Path = "/api/fixture" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := snapshotFixture()
			tc.change(&snapshot.Routes[0])
			if _, err := EncodeSnapshot(snapshot); err == nil {
				t.Fatal("snapshot accepted an invalid public path or version identity")
			}
			bundle := schemaSecretBundle(snapshot.Routes[0], nil)
			if err := bundle.Validate(); err == nil {
				t.Fatal("Bundle accepted an invalid public path or version identity")
			}
		})
	}
}
