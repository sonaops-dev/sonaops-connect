package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func schemaSecretBundle(route Route, schemas []SchemaRevision) APIBundle {
	return APIBundle{
		APIVersion: BundleVersion, Kind: BundleKind, Name: "secret-check",
		Products: []BundleProduct{{Key: "product", Name: "Product"}},
		Groups:   []BundleGroup{{Key: "group", Name: "Group", ProductKey: "product"}}, Schemas: schemas,
		APIs: []BundleAPI{{
			Key: "api", GroupKey: "group", ServiceKey: "service", Definition: DefinitionOf(route),
		}},
	}
}

func TestBundleRejectsSensitiveLiteralsThroughSchemaReferences(t *testing.T) {
	route := snapshotFixture().Routes[0]
	scalar := revisionForTest(t, "shared-value", Schema{Type: "string", Enum: []json.RawMessage{json.RawMessage(`"opaque-value"`)}})
	alias := revisionForTest(t, "alias", Schema{Reference: &SchemaReference{Key: scalar.Key, Revision: scalar.Revision}})
	route.PublicRequest.Query = map[string]Parameter{"api_key": {Schema: Schema{Reference: &SchemaReference{Key: alias.Key, Revision: alias.Revision}}}}
	bundle := schemaSecretBundle(route, []SchemaRevision{scalar, alias})
	if err := bundle.Validate(); err == nil || !strings.Contains(err.Error(), "credential literal") {
		t.Fatalf("credential escaped through referenced scalar: %v", err)
	}
	route.PublicRequest.Query = map[string]Parameter{"category": {Schema: Schema{Reference: &SchemaReference{Key: alias.Key, Revision: alias.Revision}}}}
	if err := schemaSecretBundle(route, []SchemaRevision{scalar, alias}).Validate(); err != nil {
		t.Fatalf("ordinary reusable enum rejected: %v", err)
	}
}

func TestBundleRejectsCredentialsInInlineAndReferencedSSEEventSchemas(t *testing.T) {
	for _, reference := range []bool{false, true} {
		route := streamFixture()
		event := route.PublicResponse.Events["delta"]
		field := event.Schema.Properties["text"]
		field.Enum = []json.RawMessage{json.RawMessage(`"Bearer not-exportable"`)}
		event.Schema.Properties["text"] = field
		library := []SchemaRevision{}
		if reference {
			shared := revisionForTest(t, "event-data", event.Schema)
			library = append(library, shared)
			event.Schema = Schema{Reference: &SchemaReference{Key: shared.Key, Revision: shared.Revision}}
		}
		route.PublicResponse.Events["delta"] = event
		if err := schemaSecretBundle(route, library).Validate(); err == nil || !strings.Contains(err.Error(), "credential literal") {
			t.Fatalf("event credential escaped (reference=%v):%v", reference, err)
		}
	}
}
