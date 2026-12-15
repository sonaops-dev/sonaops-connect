package managementmcp

import (
	"net/http"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// ProtectedResourceMetadata serves RFC 9728 metadata for the MCP resource.
func ProtectedResourceMetadata(resourceURL string, authorizationServers, scopes []string) http.Handler {
	return auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               resourceURL,
		ResourceName:           "Sonaops Connect Management MCP",
		AuthorizationServers:   slices.Clone(authorizationServers),
		ScopesSupported:        slices.Clone(scopes),
		BearerMethodsSupported: []string{"header"},
	})
}
