-- name: ListAPISummaries :many
WITH current_policy AS MATERIALIZED (
  SELECT coalesce('sha256:' || nullif(policy_hash, ''), sqlc.arg(default_policy_digest)::text) AS digest
  FROM auth.active_operating_policy
), selected AS MATERIALIZED (
  SELECT a.id, a.key, a.name, a.method, a.path, a.group_id, g.name AS group_name,
         p.id AS product_id, p.name AS product_name, a.service_id, a.enabled, a.draft_definition,
         a.draft_generation, (published.api_id IS NOT NULL)::boolean AS published,
         publication.status::text AS publication_status, published.product_id AS published_product_id,
         published.group_id AS published_group_id, published.group_name AS published_group_name,
         coalesce(published.public_definition->'consumer_version'->>'family_id', a.key)::text AS family_id,
         coalesce(published.public_definition->'consumer_version'->>'version', '')::text AS api_version,
         coalesce(published.public_definition->'consumer_version'->>'state', '')::text AS lifecycle_state
  FROM management.apis a
  JOIN management.api_groups g ON g.id = a.group_id
  JOIN management.products p ON p.id = g.product_id
  LEFT JOIN LATERAL (
    SELECT entry.api_id, entry.service_id, entry.product_id, entry.group_id, entry.group_name, entry.draft_hash, entry.public_definition
    FROM management.release_api_catalog entry
    WHERE entry.version_id = (SELECT version_id FROM gateway.active) AND entry.api_id = a.id
    LIMIT 1
  ) published ON true
  CROSS JOIN LATERAL (
    SELECT CASE
      WHEN published.api_id IS NULL THEN 'draft'
      WHEN published.draft_hash = a.draft_hash THEN 'published'
      ELSE 'unpublished_changes'
    END AS status
  ) publication
  WHERE coalesce(published.public_definition->'consumer_version'->>'family_id', a.key) > sqlc.arg(cursor_key)::text
    AND (sqlc.narg(selected_ids)::text[] IS NULL OR a.id = ANY(sqlc.narg(selected_ids)::text[]::uuid[]))
    AND (sqlc.arg(can_read_all)::boolean OR EXISTS (
      SELECT 1 FROM management.resource_permissions permission
      WHERE permission.actor_type = sqlc.arg(actor_type)::text AND permission.actor_key = sqlc.arg(actor_key)::text
        AND permission.scope = 'apis:read' AND permission.resource_kind = 'api' AND permission.resource_id = a.id
    ))
    AND (sqlc.arg(search_text)::text = '' OR
      strpos(lower(concat_ws(' ', a.name, a.path, g.name, p.name, a.method, a.key)), lower(sqlc.arg(search_text)::text)) > 0)
    AND (sqlc.narg(product_filter)::uuid IS NULL OR p.id = sqlc.narg(product_filter)::uuid)
    AND (sqlc.narg(group_filter)::uuid IS NULL OR g.id = sqlc.narg(group_filter)::uuid)
    AND (sqlc.narg(service_filter)::uuid IS NULL OR a.service_id = sqlc.narg(service_filter)::uuid
      OR published.service_id = sqlc.narg(service_filter)::uuid)
    AND (sqlc.arg(method_filter)::text = '' OR a.method = sqlc.arg(method_filter)::text)
    AND (sqlc.arg(status_filter)::text = '' OR publication.status = sqlc.arg(status_filter)::text)
), page_families AS (
  SELECT DISTINCT family_id FROM selected ORDER BY family_id LIMIT sqlc.arg(row_limit)::integer
)
SELECT a.id::text AS id, a.key, a.name, a.method, a.path, a.group_id::text AS group_id, a.group_name,
       a.product_id::text AS product_id, a.product_name, a.service_id::text AS service_id, u.name AS service_name,
       a.enabled, a.published, a.publication_status, a.family_id, a.api_version, a.lifecycle_state,
       coalesce(a.published_product_id::text, '')::text AS published_product_id,
       coalesce(published_product.name, '') AS published_product_name,
       coalesce(a.published_group_id::text, '')::text AS published_group_id,
       coalesce(a.published_group_name, '') AS published_group_name,
       coalesce((a.draft_definition->>'rate_per_minute')::integer, 0)::integer AS rate_per_minute,
       a.draft_generation,
       management.api_test_evidence_status(evidence, api_draft, u,
         policy.digest, sqlc.arg(compiler_digest)::text)::text AS test_status,
       coalesce(evidence.mode, '')::text AS test_mode,
       CASE
         WHEN NOT a.enabled THEN 'api_disabled'
         WHEN NOT u.enabled THEN 'service_disabled'
         WHEN u.published_revision_id IS NULL THEN 'service_unapplied'
         WHEN a.publication_status = 'published' THEN 'unchanged'
         ELSE ''
       END::text AS publish_blocker
FROM selected a
JOIN page_families family ON family.family_id = a.family_id
JOIN management.apis api_draft ON api_draft.id = a.id
JOIN management.services u ON u.id = a.service_id
CROSS JOIN current_policy policy
LEFT JOIN LATERAL (
  SELECT test.id FROM management.test_evidence test
  WHERE test.api_id = a.id
  ORDER BY test.created_at DESC, test.id DESC LIMIT 1
) latest ON true
LEFT JOIN management.test_evidence evidence ON evidence.id = latest.id
LEFT JOIN management.products published_product ON published_product.id = a.published_product_id
ORDER BY a.family_id, length(a.api_version) DESC, a.api_version DESC, a.key;

-- name: GetAPIPublication :one
SELECT (published.api_id IS NOT NULL)::boolean AS published,
       CASE
         WHEN published.api_id IS NULL THEN 'draft'
         WHEN published.draft_hash = a.draft_hash THEN 'published'
         ELSE 'unpublished_changes'
       END::text AS publication_status,
       coalesce(published.product_id::text, '')::text AS published_product_id,
       coalesce(published_product.name, '') AS published_product_name,
       coalesce(published.group_id::text, '')::text AS published_group_id,
       coalesce(published.group_name, '') AS published_group_name,
       coalesce(published.public_definition->'consumer_version', 'null'::jsonb)::jsonb AS consumer_version
FROM management.apis a
LEFT JOIN management.release_api_catalog published
  ON published.version_id = (SELECT version_id FROM gateway.active) AND published.api_id = a.id
LEFT JOIN management.products published_product ON published_product.id = published.product_id
WHERE a.id = sqlc.arg(api_id)::uuid;

-- name: ListPublicCatalog :many
SELECT public_definition, product_name, replacement_version
FROM management.visible_public_catalog
WHERE developer_id = sqlc.arg(developer_id)::uuid
ORDER BY api_id;

-- name: InsertReleaseCatalog :exec
INSERT INTO management.release_api_catalog (
  version_id, api_id, service_id, product_id, group_id, group_name, service_path, draft_hash, public_definition, replacement_version, required_api_ids
)
SELECT sqlc.arg(version_id)::bigint, entry.api_id, entry.service_id, entry.product_id, entry.group_id, entry.group_name, entry.service_path,
       sha256(convert_to(entry.draft::text, 'UTF8')), entry.public_definition, entry.replacement_version, entry.required_api_ids
FROM jsonb_to_recordset(sqlc.arg(entries)::jsonb) AS entry(
  api_id uuid, service_id uuid, product_id uuid, group_id uuid, group_name text, service_path text,
  draft jsonb, public_definition jsonb, replacement_version text, required_api_ids uuid[]
);

-- name: LockActiveGrantRelease :one
SELECT coalesce(version_id, 0)::bigint FROM gateway.active FOR SHARE;

-- name: ListReleasedGrantMembers :many
SELECT api_id::text FROM management.release_api_catalog
WHERE version_id = sqlc.arg(version_id)::bigint
  AND (product_id = ANY(sqlc.arg(product_ids)::text[]::uuid[])
    OR group_id = ANY(sqlc.arg(group_ids)::text[]::uuid[]))
ORDER BY api_id;

-- name: ListGrantableAPIs :many
SELECT a.id::text FROM management.release_api_catalog catalog
JOIN management.apis a ON a.id = catalog.api_id AND a.enabled AND a.consumer_retired_at IS NULL
JOIN management.services s ON s.id = catalog.service_id AND s.enabled
WHERE catalog.version_id = sqlc.arg(version_id)::bigint
  AND (catalog.api_id = ANY(sqlc.arg(api_ids)::text[]::uuid[])
    OR catalog.product_id = ANY(sqlc.arg(product_ids)::text[]::uuid[])
    OR catalog.group_id = ANY(sqlc.arg(group_ids)::text[]::uuid[]))
  AND coalesce(catalog.public_definition->'consumer_version'->>'state', 'active') = 'active'
ORDER BY a.id FOR SHARE OF a,s;

-- name: ListReleasedGrantRequirements :many
SELECT api_id::text AS api_id, required_api_ids::text[] AS required_api_ids,
       coalesce(public_definition->'consumer_version'->>'state', 'active')::text AS consumer_state
FROM management.release_api_catalog
WHERE version_id = sqlc.arg(version_id)::bigint AND api_id = ANY(sqlc.arg(api_ids)::text[]::uuid[])
ORDER BY api_id;
