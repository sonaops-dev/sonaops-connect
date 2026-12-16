package contract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func revisionForTest(t *testing.T, key string, definition Schema) SchemaRevision {
	t.Helper()
	digest, err := SchemaRevisionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	return SchemaRevision{Key: key, Revision: digest, Definition: definition}
}

func TestPinnedSchemaResolutionAndClosedReferences(t *testing.T) {
	one := revisionForTest(t, "order", Schema{Type: "object", Properties: map[string]Schema{"id": {Type: "string"}}, Required: []string{"id"}})
	two := revisionForTest(t, "order", Schema{Type: "object", Properties: map[string]Schema{"id": {Type: "string"}, "extra": {Type: "string"}}, Required: []string{"id"}})
	alias := revisionForTest(t, "order-alias", Schema{Reference: &SchemaReference{Key: one.Key, Revision: one.Revision}})
	ref := Schema{Reference: &SchemaReference{Key: alias.Key, Revision: alias.Revision}}
	catalog := []SchemaRevision{two, alias, one}
	before, _ := json.Marshal(catalog)
	resolved, err := ResolveSchemas(ref, catalog)
	if err != nil || len(resolved.Properties) != 1 || resolved.Properties["id"].Type != "string" {
		t.Fatalf("pinned revision drifted %+v %v", resolved, err)
	}
	after, _ := json.Marshal(catalog)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("resolution mutated catalog")
	}
	if _, err = ResolveSchemas(ref, []SchemaRevision{alias, two}); err == nil {
		t.Fatal("missing exact revision used another revision")
	}
	bad := one
	bad.Definition = two.Definition
	if _, err = ResolveSchemas(ref, []SchemaRevision{alias, bad}); err == nil {
		t.Fatal("digest tampering accepted")
	}
	for _, raw := range []string{
		`{"reference":{"key":"order","revision":"latest"}}`,
		`{"reference":{"key":"https://example.invalid/schema","revision":"sha256:` + strings.Repeat("a", 64) + `"}}`,
		`{"reference":{"key":"order","revision":"` + one.Revision + `"},"type":"string"}`,
	} {
		var schema Schema
		if json.Unmarshal([]byte(raw), &schema) == nil {
			t.Fatalf("invalid reference accepted %s", raw)
		}
	}
}

func TestSchemaClosurePrunesUnrelatedPrivateDefinitions(t *testing.T) {
	public := revisionForTest(t, "public", Schema{Type: "string"})
	private := revisionForTest(t, "private", Schema{Type: "string", Description: "not for callers"})
	route := Route{PublicRequest: RequestSpec{Body: &Schema{Reference: &SchemaReference{Key: public.Key, Revision: public.Revision}}}}
	closure, err := SchemaClosure([]Route{route}, []SchemaRevision{private, public})
	if err != nil || len(closure) != 1 || closure[0].Key != "public" {
		t.Fatalf("bad dependency closure %+v %v", closure, err)
	}
}

func TestSchemaReferenceExpansionBudgetIsCumulative(t *testing.T) {
	leaf := revisionForTest(t, "leaf", Schema{Type: "object", Properties: map[string]Schema{}})
	for i := 0; i < 40; i++ {
		leaf.Definition.Properties["field"+strings.Repeat("x", i)] = Schema{Type: "string"}
	}
	leaf = revisionForTest(t, "leaf", leaf.Definition)
	root := Schema{Type: "object", Properties: map[string]Schema{}}
	for i := 0; i < 10; i++ {
		root.Properties["copy"+strings.Repeat("x", i)] = Schema{Reference: &SchemaReference{Key: leaf.Key, Revision: leaf.Revision}}
	}
	if _, err := ResolveSchemas(root, []SchemaRevision{leaf}); err == nil {
		t.Fatal("repeated references exceeded node budget")
	}
}

func TestSnapshotReferenceRoundTripAttachesItsImmutableCatalog(t *testing.T) {
	snapshot := snapshotFixture()
	revision := revisionForTest(t, "query-category", Schema{Type: "string"})
	snapshot.Schemas = []SchemaRevision{revision}
	snapshot.Routes[0].PublicRequest.Query = map[string]Parameter{"category": {Schema: Schema{Reference: &SchemaReference{Key: revision.Key, Revision: revision.Revision}}}}
	raw, err := EncodeSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSnapshot(raw)
	if err != nil {
		t.Fatal("reference catalog was not attached before snapshot validation", err)
	}
	if _, err = Compile(decoded.Routes[0]); err != nil {
		t.Fatal(err)
	}
}

func TestPublicAPIProjectionRejectsMissingPinnedDependency(t *testing.T) {
	route := snapshotFixture().Routes[0]
	route.PublicResponse.Schema = &Schema{
		Reference: &SchemaReference{
			Key:      "missing-public-data",
			Revision: "sha256:" + strings.Repeat("a", 64),
		},
	}
	public, err := route.PublicAPI()
	if err == nil {
		t.Fatal("unresolved public schema was silently projected")
	}
	if public.ID != "" || public.PublicResponse.Schema != nil {
		t.Fatal("projection returned a partial authored model after resolution failed")
	}
}

func TestReferencedCELInputsAndTargetsCompileWithPinnedTypes(t *testing.T) {
	input := revisionForTest(t, "filtered-input", Schema{
		Type: "array",
		Items: &Schema{
			Type: "object",
			Properties: map[string]Schema{
				"name":    {Type: "string"},
				"publish": {Type: "boolean"},
			},
			Required: []string{"name", "publish"},
		},
	})
	output := revisionForTest(t, "filtered-output", Schema{
		Type:  "array",
		Items: &Schema{Type: "string"},
	})
	route := snapshotFixture().Routes[0]
	route.SchemaCatalog = []SchemaRevision{input, output}
	route.PublicResponse.Schema = &Schema{
		Reference: &SchemaReference{Key: output.Key, Revision: output.Revision},
	}
	expression := &Expression{
		Code: "items.filter(x, x.publish).map(x, x.name)",
		Inputs: map[string]ExpressionInput{
			"items": {
				Ref: "items",
				Schema: Schema{
					Reference: &SchemaReference{Key: input.Key, Revision: input.Revision},
				},
			},
		},
	}
	route.PublicResponse.Mapping = &Projection{Expression: expression}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	result := plan.Respond(200, map[string]any{
		"items": []any{
			map[string]any{"name": "public", "publish": true, "secret": "hidden"},
			map[string]any{"name": "excluded", "publish": false},
		},
	}, true, nil)
	if result.Code != "OK" || !reflect.DeepEqual(result.Data, []any{"public"}) {
		t.Fatalf("referenced expression did not filter typed input: %+v", result)
	}
	expression.Code = "items.map(x, x.secret)"
	if _, err := Compile(route); err == nil {
		t.Fatal("referenced input allowed an undeclared provider field")
	}
}
