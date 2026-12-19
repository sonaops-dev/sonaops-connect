-- name: GetAPIDraft :one
SELECT id, key, group_id, service_id, management.api_definition(a)::jsonb AS definition, draft_generation, enabled
FROM management.apis a WHERE id = sqlc.arg(id)::uuid;

-- name: UpdateAPIDraft :one
UPDATE management.apis SET name = sqlc.arg(name), description = sqlc.arg(description), method = sqlc.arg(method), path = sqlc.arg(path),
  group_id = sqlc.arg(group_id)::uuid, service_id = sqlc.arg(service_id)::uuid, draft_definition = sqlc.arg(draft_definition)::jsonb
WHERE id = sqlc.arg(id)::uuid AND draft_generation = sqlc.arg(expected_generation)::bigint
RETURNING id, draft_generation;

-- name: InsertAPIRevision :one
INSERT INTO management.api_revisions(api_id, draft_generation, digest, definition, compiler_digest, actor_id)
VALUES (sqlc.arg(api_id)::uuid, sqlc.arg(draft_generation), sqlc.arg(digest), sqlc.arg(definition)::jsonb,
  sqlc.arg(compiler_digest), sqlc.arg(actor_id)::uuid) RETURNING *;

-- name: GetAPIRevision :one
SELECT * FROM management.api_revisions WHERE id = sqlc.arg(id)::uuid;

-- name: InsertServiceRevision :one
INSERT INTO management.service_revisions(service_id, draft_generation, digest, definition, actor_id)
VALUES (sqlc.arg(service_id)::uuid, sqlc.arg(draft_generation), sqlc.arg(digest), sqlc.arg(definition)::jsonb,
  sqlc.arg(actor_id)::uuid) RETURNING *;

-- name: GetServiceRevision :one
SELECT * FROM management.service_revisions WHERE id = sqlc.arg(id)::uuid;

-- name: InsertTestEvidence :one
INSERT INTO management.test_evidence(api_revision_id, candidate_digest, service_revision_id, policy_digest, compiler_digest,
  input_digest, result_digest, mode, passed, actor_id)
VALUES (sqlc.arg(api_revision_id)::uuid, sqlc.arg(candidate_digest), sqlc.arg(service_revision_id)::uuid, sqlc.arg(policy_digest),
  sqlc.arg(compiler_digest), sqlc.arg(input_digest), sqlc.arg(result_digest), sqlc.arg(mode), sqlc.arg(passed), sqlc.arg(actor_id)::uuid)
RETURNING *;

-- name: ListRevisionEvidence :many
SELECT * FROM management.test_evidence
WHERE api_revision_id = sqlc.arg(api_revision_id)::uuid AND service_revision_id = sqlc.arg(service_revision_id)::uuid
ORDER BY created_at DESC, id;

-- name: InsertChangeSet :one
INSERT INTO management.change_sets(actor_id, base_version_id, digest, selections, preview, expires_at)
VALUES (sqlc.arg(actor_id)::uuid, sqlc.narg(base_version_id)::bigint, sqlc.arg(digest), sqlc.arg(selections)::jsonb,
  sqlc.arg(preview)::jsonb, sqlc.arg(expires_at)::timestamptz) RETURNING *;

-- name: LockChangeSet :one
SELECT * FROM management.change_sets WHERE id = sqlc.arg(id)::uuid FOR UPDATE;

-- name: PublishChangeSet :one
UPDATE management.change_sets SET status = 'published', published_version_id = sqlc.arg(published_version_id)::bigint,
  published_generation = sqlc.arg(published_generation)::bigint
WHERE id = sqlc.arg(id)::uuid AND status = 'planned' AND digest = sqlc.arg(digest) AND expires_at > now()
RETURNING *;

-- name: ReportGatewayInstance :exec
WITH heartbeat AS (
  INSERT INTO gateway.instances(
    instance_id, instance_name, desired_generation, loaded_generation, loaded_version_id, attempted_version_id,
    snapshot_digest, ready, serving, load_error
  )
  VALUES (
    sqlc.arg(instance_id)::uuid, sqlc.arg(instance_name), sqlc.arg(desired_generation), sqlc.arg(loaded_generation),
    sqlc.narg(loaded_version_id)::bigint, sqlc.narg(attempted_version_id)::bigint,
    sqlc.arg(snapshot_digest), sqlc.arg(ready), sqlc.arg(serving), sqlc.arg(load_error)
  )
  ON CONFLICT (instance_id) DO UPDATE SET
    desired_generation = EXCLUDED.desired_generation, loaded_generation = EXCLUDED.loaded_generation,
    loaded_version_id = EXCLUDED.loaded_version_id, attempted_version_id = EXCLUDED.attempted_version_id,
    snapshot_digest = EXCLUDED.snapshot_digest, ready = EXCLUDED.ready, serving = EXCLUDED.serving,
    load_error = EXCLUDED.load_error, last_seen_at = now()
  WHERE gateway.instances.stopped_at IS NULL
  RETURNING *
)
UPDATE gateway.release_targets target SET
  confirmed_at = CASE WHEN i.ready AND i.loaded_version_id = target.version_id
    AND i.snapshot_digest = 'sha256:' || (v.snapshot->>'payload_hash') THEN i.last_seen_at END,
  observed_generation = i.loaded_generation,
  observed_digest = i.snapshot_digest,
  observed_at = i.last_seen_at,
  load_error = i.load_error
FROM heartbeat i, gateway.versions v
WHERE target.instance_id = i.instance_id
  AND target.version_id = v.id AND target.version_id = i.attempted_version_id
  AND target.required_generation = i.desired_generation
  AND target.confirmed_at IS NULL AND target.deadline >= i.last_seen_at;

-- name: StopGatewayInstance :exec
UPDATE gateway.instances SET stopped_at = now(), ready = false, serving = false
WHERE instance_id = sqlc.arg(instance_id)::uuid;

-- name: ListGatewayInstances :many
SELECT * FROM gateway.instances ORDER BY instance_id;

-- name: InsertReleaseTarget :exec
INSERT INTO gateway.release_targets(version_id, instance_id, instance_name, required_generation, deadline)
VALUES (sqlc.arg(version_id), sqlc.arg(instance_id)::uuid, sqlc.arg(instance_name), sqlc.arg(required_generation), sqlc.arg(deadline)::timestamptz);

-- name: ListReleaseTargets :many
SELECT version_id, instance_id, instance_name, required_generation, deadline, confirmed_at,
  observed_generation, observed_digest, observed_at, load_error
FROM gateway.release_targets
WHERE version_id = sqlc.arg(version_id) ORDER BY instance_id;

-- name: HasResourcePermission :one
SELECT EXISTS (SELECT 1 FROM management.resource_permissions
WHERE actor_type = sqlc.arg(actor_type) AND actor_key = sqlc.arg(actor_key) AND scope = sqlc.arg(scope)
  AND resource_kind = sqlc.arg(resource_kind) AND resource_id = sqlc.arg(resource_id)::uuid)::bool;
