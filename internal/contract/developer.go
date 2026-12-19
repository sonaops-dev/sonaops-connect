package contract

import "time"

func ValidateDeveloperMetadata(name, note string) error {
	err := ValidateDisplayMetadata(name, note, ResourceDescriptionLimit, true)
	if field, ok := err.(MetadataFieldError); ok && field.Field == "description" {
		field.Field = "note"
		return field
	}
	return err
}

func ValidDeveloperIdentity(name, kind, note string) bool {
	return (kind == "individual" || kind == "organization") &&
		ValidateDeveloperMetadata(name, note) == nil
}

type DeveloperCreate struct {
	Name   string   `json:"name"`
	Email  string   `json:"email"`
	Kind   string   `json:"kind"`
	Note   string   `json:"note"`
	APIIDs []string `json:"api_ids"`
}

type DeveloperProvisionRequest struct {
	DeveloperCreate
	ActorID string            `json:"actor_id"`
	Access  *ManagementAccess `json:"access,omitempty"`
}

type DeveloperProvisionResult struct {
	ID              string    `json:"id"`
	Email           string    `json:"email"`
	InitialPassword string    `json:"initial_password"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type DeveloperAccountAction struct {
	Action  string            `json:"action"`
	Enabled *bool             `json:"enabled,omitempty"`
	Email   string            `json:"email,omitempty"`
	ActorID string            `json:"actor_id"`
	Access  *ManagementAccess `json:"access,omitempty"`
}
