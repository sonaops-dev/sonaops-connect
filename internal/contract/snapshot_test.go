package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func snapshotFixture() Snapshot {
	upstream := Upstream{Revision: "test-revision",
		ID: "00000000-0000-4000-8000-000000000001", Name: "Fixture", Identifier: "fixture",
		Scheme: "https", Host: "provider.example.invalid", Port: 443, HealthPath: "/health",
		AllowCIDRs: []string{"192.0.2.10/32"}, TimeoutMS: 500, BreakerFailures: 2, BreakerCooldownMS: 1000,
	}
	return Snapshot{
		Policy:    DefaultRuntimePolicy(),
		Upstreams: []Upstream{upstream},
		Routes: []Route{{
			ID: "00000000-0000-4000-8000-000000000002", GroupID: "00000000-0000-4000-8000-000000000003",
			UpstreamRevision: "test-revision", UpstreamID: upstream.ID, Name: "café & <label>", Method: "GET", Path: "/api/v1/fixture",
			UpstreamMethod: "GET", UpstreamPath: "/", TimeoutMS: 500, RatePerMinute: 60,
			PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: 200}, Outcome: Outcome{SuccessStatuses: []int{200}},
		}},
	}
}

func TestSnapshotHashSurvivesReorderedJSON(t *testing.T) {
	want := snapshotFixture()
	raw, err := EncodeSnapshot(want)
	if err != nil {
		t.Fatal(err)
	}
	var doc snapshotDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(doc.Payload, &fields); err != nil {
		t.Fatal(err)
	}
	reordered := fmt.Sprintf(`{"payload":{"upstreams":%s,"routes":%s,"policy":%s},"schema_version":%d,"policy_hash":%q,"payload_hash":%q}`,
		fields["upstreams"], fields["routes"], fields["policy"], SnapshotSchemaVersion, doc.PolicyHash, doc.PayloadHash)
	reordered = strings.Replace(reordered, `café \u0026 \u003clabel\u003e`, `caf\u00e9 & <label>`, 1)
	got, err := DecodeSnapshot([]byte(reordered))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded snapshot mismatch: %+v %v", got, err)
	}
}

func TestSnapshotRejectsCorruptionAndAmbiguity(t *testing.T) {
	encoded, err := EncodeSnapshot(snapshotFixture())
	if err != nil {
		t.Fatal(err)
	}
	raw := string(encoded)
	var document snapshotDocument
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatal(err)
	}
	version := fmt.Sprintf(`"schema_version":%d`, SnapshotSchemaVersion)
	unknown := `{"routes":[],"upstreams":[{"unknown":true}]}`
	for name, input := range map[string]string{
		"changed policy digest":   strings.Replace(raw, document.PolicyHash, strings.Repeat("0", 64), 1),
		"changed upstream":        strings.Replace(raw, "provider.example.invalid", "other.example.invalid", 1),
		"unknown version":         strings.Replace(raw, version, `"schema_version":999`, 1),
		"case alias":              strings.Replace(raw, "schema_version", "SCHEMA_VERSION", 1),
		"duplicate version":       strings.Replace(raw, version, version+","+version, 1),
		"duplicate nested field":  strings.Replace(raw, `"name":"Fixture"`, `"name":"Fixture","name":"Fixture"`, 1),
		"trailing object":         raw + "{}",
		"unknown root field":      strings.Replace(raw, "{", `{"extra":null,`, 1),
		"unknown upstream field":  fmt.Sprintf(`{"schema_version":%d,"payload_hash":%q,"payload":%s}`, SnapshotSchemaVersion, hashSnapshotPayload([]byte(unknown)), unknown),
		"unversioned route array": "[]",
		"old release":             `{"schema_version":1,"payload_hash":"unused","routes":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeSnapshot([]byte(input)); err == nil {
				t.Fatal("accepted invalid snapshot")
			}
		})
	}
}

func TestSnapshotRejectsDanglingReferenceAndUsesEmptyArrays(t *testing.T) {
	missing := snapshotFixture()
	missing.Upstreams = nil
	if _, err := EncodeSnapshot(missing); err == nil {
		t.Fatal("accepted missing upstream")
	}
	raw, err := EncodeSnapshot(Snapshot{Policy: DefaultRuntimePolicy()})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := DecodeSnapshot(raw)
	if err != nil || empty.Routes == nil || empty.Upstreams == nil || len(empty.Routes)+len(empty.Upstreams) != 0 {
		t.Fatalf("invalid decoded empty snapshot: %+v %v", empty, err)
	}
}
