package contract

// These closed sets are shared by gateway telemetry and call-log filters.
var CallOutcomes = [...]string{"success", "rejected", "cancelled", "disconnected", "revoked", "expired", "resource_limit", "upstream_failure", "dependency_failure", "internal_failure"}

var CallTerminationReasons = [...]string{
	"completed", "stream_closed", "request_rejected", "business_rejected", "authentication",
	"authorization", "rate_limit", "concurrency_limit", "client_cancelled", "client_disconnected",
	"authorization_revoked", "token_expired", "evaluation_budget", "upload_limit", "transfer_budget",
	"stream_budget", "lifetime_limit", "upload_idle", "upstream_response_limit", "invalid_upstream_response",
	"upstream_status", "upstream_timeout", "upstream_transport", "upstream_idle", "first_event_timeout",
	"stream_incomplete", "upload_incomplete", "upstream_unavailable", "dependency_unavailable", "upstream_authentication",
	"internal_failure",
}
