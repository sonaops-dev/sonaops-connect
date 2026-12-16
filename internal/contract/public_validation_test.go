package contract

import (
	"encoding/json"
	"testing"
)

func TestFinalPublicValueValidationIncludesEnums(t *testing.T) {
	route := snapshotFixture().Routes[0]
	route.PublicResponse.Schema = &Schema{Type: "string", Enum: []json.RawMessage{json.RawMessage(`"declared"`)}}
	route.PublicResponse.Mapping = &Projection{From: "value"}
	plan, err := Compile(route)
	if err != nil {
		t.Fatal(err)
	}
	result := plan.Respond(200, map[string]any{"value": "declared"}, true, nil)
	if result.Code != "OK" || plan.ValidatePublicData(result.Data) != nil {
		t.Fatal(result)
	}
	if plan.ValidatePublicData("[redacted]") == nil {
		t.Fatal("post-processing enum violation accepted")
	}
}
