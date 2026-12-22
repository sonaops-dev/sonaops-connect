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

-- name: InsertReleaseProducts :exec
INSERT INTO management.release_products (version_id, product_id, key, name, description)
SELECT sqlc.arg(version_id)::bigint, p.id, p.key, p.name, p.description
FROM management.products p
WHERE sqlc.arg(source_version)::bigint = 0 AND p.id = ANY(sqlc.arg(product_ids)::text[]::uuid[])
UNION ALL
SELECT sqlc.arg(version_id)::bigint, p.product_id, p.key, p.name, p.description
FROM management.release_products p
WHERE p.version_id = sqlc.arg(source_version)::bigint
  AND p.product_id = ANY(sqlc.arg(product_ids)::text[]::uuid[])
UNION ALL
SELECT sqlc.arg(version_id)::bigint, p.product_id, p.key, p.name, p.description
FROM management.release_products p
WHERE sqlc.arg(source_version)::bigint <> 0
  AND p.version_id = (SELECT version_id FROM gateway.active)
  AND p.product_id = ANY(sqlc.arg(product_ids)::text[]::uuid[])
  AND NOT EXISTS (
    SELECT FROM management.release_products source
    WHERE source.version_id = sqlc.arg(source_version)::bigint AND source.product_id = p.product_id
  );

-- name: InsertReleaseGroups :exec
INSERT INTO management.release_groups (version_id, group_id, product_id, key, name, description)
SELECT sqlc.arg(version_id)::bigint, g.id, g.product_id, g.key, g.name, g.description
FROM management.api_groups g
WHERE sqlc.arg(source_version)::bigint = 0 AND g.id = ANY(sqlc.arg(group_ids)::text[]::uuid[])
UNION ALL
SELECT sqlc.arg(version_id)::bigint, g.group_id, g.product_id, g.key, g.name, g.description
FROM management.release_groups g
WHERE g.version_id = sqlc.arg(source_version)::bigint
  AND g.group_id = ANY(sqlc.arg(group_ids)::text[]::uuid[])
UNION ALL
SELECT sqlc.arg(version_id)::bigint, g.group_id, g.product_id, g.key, g.name, g.description
FROM management.release_groups g
WHERE sqlc.arg(source_version)::bigint <> 0
  AND g.version_id = (SELECT version_id FROM gateway.active)
  AND g.group_id = ANY(sqlc.arg(group_ids)::text[]::uuid[])
  AND NOT EXISTS (
    SELECT FROM management.release_groups source
    WHERE source.version_id = sqlc.arg(source_version)::bigint AND source.group_id = g.group_id
  );

-- name: ListReleaseBundleMetadata :many
SELECT g.group_id::text AS group_id, g.key AS group_key, g.name AS group_name, g.description AS group_description,
       p.key AS product_key, p.name AS product_name, p.description AS product_description
FROM management.release_groups g
JOIN management.release_products p ON p.version_id = g.version_id AND p.product_id = g.product_id
WHERE g.version_id = sqlc.arg(version_id)::bigint AND g.group_id = ANY(sqlc.arg(group_ids)::text[]::uuid[]);
