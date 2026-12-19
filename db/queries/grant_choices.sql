-- name: ListManagementGrantChoices :many
WITH choices AS (
  SELECT a.id, a.key, coalesce(published.public_definition->>'name', a.name) AS name,
         coalesce(published.public_definition->>'method', a.method) AS method,
         coalesce(published.public_definition->>'path', a.path) AS path,
         product.id AS product_id, product.name AS product,
         coalesce(published.group_id, a.group_id) AS group_id,
         coalesce(published.group_name, draft_group.name) AS group_name,
         published.api_id IS NOT NULL AS published, a.enabled AND service.enabled AS enabled,
         CASE
           WHEN published.api_id IS NULL THEN 'unpublished'
           WHEN a.consumer_retired_at IS NOT NULL OR a.consumer_sunset_at <= now() THEN 'retired'
           WHEN NOT a.enabled OR NOT service.enabled THEN 'disabled'
           ELSE coalesce(published.public_definition->'consumer_version'->>'state', 'active')
         END AS state,
         (sqlc.arg(can_read_all)::bool OR (sqlc.arg(has_grant_scope)::bool AND EXISTS (
           SELECT FROM management.resource_permissions permission
           WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
             AND permission.scope = 'grants:write' AND permission.resource_kind = 'api' AND permission.resource_id = a.id
         ))) AS can_grant,
         EXISTS (SELECT FROM management.developer_api_permissions grant_row
                 WHERE grant_row.developer_id = sqlc.narg(developer_id)::uuid AND grant_row.api_id = a.id) AS granted
  FROM management.apis a
  JOIN management.api_groups draft_group ON draft_group.id = a.group_id
  LEFT JOIN management.release_api_catalog published ON published.version_id = sqlc.arg(version_id)::bigint
    AND published.api_id = a.id
  JOIN management.products product ON product.id = coalesce(published.product_id, draft_group.product_id)
  JOIN management.services service ON service.id = coalesce(published.service_id, a.service_id)
  WHERE (sqlc.arg(can_read_all)::bool OR EXISTS (
    SELECT FROM management.resource_permissions permission
    WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
      AND permission.scope = 'apis:read' AND permission.resource_kind = 'api' AND permission.resource_id = a.id
  ))
  AND (sqlc.narg(selected_ids)::text[] IS NULL OR a.id = ANY(sqlc.narg(selected_ids)::text[]::uuid[]))
  AND (sqlc.narg(after_id)::uuid IS NULL OR a.id > sqlc.narg(after_id)::uuid)
)
SELECT id::text AS id, key, name::text AS name, method::text AS method, path::text AS path,
       product_id::text AS product_id, product, group_id::text AS group_id, group_name::text AS group_name,
       published::bool AS published, enabled::bool AS enabled,
       (state = 'active' AND (sqlc.arg(application_scope)::bool OR can_grant))::bool AS selectable,
       state::text AS state
FROM choices
WHERE CASE WHEN sqlc.arg(application_scope)::bool THEN granted
           WHEN sqlc.narg(selected_ids)::text[] IS NOT NULL THEN granted OR (state = 'active' AND can_grant)
           ELSE state = 'active' AND can_grant END
  AND (sqlc.narg(product_filter)::uuid IS NULL OR product_id = sqlc.narg(product_filter)::uuid)
  AND (sqlc.narg(group_filter)::uuid IS NULL OR group_id = sqlc.narg(group_filter)::uuid)
  AND (sqlc.arg(search_text)::text = '' OR
    strpos(lower(concat_ws(' ', name, method, path, key, product, group_name)), lower(sqlc.arg(search_text)::text)) > 0)
ORDER BY id::uuid LIMIT sqlc.arg(row_limit)::integer;

-- name: ListPortalGrantChoices :many
WITH choices AS (
  SELECT api_id AS id, api_name AS name, method, path,
         (public_definition->>'product_id')::uuid AS product_id, product_name AS product,
         (public_definition->>'group_id')::uuid AS group_id,
         coalesce(public_definition->>'group', '') AS group_name,
         coalesce(public_definition->'consumer_version'->>'state', 'active') AS state
  FROM management.visible_public_catalog
  WHERE developer_id = sqlc.arg(developer_id)::uuid
    AND (sqlc.narg(selected_ids)::text[] IS NULL OR api_id = ANY(sqlc.narg(selected_ids)::text[]::uuid[]))
    AND (sqlc.narg(after_id)::uuid IS NULL OR api_id > sqlc.narg(after_id)::uuid)
)
SELECT id::text AS id, ''::text AS key, name::text AS name, method::text AS method, path::text AS path,
       product_id::text AS product_id, product, group_id::text AS group_id, group_name::text AS group_name,
       true::bool AS published, true::bool AS enabled, (state = 'active')::bool AS selectable, state::text AS state
FROM choices
WHERE (sqlc.narg(selected_ids)::text[] IS NOT NULL OR state = 'active')
  AND (sqlc.narg(product_filter)::uuid IS NULL OR product_id = sqlc.narg(product_filter)::uuid)
  AND (sqlc.narg(group_filter)::uuid IS NULL OR group_id = sqlc.narg(group_filter)::uuid)
  AND (sqlc.arg(search_text)::text = '' OR
    strpos(lower(concat_ws(' ', name, method, path, product, group_name)), lower(sqlc.arg(search_text)::text)) > 0)
ORDER BY id::uuid LIMIT sqlc.arg(row_limit)::integer;
