package contract

// BundleDiagnostic contains only input identifiers and stable remediation codes.
// Local object names, connection details and field values never belong here.
type BundleDiagnostic struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	ResourceKey string `json:"resource_key"`
	Path        string `json:"path"`
	Action      string `json:"action"`
}
