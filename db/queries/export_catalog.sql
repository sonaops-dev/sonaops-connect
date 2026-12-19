-- name: ReleaseExists :one
SELECT EXISTS (SELECT FROM gateway.versions WHERE id = sqlc.arg(version_id)::bigint)::boolean;

-- name: ListExportableReleaseAPIs :many
SELECT a.key, (published.public_definition->>'name')::text AS name,
       (published.public_definition->>'method')::text AS method,
       (published.public_definition->>'path')::text AS path
FROM management.release_api_catalog published
JOIN management.apis a ON a.id = published.api_id
WHERE published.version_id = sqlc.arg(version_id)::bigint
  AND (sqlc.arg(can_export_all)::boolean OR EXISTS (
    SELECT FROM management.resource_permissions permission
    WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
      AND permission.scope = 'bundles:export' AND permission.resource_kind = 'api' AND permission.resource_id = published.api_id
  ))
ORDER BY published.api_id;

-- name: CanExportSelectedAPIs :one
SELECT NOT EXISTS (
  SELECT FROM unnest(sqlc.arg(api_ids)::text[]::uuid[]) AS target(id)
  WHERE NOT EXISTS (
    SELECT FROM management.resource_permissions permission
    WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
      AND permission.scope = 'bundles:export' AND permission.resource_kind = 'api' AND permission.resource_id = target.id
  )
)::boolean AS allowed;
