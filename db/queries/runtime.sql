-- name: ActiveVersion :one
SELECT a.generation, a.version_id, coalesce(v.snapshot, '[]'::jsonb)::jsonb AS snapshot
FROM gateway.active a LEFT JOIN gateway.versions v ON v.id = a.version_id;

-- name: CheckAccess :one
SELECT ip_allowlist::text[] FROM gateway.check_access(
  sqlc.arg(application_id)::uuid,
  sqlc.arg(api_id)::uuid,
  sqlc.arg(upstream_id)::uuid,
  sqlc.arg(credential_id)::uuid,
  sqlc.arg(token_id)::uuid
);

-- name: GetBrowserSession :one
SELECT account_id, email, role, developer_id
FROM auth.browser_sessions
WHERE digest = sqlc.arg(digest) AND client_id = sqlc.arg(client_id) AND expires_at > now();
