package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type metadataFieldError = contract.MetadataFieldError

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
	return name, description, contract.ValidateDisplayMetadata(name, description, contract.ResourceDescriptionLimit, true)
}
