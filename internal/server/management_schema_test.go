package server

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func validateWire(t *testing.T, schema *jsonschema.Schema, value any) {
	t.Helper()
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if err = resolved.Validate(decoded); err != nil {
		t.Fatalf("wire schema rejected %s: %v", raw, err)
	}
}

func TestManagementSchemasDescribeTransformationAndRuntimeContracts(t *testing.T) {
	route := fixtureBundle().APIs[0].Definition.Route("00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002")
	route.Governance = &contract.GovernanceLimits{MaxStreamsPerApplication: 10}
	route.CallPolicy = &contract.CallPolicy{PublicSemantics: "safe", ServiceSemantics: "safe"}
	expression := &contract.Expression{Code: "value", Inputs: map[string]contract.ExpressionInput{"value": {Ref: "value", Schema: contract.Schema{Type: "integer"}}}}
	route.PublicResponse = contract.ResponseSpec{Mode: "events", Format: "sse", Status: 200, Events: map[string]contract.EventSpec{
		"delta": {From: "token", Schema: contract.Schema{Type: "integer"}, Mapping: contract.Projection{Expression: expression}},
	}}
	route.StreamPolicy = &contract.StreamPolicy{Kind: "subscription", Resume: "none", IdleTimeoutMS: 45000, HeartbeatIntervalMS: 1000, MaxDurationMS: 60000, MaxEventBytes: 4096, MaxEvents: 100, MaxBytes: 65536}
	route.Bindings = []contract.Binding{{Target: "body.value", Source: contract.Source{Kind: "expression", Expression: expression}}}
	route.Outcome.Success = &contract.Predicate{Expression: &contract.Expression{Code: "value > 0", Inputs: expression.Inputs}}
	validateWire(t, managementSchema[mcpDraftInput](), mcpDraftInput{Key: "schema.events", Route: route, Generation: 3})
	validateWire(t, managementSchema[apiDraftForm](), apiDraftForm{Route: route, Generation: 3})
	validateWire(t, managementSchema[api](), api{Route: route, Generation: 3, PublicationStatus: contract.APIDraft})
	public, err := route.PublicAPI()
	if err != nil {
		t.Fatal(err)
	}
	validateWire(t, managementSchema[contract.PublicAPI](), public)
	validateWire(t, managementSchema[grantPreview](), grantPreview{Added: []string{}, Removed: []string{}, AffectedApplications: []string{}})
}

func TestManagementStateSchemasRejectUnknownValues(t *testing.T) {
	for _, test := range []struct {
		schema *jsonschema.Schema
		value  string
	}{
		{managementSchema[contract.ReleaseKind](), "unknown"},
		{managementSchema[contract.APIPublicationStatus](), ""},
		{managementSchema[contract.TestEvidenceStatus](), "unknown"},
		{managementSchema[contract.RecordedTestEvidenceStatus](), "none"},
		{managementSchema[contract.APIPublishBlocker](), ""},
	} {
		resolved, err := test.schema.Resolve(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := resolved.Validate(test.value); err == nil {
			t.Fatalf("%v accepted an invalid value %q", test.schema.Enum, test.value)
		}
		for _, value := range test.schema.Enum {
			if err := resolved.Validate(value); err != nil {
				t.Errorf("%v rejected declared value %q: %v", test.schema.Enum, value, err)
			}
		}
	}
}

func TestPredicateExpressionSurvivesWireRoundTrip(t *testing.T) {
	p := contract.Predicate{Expression: &contract.Expression{Code: "true", Inputs: map[string]contract.ExpressionInput{}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var decoded contract.Predicate
	if err = contract.DecodeDocument(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Path != "" || len(decoded.Equals) > 0 || decoded.Expression == nil {
		t.Fatalf("mixed predicate wire representations: %s", raw)
	}
	validateWire(t, managementSchema[contract.Predicate](), p)
}

func TestServiceReferencesUseStrictProjection(t *testing.T) {
	schema := managementSchema[serviceReferences]()
	validateWire(t, schema, serviceReferences{})
	for _, status := range []serviceReferenceStatus{
		serviceReferencePublished, serviceReferenceUnpublished, serviceReferencePendingAttach, serviceReferencePendingSwitch,
	} {
		validateWire(t, schema, serviceReferences{{
			ID: "a", Name: "Orders", Method: "GET", Path: "/api/orders", ServicePath: "/orders", Status: status,
		}})
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		`null`,
		`[{"id":"a","name":"Orders","published":true,"draft":false}]`,
		`[{"id":"a","name":"Orders","method":"GET","path":"/api/orders","service_path":"/orders","status":"other"}]`,
	} {
		var decoded any
		if err := json.Unmarshal([]byte(invalid), &decoded); err != nil {
			t.Fatal(err)
		}
		if err := resolved.Validate(decoded); err == nil {
			t.Fatalf("wire schema accepted an invalid service reference: %s", invalid)
		}
	}
}

func TestServiceManagementSeparatesRegistrationAndEditingFields(t *testing.T) {
	create := managementSchema[serviceCreateInput]()
	update := managementSchema[serviceUpdateInput]()
	spec := serviceInput{
		Name: "Orders", Description: "Order lookup", Nodes: []contract.ServiceNode{}, AllowCIDRs: []string{},
		Authentication: contract.ServiceAuthentication{Type: "none"}, CallerIdentity: contract.CallerIdentity{Type: "none"},
	}
	validateWire(t, create, serviceCreateInput{serviceInput: spec, OwnerProductID: "product"})
	validateWire(t, update, serviceUpdateInput{serviceInput: spec, EditGeneration: 1})
	for _, tc := range []struct {
		schema    *jsonschema.Schema
		forbidden []string
	}{
		{create, []string{"generation", "edit_generation"}},
		{update, []string{"generation", "owner_product_id", "identifier"}},
	} {
		for _, field := range tc.forbidden {
			if tc.schema.Properties[field] != nil {
				t.Fatalf("service input schema exposes %q", field)
			}
		}
	}
}
