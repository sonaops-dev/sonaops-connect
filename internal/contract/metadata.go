package contract

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	ResourceNameLimit                = 120
	ResourceDescriptionLimit         = 4000
	ManagementClientDescriptionLimit = 2000
)

type MetadataFieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Limit   int    `json:"limit,omitempty"`
}

func (e MetadataFieldError) Error() string { return e.Message }

// ValidateDisplayMetadata measures display text in Unicode code points.
// Callers that store editable metadata normalize surrounding whitespace first.
func ValidateDisplayMetadata(name, description string, descriptionLimit int, requireName bool) error {
	if requireName && strings.TrimSpace(name) == "" {
		return MetadataFieldError{Field: "name", Code: "FIELD_REQUIRED", Message: "Name is required"}
	}
	for _, field := range []struct {
		key, label, value string
		limit             int
	}{
		{"name", "Name", name, ResourceNameLimit},
		{"description", "Description", description, descriptionLimit},
	} {
		if !utf8.ValidString(field.value) || strings.ContainsRune(field.value, 0) {
			return MetadataFieldError{Field: field.key, Code: "FIELD_INVALID", Message: field.label + " contains invalid text"}
		}
		if utf8.RuneCountInString(field.value) > field.limit {
			return MetadataFieldError{
				Field: field.key, Code: "FIELD_TOO_LONG", Limit: field.limit,
				Message: fmt.Sprintf("%s exceeds %d characters", field.label, field.limit),
			}
		}
	}
	return nil
}
