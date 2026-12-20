package contract

import (
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	ManagementAPIResourcePath               = "/v1"
	ManagementTokenType                     = "sonaops-management+jwt"
	ManagementTokenDuration                 = 5 * time.Minute
	ManagementClientPrefix                  = "mgmt_"
	ManagementDefaultRequestLimit           = 600
	ManagementMCPResourcePath               = "/mcp"
	ManagementProtectedResourceMetadataPath = "/.well-known/oauth-protected-resource/mcp"
)

type ManagementClaims struct {
	CredentialID  string `json:"credential_id"`
	PolicyVersion int64  `json:"policy_version"`
	Scope         string `json:"scope"`
	jwt.RegisteredClaims
}

var managementScopes = []string{
	"accounts:manage",
	"apis:read", "apis:simulate", "apis:status", "apis:test", "apis:write",
	"applications:read", "applications:write",
	"audit:read",
	"bundles:export", "bundles:import", "bundles:read",
	"credentials:rotate",
	"developers:read", "developers:status", "developers:write",
	"gateway:read",
	"grants:write",
	"api-groups:read", "api-groups:write",
	"logs:read",
	"overview:read",
	"products:read", "products:write", "products:share",
	"releases:publish", "releases:read", "releases:review", "releases:rollback",
	"schemas:read", "schemas:write", "schemas:publish",
	"settings:read", "settings:write",
	"services:apply", "services:read", "services:restore", "services:test", "services:write",
	"events:read", "events:manage", "events:publish", "events:replay", "inbound:read", "inbound:write", "inbound:publish", "inbound:credentials",
}

func ManagementScopes() []string {
	return slices.Clone(managementScopes)
}

func ValidManagementScopes(scopes []string) bool {
	if len(scopes) == 0 || len(scopes) > len(managementScopes) {
		return false
	}
	known := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if known[scope] || !slices.Contains(managementScopes, scope) {
			return false
		}
		known[scope] = true
	}
	return true
}

// ManagementAccess carries the authenticated actor across the private Server-to-Auth channel.
type ManagementAccess struct {
	OperatorAccountID string   `json:"operator_account_id,omitempty"`
	CredentialID      string   `json:"credential_id,omitempty"`
	PolicyVersion     int64    `json:"policy_version,omitempty"`
	RequestID         string   `json:"request_id,omitempty"`
	OperatorIssuer    string   `json:"operator_issuer,omitempty"`
	OperatorSubject   string   `json:"operator_subject,omitempty"`
	OAuthClientID     string   `json:"oauth_client_id,omitempty"`
	Scopes            []string `json:"scopes,omitempty"`
}

const (
	managementAccount          = "account"
	managementOperator         = "operator_account"
	managementClient           = "management_client"
	managementExternalOperator = "external_operator"
)

func ManagementActorTypes() []string {
	return []string{managementAccount, managementOperator, managementClient, managementExternalOperator}
}

func (a ManagementAccess) ActorType() string {
	switch {
	case a.OperatorAccountID != "":
		return managementOperator
	case a.OperatorIssuer != "":
		return managementExternalOperator
	case a.CredentialID != "":
		return managementClient
	default:
		return managementAccount
	}
}
