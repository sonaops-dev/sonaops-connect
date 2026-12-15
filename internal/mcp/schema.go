package managementmcp

import (
	"encoding/json"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sonaops/sonaops-openapi/internal/contract"
)

// SchemaFor describes the supported wire representation of a management
// contract, including its recursive definitions and custom JSON types.
func SchemaFor[T any](overrides map[reflect.Type]*jsonschema.Schema) (*jsonschema.Schema, error) {
	types := map[reflect.Type]*jsonschema.Schema{
		// Enumerate all JSON types so pointer inference also keeps every
		// non-null value. An empty schema turns into a null-only schema
		// when inferred for a pointer field.
		reflect.TypeFor[json.RawMessage]():     {Types: []string{"null", "boolean", "number", "string", "array", "object"}},
		reflect.TypeFor[json.Number]():         {Type: "number"},
		reflect.TypeFor[contract.Schema]():     definitionRef("schema"),
		reflect.TypeFor[contract.Projection](): definitionRef("projection"),
		reflect.TypeFor[contract.Source]():     definitionRef("source"),
	}
	for value, schema := range overrides {
		types[value] = schema
	}
	root, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: types})
	if err != nil {
		return nil, err
	}
	root.Defs = managementDefinitions()
	return root, nil
}

func definitionRef(name string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Ref: "#/$defs/" + name}
}

func managementDefinitions() map[string]*jsonschema.Schema {
	stringField := func() *jsonschema.Schema { return &jsonschema.Schema{Type: "string"} }
	integerField := func() *jsonschema.Schema { return &jsonschema.Schema{Type: "integer"} }
	numberField := func() *jsonschema.Schema { return &jsonschema.Schema{Type: "number"} }
	primitiveType := func() *jsonschema.Schema {
		return &jsonschema.Schema{
			Type: "string",
			Enum: []any{"object", "array", "string", "integer", "number", "boolean"},
		}
	}
	return map[string]*jsonschema.Schema{
		"schema": {
			Type: "object", Required: []string{"type"}, AdditionalProperties: falseSchema(),
			Properties: map[string]*jsonschema.Schema{
				"type": {AnyOf: []*jsonschema.Schema{
					primitiveType(),
					{Type: "array", PrefixItems: []*jsonschema.Schema{primitiveType(), {Type: "string", Enum: []any{"null"}}},
						MinItems: new(2), MaxItems: new(2)},
				}},
				"properties":           {Type: "object", AdditionalProperties: definitionRef("schema")},
				"required":             {Type: "array", Items: stringField()},
				"items":                definitionRef("schema"),
				"minimum":              numberField(),
				"maximum":              numberField(),
				"minLength":            integerField(),
				"maxLength":            integerField(),
				"minItems":             integerField(),
				"maxItems":             integerField(),
				"format":               stringField(),
				"enum":                 {Type: "array"},
				"description":          stringField(),
				"default":              {},
				"additionalProperties": {Type: "boolean", Enum: []any{false}},
			},
		},
		"projection": {
			Type: "object", AdditionalProperties: falseSchema(),
			Properties: map[string]*jsonschema.Schema{
				"from":       stringField(),
				"properties": {Type: "object", AdditionalProperties: definitionRef("projection")},
				"items":      definitionRef("projection"),
				"conversion": definitionRef("conversion"),
				"when":       definitionRef("predicate"),
			},
		},
		"source": {
			Type: "object", Required: []string{"kind"}, AdditionalProperties: falseSchema(),
			Properties: map[string]*jsonschema.Schema{
				"kind":       stringField(),
				"ref":        stringField(),
				"value":      {},
				"parts":      {Type: "array", Items: definitionRef("source")},
				"conversion": definitionRef("conversion"),
			},
		},
		"conversion": {
			Type: "object", Required: []string{"kind"}, AdditionalProperties: falseSchema(),
			Properties: map[string]*jsonschema.Schema{"kind": stringField(), "values": {Type: "object"}},
		},
		"predicate": {
			Type: "object", Required: []string{"path", "equals"}, AdditionalProperties: falseSchema(),
			Properties: map[string]*jsonschema.Schema{"path": stringField(), "equals": {}},
		},
	}
}

func falseSchema() *jsonschema.Schema {
	return &jsonschema.Schema{Not: &jsonschema.Schema{}}
}
