package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestSnapshotHashSurvivesReorderedJSON(t *testing.T) {
	routes := []Route{{ID: "first", Name: "café & <label>", TimeoutMS: 500, RatePerMinute: 60,
		Request: []Field{{From: "path.id", To: "path.id", Required: true}}}}
	raw, err := EncodeSnapshot(routes)
	if err != nil {
		t.Fatal(err)
	}
	var doc snapshotDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	canonical := string(doc.Routes)
	route := strings.Replace(canonical, `{"errors":null,"group_id":"","id":"first","method":"","name":"café \u0026 \u003clabel\u003e",`,
		`{"id": "first", "name": "caf\u00e9 & <label>", "group_id":"", "errors":null,"method":"",`, 1)
	if route == canonical {
		t.Fatal("test did not reorder payload")
	}
	reordered := fmt.Sprintf(`{ "routes": %s, "schema_version": 1, "payload_hash": %q }`, route, doc.PayloadHash)
	got, err := DecodeSnapshot([]byte(reordered))
	if err != nil || !reflect.DeepEqual(got, routes) {
		t.Fatalf("decoded route mismatch: %+v %v", got, err)
	}
}

func TestSnapshotRejectsCorruptionAndAmbiguity(t *testing.T) {
	encoded, err := EncodeSnapshot([]Route{{Name: "Before"}})
	if err != nil {
		t.Fatal(err)
	}
	raw := string(encoded)
	unknownField := `[{"name":"Route","unknown":true}]`
	for name, input := range map[string]string{
		"changed payload":        strings.Replace(raw, "Before", "After", 1),
		"unknown version":        strings.Replace(raw, `"schema_version":1`, `"schema_version":2`, 1),
		"case alias":             strings.Replace(raw, `"schema_version"`, `"SCHEMA_VERSION"`, 1),
		"duplicate version":      strings.Replace(raw, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		"duplicate nested field": strings.Replace(raw, `"name":"Before"`, `"name":"Before","name":"Before"`, 1),
		"trailing object":        raw + "{}",
		"unknown root field":     strings.Replace(raw, `{`, `{"extra":null,`, 1),
		"unknown route field":    fmt.Sprintf(`{"schema_version":1,"payload_hash":%q,"routes":%s}`, hashSnapshotPayload([]byte(unknownField)), unknownField),
		"null route":             "[null]",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeSnapshot([]byte(input)); err == nil {
				t.Fatal("accepted invalid snapshot")
			}
		})
	}
}

func TestSnapshotReadsLegacyAndUsesEmptyArrays(t *testing.T) {
	legacy, err := DecodeSnapshot([]byte(`[{"name":"Prior","request":null}]`))
	if err != nil || len(legacy) != 1 || legacy[0].Name != "Prior" {
		t.Fatalf("could not read legacy routes: %+v %v", legacy, err)
	}
	current, err := EncodeSnapshot(nil)
	if err != nil || !strings.Contains(string(current), `"routes":[]`) {
		t.Fatalf("invalid current empty snapshot: %s %v", current, err)
	}
	empty, err := DecodeSnapshot(current)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("invalid decoded empty snapshot: %+v %v", empty, err)
	}
}
