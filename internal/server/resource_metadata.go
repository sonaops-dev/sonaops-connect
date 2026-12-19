package server

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	resourceNameMax        = 120
	resourceDescriptionMax = 4000
)

type metadataFieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Limit   int    `json:"limit,omitempty"`
}

func (e metadataFieldError) Error() string { return e.Message }

func writeMetadataError(w http.ResponseWriter, err error) bool {
	var field metadataFieldError
	if !errors.As(err, &field) {
		return false
	}
	platform.JSON(w, http.StatusBadRequest, field)
	return true
}

func validateResourceMetadata(name, description string) (string, string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	switch {
	case name == "":
		return name, description, metadataFieldError{Field: "name", Code: "FIELD_REQUIRED", Message: "Name is required"}
	case utf8.RuneCountInString(name) > resourceNameMax:
		return name, description, metadataFieldError{Field: "name", Code: "FIELD_TOO_LONG", Message: "Name exceeds 120 characters", Limit: resourceNameMax}
	case utf8.RuneCountInString(description) > resourceDescriptionMax:
		return name, description, metadataFieldError{Field: "description", Code: "FIELD_TOO_LONG", Message: "Description exceeds 4000 characters", Limit: resourceDescriptionMax}
	default:
		return name, description, nil
	}
}
