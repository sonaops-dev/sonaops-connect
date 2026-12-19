-- name: ListServiceReferences :many
WITH active_release AS (
  SELECT version_id FROM gateway.active
), references_by_service AS (
  SELECT live.service_id, live.api_id,
         live.public_definition->>'name' AS name, live.public_definition->>'method' AS method,
         live.public_definition->>'path' AS path, live.service_path,
         CASE WHEN draft.service_id IS DISTINCT FROM live.service_id AND draft.id IS NOT NULL
              THEN 'pending_switch' ELSE 'published' END AS status
  FROM active_release
  JOIN management.release_api_catalog live ON live.version_id = active_release.version_id
  LEFT JOIN management.apis draft ON draft.id = live.api_id
  WHERE sqlc.narg(service_filter)::uuid IS NULL OR live.service_id = sqlc.narg(service_filter)::uuid

  UNION ALL

  SELECT draft.service_id, draft.id, draft.name, draft.method, draft.path,
         coalesce(draft.draft_definition->>'service_path', ''),
         CASE WHEN live.api_id IS NULL THEN 'unpublished' ELSE 'pending_attach' END
  FROM management.apis draft
  CROSS JOIN active_release
  LEFT JOIN management.release_api_catalog live ON live.version_id = active_release.version_id AND live.api_id = draft.id
  WHERE (sqlc.narg(service_filter)::uuid IS NULL OR draft.service_id = sqlc.narg(service_filter)::uuid)
    AND (live.api_id IS NULL OR live.service_id <> draft.service_id)
)
SELECT ref.service_id::text AS service_id, ref.api_id::text AS api_id,
       ref.name::text AS name, ref.method::text AS method, ref.path::text AS path,
       ref.service_path::text AS service_path, ref.status::text AS status
FROM references_by_service ref
ORDER BY ref.service_id, ref.name COLLATE "C", ref.api_id;

-- name: ListServiceChoices :many
SELECT u.id::text AS id, u.name, u.owner_product_id::text AS owner_product_id, u.enabled,
       ARRAY(
         SELECT sharing.product_id::text FROM management.product_service_references sharing
         WHERE sharing.service_id = u.id AND (sqlc.arg(can_read_all)::boolean OR (sqlc.arg(can_read_products)::boolean AND EXISTS (
           SELECT FROM management.resource_permissions permission
           WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
             AND permission.scope = 'products:read' AND permission.resource_kind = 'product' AND permission.resource_id = sharing.product_id
         )))
         ORDER BY sharing.product_id
       )::text[] AS shared_product_ids,
       coalesce(r.id::text, '')::text AS published_revision,
       coalesce(r.definition->'caller_identity'->>'type', '')::text AS caller_identity
FROM management.services u
LEFT JOIN management.service_revisions r ON r.id = u.published_revision_id
WHERE sqlc.arg(can_read_all)::boolean OR EXISTS (
  SELECT FROM management.resource_permissions permission
  WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
    AND permission.scope = 'services:read' AND permission.resource_kind = 'service' AND permission.resource_id = u.id
)
ORDER BY u.name, u.id;
