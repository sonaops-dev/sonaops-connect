package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestPortableManifestIsolation(t *testing.T) {
	b := fixtureBundle()
	first, err := inspectBundle(b)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(first)
	if bytes.Contains(raw, []byte("/api/v1/orders")) || bytes.Contains(raw, []byte("Order APIs")) {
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

// Exercise the actual wire producer and reader on both sides of the file handoff.
func verifyPortableManifests(t *testing.T, ctx context.Context, target *service, source contract.APIBundle, version int64, other string) {
	t.Helper()
	second, err := target.exportBundle(ctx, bundleExportInput{Name: source.Name, VersionID: version, APIKeys: []string{source.APIs[0].Key, other}})
	if err != nil {
		t.Fatal(err)
	}
	state := func() (out [4]int64) {
		if err := target.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM management.change_sets),
 (SELECT count(*) FROM management.apis), (SELECT sum(draft_generation) FROM management.apis),
 (SELECT version_id FROM gateway.active)`).Scan(&out[0], &out[1], &out[2], &out[3]); err != nil {
			t.Fatal(err)
		}
		return
	}
	inspect := func(bundle contract.APIBundle) portableManifest {
		raw, err := json.Marshal(bundle)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/bundles/manifest", bytes.NewReader(raw)).WithContext(ctx)
		w := httptest.NewRecorder()
		target.inspectBundleHTTP(w, req)
		var result portableManifest
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("manifest failed: %d %s", w.Code, w.Body.String())
		}
		return result
	}
	before := state()
	a, b := inspect(source), inspect(second)
	if len(a.APIs) != 1 || len(b.APIs) != 2 || a.Digest == b.Digest || !reflect.DeepEqual(a, inspect(source)) {
		t.Fatal("expected source without local binding and two distinct stable manifests")
	}
	for _, api := range b.APIs {
		if api.Key == other {
			continue
		}
		if a.APIs[0].Key != api.Key || a.APIs[0].Service == api.Service || !reflect.DeepEqual(a.APIs[0].Sections, api.Sections) {
			t.Fatalf("expected only an environment binding difference: %+v", api)
		}
	}
	if after := state(); after != before {
		t.Fatalf("manifest mutated target %v -> %v", before, after)
	}
}
