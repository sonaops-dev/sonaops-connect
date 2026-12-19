package contract

// These closed sets are shared by gateway telemetry and call-log filters.
var CallOutcomes = [...]string{"success", "rejected", "cancelled", "disconnected", "revoked", "expired", "resource_limit", "service_failure", "dependency_failure", "internal_failure"}

var CallTerminationReasons = [...]string{
	"completed", "stream_closed", "request_rejected", "business_rejected", "authentication",
	"authorization", "rate_limit", "concurrency_limit", "client_cancelled", "client_disconnected",
	"authorization_revoked", "token_expired", "evaluation_budget", "upload_limit", "transfer_budget",
	"stream_budget", "lifetime_limit", "upload_idle", "service_response_limit", "invalid_service_response",
	"service_status", "service_timeout", "service_transport", "service_idle", "first_event_timeout",
	"stream_incomplete", "upload_incomplete", "service_unavailable", "dependency_unavailable", "service_authentication",
	"internal_failure",
}
