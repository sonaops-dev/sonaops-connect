-- name: ActiveVersion :one
SELECT a.generation, a.version_id, v.snapshot
FROM gateway.active a LEFT JOIN gateway.versions v ON v.id = a.version_id;

-- name: CheckAccess :one
SELECT ip_allowlist::text[], governance::jsonb FROM gateway.check_access(
  sqlc.arg(application_id)::uuid,
  sqlc.arg(api_id)::uuid,
  sqlc.arg(upstream_id)::uuid,
  sqlc.arg(credential_id)::uuid,
  sqlc.arg(token_id)::uuid
);

-- name: GetUpstreamCredential :one
SELECT id::uuid, ciphertext::bytea FROM gateway.upstream_credential(sqlc.arg(upstream_id)::uuid);

-- name: GetBrowserSession :one
SELECT account_id, email, role, developer_id, scopes
FROM auth.browser_sessions
WHERE digest = sqlc.arg(digest) AND client_id = sqlc.arg(client_id) AND expires_at > now();

-- name: GetPortalSessionDeveloper :one
SELECT developer_id::uuid FROM gateway.portal_session_developer(sqlc.arg(digest)::bytea);

-- name: GetActiveOperatingPolicy :one
SELECT generation, schema_version::text, policy::jsonb, policy_hash::text, compiler_digest::text FROM auth.active_operating_policy;
