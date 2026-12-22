CREATE SCHEMA management AUTHORIZATION CURRENT_USER;
CREATE SCHEMA auth AUTHORIZATION CURRENT_USER;
CREATE SCHEMA gateway AUTHORIZATION CURRENT_USER;
CREATE SCHEMA audit AUTHORIZATION CURRENT_USER;

CREATE TABLE management.developers (
  grant_generation bigint NOT NULL DEFAULT 1 CHECK (grant_generation > 0),
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  kind text NOT NULL CHECK (kind IN ('individual', 'organization')),
  enabled bool NOT NULL DEFAULT true,
  contact text NOT NULL DEFAULT '' CHECK (char_length(contact) <= 120),
  phone text NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40),
  note text NOT NULL DEFAULT '' CHECK (char_length(note) <= 4000),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE management.grant_previews (
  revision text PRIMARY KEY,
  actor text NOT NULL,
  developer_id uuid NOT NULL REFERENCES management.developers,
  generation bigint NOT NULL,
  preview jsonb NOT NULL,
  expires_at timestamptz NOT NULL,
  used_at timestamptz
);
CREATE INDEX grant_previews_expiry ON management.grant_previews(expires_at, revision);
CREATE TABLE management.applications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  developer_id uuid NOT NULL REFERENCES management.developers,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  enabled bool NOT NULL DEFAULT true,
  ip_allowlist text[] NOT NULL DEFAULT '{}',
  governance jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(governance)='object'),
  created_at timestamptz NOT NULL DEFAULT now(),
  first_success_at timestamptz,
  UNIQUE (developer_id, name),
  UNIQUE (id, developer_id)
);

CREATE TABLE management.products (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  key text NOT NULL UNIQUE CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  name text NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0)
);
CREATE TABLE management.api_groups (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  product_id uuid NOT NULL REFERENCES management.products,
  key text NOT NULL UNIQUE CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
  UNIQUE (product_id, name)
);
CREATE TABLE management.services (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_product_id uuid NOT NULL REFERENCES management.products,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  identifier text NOT NULL UNIQUE CHECK (identifier ~ '^[a-z][a-z0-9-]{0,62}$'),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  draft jsonb NOT NULL CHECK (jsonb_typeof(draft) = 'object' AND NOT (draft ?| ARRAY['name', 'description', 'timeout_ms'])),
  draft_generation bigint NOT NULL DEFAULT 1 CHECK (draft_generation > 0),
  edit_generation bigint NOT NULL DEFAULT 1 CHECK (edit_generation > 0),
  enabled bool NOT NULL DEFAULT true,
  UNIQUE (owner_product_id, name)
);
CREATE TABLE management.product_service_references (
  product_id uuid NOT NULL REFERENCES management.products,
  service_id uuid NOT NULL REFERENCES management.services,
  PRIMARY KEY (product_id, service_id)
);
CREATE INDEX product_service_references_by_service ON management.product_service_references(service_id, product_id);
CREATE TABLE management.service_credentials (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id uuid NOT NULL REFERENCES management.services,
  ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) = 60),
  state text NOT NULL CHECK (state IN ('pending', 'active', 'revoked')),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX service_one_pending_key ON management.service_credentials(service_id) WHERE state = 'pending';
CREATE UNIQUE INDEX service_one_active_key ON management.service_credentials(service_id) WHERE state = 'active';
CREATE FUNCTION management.is_business_api_path(path text) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path=pg_catalog AS $$
  SELECT CASE WHEN octet_length(path) <= 512 AND path COLLATE "C" ~ '^/api/v[1-9][0-9]{0,19}/[^/]+(/[^/]+)*$' THEN
    substring(split_part(path, '/', 3) from 2)::numeric <= 18446744073709551615
    AND (
      SELECT bool_and(
        (ordinal <> 1 OR segment COLLATE "C" !~* '^api$')
        AND segment COLLATE "C" !~ '^[vV][0-9]+$'
        AND (
          segment COLLATE "C" ~ '^[-_A-Za-z0-9]{1,80}$'
          OR is_parameter
          OR (octet_length(segment) <= 256 AND strpos(segment, '.') > 0 AND segment NOT IN ('.', '..')
            AND segment !~ '[?#%{} ]' AND strpos(segment, chr(92)) = 0
            AND strpos(segment, chr(13)) = 0 AND strpos(segment, chr(10)) = 0)
        )
      )
      AND count(*) FILTER (WHERE is_parameter) = count(DISTINCT segment COLLATE "C") FILTER (WHERE is_parameter)
      FROM (
        SELECT segment, ordinality - 3 AS ordinal, segment COLLATE "C" ~ '^\{[-_A-Za-z0-9]{1,80}\}$' AS is_parameter
        FROM unnest(string_to_array(path, '/')) WITH ORDINALITY AS parts(segment, ordinality)
        WHERE ordinality > 3
      ) AS segments
    )
  ELSE false END
$$;
REVOKE ALL ON FUNCTION management.is_business_api_path(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.is_business_api_path(text) TO sona_server;

CREATE TABLE management.apis (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  key text NOT NULL UNIQUE CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  last_bundle_draft_revision text NOT NULL DEFAULT ''
    CHECK (last_bundle_draft_revision = '' OR last_bundle_draft_revision ~ '^sha256:[0-9a-f]{64}$'),
  group_id uuid NOT NULL REFERENCES management.api_groups,
  service_id uuid NOT NULL REFERENCES management.services,
  -- Derived by the binding trigger so the FK protects concurrent draft writes and reference removal.
  shared_service_product_id uuid,
  name text NOT NULL CHECK (char_length(name) <= 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  method text NOT NULL CHECK (method IN ('', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE')),
  path text NOT NULL CHECK (management.is_business_api_path(path)),
  enabled bool NOT NULL DEFAULT true,
  consumer_retired_at timestamptz,
  draft_definition jsonb NOT NULL,
  draft_generation bigint NOT NULL DEFAULT 1 CHECK (draft_generation > 0),
  draft_hash bytea NOT NULL CHECK (octet_length(draft_hash) = 32),
  FOREIGN KEY (shared_service_product_id, service_id) REFERENCES management.product_service_references(product_id, service_id),
  CHECK (
    jsonb_typeof(draft_definition) = 'object'
    AND NOT (draft_definition ?| ARRAY['name','description','method','path','group_id','service_id','id','group','product','product_id','consumer_version'])
    AND draft_definition ?& ARRAY['request_mode','response_mode','public_request','service_request','bindings','public_response','outcome']
    AND coalesce(draft_definition->>'request_mode','') IN ('passthrough','validate','transform')
    AND coalesce(draft_definition->>'response_mode','') IN ('passthrough','validate','transform')
    AND jsonb_typeof(draft_definition->'public_request') = 'object'
    AND jsonb_typeof(draft_definition->'service_request') = 'object'
    AND jsonb_typeof(draft_definition->'bindings') IN ('array','null')
    AND jsonb_typeof(draft_definition->'public_response') = 'object'
    AND jsonb_typeof(draft_definition->'outcome') = 'object'
  )
);
-- Assemble the strict draft contract from its relational metadata and nested definition.
CREATE FUNCTION management.api_definition(api management.apis) RETURNS jsonb
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $$
  SELECT api.draft_definition || jsonb_build_object(
    'name',api.name,'method',api.method,'path',api.path,'group_id',api.group_id,'service_id',api.service_id
  ) || CASE WHEN api.description = '' THEN '{}'::jsonb ELSE jsonb_build_object('description',api.description) END
$$;
REVOKE ALL ON FUNCTION management.api_definition(management.apis) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.api_definition(management.apis) TO sona_server;

CREATE INDEX apis_by_group ON management.apis(group_id);
CREATE INDEX apis_by_shared_service ON management.apis(shared_service_product_id, service_id)
  WHERE shared_service_product_id IS NOT NULL;
CREATE FUNCTION management.keep_api_resource_key() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog
AS $$
BEGIN
  IF OLD.key IS DISTINCT FROM NEW.key THEN
    RAISE check_violation USING MESSAGE = 'Resource key is immutable';
  END IF;
  RETURN NEW;
END;
$$;

CREATE TRIGGER keep_api_key BEFORE UPDATE OF key ON management.apis
  FOR EACH ROW EXECUTE FUNCTION management.keep_api_resource_key();
CREATE TRIGGER keep_api_group_key BEFORE UPDATE OF key ON management.api_groups
  FOR EACH ROW EXECUTE FUNCTION management.keep_api_resource_key();
CREATE TRIGGER keep_product_key BEFORE UPDATE OF key ON management.products
  FOR EACH ROW EXECUTE FUNCTION management.keep_api_resource_key();

CREATE FUNCTION management.reject_affiliation_change() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  RAISE check_violation USING MESSAGE = 'Product affiliation is immutable';
END;
$$;
CREATE TRIGGER keep_api_group_product BEFORE UPDATE OF product_id ON management.api_groups
  FOR EACH ROW WHEN (OLD.product_id IS DISTINCT FROM NEW.product_id)
  EXECUTE FUNCTION management.reject_affiliation_change();
CREATE TRIGGER keep_service_owner BEFORE UPDATE OF owner_product_id ON management.services
  FOR EACH ROW WHEN (OLD.owner_product_id IS DISTINCT FROM NEW.owner_product_id)
  EXECUTE FUNCTION management.reject_affiliation_change();
CREATE TRIGGER keep_product_service_reference BEFORE UPDATE ON management.product_service_references
  FOR EACH ROW WHEN (OLD IS DISTINCT FROM NEW)
  EXECUTE FUNCTION management.reject_affiliation_change();

CREATE FUNCTION management.check_service_reference_owner() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF EXISTS (SELECT FROM management.services
    WHERE id=NEW.service_id AND owner_product_id=NEW.product_id) THEN
    RAISE check_violation USING MESSAGE = 'A product already has access to its own service';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER check_service_reference_owner BEFORE INSERT ON management.product_service_references
  FOR EACH ROW EXECUTE FUNCTION management.check_service_reference_owner();

CREATE FUNCTION management.bind_api_product_service() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  SELECT CASE WHEN g.product_id <> s.owner_product_id THEN g.product_id END
  INTO NEW.shared_service_product_id
  FROM management.api_groups g
  CROSS JOIN management.services s
  WHERE g.id=NEW.group_id AND s.id=NEW.service_id;
  RETURN NEW;
END;
$$;
CREATE TRIGGER bind_api_product_service
  BEFORE INSERT OR UPDATE OF group_id, service_id, shared_service_product_id ON management.apis
  FOR EACH ROW EXECUTE FUNCTION management.bind_api_product_service();

-- Work documents may be incomplete. Only fully compiled immutable revisions can be published.
CREATE FUNCTION management.advance_service_generations() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  NEW.draft_generation := OLD.draft_generation;
  NEW.edit_generation := OLD.edit_generation;
  IF NEW.draft IS DISTINCT FROM OLD.draft THEN
    NEW.draft_generation := OLD.draft_generation + 1;
  END IF;
  IF (NEW.name, NEW.description, NEW.draft) IS DISTINCT FROM (OLD.name, OLD.description, OLD.draft) THEN
    NEW.edit_generation := OLD.edit_generation + 1;
  END IF;
  RETURN NEW;
END;
$$;
CREATE FUNCTION management.advance_api_draft_generation() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    NEW.draft_hash := sha256(convert_to(management.api_definition(NEW)::text, 'UTF8'));
    RETURN NEW;
  END IF;
  NEW.draft_generation := OLD.draft_generation;
  NEW.draft_hash := OLD.draft_hash;
  IF (NEW.name,NEW.description,NEW.method,NEW.path,NEW.group_id,NEW.service_id,NEW.draft_definition)
     IS DISTINCT FROM (OLD.name,OLD.description,OLD.method,OLD.path,OLD.group_id,OLD.service_id,OLD.draft_definition) THEN
    NEW.draft_generation := OLD.draft_generation + 1;
    NEW.draft_hash := sha256(convert_to(management.api_definition(NEW)::text, 'UTF8'));
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER advance_api_draft BEFORE INSERT OR UPDATE ON management.apis
  FOR EACH ROW EXECUTE FUNCTION management.advance_api_draft_generation();
CREATE TRIGGER advance_service_generations BEFORE UPDATE ON management.services
  FOR EACH ROW EXECUTE FUNCTION management.advance_service_generations();

CREATE TABLE management.service_revisions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id uuid NOT NULL REFERENCES management.services,
  draft_generation bigint NOT NULL CHECK (draft_generation > 0),
  digest text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object' AND NOT (definition ?| ARRAY['name', 'description', 'timeout_ms'])),
  actor_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (service_id, digest),
  UNIQUE (id, service_id)
);
ALTER TABLE management.services ADD COLUMN published_revision_id uuid;
ALTER TABLE management.services ADD CONSTRAINT published_service_revision
  FOREIGN KEY (published_revision_id, id) REFERENCES management.service_revisions(id, service_id);
CREATE TABLE management.api_revisions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  api_id uuid NOT NULL REFERENCES management.apis,
  draft_generation bigint NOT NULL CHECK (draft_generation > 0),
  digest text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
  compiler_digest text NOT NULL CHECK (compiler_digest ~ '^sha256:[0-9a-f]{64}$'),
  actor_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (api_id, digest, compiler_digest),
  UNIQUE (id, api_id)
);
CREATE TABLE management.test_evidence (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  api_id uuid NOT NULL,
  api_revision_id uuid,
  candidate_digest text NOT NULL CHECK (candidate_digest ~ '^sha256:[0-9a-f]{64}$'),
  change_set_id uuid,
  asserted bool NOT NULL DEFAULT false,
  case_key text NOT NULL DEFAULT '',
  successful_case bool NOT NULL DEFAULT false,
  service_revision_id uuid REFERENCES management.service_revisions,
  service_draft_generation bigint CHECK (service_draft_generation > 0),
  service_target text NOT NULL DEFAULT 'applied' CHECK(service_target IN ('applied','pending')),
  service_digest text NOT NULL CHECK(service_digest ~ '^sha256:[0-9a-f]{64}$'),
  policy_digest text NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  compiler_digest text NOT NULL CHECK (compiler_digest ~ '^sha256:[0-9a-f]{64}$'),
  input_digest text NOT NULL CHECK (input_digest ~ '^sha256:[0-9a-f]{64}$'),
  result_digest text NOT NULL CHECK (result_digest ~ '^sha256:[0-9a-f]{64}$'),
  mode text NOT NULL CHECK (mode IN ('simulate', 'live')),
  passed bool NOT NULL,
  actor_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (api_revision_id, api_id) REFERENCES management.api_revisions(id, api_id),
  CHECK ((change_set_id IS NULL) = (api_revision_id IS NOT NULL)),
  CHECK ((service_target='applied' AND service_revision_id IS NOT NULL AND service_draft_generation IS NULL)
      OR (service_target='pending' AND service_revision_id IS NULL AND service_draft_generation IS NOT NULL))
);
CREATE INDEX evidence_latest_api ON management.test_evidence(api_id, created_at DESC, id DESC);

CREATE FUNCTION management.api_test_evidence_status(evidence management.test_evidence, draft management.apis,
  service management.services, active_policy_digest text, active_compiler_digest text) RETURNS text
LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
  SELECT CASE
    WHEN evidence.id IS NULL THEN 'none'
    WHEN evidence.change_set_id IS NOT NULL THEN 'candidate'
    WHEN evidence.compiler_digest <> active_compiler_digest THEN 'compiler_changed'
    WHEN evidence.policy_digest <> active_policy_digest THEN 'policy_changed'
    WHEN (SELECT definition FROM management.api_revisions WHERE id=evidence.api_revision_id)
      IS DISTINCT FROM management.api_definition(draft) THEN 'api_changed'
    WHEN evidence.service_target = 'pending' THEN
      CASE WHEN evidence.service_draft_generation <> service.draft_generation THEN 'service_changed' ELSE 'pending' END
    WHEN evidence.service_revision_id IS DISTINCT FROM service.published_revision_id
      OR evidence.service_digest IS DISTINCT FROM (SELECT digest FROM management.service_revisions WHERE id=service.published_revision_id)
      THEN 'service_changed'
    WHEN evidence.passed THEN 'passed'
    ELSE 'failed'
  END
$$;
REVOKE ALL ON FUNCTION management.api_test_evidence_status(management.test_evidence,management.apis,management.services,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.api_test_evidence_status(management.test_evidence,management.apis,management.services,text,text) TO sona_server;
CREATE FUNCTION management.reject_revision_mutation() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  RAISE check_violation USING MESSAGE = 'Published evidence and revisions are immutable';
END;
$$;
CREATE TRIGGER immutable_api_revision BEFORE UPDATE OR DELETE ON management.api_revisions
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();
CREATE TRIGGER immutable_service_revision BEFORE UPDATE OR DELETE ON management.service_revisions
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE management.resource_permissions (
  actor_type text NOT NULL CHECK (actor_type IN ('operator_account', 'management_client', 'external_operator')),
  actor_key text NOT NULL CHECK (length(actor_key) BETWEEN 1 AND 512),
  scope text NOT NULL CHECK (length(scope) BETWEEN 1 AND 80),
  resource_kind text NOT NULL CHECK (resource_kind IN ('product', 'service', 'api_group', 'api', 'developer', 'application', 'change_set', 'schema', 'event_type', 'inbound_endpoint')),
  resource_id uuid NOT NULL,
  granted_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (actor_type, actor_key, scope, resource_kind, resource_id)
);

-- Scope names mirror the contract registry and are verified by SQL lifecycle tests.
CREATE FUNCTION auth.valid_operator_scopes(candidate text[]) RETURNS bool
LANGUAGE sql IMMUTABLE SET search_path=pg_catalog AS $function$
  SELECT candidate IS NOT NULL AND cardinality(candidate)<=64
    AND coalesce(array_ndims(candidate),1)=1
    AND cardinality(candidate)=(SELECT count(DISTINCT scope) FROM unnest(candidate) AS scope)
    AND NOT EXISTS(SELECT 1 FROM unnest(candidate) AS scope
      WHERE scope IS NULL OR scope <> ALL(ARRAY[
        'accounts:manage', 'apis:read', 'apis:simulate', 'apis:status',
        'apis:test', 'apis:write', 'applications:read', 'applications:write',
        'audit:read', 'bundles:export', 'bundles:import', 'bundles:read',
        'credentials:rotate', 'developers:read', 'developers:status', 'developers:write',
        'gateway:read', 'grants:write', 'api-groups:read', 'api-groups:write',
        'logs:read', 'overview:read', 'products:read', 'products:share', 'products:write',
        'releases:publish', 'releases:read',
        'releases:review', 'releases:rollback', 'schemas:read', 'schemas:write',
        'schemas:publish', 'settings:read', 'settings:write', 'services:apply',
        'services:read', 'services:restore', 'services:test', 'services:write',
        'events:read', 'events:manage', 'events:publish', 'events:replay', 'inbound:read', 'inbound:write', 'inbound:publish', 'inbound:credentials'
      ]::text[]));
$function$;
REVOKE ALL ON FUNCTION auth.valid_operator_scopes(text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.valid_operator_scopes(text[]) TO sona_auth, sona_server;

CREATE TABLE management.clients (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
  enabled bool NOT NULL DEFAULT false,
  allow_rest bool NOT NULL,
  allow_mcp bool NOT NULL,
  scopes text[] NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 64 AND auth.valid_operator_scopes(scopes)),
  allowed_cidrs text[] NOT NULL DEFAULT '{}' CHECK (cardinality(allowed_cidrs) <= 32),
  requests_per_minute int NOT NULL CHECK (requests_per_minute BETWEEN 1 AND 60000),
  policy_version bigint NOT NULL DEFAULT 1 CHECK (policy_version > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (allow_rest OR allow_mcp)
);

CREATE TABLE auth.management_credentials (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id uuid NOT NULL REFERENCES management.clients,
  digest bytea NOT NULL UNIQUE CHECK (octet_length(digest) = 32),
  last_issued_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  CHECK (expires_at > created_at)
);
CREATE INDEX management_credentials_client ON auth.management_credentials (client_id, created_at DESC);

CREATE TABLE auth.accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL UNIQUE CHECK (email = lower(email)),
  password_hash text NOT NULL,
  enabled bool NOT NULL DEFAULT true,
  must_change_password bool NOT NULL DEFAULT false,
  temporary_password_expires_at timestamptz,
  credential_version bigint NOT NULL DEFAULT 1,
  role text NOT NULL CHECK (role IN ('admin', 'operator', 'developer')),
  developer_id uuid UNIQUE REFERENCES management.developers,
  scopes text[] NOT NULL DEFAULT '{}' CHECK (auth.valid_operator_scopes(scopes)),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (role='operator' OR cardinality(scopes)=0),
  CHECK ((role = 'developer') = (developer_id IS NOT NULL)),
  CHECK (role IN ('developer','operator') OR NOT must_change_password),
  CHECK (must_change_password = (temporary_password_expires_at IS NOT NULL))
);
CREATE UNIQUE INDEX first_admin ON auth.accounts(role) WHERE role = 'admin';

CREATE TABLE management.developer_api_permissions (
  developer_id uuid NOT NULL REFERENCES management.developers,
  api_id uuid NOT NULL REFERENCES management.apis,
  granted_by uuid NOT NULL,
  granted_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (developer_id, api_id)
);
COMMENT ON COLUMN management.developer_api_permissions.granted_by IS 'Authenticated actor ID, with its identity recorded in the grant audit event';

CREATE TABLE management.application_apis (
  assigned_at timestamptz NOT NULL DEFAULT now(),
  application_id uuid NOT NULL,
  developer_id uuid NOT NULL,
  api_id uuid NOT NULL,
  PRIMARY KEY (application_id, api_id),
  FOREIGN KEY (application_id, developer_id) REFERENCES management.applications(id, developer_id) ON DELETE CASCADE,
  FOREIGN KEY (developer_id, api_id) REFERENCES management.developer_api_permissions ON DELETE CASCADE
);
CREATE INDEX application_apis_developer_grant ON management.application_apis(developer_id, api_id);

CREATE TABLE auth.initialization (
  name text PRIMARY KEY,
  completed_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE auth.sessions (
  digest bytea PRIMARY KEY,
  account_id uuid NOT NULL REFERENCES auth.accounts,
  client_id text NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX session_expiry ON auth.sessions(expires_at);
CREATE TABLE auth.codes (
  digest bytea PRIMARY KEY,
  account_id uuid NOT NULL REFERENCES auth.accounts,
  client_id text NOT NULL,
  redirect_uri text NOT NULL,
  challenge text NOT NULL,
  nonce text NOT NULL,
  credential_version bigint NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX code_expiry ON auth.codes(expires_at);
CREATE TABLE auth.credentials (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  application_id uuid NOT NULL REFERENCES management.applications,
  digest bytea NOT NULL,
  last_issued_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz
);
CREATE INDEX app_credentials ON auth.credentials(application_id) WHERE revoked_at IS NULL;
CREATE TABLE auth.revocations (
  jti uuid PRIMARY KEY,
  expires_at timestamptz NOT NULL
);
CREATE INDEX token_expiry ON auth.revocations(expires_at);

CREATE TABLE gateway.schema_baseline (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton),
  digest text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
  structure jsonb NOT NULL CHECK (jsonb_typeof(structure) = 'object' AND structure <> '{}')
);

CREATE TABLE gateway.versions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
  policy_hash text GENERATED ALWAYS AS (snapshot->>'policy_hash') STORED,
  kind text NOT NULL CHECK (kind IN ('api', 'bundle', 'rollback', 'inbound', 'service', 'policy', 'system')),
  actor uuid NOT NULL,
  actor_type text NOT NULL CHECK (actor_type IN ('account', 'operator_account', 'management_client', 'external_operator')),
  actor_name text NOT NULL,
  note text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
-- The portable catalog's product and group metadata is captured once per release.
CREATE TABLE management.release_products (
  version_id bigint NOT NULL REFERENCES gateway.versions,
  product_id uuid NOT NULL,
  key text NOT NULL CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL CHECK (char_length(description) <= 4000),
  PRIMARY KEY (version_id, product_id)
);
CREATE TRIGGER immutable_release_products BEFORE UPDATE OR DELETE ON management.release_products
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE management.release_groups (
  version_id bigint NOT NULL,
  group_id uuid NOT NULL,
  product_id uuid NOT NULL,
  key text NOT NULL CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL CHECK (char_length(description) <= 4000),
  PRIMARY KEY (version_id, group_id),
  UNIQUE (version_id, group_id, product_id),
  FOREIGN KEY (version_id, product_id) REFERENCES management.release_products
);
CREATE TRIGGER immutable_release_groups BEFORE UPDATE OR DELETE ON management.release_groups
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

-- Derived from the immutable release before its active pointer can advance.
-- UUID columns retain the identities at publication independently of draft edits.
CREATE TABLE management.release_api_catalog (
  version_id bigint NOT NULL REFERENCES gateway.versions,
  api_id uuid NOT NULL,
  service_id uuid NOT NULL,
  product_id uuid NOT NULL,
  group_id uuid NOT NULL,
  group_name text NOT NULL,
  service_path text NOT NULL,
  draft_hash bytea NOT NULL CHECK (octet_length(draft_hash) = 32),
  replacement_version text NOT NULL,
  required_api_ids uuid[] NOT NULL CHECK (cardinality(required_api_ids) <= 2 AND array_position(required_api_ids, NULL) IS NULL),
  public_definition jsonb NOT NULL CHECK (jsonb_typeof(public_definition) = 'object'),
  CHECK (management.is_business_api_path(public_definition->>'path')
    AND split_part(public_definition->>'path', '/', 3) = coalesce(public_definition->'consumer_version'->>'version', '')),
  PRIMARY KEY (version_id, api_id),
  FOREIGN KEY (version_id, group_id, product_id) REFERENCES management.release_groups(version_id, group_id, product_id)
);
CREATE INDEX release_api_catalog_product ON management.release_api_catalog(version_id, product_id, api_id);
CREATE INDEX release_api_catalog_group ON management.release_api_catalog(version_id, group_id, api_id);
CREATE INDEX release_api_catalog_service ON management.release_api_catalog(version_id, service_id, api_id);
CREATE TRIGGER immutable_release_api_catalog BEFORE UPDATE OR DELETE ON management.release_api_catalog
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE management.service_applications (
  release_id bigint PRIMARY KEY REFERENCES gateway.versions,
  service_id uuid NOT NULL REFERENCES management.services,
  config_id uuid NOT NULL,
  FOREIGN KEY (config_id, service_id) REFERENCES management.service_revisions(id, service_id)
);
CREATE INDEX service_application_history ON management.service_applications(service_id, release_id DESC);
CREATE TRIGGER immutable_service_application BEFORE UPDATE OR DELETE ON management.service_applications
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE gateway.active (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton),
  version_id bigint REFERENCES gateway.versions,
  generation bigint NOT NULL DEFAULT 0 CHECK (generation >= 0),
  CHECK ((version_id IS NULL) = (generation = 0))
);
INSERT INTO gateway.active DEFAULT VALUES;

-- Serialize publication and removal of shares with a single lock order.
CREATE FUNCTION management.lock_active_for_service_reference_removal() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  PERFORM 1 FROM gateway.active FOR SHARE;
  RETURN NULL;
END;
$$;
CREATE TRIGGER lock_active_for_service_reference_removal BEFORE DELETE ON management.product_service_references
  FOR EACH STATEMENT EXECUTE FUNCTION management.lock_active_for_service_reference_removal();

CREATE FUNCTION management.check_published_service_reference() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF EXISTS (
    SELECT FROM gateway.active a
    JOIN gateway.versions v ON v.id=a.version_id
    CROSS JOIN LATERAL jsonb_array_elements(v.snapshot #> '{payload,routes}') AS route
    WHERE route->>'product_id'=OLD.product_id::text AND route->>'service_id'=OLD.service_id::text
  ) THEN
    RAISE foreign_key_violation USING MESSAGE = 'Published APIs still use this shared service';
  END IF;
  RETURN OLD;
END;
$$;
CREATE TRIGGER keep_published_service_reference BEFORE DELETE ON management.product_service_references
  FOR EACH ROW EXECUTE FUNCTION management.check_published_service_reference();

CREATE FUNCTION management.check_release_product_affiliations() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF EXISTS (
    SELECT FROM gateway.versions v
    CROSS JOIN LATERAL jsonb_array_elements(v.snapshot #> '{payload,routes}') AS route
    LEFT JOIN management.api_groups g ON g.id=(route->>'group_id')::uuid
    LEFT JOIN management.services s ON s.id=(route->>'service_id')::uuid
    WHERE v.id=NEW.version_id
      AND (g.id IS NULL OR s.id IS NULL OR (route->>'product_id')::uuid IS DISTINCT FROM g.product_id
        OR (g.product_id <> s.owner_product_id AND NOT EXISTS (
          SELECT FROM management.product_service_references ref
          WHERE ref.product_id=g.product_id AND ref.service_id=s.id
          FOR KEY SHARE
        )))
  ) THEN
    RAISE foreign_key_violation USING MESSAGE = 'A published API has an invalid product or service affiliation';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER check_release_product_affiliations BEFORE UPDATE OF version_id ON gateway.active
  FOR EACH ROW WHEN (OLD.version_id IS DISTINCT FROM NEW.version_id)
  EXECUTE FUNCTION management.check_release_product_affiliations();

CREATE TABLE management.change_sets (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_id uuid NOT NULL,
  base_version_id bigint REFERENCES gateway.versions,
  digest text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
  selections jsonb NOT NULL CHECK (jsonb_typeof(selections) = 'array'),
  preview jsonb NOT NULL CHECK (jsonb_typeof(preview) = 'object'),
  status text NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'published')),
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  published_version_id bigint REFERENCES gateway.versions,
  published_generation bigint,
  CHECK (expires_at > created_at),
  CHECK ((status = 'published') = (published_version_id IS NOT NULL AND published_generation IS NOT NULL)),
  CHECK (published_generation IS NULL OR published_generation > 0)
);
CREATE INDEX change_set_expiry ON management.change_sets(expires_at);
CREATE TABLE management.api_quality_targets (
  api_id uuid PRIMARY KEY REFERENCES management.apis,
  generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
  target_bps integer NOT NULL CHECK (target_bps BETWEEN 1 AND 10000),
  latency_ms integer NOT NULL CHECK (latency_ms BETWEEN 1 AND 600000),
  days integer NOT NULL CHECK (days IN (1, 7, 30)),
  minimum_samples integer NOT NULL CHECK (minimum_samples BETWEEN 1 AND 1000000)
);
GRANT SELECT, INSERT, UPDATE ON management.api_quality_targets TO sona_server;

CREATE TABLE management.api_test_cases (
  id uuid PRIMARY KEY,
  api_id uuid NOT NULL REFERENCES management.apis,
  case_key text NOT NULL CHECK (case_key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  generation bigint NOT NULL CHECK (generation > 0),
  revision text NOT NULL,
  archived_at timestamptz,
  UNIQUE (api_id, case_key)
);

CREATE TABLE management.api_test_case_revisions (
  case_id uuid NOT NULL REFERENCES management.api_test_cases,
  digest text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
  definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
  actor_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (case_id, digest)
);
ALTER TABLE management.api_test_cases ADD FOREIGN KEY (id, revision)
  REFERENCES management.api_test_case_revisions(case_id, digest) DEFERRABLE INITIALLY DEFERRED;
CREATE TRIGGER immutable_case_revision BEFORE UPDATE OR DELETE ON management.api_test_case_revisions
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE management.regression_runs (
  id uuid PRIMARY KEY,
  change_set_id uuid NOT NULL UNIQUE REFERENCES management.change_sets ON DELETE CASCADE,
  manifest text NOT NULL,
  service_id uuid NOT NULL,
  cancelled boolean NOT NULL DEFAULT false
);

CREATE TABLE management.regression_batches (
  run_id uuid NOT NULL REFERENCES management.regression_runs ON DELETE CASCADE,
  id uuid NOT NULL,
  request_digest text NOT NULL,
  PRIMARY KEY (run_id, id)
);

CREATE TABLE management.regression_items (
  run_id uuid NOT NULL REFERENCES management.regression_runs ON DELETE CASCADE,
  api_id uuid NOT NULL,
  case_id uuid NOT NULL,
  case_key text NOT NULL,
  revision text NOT NULL,
  attempt integer NOT NULL DEFAULT 0,
  batch_id uuid,
  lease_until timestamptz,
  offline text NOT NULL DEFAULT 'pending' CHECK (offline IN ('pending','running','passed','failed')),
  successful boolean NOT NULL DEFAULT false,
  differences text[] NOT NULL DEFAULT '{}',
  live text NOT NULL DEFAULT 'untested' CHECK (live IN ('untested','running','passed','failed','unknown')),
  live_differences text[] NOT NULL DEFAULT '{}',
  PRIMARY KEY (run_id, api_id, case_key),
  FOREIGN KEY (case_id, revision) REFERENCES management.api_test_case_revisions,
  FOREIGN KEY (run_id, batch_id) REFERENCES management.regression_batches,
  CHECK ((lease_until IS NOT NULL) = (live='running' OR offline='running'))
);
CREATE INDEX regression_case_history ON management.regression_items(case_id, run_id) WHERE offline IN ('passed','failed');
CREATE INDEX regression_live_leases ON management.regression_items(lease_until) WHERE live='running';

CREATE TABLE management.candidate_attempts (
  scenarios text[] NOT NULL,
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  change_set_id uuid NOT NULL REFERENCES management.change_sets ON DELETE CASCADE,
  api_id uuid NOT NULL,
  case_key text NOT NULL,
  case_id uuid,
  revision text,
  input_digest text NOT NULL,
  expires_at timestamptz NOT NULL,
  FOREIGN KEY (case_id, revision) REFERENCES management.api_test_case_revisions(case_id, digest) MATCH FULL
);
CREATE INDEX latest_candidate_attempt ON management.candidate_attempts(change_set_id, api_id, case_key, id DESC);
ALTER TABLE management.test_evidence ADD COLUMN attempt_id bigint UNIQUE REFERENCES management.candidate_attempts;

CREATE TABLE management.change_set_reviews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 change_set_id uuid NOT NULL REFERENCES management.change_sets,
 digest text NOT NULL UNIQUE CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
 plan_digest text NOT NULL CHECK (plan_digest ~ '^sha256:[0-9a-f]{64}$'),
 evidence_ids uuid[] NOT NULL,
 actor_id uuid NOT NULL,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE management.test_evidence ADD FOREIGN KEY (change_set_id) REFERENCES management.change_sets;
CREATE INDEX test_evidence_change_set ON management.test_evidence(change_set_id) WHERE change_set_id IS NOT NULL;
CREATE INDEX test_evidence_temporary_expiry ON management.test_evidence(created_at, id) WHERE change_set_id IS NULL;
CREATE INDEX change_review_by_set ON management.change_set_reviews(change_set_id);
CREATE INDEX change_review_evidence ON management.change_set_reviews USING gin(evidence_ids);

CREATE FUNCTION management.guard_test_evidence_retention() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF NOT EXISTS (
      SELECT FROM management.change_set_reviews WHERE evidence_ids @> ARRAY[OLD.id]
    ) AND (
      (OLD.change_set_id IS NULL AND OLD.created_at < now() - interval '30 days') OR
      EXISTS (
        SELECT FROM management.change_sets
        WHERE id = OLD.change_set_id AND status = 'planned' AND expires_at < now() - interval '1 day'
      )
    ) THEN
      RETURN OLD;
    END IF;
  END IF;
  RAISE check_violation USING MESSAGE = 'Referenced or current test evidence is immutable';
END;
$$;
CREATE TRIGGER immutable_test_evidence BEFORE UPDATE OR DELETE ON management.test_evidence
  FOR EACH ROW EXECUTE FUNCTION management.guard_test_evidence_retention();

CREATE FUNCTION management.guard_change_review_retention() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF TG_OP = 'DELETE' AND EXISTS (
    SELECT FROM management.change_sets
    WHERE id = OLD.change_set_id AND status = 'planned' AND expires_at < now() - interval '1 day'
  ) THEN
    RETURN OLD;
  END IF;
  RAISE check_violation USING MESSAGE = 'Published or current reviews are immutable';
END;
$$;
CREATE TRIGGER immutable_change_review BEFORE UPDATE OR DELETE ON management.change_set_reviews
 FOR EACH ROW EXECUTE FUNCTION management.guard_change_review_retention();

CREATE FUNCTION management.keep_change_set_preview() RETURNS trigger LANGUAGE plpgsql
SET search_path = pg_catalog AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    IF OLD.status = 'planned' AND OLD.expires_at < now() - interval '1 day' THEN
      RETURN OLD;
    END IF;
    RAISE check_violation USING MESSAGE = 'Published or current change sets are immutable';
  END IF;
  IF ROW(NEW.id, NEW.actor_id, NEW.base_version_id, NEW.digest, NEW.selections, NEW.preview,
         NEW.expires_at, NEW.created_at)
     IS DISTINCT FROM
     ROW(OLD.id, OLD.actor_id, OLD.base_version_id, OLD.digest, OLD.selections, OLD.preview,
         OLD.expires_at, OLD.created_at)
     OR OLD.status = 'published' THEN
    RAISE check_violation USING MESSAGE = 'Reviewed change set content is immutable';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER keep_change_set_preview BEFORE UPDATE OR DELETE ON management.change_sets
  FOR EACH ROW EXECUTE FUNCTION management.keep_change_set_preview();
CREATE TRIGGER immutable_release BEFORE UPDATE OR DELETE ON gateway.versions
  FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

CREATE TABLE gateway.instances (
  instance_id uuid PRIMARY KEY,
  instance_name text NOT NULL CHECK (length(btrim(instance_name)) BETWEEN 1 AND 120),
  desired_generation bigint NOT NULL CHECK (desired_generation >= 0),
  loaded_generation bigint NOT NULL CHECK (loaded_generation >= 0),
  loaded_version_id bigint REFERENCES gateway.versions,
  attempted_version_id bigint REFERENCES gateway.versions,
  snapshot_digest text NOT NULL CHECK (snapshot_digest = '' OR snapshot_digest ~ '^sha256:[0-9a-f]{64}$'),
  ready bool NOT NULL,
  serving bool NOT NULL,
  first_seen_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  stopped_at timestamptz,
  load_error text NOT NULL DEFAULT '' CHECK (length(load_error) <= 1000),
  CHECK ((loaded_generation = 0) = (loaded_version_id IS NULL)),
  CHECK ((desired_generation = 0) = (attempted_version_id IS NULL)),
  CHECK (NOT ready OR loaded_generation = desired_generation),
  CHECK (NOT serving OR (loaded_version_id IS NOT NULL AND stopped_at IS NULL))
);
CREATE INDEX instance_heartbeat ON gateway.instances(last_seen_at);
CREATE TABLE gateway.release_targets (
  version_id bigint NOT NULL REFERENCES gateway.versions,
  instance_id uuid NOT NULL,
  instance_name text NOT NULL CHECK (length(btrim(instance_name)) BETWEEN 1 AND 120),
  required_generation bigint NOT NULL CHECK (required_generation > 0),
  deadline timestamptz NOT NULL,
  confirmed_at timestamptz,
  observed_generation bigint NOT NULL DEFAULT 0 CHECK (observed_generation >= 0),
  observed_digest text NOT NULL DEFAULT '' CHECK (observed_digest = '' OR observed_digest ~ '^sha256:[0-9a-f]{64}$'),
  observed_at timestamptz,
  load_error text NOT NULL DEFAULT '' CHECK (length(load_error) <= 1000),
  PRIMARY KEY (version_id, instance_id)
);
CREATE INDEX release_target_observations ON gateway.release_targets(instance_id, required_generation)
  WHERE confirmed_at IS NULL;

CREATE FUNCTION management.prune_temporary_state() RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
  expired_sets uuid[];
BEGIN
  SELECT ARRAY(
    SELECT c.id FROM management.change_sets c
    WHERE c.status = 'planned' AND c.expires_at < now() - interval '1 day' AND NOT EXISTS (
      SELECT FROM management.test_evidence e
      JOIN management.change_set_reviews r ON r.evidence_ids @> ARRAY[e.id]
      WHERE e.change_set_id = c.id AND r.change_set_id <> c.id
    )
    ORDER BY c.expires_at LIMIT 100 FOR UPDATE OF c SKIP LOCKED
  ) INTO expired_sets;

  DELETE FROM management.change_set_reviews WHERE change_set_id = ANY(expired_sets);
  DELETE FROM management.test_evidence e
    WHERE e.change_set_id = ANY(expired_sets) AND NOT EXISTS (
      SELECT FROM management.change_set_reviews r WHERE r.evidence_ids @> ARRAY[e.id]
    );
  DELETE FROM management.change_sets c WHERE c.id = ANY(expired_sets) AND NOT EXISTS (
    SELECT FROM management.test_evidence e WHERE e.change_set_id = c.id
  );
  DELETE FROM management.resource_permissions p
    WHERE p.resource_kind = 'change_set' AND p.resource_id = ANY(expired_sets) AND NOT EXISTS (
      SELECT FROM management.change_sets c WHERE c.id = p.resource_id
    );

  DELETE FROM management.test_evidence WHERE id IN (
    SELECT e.id FROM management.test_evidence e
    WHERE e.change_set_id IS NULL AND e.created_at < now() - interval '30 days' AND NOT EXISTS (
      SELECT FROM management.change_set_reviews r WHERE r.evidence_ids @> ARRAY[e.id]
    )
    ORDER BY e.created_at, e.id LIMIT 10000 FOR UPDATE OF e SKIP LOCKED
  );
  DELETE FROM management.grant_previews WHERE revision IN (
    SELECT revision FROM management.grant_previews WHERE expires_at <= now()
    ORDER BY expires_at, revision LIMIT 10000 FOR UPDATE SKIP LOCKED
  );
  DELETE FROM gateway.instances WHERE instance_id IN (
    SELECT instance_id FROM gateway.instances WHERE last_seen_at < now() - interval '7 days'
    ORDER BY last_seen_at LIMIT 1000 FOR UPDATE SKIP LOCKED
  );
END;
$$;
REVOKE ALL ON FUNCTION management.prune_temporary_state() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.prune_temporary_state() TO sona_server;

CREATE TABLE audit.events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  actor text NOT NULL,
  action text NOT NULL,
  subject text NOT NULL,
  actor_type text NOT NULL DEFAULT 'account'
    CHECK (actor_type IN ('account', 'operator_account', 'management_client', 'external_operator')),
  credential_id uuid,
  request_id uuid,
  operator_issuer text,
  operator_subject text,
  oauth_client_id text
);
CREATE INDEX events_time ON audit.events(occurred_at);
CREATE FUNCTION audit.call_category(outcome text, termination_reason text)
RETURNS text LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
  SELECT CASE
    WHEN outcome = 'success' AND termination_reason IN ('completed', 'stream_closed') THEN 'success'
    WHEN outcome IN ('cancelled', 'disconnected') THEN 'canceled'
    WHEN outcome IN ('rejected', 'revoked', 'expired', 'resource_limit') THEN 'rejected'
    ELSE 'errors'
  END
$$;
REVOKE ALL ON FUNCTION audit.call_category(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION audit.call_category(text, text) TO sona_server;

CREATE FUNCTION audit.valid_call_timing(doc jsonb)
RETURNS boolean LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE SET search_path = pg_catalog AS $$
DECLARE
  phases constant text[] := ARRAY['authentication_us','authorization_us','admission_us',
    'request_mapping_us','response_mapping_us','downstream_write_us'];
  durations constant text[] := ARRAY['offset_us','first_byte_us','headers_us','duration_us','retry_wait_us'];
  fields constant text[] := durations || ARRAY['reused','status','result'];
  attempt jsonb;
  key text;
BEGIN
  IF pg_column_size(doc) > 4096 OR jsonb_typeof(doc) <> 'object'
    OR NOT doc ?& phases OR doc - phases <> jsonb_build_object('attempts',doc->'attempts')
    OR jsonb_typeof(doc->'attempts') <> 'array' THEN
    RETURN false;
  END IF;
  IF jsonb_array_length(doc->'attempts') > 3 THEN RETURN false; END IF;
  FOREACH key IN ARRAY phases LOOP
    IF doc->key <> 'null'::jsonb AND (jsonb_typeof(doc->key) <> 'number'
      OR doc->>key !~ '^[0-9]{1,18}$') THEN RETURN false; END IF;
  END LOOP;
  FOR attempt IN SELECT value FROM jsonb_array_elements(doc->'attempts') LOOP
    IF jsonb_typeof(attempt) <> 'object' OR NOT attempt ?& fields OR attempt - fields <> '{}'
      OR jsonb_typeof(attempt->'reused') NOT IN ('boolean','null')
      OR attempt->'offset_us' = 'null' OR attempt->'duration_us' = 'null'
      OR attempt->'result' NOT IN ('"response"','"transport_error"') THEN RETURN false; END IF;
    FOREACH key IN ARRAY durations LOOP
      IF attempt->key <> 'null'::jsonb AND (jsonb_typeof(attempt->key) <> 'number'
        OR attempt->>key !~ '^[0-9]{1,18}$') THEN RETURN false; END IF;
    END LOOP;
    IF attempt->>'result' = 'response' THEN
      IF jsonb_typeof(attempt->'status') <> 'number' OR attempt->>'status' !~ '^[1-9][0-9]{2}$'
        OR attempt->'headers_us' = 'null' THEN RETURN false; END IF;
    ELSIF attempt->'status' <> 'null' OR attempt->'headers_us' <> 'null' THEN RETURN false;
    END IF;
  END LOOP;
  RETURN true;
END $$;
REVOKE ALL ON FUNCTION audit.valid_call_timing(jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION audit.valid_call_timing(jsonb) TO sona_gateway;

CREATE TABLE audit.calls (
  service_id uuid,
  deviation text CHECK (deviation IN (
    'request_body','request_query','request_path','request_header','request_field',
    'request_media','request_message','response','stream','response_message'
  )),
  trace_id text NOT NULL CHECK (trace_id ~ '^[0-9a-f]{32}$' AND trace_id <> repeat('0',32)),
  span_id text NOT NULL CHECK (span_id ~ '^[0-9a-f]{16}$' AND span_id <> repeat('0',16)),
  version_id bigint CHECK (version_id > 0),
  timing jsonb NOT NULL CHECK (audit.valid_call_timing(timing)),
  id bigint GENERATED ALWAYS AS IDENTITY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  request_id text NOT NULL,
  app_id text NOT NULL,
  api_id text NOT NULL,
  method text NOT NULL,
  response_format text NOT NULL CHECK (response_format IN ('json', 'raw', 'sse', 'ndjson', 'websocket', 'unmatched')),
  protocol text GENERATED ALWAYS AS (
    CASE response_format
      WHEN 'json' THEN 'http'
      WHEN 'raw' THEN 'http'
      WHEN 'sse' THEN 'stream'
      WHEN 'ndjson' THEN 'stream'
      ELSE response_format
    END
  ) STORED,
  status int NOT NULL,
  code text NOT NULL,
  latency_ms int NOT NULL,
  event_count bigint NOT NULL DEFAULT 0 CHECK (event_count >= 0),
  response_bytes bigint NOT NULL DEFAULT 0 CHECK (response_bytes >= 0),
  first_event_ms bigint NOT NULL DEFAULT 0 CHECK (first_event_ms >= 0),
  outcome text NOT NULL CHECK (outcome IN ('success','rejected','cancelled','disconnected','revoked','expired','resource_limit','service_failure','dependency_failure','internal_failure')),
  service_observation text NOT NULL CHECK (service_observation IN ('success','failure','ignored')),
  termination_reason text NOT NULL CHECK (termination_reason IN (
    'completed', 'stream_closed', 'request_rejected', 'business_rejected', 'authentication', 'authorization',
    'rate_limit', 'concurrency_limit', 'client_cancelled', 'client_disconnected', 'authorization_revoked', 'token_expired',
    'evaluation_budget', 'upload_limit', 'transfer_budget', 'stream_budget', 'lifetime_limit', 'upload_idle',
    'service_response_limit', 'invalid_service_response', 'service_status', 'service_timeout', 'service_transport',
    'service_idle', 'first_event_timeout', 'stream_incomplete', 'upload_incomplete', 'service_unavailable',
    'dependency_unavailable', 'service_authentication', 'internal_failure'
  )),
  write_outcome_unknown boolean NOT NULL,
  PRIMARY KEY (occurred_at, id)
) PARTITION BY RANGE (occurred_at);
CREATE INDEX calls_assignment_time ON audit.calls(app_id, api_id, occurred_at DESC, id DESC);
CREATE INDEX calls_request ON audit.calls(request_id, occurred_at DESC, id DESC);
CREATE INDEX calls_trace ON audit.calls(trace_id, occurred_at DESC, id DESC);
CREATE INDEX app_calls_time ON audit.calls(app_id, occurred_at DESC, id DESC);
CREATE INDEX api_calls_time ON audit.calls(api_id, occurred_at DESC, id DESC);

-- The names of these partitions are assigned here. Use UTC bounds even when
-- the database session uses a local time zone.
CREATE FUNCTION audit.call_partitions() RETURNS TABLE(name name, utc_day date)
LANGUAGE sql STABLE SET search_path = pg_catalog AS $function$
SELECT child.relname AS name, to_date(substring(child.relname::text FROM 7), 'YYYYMMDD') AS utc_day
FROM pg_inherits AS inheritance
JOIN pg_class AS child ON child.oid = inheritance.inhrelid
JOIN pg_namespace AS namespace ON namespace.oid = child.relnamespace
WHERE inheritance.inhparent = 'audit.calls'::regclass
  AND namespace.nspname = 'audit' AND child.relname ~ '^calls_[0-9]{8}$';
$function$;
REVOKE ALL ON FUNCTION audit.call_partitions() FROM PUBLIC;

CREATE TABLE audit.call_retention (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  oldest_intact_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO audit.call_retention DEFAULT VALUES;

-- Reporting covers only the configured window and contiguous UTC partitions.
-- A previous cleanup can establish a later boundary than the current policy.
CREATE FUNCTION audit.call_history_since(window_end timestamptz, retention_days integer) RETURNS timestamptz
LANGUAGE sql STABLE SET search_path = pg_catalog AS $function$
  WITH bounds AS (
    SELECT (window_end AT TIME ZONE 'UTC')::date AS today,
           window_end-make_interval(hours => retention_days * 24) AS policy_cutoff
  ), available AS MATERIALIZED (
    SELECT utc_day FROM audit.call_partitions()
  ), gap AS (
    SELECT max(bounds.today-days.offset_days) AS missing_day
    FROM bounds CROSS JOIN generate_series(0, retention_days) AS days(offset_days)
    WHERE NOT EXISTS (SELECT FROM available p WHERE p.utc_day=bounds.today-days.offset_days)
  )
  SELECT least(window_end, greatest(bounds.policy_cutoff, floor.oldest_intact_at,
    ((gap.missing_day+1)::timestamp AT TIME ZONE 'UTC')))
  FROM bounds CROSS JOIN gap CROSS JOIN audit.call_retention floor;
$function$;
REVOKE ALL ON FUNCTION audit.call_history_since(timestamptz, integer) FROM PUBLIC;


CREATE FUNCTION audit.create_call_partition(utc_day date) RETURNS void
LANGUAGE plpgsql SET search_path = pg_catalog AS $function$
DECLARE
  partition_name text := 'calls_' || to_char(utc_day, 'YYYYMMDD');
BEGIN
  IF EXISTS (SELECT FROM audit.call_partitions() WHERE name = partition_name) THEN
    RETURN;
  END IF;
  -- Building the empty table separately lets ATTACH take a lock on the
  -- parent that is compatible with inserts into existing partitions.
  EXECUTE format('CREATE TABLE audit.%I (LIKE audit.calls INCLUDING GENERATED INCLUDING CONSTRAINTS)', partition_name);
  EXECUTE format(
    'ALTER TABLE audit.calls ATTACH PARTITION audit.%I FOR VALUES FROM (%L) TO (%L)',
    partition_name, utc_day::timestamp AT TIME ZONE 'UTC', (utc_day + 1)::timestamp AT TIME ZONE 'UTC'
  );
END
$function$;
REVOKE ALL ON FUNCTION audit.create_call_partition(date) FROM PUBLIC;

CREATE FUNCTION audit.prepare_call_partitions() RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog SET lock_timeout = '50ms' AS $function$
DECLARE
  today date := (now() AT TIME ZONE 'UTC')::date;
BEGIN
  IF pg_try_advisory_xact_lock(802552) THEN
    PERFORM audit.create_call_partition(today + day_offset)
    FROM generate_series(-1, 7) AS days(day_offset);
  END IF;
END
$function$;
REVOKE ALL ON FUNCTION audit.prepare_call_partitions() FROM PUBLIC;
SELECT audit.prepare_call_partitions();

-- Remove one complete partition per transaction. This keeps the parent lock
-- short even when reducing retention makes many partitions eligible at once.
CREATE FUNCTION audit.drop_expired_call_partition(retention_days integer) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog SET lock_timeout = '50ms' AS $function$
DECLARE
  cutoff timestamptz;
  partition_name text;
  partition_day date;
BEGIN
  IF retention_days IS NULL OR retention_days NOT BETWEEN 1 AND 365 THEN
    RAISE EXCEPTION 'invalid call retention days';
  END IF;
  IF NOT pg_try_advisory_xact_lock(802552) THEN
    RETURN;
  END IF;
  cutoff := now() - make_interval(hours => retention_days * 24);
  SELECT name, utc_day INTO partition_name, partition_day FROM audit.call_partitions()
  WHERE utc_day < (cutoff AT TIME ZONE 'UTC')::date ORDER BY utc_day LIMIT 1;
  IF FOUND THEN
    EXECUTE format('DROP TABLE audit.%I', partition_name);
    UPDATE audit.call_retention SET oldest_intact_at=greatest(oldest_intact_at, (partition_day+1)::timestamp AT TIME ZONE 'UTC');
  END IF;
END
$function$;
REVOKE ALL ON FUNCTION audit.drop_expired_call_partition(integer) FROM PUBLIC;

CREATE FUNCTION audit.prune_call_boundary(retention_days integer) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog SET lock_timeout = '50ms' AS $function$
DECLARE
  cutoff timestamptz;
  boundary_start timestamptz;
  removed integer;
BEGIN
  IF retention_days IS NULL OR retention_days NOT BETWEEN 1 AND 365 THEN
    RAISE EXCEPTION 'invalid call retention days';
  END IF;
  IF NOT pg_try_advisory_xact_lock(802553) THEN
    RETURN 0;
  END IF;
  cutoff := now() - make_interval(hours => retention_days * 24);
  boundary_start := date_trunc('day', cutoff, 'UTC');
  WITH expired AS (
    SELECT occurred_at, id FROM audit.calls
    WHERE occurred_at >= boundary_start AND occurred_at < cutoff
    ORDER BY occurred_at, id LIMIT 5000 FOR UPDATE SKIP LOCKED
  )
  DELETE FROM audit.calls AS call USING expired
  WHERE call.occurred_at = expired.occurred_at AND call.id = expired.id
    AND call.occurred_at >= boundary_start AND call.occurred_at < cutoff;
  GET DIAGNOSTICS removed = ROW_COUNT;
  IF removed > 0 THEN
    UPDATE audit.call_retention SET oldest_intact_at=greatest(oldest_intact_at, cutoff);
  END IF;
  RETURN removed;
END
$function$;
REVOKE ALL ON FUNCTION audit.prune_call_boundary(integer) FROM PUBLIC;

CREATE VIEW auth.browser_sessions AS
SELECT s.digest, s.client_id, s.expires_at, a.id AS account_id, a.email, a.role, a.developer_id, a.credential_version, a.scopes
FROM auth.sessions s JOIN auth.accounts a ON a.id = s.account_id
LEFT JOIN management.developers d ON d.id = a.developer_id
WHERE a.enabled AND NOT a.must_change_password AND (a.role IN ('admin','operator') OR d.enabled);

CREATE VIEW management.operator_accounts AS
SELECT id,email,enabled,scopes,must_change_password,temporary_password_expires_at,created_at
FROM auth.accounts WHERE role='operator';

CREATE VIEW auth.developer_accounts AS
SELECT developer_id, email, enabled, must_change_password, temporary_password_expires_at
FROM auth.accounts WHERE role='developer';

CREATE VIEW auth.active_operating_policy AS
SELECT a.generation, coalesce(v.snapshot->>'schema_version','') AS schema_version,
       v.snapshot->'payload'->'policy' AS policy,
       coalesce(v.policy_hash,'') AS policy_hash,
       coalesce(v.snapshot->>'compiler_digest','') AS compiler_digest
FROM gateway.active a LEFT JOIN gateway.versions v ON v.id = a.version_id;
GRANT SELECT ON auth.active_operating_policy TO sona_auth, sona_server;

GRANT USAGE ON SCHEMA management, auth, gateway, audit TO sona_server;
GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA management TO sona_server;
REVOKE INSERT,UPDATE ON management.operator_accounts FROM sona_server;
REVOKE INSERT, UPDATE ON management.applications FROM sona_server;
GRANT INSERT (developer_id, name, description, ip_allowlist, governance),
      UPDATE (name, description, enabled, ip_allowlist, governance)
  ON management.applications TO sona_server;
REVOKE UPDATE ON management.regression_runs, management.regression_batches, management.regression_items FROM sona_server;
GRANT UPDATE (cancelled) ON management.regression_runs TO sona_server;
GRANT UPDATE (attempt, batch_id, lease_until, offline, successful, differences, live, live_differences)
  ON management.regression_items TO sona_server;
REVOKE UPDATE ON management.api_test_cases, management.api_test_case_revisions, management.candidate_attempts FROM sona_server;
GRANT UPDATE (generation, revision, archived_at) ON management.api_test_cases TO sona_server;
GRANT USAGE ON SEQUENCE management.candidate_attempts_id_seq TO sona_server;
REVOKE UPDATE ON management.release_api_catalog, management.service_applications, management.api_revisions, management.service_revisions, management.test_evidence, management.change_set_reviews FROM sona_server;
REVOKE UPDATE ON management.release_products, management.release_groups FROM sona_server;
GRANT DELETE ON management.resource_permissions, management.products, management.product_service_references TO sona_server;
REVOKE SELECT, INSERT, UPDATE ON management.service_credentials FROM sona_server;
GRANT SELECT (id, service_id, state), INSERT (id, service_id, ciphertext, state), UPDATE (state)
  ON management.service_credentials TO sona_server;
GRANT SELECT ON auth.browser_sessions, auth.developer_accounts TO sona_server;
GRANT SELECT (id, client_id, created_at, expires_at, revoked_at, last_issued_at),
      INSERT (client_id, digest, expires_at), UPDATE (revoked_at)
  ON auth.management_credentials TO sona_server;
REVOKE INSERT, UPDATE ON management.developers FROM sona_server;
GRANT UPDATE (name, kind, contact, phone, note, grant_generation) ON management.developers TO sona_server;
GRANT DELETE ON management.developer_api_permissions, management.application_apis TO sona_server;
-- The portal documents and dashboard share the same live access predicate.
CREATE VIEW management.visible_public_catalog WITH (security_invoker = true) AS
SELECT p.developer_id, catalog.api_id, catalog.public_definition, product.name AS product_name,
       catalog.replacement_version, catalog.public_definition->>'name' AS api_name,
       catalog.public_definition->>'method' AS method, catalog.public_definition->>'path' AS path
FROM gateway.active active
JOIN management.release_api_catalog catalog ON catalog.version_id = active.version_id
JOIN management.apis a ON a.id = catalog.api_id AND a.enabled AND a.consumer_retired_at IS NULL
JOIN management.services s ON s.id = catalog.service_id AND s.enabled
JOIN management.products product ON product.id = catalog.product_id
JOIN management.developer_api_permissions p ON p.api_id = a.id
JOIN management.developers d ON d.id = p.developer_id AND d.enabled;
GRANT SELECT ON management.visible_public_catalog TO sona_server;
GRANT SELECT, INSERT ON gateway.versions TO sona_server;
GRANT USAGE ON SEQUENCE gateway.versions_id_seq TO sona_server;
GRANT SELECT, UPDATE ON gateway.active TO sona_server;
GRANT SELECT, INSERT, DELETE ON audit.events TO sona_server;
GRANT SELECT ON audit.calls, audit.call_retention TO sona_server;
GRANT EXECUTE ON FUNCTION audit.call_partitions(), audit.prepare_call_partitions(), audit.drop_expired_call_partition(integer),
  audit.prune_call_boundary(integer), audit.call_history_since(timestamptz, integer) TO sona_server;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_server;

GRANT USAGE ON SCHEMA management, auth, audit TO sona_auth;
GRANT SELECT (id, enabled) ON management.developers TO sona_auth;
GRANT SELECT (id, developer_id, enabled) ON management.applications TO sona_auth;
GRANT SELECT ON management.clients TO sona_auth;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA auth TO sona_auth;
REVOKE UPDATE, DELETE ON auth.initialization FROM sona_auth;
REVOKE INSERT, UPDATE, DELETE ON auth.management_credentials FROM sona_auth;
GRANT UPDATE (last_issued_at) ON auth.management_credentials TO sona_auth;
GRANT INSERT ON audit.events TO sona_auth;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_auth;

CREATE VIEW auth.credentialed_applications AS
SELECT DISTINCT application_id FROM auth.credentials WHERE revoked_at IS NULL;
GRANT SELECT ON auth.credentialed_applications TO sona_server;

CREATE FUNCTION management.has_operator_permission(actor_id uuid, access_context jsonb, required_scopes text[])
RETURNS bool
LANGUAGE sql STABLE SET search_path = pg_catalog
AS $function$
  SELECT CASE
  WHEN access_context->>'operator_account_id' IS NOT NULL THEN EXISTS (
    SELECT 1 FROM auth.accounts a
    WHERE a.id=actor_id AND a.id::text=access_context->>'operator_account_id' AND a.role='operator'
      AND a.enabled AND NOT a.must_change_password AND required_scopes <@ a.scopes
  )
  WHEN access_context->>'operator_issuer' IS NOT NULL THEN required_scopes <@ ARRAY(
    SELECT jsonb_array_elements_text(access_context->'scopes')
  )
  WHEN access_context->>'credential_id' IS NULL THEN EXISTS (
    SELECT 1 FROM auth.accounts
    WHERE id = actor_id AND role = 'admin' AND enabled AND NOT must_change_password
  ) ELSE
    required_scopes <@ ARRAY(SELECT jsonb_array_elements_text(access_context->'scopes'))
    AND EXISTS (
      SELECT 1 FROM management.clients m JOIN auth.management_credentials c ON c.client_id = m.id
      WHERE m.id = actor_id AND m.enabled AND m.allow_rest AND m.policy_version = (access_context->>'policy_version')::bigint
        AND m.scopes @> required_scopes AND c.id = (access_context->>'credential_id')::uuid AND c.revoked_at IS NULL AND c.expires_at > now()
    )
  END;
$function$;
REVOKE ALL ON FUNCTION management.has_operator_permission(uuid, jsonb, text[]) FROM PUBLIC;

CREATE FUNCTION auth.provision_developer(
  developer_name text, login_email text, developer_kind text, internal_note text,
  api_ids uuid[], actor_id uuid, new_password_hash text, expires_at timestamptz,
  access_context jsonb
) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  subject_id uuid;
  actor_kind text := CASE WHEN access_context->>'operator_account_id' IS NOT NULL THEN 'operator_account'
         WHEN access_context->>'operator_issuer' IS NOT NULL THEN 'external_operator'
    WHEN access_context->>'credential_id' IS NOT NULL THEN 'management_client' ELSE 'account' END;
BEGIN
  IF NOT management.has_operator_permission(actor_id, access_context, CASE WHEN cardinality(api_ids) = 0
      THEN ARRAY['developers:write'] ELSE ARRAY['developers:write', 'grants:write'] END) THEN
    RAISE insufficient_privilege USING MESSAGE = 'The actor cannot provision developers';
  END IF;
  IF actor_kind <> 'account' AND EXISTS (
    SELECT 1 FROM unnest(api_ids) AS selected(api_id)
    WHERE NOT EXISTS (SELECT 1 FROM management.resource_permissions p
      WHERE p.actor_type=actor_kind AND p.actor_key=actor_id::text
        AND p.scope='grants:write' AND p.resource_kind='api' AND p.resource_id=selected.api_id)
  ) THEN
    RAISE insufficient_privilege USING MESSAGE = 'The actor cannot grant the selected API';
  END IF;
  INSERT INTO management.developers(name, kind, note)
  VALUES (developer_name, developer_kind, internal_note)
  RETURNING id INTO subject_id;
  INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
  SELECT actor_kind,actor_id::text,scope,'developer',subject_id,actor_id
  FROM jsonb_array_elements_text(coalesce(access_context->'scopes','[]'::jsonb)) AS scope
  WHERE actor_kind <> 'account' AND scope=ANY(ARRAY['developers:read','developers:write','developers:status','grants:write','accounts:manage','audit:read','overview:read'])
  ON CONFLICT DO NOTHING;
  INSERT INTO auth.accounts(email, password_hash, role, developer_id, must_change_password, temporary_password_expires_at)
  VALUES (login_email, new_password_hash, 'developer', subject_id, true, expires_at);
  INSERT INTO management.developer_api_permissions(developer_id, api_id, granted_by)
  SELECT subject_id, api_id, actor_id FROM unnest(api_ids) AS api_id;
  INSERT INTO audit.events(actor, action, subject, credential_id, request_id, actor_type, operator_issuer, operator_subject, oauth_client_id) VALUES (actor_id::text, 'developer.created', subject_id::text,
    (access_context->>'credential_id')::uuid, (access_context->>'request_id')::uuid,
    CASE WHEN access_context->>'operator_account_id' IS NOT NULL THEN 'operator_account'
         WHEN access_context->>'operator_issuer' IS NOT NULL THEN 'external_operator'
         WHEN access_context->>'credential_id' IS NOT NULL THEN 'management_client' ELSE 'account' END,
    access_context->>'operator_issuer', access_context->>'operator_subject', access_context->>'oauth_client_id');
  INSERT INTO audit.events(actor, action, subject, credential_id, request_id, actor_type, operator_issuer, operator_subject, oauth_client_id)
  SELECT actor_id::text, 'developer.api_granted', subject_id::text || '/' || api_id::text,
    (access_context->>'credential_id')::uuid, (access_context->>'request_id')::uuid,
    CASE WHEN access_context->>'operator_account_id' IS NOT NULL THEN 'operator_account'
         WHEN access_context->>'operator_issuer' IS NOT NULL THEN 'external_operator'
         WHEN access_context->>'credential_id' IS NOT NULL THEN 'management_client' ELSE 'account' END,
    access_context->>'operator_issuer', access_context->>'operator_subject', access_context->>'oauth_client_id'
  FROM unnest(api_ids) AS api_id;
  RETURN subject_id;
END
$function$;
REVOKE ALL ON FUNCTION auth.provision_developer(text, text, text, text, uuid[], uuid, text, timestamptz, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.provision_developer(text, text, text, text, uuid[], uuid, text, timestamptz, jsonb) TO sona_auth;

CREATE FUNCTION auth.control_developer_account(
  developer uuid, account_action text, set_enabled bool, new_email text, actor_id uuid, new_password_hash text, expires_at timestamptz,
  access_context jsonb
) RETURNS TABLE(id uuid, email text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  target_account_id uuid;
  target_account_email text;
BEGIN
  IF NOT management.has_operator_permission(actor_id, access_context, ARRAY[
        'accounts:manage'
      ]) THEN
    RAISE insufficient_privilege USING MESSAGE = 'The actor cannot manage developer accounts';
  END IF;
  PERFORM d.id FROM management.developers d WHERE d.id = developer FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;
  IF account_action NOT IN ('reset_password', 'revoke_sessions', 'set_enabled', 'set_email')
     OR (account_action = 'set_enabled' AND set_enabled IS NULL)
     OR (account_action = 'set_email' AND new_email IS NULL) THEN
    RAISE check_violation USING MESSAGE = 'Invalid account action';
  END IF;
  UPDATE auth.accounts a
  SET enabled = CASE WHEN account_action = 'set_enabled' THEN set_enabled ELSE a.enabled END,
      email = CASE WHEN account_action = 'set_email' THEN new_email ELSE a.email END,
      password_hash = CASE WHEN account_action = 'reset_password' THEN new_password_hash ELSE a.password_hash END,
      must_change_password = CASE WHEN account_action = 'reset_password' THEN true ELSE a.must_change_password END,
      temporary_password_expires_at = CASE WHEN account_action = 'reset_password' THEN expires_at ELSE a.temporary_password_expires_at END,
      credential_version = a.credential_version + 1
  WHERE a.developer_id = developer AND a.role = 'developer'
  RETURNING a.id, a.email INTO target_account_id, target_account_email;
  IF NOT FOUND THEN
    RETURN;
  END IF;
  DELETE FROM auth.sessions s WHERE s.account_id = target_account_id;
  DELETE FROM auth.codes c WHERE c.account_id = target_account_id;
  INSERT INTO audit.events(actor, action, subject, credential_id, request_id, actor_type, operator_issuer, operator_subject, oauth_client_id)
  VALUES (actor_id::text, 'developer.account.' || account_action, developer::text,
    (access_context->>'credential_id')::uuid, (access_context->>'request_id')::uuid,
    CASE WHEN access_context->>'operator_account_id' IS NOT NULL THEN 'operator_account'
         WHEN access_context->>'operator_issuer' IS NOT NULL THEN 'external_operator'
         WHEN access_context->>'credential_id' IS NOT NULL THEN 'management_client' ELSE 'account' END,
    access_context->>'operator_issuer', access_context->>'operator_subject', access_context->>'oauth_client_id');
  RETURN QUERY SELECT target_account_id, target_account_email;
END
$function$;
REVOKE ALL ON FUNCTION auth.control_developer_account(uuid, text, bool, text, uuid, text, timestamptz, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.control_developer_account(uuid, text, bool, text, uuid, text, timestamptz, jsonb) TO sona_auth;

CREATE FUNCTION management.set_developer_enabled(developer uuid, set_enabled bool, actor_id uuid,
  access_context jsonb)
RETURNS bool
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  account_key uuid;
BEGIN
  IF NOT management.has_operator_permission(actor_id, access_context, ARRAY['developers:status']) THEN
    RAISE insufficient_privilege USING MESSAGE = 'The actor cannot change developer status';
  END IF;
  PERFORM id FROM management.developers WHERE id = developer FOR UPDATE;
  IF NOT FOUND THEN
    RETURN false;
  END IF;
  UPDATE management.developers SET enabled = set_enabled WHERE id = developer AND enabled <> set_enabled;
  IF FOUND THEN
    IF NOT set_enabled THEN
      UPDATE auth.accounts SET credential_version = credential_version + 1
      WHERE developer_id = developer RETURNING id INTO account_key;
      DELETE FROM auth.sessions WHERE account_id = account_key;
      DELETE FROM auth.codes WHERE account_id = account_key;
    END IF;
    INSERT INTO audit.events(actor, action, subject, credential_id, request_id, actor_type, operator_issuer, operator_subject, oauth_client_id)
    VALUES (actor_id::text, CASE WHEN set_enabled THEN 'developer.enabled' ELSE 'developer.disabled' END, developer::text,
      (access_context->>'credential_id')::uuid, (access_context->>'request_id')::uuid,
    CASE WHEN access_context->>'operator_account_id' IS NOT NULL THEN 'operator_account'
         WHEN access_context->>'operator_issuer' IS NOT NULL THEN 'external_operator'
         WHEN access_context->>'credential_id' IS NOT NULL THEN 'management_client' ELSE 'account' END,
    access_context->>'operator_issuer', access_context->>'operator_subject', access_context->>'oauth_client_id');
  END IF;
  RETURN true;
END
$function$;

REVOKE ALL ON FUNCTION management.set_developer_enabled(uuid, bool, uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.set_developer_enabled(uuid, bool, uuid, jsonb) TO sona_server;

CREATE FUNCTION management.access_checks(application_key uuid, api_key uuid, service_key uuid)
RETURNS TABLE (
  developer_enabled boolean, application_enabled boolean, developer_granted boolean,
  application_assigned boolean, api_enabled boolean, service_enabled boolean,
  not_retired boolean, allowed boolean
)
LANGUAGE sql STABLE SECURITY INVOKER
AS $function$
  SELECT checks.*, developer_enabled AND application_enabled AND developer_granted
    AND application_assigned AND api_enabled AND coalesce(service_enabled, false)
    AND not_retired
  FROM (
    SELECT d.enabled AS developer_enabled, a.enabled AS application_enabled,
      EXISTS (SELECT FROM management.developer_api_permissions g
              WHERE g.developer_id=d.id AND g.api_id=api.id) AS developer_granted,
      EXISTS (SELECT FROM management.application_apis l
              WHERE l.application_id=a.id AND l.developer_id=d.id AND l.api_id=api.id) AS application_assigned,
      api.enabled AS api_enabled, u.enabled AS service_enabled,
      api.consumer_retired_at IS NULL AS not_retired
    FROM management.applications a
    JOIN management.developers d ON d.id=a.developer_id
    JOIN management.apis api ON api.id=api_key
    LEFT JOIN management.services u ON u.id=service_key
    WHERE a.id=application_key
  ) checks;
$function$;
REVOKE ALL ON FUNCTION management.access_checks(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.access_checks(uuid, uuid, uuid) TO sona_server;

CREATE FUNCTION gateway.check_access(
  application_key uuid, api_key uuid, service_key uuid, credential_key uuid, token_key uuid, required_api_keys uuid[]
) RETURNS TABLE (ip_allowlist text[], governance jsonb, first_success_at timestamptz, required_apis_allowed boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT a.ip_allowlist, a.governance, a.first_success_at,
    NOT EXISTS (
      SELECT FROM unnest(required_api_keys) AS dependency(id)
      WHERE (SELECT allowed FROM management.access_checks(application_key, dependency.id, service_key)) IS NOT TRUE
    )
  FROM management.applications a
  JOIN auth.credentials c ON c.application_id = a.id
  WHERE a.id = application_key AND c.id = credential_key AND c.revoked_at IS NULL
    AND (SELECT allowed FROM management.access_checks(application_key, api_key, service_key))
    AND NOT EXISTS (SELECT 1 FROM auth.revocations r WHERE r.jti = token_key AND r.expires_at > now());
$function$;
REVOKE ALL ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid, uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid, uuid[]) TO sona_gateway;

-- A busy application stays pending without delaying the others in this batch.
-- Concurrent reports can only move the milestone to an earlier timestamp.
CREATE FUNCTION gateway.record_application_successes(application_keys uuid[], success_times timestamptz[]) RETURNS SETOF uuid
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $function$
  WITH earliest AS (
    SELECT application, min(successful_at) AS first_at
    FROM unnest(application_keys, success_times) AS batch(application, successful_at)
    WHERE cardinality(application_keys) = cardinality(success_times) AND cardinality(application_keys) <= 128
      AND application IS NOT NULL AND successful_at IS NOT NULL
    GROUP BY application
  ), pending AS (
    SELECT app.id, earliest.first_at
    FROM management.applications AS app JOIN earliest ON earliest.application = app.id
    WHERE app.first_success_at IS NULL OR earliest.first_at < app.first_success_at
    ORDER BY app.id FOR UPDATE OF app SKIP LOCKED
  ), applied AS (
    UPDATE management.applications AS app
    SET first_success_at = least(app.first_success_at, pending.first_at)
    FROM pending WHERE app.id = pending.id
    RETURNING app.id
  )
  SELECT earliest.application
  FROM earliest
  LEFT JOIN management.applications AS app ON app.id = earliest.application
  LEFT JOIN applied ON applied.id = earliest.application
  WHERE applied.id IS NOT NULL OR app.id IS NULL OR app.first_success_at <= earliest.first_at;
$function$;
REVOKE ALL ON FUNCTION gateway.record_application_successes(uuid[], timestamptz[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.record_application_successes(uuid[], timestamptz[]) TO sona_gateway;

CREATE FUNCTION gateway.service_credential(service_key uuid)
RETURNS TABLE (id uuid, ciphertext bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT c.id, c.ciphertext
  FROM management.service_credentials c
  JOIN management.services u ON u.id = c.service_id
  WHERE u.id = service_key AND u.enabled AND c.state = 'active';
$function$;
REVOKE ALL ON FUNCTION gateway.service_credential(uuid) FROM PUBLIC;
CREATE FUNCTION gateway.portal_session_developer(session_digest bytea)
RETURNS TABLE (developer_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT session.developer_id
  FROM auth.browser_sessions session
  WHERE session.digest = session_digest AND session.client_id = 'sonaops-portal'
    AND session.role = 'developer' AND session.expires_at > now();
$function$;
REVOKE ALL ON FUNCTION gateway.portal_session_developer(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.portal_session_developer(bytea) TO sona_gateway;
GRANT USAGE ON SCHEMA gateway, audit TO sona_gateway;
GRANT EXECUTE ON FUNCTION gateway.service_credential(uuid) TO sona_gateway;
GRANT SELECT (id, snapshot) ON gateway.versions TO sona_gateway;
GRANT SELECT ON gateway.active TO sona_gateway;
GRANT SELECT, INSERT, UPDATE ON gateway.instances TO sona_gateway;
GRANT SELECT ON gateway.instances TO sona_server;
GRANT SELECT, INSERT ON gateway.release_targets TO sona_server;
GRANT SELECT ON gateway.release_targets TO sona_gateway;
GRANT UPDATE(confirmed_at, observed_generation, observed_digest, observed_at, load_error)
  ON gateway.release_targets TO sona_gateway;
GRANT DELETE ON gateway.instances TO sona_server;
GRANT INSERT ON audit.calls TO sona_gateway;
GRANT USAGE ON SEQUENCE audit.calls_id_seq TO sona_gateway;

CREATE FUNCTION auth.provision_operator(
  login_email text, selected_scopes text[], actor_id uuid, new_password_hash text, expires_at timestamptz
) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  account_key uuid;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM auth.accounts WHERE id=actor_id AND role='admin' AND enabled AND NOT must_change_password) THEN
    RAISE insufficient_privilege USING MESSAGE='Only an active administrator can provision operator accounts';
  END IF;
  IF NOT auth.valid_operator_scopes(selected_scopes)
     OR new_password_hash IS NULL OR new_password_hash='' OR expires_at IS NULL OR expires_at<=now() THEN
    RAISE check_violation USING MESSAGE='Operator scopes and a valid temporary credential are required';
  END IF;
  INSERT INTO auth.accounts(email,password_hash,role,scopes,must_change_password,temporary_password_expires_at)
    VALUES(login_email,new_password_hash,'operator',selected_scopes,true,expires_at) RETURNING id INTO account_key;
  INSERT INTO audit.events(actor,action,subject,actor_type)
    VALUES(actor_id::text,'operator.created',account_key::text,'account');
  RETURN account_key;
END;
$function$;
REVOKE ALL ON FUNCTION auth.provision_operator(text,text[],uuid,text,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.provision_operator(text,text[],uuid,text,timestamptz) TO sona_auth;

CREATE FUNCTION auth.control_operator_account(
  account_key uuid, account_action text, set_enabled bool, new_email text, actor_id uuid,
  new_password_hash text, expires_at timestamptz, selected_scopes text[]
) RETURNS TABLE(id uuid,email text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  target_id uuid;
  target_email text;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM auth.accounts WHERE auth.accounts.id=actor_id AND role='admin' AND enabled AND NOT must_change_password) THEN
    RAISE insufficient_privilege USING MESSAGE='Only an active administrator can control operator accounts';
  END IF;
  SELECT a.id INTO target_id FROM auth.accounts a WHERE a.id=account_key AND a.role='operator' FOR UPDATE;
  IF NOT FOUND THEN RETURN; END IF;
  IF account_action IS NULL OR account_action NOT IN ('set_enabled','set_email','set_scopes','reset_password','revoke_sessions')
     OR (account_action='set_enabled' AND set_enabled IS NULL)
     OR (account_action='set_email' AND (new_email IS NULL OR new_email=''))
     OR (account_action='set_scopes' AND NOT auth.valid_operator_scopes(selected_scopes))
     OR (account_action='reset_password' AND (new_password_hash IS NULL OR new_password_hash='' OR expires_at IS NULL OR expires_at<=now())) THEN
    RAISE check_violation USING MESSAGE='Invalid operator account action';
  END IF;
  UPDATE auth.accounts a
    SET enabled=CASE WHEN account_action='set_enabled' THEN set_enabled ELSE a.enabled END,
        email=CASE WHEN account_action='set_email' THEN new_email ELSE a.email END,
        scopes=CASE WHEN account_action='set_scopes' THEN selected_scopes ELSE a.scopes END,
        password_hash=CASE WHEN account_action='reset_password' THEN new_password_hash ELSE a.password_hash END,
        must_change_password=CASE WHEN account_action='reset_password' THEN true ELSE a.must_change_password END,
        temporary_password_expires_at=CASE WHEN account_action='reset_password' THEN expires_at ELSE a.temporary_password_expires_at END,
        credential_version=a.credential_version+1
    WHERE a.id=target_id RETURNING a.email INTO target_email;
  DELETE FROM auth.sessions WHERE account_id=target_id;
  DELETE FROM auth.codes WHERE account_id=target_id;
  INSERT INTO audit.events(actor,action,subject,actor_type)
    VALUES(actor_id::text,'operator.account.'||account_action,target_id::text,'account');
  RETURN QUERY SELECT target_id,target_email;
END;
$function$;
REVOKE ALL ON FUNCTION auth.control_operator_account(uuid,text,bool,text,uuid,text,timestamptz,text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.control_operator_account(uuid,text,bool,text,uuid,text,timestamptz,text[]) TO sona_auth;

-- Service authentication profiles have immutable kinds; only Gateway decrypts secrets.
CREATE TABLE management.service_auth_profiles (
  id uuid PRIMARY KEY,
  service_id uuid NOT NULL REFERENCES management.services,
  kind text NOT NULL CHECK (kind IN (
    'basic', 'bearer', 'api_key', 'oauth2_client_credentials', 'client_certificate'
  )),
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
  enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, service_id)
);

CREATE TABLE management.service_auth_credentials (
  id uuid PRIMARY KEY,
  profile_id uuid NOT NULL REFERENCES management.service_auth_profiles,
  ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) BETWEEN 29 AND 65564),
  state text NOT NULL CHECK (state IN ('pending', 'active', 'revoked')),
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION management.auth_credential_transition()
RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog
AS $function$
BEGIN
  IF OLD.state <> NEW.state AND (OLD.state = 'revoked' OR NEW.state = 'pending') THEN
    RAISE check_violation USING MESSAGE = 'Invalid credential lifecycle transition';
  END IF;
  RETURN NEW;
END;
$function$;
REVOKE ALL ON FUNCTION management.auth_credential_transition() FROM PUBLIC;
CREATE TRIGGER auth_credential_transition
  BEFORE UPDATE ON management.service_auth_credentials
  FOR EACH ROW EXECUTE FUNCTION management.auth_credential_transition();

CREATE UNIQUE INDEX service_auth_one_active
  ON management.service_auth_credentials(profile_id) WHERE state = 'active';
CREATE UNIQUE INDEX service_auth_one_pending
  ON management.service_auth_credentials(profile_id) WHERE state = 'pending';

GRANT SELECT, INSERT ON management.service_auth_profiles TO sona_server;
GRANT UPDATE (enabled, name) ON management.service_auth_profiles TO sona_server;
GRANT SELECT (id, profile_id, state, expires_at, created_at),
  INSERT (id, profile_id, ciphertext, state, expires_at), UPDATE (state)
  ON management.service_auth_credentials TO sona_server;

CREATE FUNCTION gateway.service_auth_credential(service_key uuid, profile_key uuid)
RETURNS TABLE (id uuid, kind text, ciphertext bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT c.id, p.kind, c.ciphertext
  FROM management.service_auth_profiles p
  JOIN management.service_auth_credentials c ON c.profile_id = p.id
  JOIN management.services u ON u.id = p.service_id
  WHERE p.id = profile_key AND p.service_id = service_key
    AND p.enabled AND u.enabled AND c.state = 'active'
    AND (c.expires_at IS NULL OR c.expires_at > now());
$function$;
REVOKE ALL ON FUNCTION gateway.service_auth_credential(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.service_auth_credential(uuid, uuid) TO sona_gateway;

-- Only aggregate certificate metadata crosses the operational boundary.
CREATE VIEW gateway.certificate_health AS
SELECT count(*) AS active_certificates,
  count(*) FILTER (WHERE c.expires_at <= now()) AS expired_certificates,
  min(c.expires_at) AS earliest_expiry
FROM management.service_auth_credentials c
JOIN management.service_auth_profiles p ON p.id = c.profile_id
JOIN management.services u ON u.id = p.service_id
WHERE c.state = 'active' AND p.kind = 'client_certificate' AND p.enabled AND u.enabled;
GRANT SELECT ON gateway.certificate_health TO sona_gateway;

-- Reusable schema definitions have stable keys and immutable content revisions.
CREATE TABLE management.schemas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  key text NOT NULL UNIQUE CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  definition jsonb NOT NULL,
  generation bigint NOT NULL DEFAULT 1 CHECK (generation > 0),
  published_revision text,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER immutable_schema_key
BEFORE UPDATE OF key ON management.schemas
FOR EACH ROW EXECUTE FUNCTION management.keep_api_resource_key();

CREATE TABLE management.schema_revisions (
  schema_id uuid NOT NULL REFERENCES management.schemas,
  revision text NOT NULL CHECK (revision ~ '^sha256:[0-9a-f]{64}$'),
  definition jsonb NOT NULL,
  actor_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (schema_id, revision)
);
ALTER TABLE management.schemas
ADD FOREIGN KEY (id, published_revision)
REFERENCES management.schema_revisions(schema_id, revision);
CREATE TRIGGER immutable_schema_revision
BEFORE UPDATE OR DELETE ON management.schema_revisions
FOR EACH ROW EXECUTE FUNCTION management.reject_revision_mutation();

GRANT SELECT, INSERT, UPDATE ON management.schemas TO sona_server;
GRANT SELECT, INSERT ON management.schema_revisions TO sona_server;

CREATE TABLE management.event_types (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  key text NOT NULL CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  version text NOT NULL CHECK (version ~ '^[a-zA-Z0-9][a-zA-Z0-9._-]{0,39}$'),
  group_id uuid NOT NULL REFERENCES management.api_groups,
  source_id uuid NOT NULL REFERENCES management.clients,
  public_schema jsonb NOT NULL CHECK (jsonb_typeof(public_schema)='object'),
  published boolean NOT NULL DEFAULT false,
  UNIQUE (key,version)
);
CREATE TABLE management.event_grants (
  id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  event_type_id uuid NOT NULL REFERENCES management.event_types,
  developer_id uuid NOT NULL REFERENCES management.developers,
  PRIMARY KEY (event_type_id,developer_id)
);
CREATE TABLE management.event_endpoints (
  id uuid PRIMARY KEY,
  application_id uuid NOT NULL REFERENCES management.applications,
  url text NOT NULL CHECK (length(url) BETWEEN 1 AND 2048),
  revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
  verified boolean NOT NULL DEFAULT false,
  enabled boolean NOT NULL DEFAULT false CHECK (NOT enabled OR verified),
  credential_id uuid NOT NULL,
  credential_ciphertext bytea NOT NULL CHECK (octet_length(credential_ciphertext)=60),
  created_at timestamptz NOT NULL DEFAULT now(),
  rotated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (application_id,url)
);
CREATE TABLE management.event_selections (
  id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  endpoint_id uuid NOT NULL REFERENCES management.event_endpoints,
  grant_id uuid NOT NULL REFERENCES management.event_grants(id) ON DELETE CASCADE,
  PRIMARY KEY (endpoint_id,grant_id)
);

CREATE TABLE management.webhook_delivery_events (
  id uuid PRIMARY KEY,
  source text NOT NULL CHECK (length(source) BETWEEN 1 AND 512),
  event_type_id uuid NOT NULL REFERENCES management.event_types,
  recipient_kind text NOT NULL CHECK (recipient_kind IN ('application','developer')),
  recipient_id uuid NOT NULL,
  synthetic boolean NOT NULL,
  source_event_id text NOT NULL CHECK (source_event_id ~ '^[A-Za-z0-9_-]{1,128}$'),
  digest bytea NOT NULL CHECK (octet_length(digest) = 32),
  body_ciphertext bytea NOT NULL CHECK (octet_length(body_ciphertext) BETWEEN 29 AND 65564),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '7 days',
  UNIQUE (source, source_event_id)
);
CREATE INDEX webhook_delivery_events_expiry ON management.webhook_delivery_events(expires_at);

CREATE TABLE management.webhook_deliveries (
  id uuid PRIMARY KEY,
  event_id uuid NOT NULL REFERENCES management.webhook_delivery_events ON DELETE CASCADE,
  endpoint_id uuid NOT NULL REFERENCES management.event_endpoints,
  endpoint_revision bigint NOT NULL,
  selection_id uuid NOT NULL,
  target_url text NOT NULL CHECK (length(target_url) BETWEEN 1 AND 2048),
  state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'succeeded', 'cancelled', 'failed')),
  cycle_attempts integer NOT NULL DEFAULT 0 CHECK (cycle_attempts BETWEEN 0 AND 8),
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 32),
  replays integer NOT NULL DEFAULT 0 CHECK (replays BETWEEN 0 AND 3),
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  lease_token uuid,
  last_reason text NOT NULL DEFAULT '',
  last_status integer CHECK (last_status BETWEEN 100 AND 599),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (event_id, endpoint_id),
  CHECK ((state = 'sending') = (lease_token IS NOT NULL))
);
CREATE INDEX webhook_deliveries_due ON management.webhook_deliveries(next_attempt_at, id)
  WHERE state IN ('pending', 'sending');
CREATE UNIQUE INDEX webhook_delivery_one_lease_per_endpoint ON management.webhook_deliveries(endpoint_id)
  WHERE state = 'sending';
CREATE INDEX webhook_deliveries_target_time ON management.webhook_deliveries(endpoint_id, created_at DESC, id);

CREATE TABLE management.webhook_delivery_attempts (
  delivery_id uuid NOT NULL REFERENCES management.webhook_deliveries ON DELETE CASCADE,
  number integer NOT NULL CHECK (number BETWEEN 1 AND 32),
  started_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz,
  outcome text NOT NULL DEFAULT 'sending' CHECK (outcome IN ('sending', 'succeeded', 'retry', 'cancelled', 'failed', 'lease_expired')),
  reason text NOT NULL DEFAULT '',
  status integer CHECK (status BETWEEN 100 AND 599),
  PRIMARY KEY (delivery_id, number),
  CHECK ((outcome = 'sending') = (finished_at IS NULL))
);

-- Each dispatch and replay re-evaluates the current authorization graph.
-- Revoking and then restoring a grant creates a new selection identity.
CREATE VIEW management.authorized_event_deliveries AS
SELECT d.id, ep.credential_id, ep.credential_ciphertext
FROM management.webhook_deliveries d
JOIN management.webhook_delivery_events e ON e.id=d.event_id
JOIN management.event_types t ON t.id=e.event_type_id AND t.published
JOIN management.event_endpoints ep ON ep.id=d.endpoint_id AND ep.enabled AND ep.verified
  AND ep.url=d.target_url AND ep.revision=d.endpoint_revision
JOIN management.applications a ON a.id=ep.application_id AND a.enabled
JOIN management.developers dev ON dev.id=a.developer_id AND dev.enabled
JOIN management.event_grants g ON g.developer_id=dev.id AND g.event_type_id=t.id
JOIN management.event_selections sel ON sel.endpoint_id=ep.id AND sel.grant_id=g.id AND sel.id=d.selection_id
WHERE e.expires_at>now() AND
  e.recipient_id=CASE e.recipient_kind WHEN 'application' THEN a.id ELSE dev.id END AND
  (e.synthetic OR (e.source=t.source_id::text
   AND EXISTS (SELECT 1 FROM management.clients c WHERE c.id=t.source_id AND c.enabled AND 'events:publish'=ANY(c.scopes))
   AND EXISTS (SELECT 1 FROM management.resource_permissions p WHERE p.actor_type='management_client'
     AND p.actor_key=e.source AND p.scope='events:publish' AND p.resource_kind='event_type' AND p.resource_id=t.id)
   AND EXISTS (SELECT 1 FROM management.resource_permissions p WHERE p.actor_type='management_client'
     AND p.actor_key=e.source AND p.scope='events:publish' AND p.resource_kind=e.recipient_kind AND p.resource_id=e.recipient_id)));

GRANT SELECT ON management.authorized_event_deliveries TO sona_server;
GRANT SELECT, INSERT ON management.event_types, management.event_endpoints TO sona_server;
GRANT UPDATE (published) ON management.event_types TO sona_server;
GRANT UPDATE (url,revision,verified,enabled,credential_id,credential_ciphertext,rotated_at)
  ON management.event_endpoints TO sona_server;
GRANT SELECT, INSERT, DELETE ON management.event_grants, management.event_selections TO sona_server;
GRANT SELECT, INSERT ON management.webhook_delivery_events TO sona_server;
CREATE FUNCTION management.prune_webhook_delivery_events(batch_size integer) RETURNS bigint
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $function$
  WITH expired AS (
    SELECT e.id FROM management.webhook_delivery_events e
    WHERE e.expires_at <= now() AND NOT EXISTS (
      SELECT 1 FROM management.webhook_deliveries d
      WHERE d.event_id=e.id AND d.state='sending' AND d.next_attempt_at > now()
    )
    ORDER BY e.expires_at, e.id LIMIT greatest(1, least(batch_size, 100)) FOR UPDATE OF e SKIP LOCKED
  ), removed AS (
    DELETE FROM management.webhook_delivery_events event USING expired WHERE event.id=expired.id
    RETURNING 1
  )
  SELECT count(*) FROM removed;
$function$;
REVOKE ALL ON FUNCTION management.prune_webhook_delivery_events(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.prune_webhook_delivery_events(integer) TO sona_server;
GRANT SELECT, INSERT ON management.webhook_deliveries, management.webhook_delivery_attempts TO sona_server;
GRANT UPDATE (state, cycle_attempts, attempts, replays, next_attempt_at, lease_token, last_reason, last_status, updated_at)
  ON management.webhook_deliveries TO sona_server;
GRANT UPDATE (finished_at, outcome, reason, status) ON management.webhook_delivery_attempts TO sona_server;

CREATE TABLE management.inbound_endpoints (
  id uuid PRIMARY KEY,
  service_id uuid NOT NULL REFERENCES management.services,
  key text UNIQUE NOT NULL CHECK (key ~ '^[a-z][a-z0-9._-]{0,79}$'),
  path text UNIQUE NOT NULL CHECK (path LIKE '/api/webhooks/%'),
  enabled boolean NOT NULL DEFAULT true,
  generation bigint NOT NULL DEFAULT 1 CHECK(generation > 0),
  draft jsonb NOT NULL CHECK (draft->>'path'=path AND draft->>'key'=key AND draft->>'service_id'=service_id::text),
  published_revision uuid,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE management.inbound_revisions (
  id uuid PRIMARY KEY,
  endpoint_id uuid NOT NULL REFERENCES management.inbound_endpoints,
  definition jsonb NOT NULL,
  generation bigint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(endpoint_id, generation),
  UNIQUE(endpoint_id, id)
);
ALTER TABLE management.inbound_endpoints ADD FOREIGN KEY (id,published_revision)
  REFERENCES management.inbound_revisions(endpoint_id,id);
GRANT SELECT, INSERT ON management.inbound_endpoints, management.inbound_revisions TO sona_server;
GRANT UPDATE (enabled,generation,draft,published_revision) ON management.inbound_endpoints TO sona_server;

CREATE TABLE management.inbound_credentials (
  id uuid PRIMARY KEY,
  endpoint_id uuid NOT NULL REFERENCES management.inbound_endpoints,
  fingerprint bytea NOT NULL UNIQUE CHECK (octet_length(fingerprint)=32),
  ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) BETWEEN 52 AND 92),
  state text NOT NULL CHECK (state IN ('pending', 'active', 'retiring', 'revoked')),
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (state <> 'retiring' OR expires_at IS NOT NULL)
);

CREATE UNIQUE INDEX inbound_credentials_one_per_live_state
  ON management.inbound_credentials(endpoint_id, state)
  WHERE state <> 'revoked';

CREATE FUNCTION management.inbound_credential_transition()
RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog
AS $function$
BEGIN
  IF OLD.state <> NEW.state AND NOT (
    (OLD.state = 'pending' AND NEW.state IN ('active', 'revoked'))
    OR (OLD.state = 'active' AND NEW.state IN ('retiring', 'revoked'))
    OR (OLD.state = 'retiring' AND NEW.state = 'revoked')
  ) THEN
    RAISE check_violation USING MESSAGE = 'Invalid webhook credential lifecycle transition';
  END IF;
  RETURN NEW;
END;
$function$;
REVOKE ALL ON FUNCTION management.inbound_credential_transition() FROM PUBLIC;
CREATE TRIGGER inbound_credential_transition BEFORE UPDATE ON management.inbound_credentials
  FOR EACH ROW EXECUTE FUNCTION management.inbound_credential_transition();

GRANT SELECT (id, endpoint_id, state, expires_at, created_at),
  INSERT (id, endpoint_id, ciphertext, fingerprint, state, expires_at), UPDATE (state, expires_at)
  ON management.inbound_credentials TO sona_server;

CREATE TABLE gateway.inbound_receipts (
  endpoint_id uuid NOT NULL REFERENCES management.inbound_endpoints,
  event_id text NOT NULL CHECK (event_id ~ '^[A-Za-z0-9_-]{1,128}$'),
  revision_id uuid NOT NULL REFERENCES management.inbound_revisions,
  request_id uuid NOT NULL,
  attempts integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  digest bytea NOT NULL CHECK (octet_length(digest) = 32),
  nonce uuid,
  leased_until timestamptz,
  accepted boolean NOT NULL DEFAULT false,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (endpoint_id, event_id),
  CHECK ((nonce IS NULL) = (leased_until IS NULL)),
  CHECK (NOT accepted OR nonce IS NULL)
);
GRANT SELECT(endpoint_id, event_id, revision_id, request_id, attempts, created_at, leased_until, accepted, expires_at) ON gateway.inbound_receipts TO sona_server;
CREATE INDEX inbound_receipt_history ON gateway.inbound_receipts(endpoint_id, created_at DESC);
CREATE INDEX inbound_receipt_expiry ON gateway.inbound_receipts(expires_at);

CREATE FUNCTION gateway.inbound_credentials(endpoint_key uuid, service_key uuid, revision_key uuid)
RETURNS TABLE(endpoint_id uuid, id uuid, ciphertext bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT p.id, c.id, c.ciphertext
  FROM management.inbound_endpoints p
  JOIN management.inbound_credentials c ON c.endpoint_id = p.id
  JOIN management.services u ON u.id = p.service_id
  WHERE p.id = endpoint_key AND p.published_revision=revision_key AND u.id=service_key AND p.enabled AND u.enabled
    AND c.state IN ('active', 'retiring')
    AND (c.expires_at IS NULL OR c.expires_at > now())
  ORDER BY c.state, c.id;
$function$;
REVOKE ALL ON FUNCTION gateway.inbound_credentials(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.inbound_credentials(uuid, uuid, uuid) TO sona_gateway;

CREATE FUNCTION gateway.claim_inbound_receipt(
  endpoint_key uuid, service_key uuid, revision_key uuid, credential_key uuid,
  event_key text, body_digest bytea, claim_nonce uuid, retention_seconds integer, request_key uuid
) RETURNS text LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  receipt gateway.inbound_receipts%ROWTYPE;
  called_at timestamptz := clock_timestamp();
BEGIN
  IF retention_seconds NOT BETWEEN 3600 AND 2592000 OR claim_nonce IS NULL THEN
    RAISE check_violation USING MESSAGE = 'Invalid webhook receipt claim';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM gateway.inbound_credentials(endpoint_key, service_key, revision_key) c WHERE c.id = credential_key
  ) THEN
    RETURN 'denied';
  END IF;
  INSERT INTO gateway.inbound_receipts(endpoint_id, event_id, revision_id, request_id, digest, nonce, leased_until, expires_at)
    VALUES (endpoint_key, event_key, revision_key, request_key, body_digest, claim_nonce, called_at + interval '45 seconds',
      called_at + make_interval(secs => retention_seconds))
    ON CONFLICT (endpoint_id, event_id) DO NOTHING;
  SELECT * INTO STRICT receipt FROM gateway.inbound_receipts
    WHERE endpoint_id = endpoint_key AND event_id = event_key FOR UPDATE;
  IF receipt.expires_at <= called_at THEN
    UPDATE gateway.inbound_receipts
    SET revision_id=revision_key, request_id=request_key, attempts=1, created_at=called_at, digest = body_digest, nonce = claim_nonce, accepted = false,
        leased_until = called_at + interval '45 seconds',
        expires_at = called_at + make_interval(secs => retention_seconds)
    WHERE endpoint_id = endpoint_key AND event_id = event_key;
    RETURN 'claimed';
  END IF;
  IF receipt.digest <> body_digest THEN
    RETURN 'conflict';
  END IF;
  IF receipt.accepted THEN
    RETURN 'accepted';
  END IF;
  IF receipt.nonce = claim_nonce THEN
    RETURN 'claimed';
  END IF;
  IF receipt.leased_until > called_at THEN
    RETURN 'pending';
  END IF;
  UPDATE gateway.inbound_receipts
  SET revision_id=revision_key, request_id=request_key, attempts=attempts+1, nonce = claim_nonce, leased_until = called_at + interval '45 seconds'
  WHERE endpoint_id = endpoint_key AND event_id = event_key;
  RETURN 'claimed';
END;
$function$;
REVOKE ALL ON FUNCTION gateway.claim_inbound_receipt(uuid, uuid, uuid, uuid, text, bytea, uuid, integer, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.claim_inbound_receipt(uuid, uuid, uuid, uuid, text, bytea, uuid, integer, uuid) TO sona_gateway;

CREATE FUNCTION gateway.finish_inbound_receipt(endpoint_key uuid, event_key text, claim_nonce uuid, confirmed boolean)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  WITH updated AS (
    UPDATE gateway.inbound_receipts SET accepted = confirmed, nonce = NULL, leased_until = NULL
    WHERE endpoint_id = endpoint_key AND event_id = event_key AND nonce = claim_nonce AND NOT accepted
      AND leased_until > clock_timestamp()
    RETURNING 1
  )
  SELECT EXISTS(SELECT FROM updated);
$function$;
REVOKE ALL ON FUNCTION gateway.finish_inbound_receipt(uuid, text, uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.finish_inbound_receipt(uuid, text, uuid, boolean) TO sona_gateway;

CREATE FUNCTION gateway.prune_inbound_receipts()
RETURNS bigint LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  WITH expired AS (
    SELECT endpoint_id, event_id FROM gateway.inbound_receipts
    WHERE expires_at <= now() AND (leased_until IS NULL OR leased_until <= now())
    ORDER BY expires_at LIMIT 256 FOR UPDATE SKIP LOCKED
  ), removed AS (
    DELETE FROM gateway.inbound_receipts r USING expired e
    WHERE r.endpoint_id = e.endpoint_id AND r.event_id = e.event_id
    RETURNING 1
  )
  SELECT count(*) FROM removed;
$function$;
REVOKE ALL ON FUNCTION gateway.prune_inbound_receipts() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.prune_inbound_receipts() TO sona_gateway;
