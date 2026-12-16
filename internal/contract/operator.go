package contract

// OperatorAccountProvision is accepted only on the authenticated Server-to-Auth channel.
type OperatorAccountProvision struct {
	Email   string   `json:"email"`
	Scopes  []string `json:"scopes"`
	ActorID string   `json:"actor_id"`
}

type OperatorAccountAction struct {
	Action  string   `json:"action"`
	Enabled *bool    `json:"enabled,omitempty"`
	Email   string   `json:"email,omitempty"`
	Scopes  []string `json:"scopes"`
	ActorID string   `json:"actor_id"`
}

func ValidOperatorScopes(scopes []string) bool {
	return len(scopes) == 0 || ValidManagementScopes(scopes)
}
