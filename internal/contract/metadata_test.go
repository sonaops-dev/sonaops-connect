package contract

import (
	"errors"
	"strings"
	"testing"
)

func TestDisplayMetadataMeasuresCodePoints(t *testing.T) {
	name := strings.Repeat("订😀", 60)
	description := strings.Repeat("描述", 2000)
	if err := ValidateDisplayMetadata(name, description, ResourceDescriptionLimit, true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, description, field, code string
		limit                          int
	}{
		{name + "😀", description, "name", "FIELD_TOO_LONG", 120},
		{name, description + "😀", "description", "FIELD_TOO_LONG", 4000},
		{" ", description, "name", "FIELD_REQUIRED", 0},
		{name, "中文\x00", "description", "FIELD_INVALID", 0},
	} {
		err := ValidateDisplayMetadata(tc.name, tc.description, ResourceDescriptionLimit, true)
		var problem MetadataFieldError
		if !errors.As(err, &problem) || problem.Field != tc.field || problem.Code != tc.code || problem.Limit != tc.limit {
			t.Fatalf("expected %s/%s (%d), got %v", tc.field, tc.code, tc.limit, err)
		}
	}
}
