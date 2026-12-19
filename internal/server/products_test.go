package server

import (
	"errors"
	"strings"
	"testing"
)

func TestProductFieldsUseUnicodeCodePoints(t *testing.T) {
	input := productInput{Key: "unicode-product", Name: strings.Repeat("测", 120), Description: strings.Repeat("🌱", 4000)}
	if _, err := validateProductInput("", input); err != nil {
		t.Fatal(err)
	}
	input.Name += "测"
	var field metadataFieldError
	if _, err := validateProductInput("", input); !errors.As(err, &field) || field.Field != "name" || field.Limit != 120 {
		t.Fatalf("name length error = %v", err)
	}
	input.Name = "产品"
	input.Description += "🌱"
	if _, err := validateProductInput("", input); !errors.As(err, &field) || field.Field != "description" || field.Limit != 4000 {
		t.Fatalf("description length error = %v", err)
	}
}
