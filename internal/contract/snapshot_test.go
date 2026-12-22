package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func snapshotFixture() Snapshot {
	service := Service{Authentication: ServiceAuthentication{Type: "signed_identity"}, CallerIdentity: CallerIdentity{Type: "signed_jwt"}, Revision: "test-revision",
		ID: "00000000-0000-4000-8000-000000000001", Identifier: "fixture",
		Scheme: "https", Nodes: []ServiceNode{{Host: "provider.example.invalid", Port: 443, Weight: 1, Role: "primary"}},
		Balance: "weighted_round_robin", HealthIntervalMS: 10000, HealthTimeoutMS: 2000, UnhealthyThreshold: 3, HealthyThreshold: 2, HealthPath: "/health",
		AllowCIDRs: []string{"192.0.2.10/32"}, Governance: &GovernanceLimits{TimeoutMS: 500}, BreakerFailures: 2, BreakerCooldownMS: 1000,
	}
	return Snapshot{
		Policy:   DefaultRuntimePolicy(),
		Services: []Service{service},
		Routes: []Route{{
			ID: "00000000-0000-4000-8000-000000000002", GroupID: "00000000-0000-4000-8000-000000000003",
			ProductID: "00000000-0000-4000-8000-000000000004", Product: "Fixture product",
			ServiceID: service.ID, Name: "café & <label>", Method: "GET", Path: "/api/v1/fixture",
			ConsumerVersion: &ConsumerVersion{FamilyID: "fixture", Version: "v1", State: ConsumerActive},
			ServiceMethod:   "GET", ServicePath: "/", TimeoutMS: 500, RatePerMinute: 60,
			RequestMode: "transform", ResponseMode: "transform",
			PublicRequest: RequestSpec{Format: "none"}, ServiceRequest: RequestSpec{Format: "none"}, PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: 200}, Outcome: Outcome{SuccessStatuses: []int{200}},
		}},
	}
}

func TestSnapshotHashSurvivesReorderedJSON(t *testing.T) {
	want := NormalizeSnapshot(snapshotFixture())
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
	reordered := fmt.Sprintf(`{"payload":{"inbound":[],"schemas":%s,"services":%s,"routes":%s,"policy":%s},"schema_version":%d,"policy_hash":%q,"payload_hash":%q,"compiler_digest":%q}`,
		fields["schemas"], fields["services"], fields["routes"], fields["policy"], SnapshotSchemaVersion, doc.PolicyHash, doc.PayloadHash, CompilerDigest())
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
	unknownTree, err := parseSnapshotJSON([]byte(strings.Replace(string(document.Payload), `"host":`, `"unknown":true,"host":`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	unknownPayload, err := json.Marshal(unknownTree)
	if err != nil {
		t.Fatal(err)
	}
	unknown := string(unknownPayload)
	for name, input := range map[string]string{
		"changed policy digest":   strings.Replace(raw, document.PolicyHash, strings.Repeat("0", 64), 1),
		"changed service":         strings.Replace(raw, "provider.example.invalid", "other.example.invalid", 1),
		"compiler mismatch":       strings.Replace(raw, CompilerDigest(), "sha256:"+strings.Repeat("0", 64), 1),
		"unknown version":         strings.Replace(raw, version, `"schema_version":999`, 1),
		"case alias":              strings.Replace(raw, "schema_version", "SCHEMA_VERSION", 1),
		"duplicate version":       strings.Replace(raw, version, version+","+version, 1),
		"duplicate nested field":  strings.Replace(raw, `"host":"provider.example.invalid"`, `"host":"provider.example.invalid","host":"provider.example.invalid"`, 1),
		"trailing object":         raw + "{}",
		"unknown root field":      strings.Replace(raw, "{", `{"extra":null,`, 1),
		"unknown service field":   fmt.Sprintf(`{"schema_version":%d,"compiler_digest":%q,"policy_hash":%q,"payload_hash":%q,"payload":%s}`, SnapshotSchemaVersion, CompilerDigest(), document.PolicyHash, hashSnapshotPayload([]byte(unknown)), unknown),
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
	missing.Services = nil
	if _, err := EncodeSnapshot(missing); err == nil {
		t.Fatal("accepted missing service")
	}
	raw, err := EncodeSnapshot(Snapshot{Policy: DefaultRuntimePolicy()})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := DecodeSnapshot(raw)
	if err != nil || empty.Routes == nil || empty.Services == nil || len(empty.Routes)+len(empty.Services) != 0 {
		t.Fatalf("invalid decoded empty snapshot: %+v %v", empty, err)
	}
}

func TestSnapshotCollectionPermutationHasOneEncodingWithoutMutation(t *testing.T) {
	first := snapshotFixture()
	secondRoute := first.Routes[0]
	secondRoute.ID = "00000000-0000-4000-8000-000000000004"
	secondRoute.Path = "/api/v1/another"
	secondRoute.ConsumerVersion = &ConsumerVersion{FamilyID: "another", Version: "v1", State: ConsumerActive}
	first.Routes = append(first.Routes, secondRoute)
	otherService := first.Services[0]
	otherService.ID = "00000000-0000-4000-8000-000000000005"
	otherService.Identifier = "another-provider"
	first.Services = append(first.Services, otherService)
	permuted := first
	permuted.Routes = []Route{first.Routes[1], first.Routes[0]}
	permuted.Services = []Service{otherService, first.Services[0]}
	before, _ := json.Marshal(permuted)
	encoded, err := EncodeSnapshot(first)
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := EncodeSnapshot(permuted)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != string(reordered) {
		t.Fatal("collection permutation changed canonical envelope or payload hash")
	}
	after, _ := json.Marshal(permuted)
	if string(before) != string(after) {
		t.Fatal("encoding mutated caller collection order")
	}
	normalized := NormalizeSnapshot(permuted)
	normalized.Routes[0].Name = "changed copy"
	normalized.Services[0].Nodes[0].Host = "changed-copy.example.invalid"
	untouched, _ := json.Marshal(permuted)
	if string(before) != string(untouched) {
		t.Fatal("normalized collections alias caller slices")
	}
	// A verified input envelope can contain a set in a different order;
	// decoding still returns the same canonical in-memory snapshot.
	var doc snapshotDocument
	if err = json.Unmarshal(encoded, &doc); err != nil {
		t.Fatal(err)
	}
	permuted.Inbound = []InboundRevision{}
	permuted.Schemas = []SchemaRevision{}
	rawPermutation, err := json.Marshal(permuted)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := parseSnapshotJSON(rawPermutation)
	if err != nil {
		t.Fatal(err)
	}
	doc.Payload, err = json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	doc.PayloadHash = hashSnapshotPayload(doc.Payload)
	incoming, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSnapshot(incoming)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Routes[0].ID != first.Routes[0].ID || decoded.Services[0].ID != first.Services[0].ID {
		t.Fatal("decoded snapshot collections are not ordered by identity")
	}
	empty, err := EncodeSnapshot(Snapshot{Policy: DefaultRuntimePolicy()})
	if err != nil {
		t.Fatal(err)
	}
	arrays, err := EncodeSnapshot(Snapshot{Policy: DefaultRuntimePolicy(), Routes: []Route{}, Services: []Service{}})
	if err != nil || string(empty) != string(arrays) {
		t.Fatal("nil and empty snapshot collections differ")
	}
}

func BenchmarkDecodeSnapshot100Routes(b *testing.B) {
	fixture := snapshotFixture()
	base := fixture.Routes[0]
	fixture.Routes = nil
	for i := range 100 {
		route := base
		route.ID = fmt.Sprintf("00000000-0000-4000-8000-%012x", i+100)
		route.Path = fmt.Sprintf("/api/v1/fixture-%d", i)
		route.ConsumerVersion = &ConsumerVersion{FamilyID: fmt.Sprintf("fixture-%d", i), Version: "v1", State: ConsumerActive}
		fixture.Routes = append(fixture.Routes, route)
	}
	raw, err := EncodeSnapshot(fixture)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("SeparateValidationAndCompile", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			snapshot, err := DecodeSnapshot(raw)
			if err != nil {
				b.Fatal(err)
			}
			for _, route := range snapshot.Routes {
				expanded, err := ResolveRouteSchemas(route, snapshot.Schemas)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := Compile(expanded); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("ReuseValidatedPlans", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, routes, err := DecodeCompiledSnapshot(raw)
			if err != nil || len(routes) != len(fixture.Routes) {
				b.Fatalf("unexpected compiled snapshot: %d routes: %v", len(routes), err)
			}
		}
	})
}
