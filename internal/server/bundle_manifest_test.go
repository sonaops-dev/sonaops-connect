package server

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPortableManifestIsolation(t *testing.T) {
	b := fixtureBundle()
	first, err := inspectBundle(b)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(first)
	if bytes.Contains(raw, []byte("/api/orders")) || bytes.Contains(raw, []byte("Order APIs")) {
		t.Fatal("configuration literal in manifest")
	}
	b.APIs[0].Definition.TimeoutMS = 5000
	second, err := inspectBundle(b)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest == second.Digest || first.APIs[0].Sections["timeout_ms"] == second.APIs[0].Sections["timeout_ms"] || first.APIs[0].Sections["path"] != second.APIs[0].Sections["path"] {
		t.Fatal("unrelated section changed")
	}
	b.APIs[0].GroupKey = "missing"
	if _, err := inspectBundle(b); err == nil {
		t.Fatal("missing dependency accepted")
	}
}
