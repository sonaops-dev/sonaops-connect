package contract

import "time"

type DeveloperCreate struct {
	Name    string   `json:"name"`
	Email   string   `json:"email"`
	Kind    string   `json:"kind"`
	Contact string   `json:"contact"`
	Phone   string   `json:"phone"`
	Note    string   `json:"note"`
	APIIDs  []string `json:"api_ids"`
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
