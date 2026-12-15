-- +goose Up
CREATE SCHEMA management AUTHORIZATION CURRENT_USER;
CREATE SCHEMA auth AUTHORIZATION CURRENT_USER;
CREATE SCHEMA gateway AUTHORIZATION CURRENT_USER;
CREATE SCHEMA audit AUTHORIZATION CURRENT_USER;

CREATE TABLE management.developers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('individual', 'organization')),
  enabled bool NOT NULL DEFAULT true,
  contact text NOT NULL DEFAULT '',
  phone text NOT NULL DEFAULT '',
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE management.applications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  developer_id uuid NOT NULL REFERENCES management.developers,
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  enabled bool NOT NULL DEFAULT true,
  ip_allowlist text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (developer_id, name),
  UNIQUE (id, developer_id)
);

CREATE TABLE management.api_groups (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL UNIQUE,
  description text NOT NULL DEFAULT ''
);
CREATE TABLE management.upstreams (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL UNIQUE,
  identifier text NOT NULL UNIQUE CHECK (identifier ~ '^[a-z][a-z0-9-]{0,62}$'),
  description text NOT NULL DEFAULT '',
  draft jsonb NOT NULL CHECK (jsonb_typeof(draft) = 'object'),
  enabled bool NOT NULL DEFAULT true
);
CREATE TABLE management.upstream_credentials (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  upstream_id uuid NOT NULL REFERENCES management.upstreams,
  ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) = 60),
  state text NOT NULL CHECK (state IN ('pending', 'active', 'revoked')),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX upstream_one_pending_key ON management.upstream_credentials(upstream_id) WHERE state = 'pending';
CREATE UNIQUE INDEX upstream_one_active_key ON management.upstream_credentials(upstream_id) WHERE state = 'active';
CREATE TABLE management.apis (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id uuid NOT NULL REFERENCES management.api_groups,
  upstream_id uuid NOT NULL REFERENCES management.upstreams,
  name text NOT NULL,
  method text NOT NULL CHECK (method IN ('GET', 'POST', 'PUT', 'PATCH', 'DELETE')),
  path text NOT NULL CHECK (path LIKE '/api/%' AND length(path) > 5 AND path NOT LIKE '/api/api/%' AND path <> '/api/api'),
  enabled bool NOT NULL DEFAULT true,
  draft jsonb NOT NULL,
  CHECK (
    jsonb_typeof(draft) = 'object'
    AND draft ?& ARRAY['name','method','path','group_id','upstream_id','public_request','upstream_request','bindings','public_response','outcome']
    AND draft->>'name' IS NOT DISTINCT FROM name
    AND draft->>'method' IS NOT DISTINCT FROM method
    AND draft->>'path' IS NOT DISTINCT FROM path
    AND draft->>'group_id' IS NOT DISTINCT FROM group_id::text
    AND draft->>'upstream_id' IS NOT DISTINCT FROM upstream_id::text
    AND jsonb_typeof(draft->'public_request') = 'object'
    AND jsonb_typeof(draft->'upstream_request') = 'object'
    AND jsonb_typeof(draft->'bindings') IN ('array','null')
    AND jsonb_typeof(draft->'public_response') = 'object'
    AND jsonb_typeof(draft->'outcome') = 'object'
  ),
  UNIQUE (method, path)
);
CREATE TABLE auth.accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL UNIQUE CHECK (email = lower(email)),
  password_hash text NOT NULL,
  enabled bool NOT NULL DEFAULT true,
  must_change_password bool NOT NULL DEFAULT false,
  temporary_password_expires_at timestamptz,
  credential_version bigint NOT NULL DEFAULT 1,
  role text NOT NULL CHECK (role IN ('admin', 'developer')),
  developer_id uuid UNIQUE REFERENCES management.developers,
  CHECK ((role = 'developer') = (developer_id IS NOT NULL)),
  CHECK (must_change_password = (temporary_password_expires_at IS NOT NULL))
);
CREATE UNIQUE INDEX first_admin ON auth.accounts(role) WHERE role = 'admin';

CREATE TABLE management.developer_api_permissions (
  developer_id uuid NOT NULL REFERENCES management.developers,
  api_id uuid NOT NULL REFERENCES management.apis,
  granted_by uuid NOT NULL REFERENCES auth.accounts,
  granted_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (developer_id, api_id)
);
CREATE TABLE management.application_apis (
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
  created_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz
);
CREATE INDEX app_credentials ON auth.credentials(application_id) WHERE revoked_at IS NULL;
CREATE TABLE auth.revocations (
  jti uuid PRIMARY KEY,
  expires_at timestamptz NOT NULL
);
CREATE INDEX token_expiry ON auth.revocations(expires_at);

CREATE TABLE gateway.structured_contract_baseline (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton)
);
INSERT INTO gateway.structured_contract_baseline DEFAULT VALUES;

CREATE TABLE gateway.versions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
  actor uuid NOT NULL,
  note text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE gateway.active (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton),
  version_id bigint REFERENCES gateway.versions,
  generation bigint NOT NULL DEFAULT 0 CHECK (generation >= 0),
  CHECK ((version_id IS NULL) = (generation = 0))
);
INSERT INTO gateway.active DEFAULT VALUES;
CREATE TABLE audit.events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  actor text NOT NULL,
  action text NOT NULL,
  subject text NOT NULL
);
CREATE INDEX events_time ON audit.events(occurred_at);
CREATE TABLE audit.calls (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  request_id text NOT NULL,
  app_id text NOT NULL,
  api_id text NOT NULL,
  method text NOT NULL,
  status int NOT NULL,
  code text NOT NULL,
  latency_ms int NOT NULL
);
CREATE INDEX calls_time ON audit.calls(occurred_at);
CREATE INDEX app_calls_time ON audit.calls(app_id, occurred_at DESC);

CREATE VIEW auth.browser_sessions AS
SELECT s.digest, s.client_id, s.expires_at, a.id AS account_id, a.email, a.role, a.developer_id, a.credential_version
FROM auth.sessions s JOIN auth.accounts a ON a.id = s.account_id
LEFT JOIN management.developers d ON d.id = a.developer_id
WHERE a.enabled AND NOT a.must_change_password AND (a.role = 'admin' OR d.enabled);

CREATE VIEW auth.developer_accounts AS
SELECT developer_id, email, enabled, must_change_password, temporary_password_expires_at
FROM auth.accounts WHERE role='developer';

CREATE VIEW auth.active_operating_policy AS
SELECT a.generation, coalesce(v.snapshot->>'schema_version','') AS schema_version,
       v.snapshot->'payload'->'policy' AS policy,
       coalesce(v.snapshot->>'policy_hash','') AS policy_hash
FROM gateway.active a LEFT JOIN gateway.versions v ON v.id = a.version_id;
GRANT SELECT ON auth.active_operating_policy TO sona_auth, sona_server;

GRANT USAGE ON SCHEMA management, auth, gateway, audit TO sona_server;
GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA management TO sona_server;
REVOKE SELECT, INSERT, UPDATE ON management.upstream_credentials FROM sona_server;
GRANT SELECT (id, upstream_id, state), INSERT (id, upstream_id, ciphertext, state), UPDATE (state)
  ON management.upstream_credentials TO sona_server;
GRANT SELECT ON auth.browser_sessions, auth.developer_accounts TO sona_server;
REVOKE INSERT, UPDATE ON management.developers FROM sona_server;
GRANT UPDATE (name, kind, contact, phone, note) ON management.developers TO sona_server;
GRANT DELETE ON management.developer_api_permissions, management.application_apis TO sona_server;
GRANT SELECT, INSERT ON gateway.versions TO sona_server;
GRANT USAGE ON SEQUENCE gateway.versions_id_seq TO sona_server;
GRANT SELECT, UPDATE ON gateway.active TO sona_server;
GRANT SELECT, INSERT, DELETE ON audit.events TO sona_server;
GRANT SELECT, DELETE ON audit.calls TO sona_server;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_server;

GRANT USAGE ON SCHEMA management, auth, audit TO sona_auth;
GRANT SELECT (id, enabled) ON management.developers TO sona_auth;
GRANT SELECT (id, developer_id, enabled) ON management.applications TO sona_auth;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA auth TO sona_auth;
REVOKE UPDATE, DELETE ON auth.initialization FROM sona_auth;
GRANT INSERT ON audit.events TO sona_auth;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_auth;

-- +goose StatementBegin
CREATE FUNCTION auth.provision_developer(
  developer_name text, login_email text, developer_kind text, contact_name text, contact_phone text, internal_note text,
  api_ids uuid[], actor_id uuid, new_password_hash text, expires_at timestamptz
) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  subject_id uuid;
BEGIN
  PERFORM id FROM auth.accounts WHERE id = actor_id AND role = 'admin' AND enabled AND NOT must_change_password;
  IF NOT FOUND THEN
    RAISE insufficient_privilege USING MESSAGE = 'An active administrator is required';
  END IF;
  INSERT INTO management.developers(name, kind, contact, phone, note)
  VALUES (developer_name, developer_kind, contact_name, contact_phone, internal_note)
  RETURNING id INTO subject_id;
  INSERT INTO auth.accounts(email, password_hash, role, developer_id, must_change_password, temporary_password_expires_at)
  VALUES (login_email, new_password_hash, 'developer', subject_id, true, expires_at);
  INSERT INTO management.developer_api_permissions(developer_id, api_id, granted_by)
  SELECT subject_id, api_id, actor_id FROM unnest(api_ids) AS api_id;
  INSERT INTO audit.events(actor, action, subject) VALUES (actor_id::text, 'developer.created', subject_id::text);
  INSERT INTO audit.events(actor, action, subject)
  SELECT actor_id::text, 'developer.api_granted', subject_id::text || '/' || api_id::text
  FROM unnest(api_ids) AS api_id;
  RETURN subject_id;
END
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION auth.provision_developer(text, text, text, text, text, text, uuid[], uuid, text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.provision_developer(text, text, text, text, text, text, uuid[], uuid, text, timestamptz) TO sona_auth;

-- +goose StatementBegin
CREATE FUNCTION auth.control_developer_account(
  developer uuid, account_action text, set_enabled bool, new_email text, actor_id uuid, new_password_hash text, expires_at timestamptz
) RETURNS TABLE(id uuid, email text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  target_account_id uuid;
  target_account_email text;
BEGIN
  PERFORM a.id FROM auth.accounts a
  WHERE a.id = actor_id AND a.role = 'admin' AND a.enabled AND NOT a.must_change_password;
  IF NOT FOUND THEN
    RAISE insufficient_privilege USING MESSAGE = 'An active administrator is required';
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
  INSERT INTO audit.events(actor, action, subject)
  VALUES (actor_id::text, 'developer.account.' || account_action, developer::text);
  RETURN QUERY SELECT target_account_id, target_account_email;
END
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION auth.control_developer_account(uuid, text, bool, text, uuid, text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.control_developer_account(uuid, text, bool, text, uuid, text, timestamptz) TO sona_auth;

-- +goose StatementBegin
CREATE FUNCTION management.set_developer_enabled(developer uuid, set_enabled bool, actor_id uuid)
RETURNS bool
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog
AS $function$
DECLARE
  account_key uuid;
BEGIN
  PERFORM id FROM auth.accounts WHERE id = actor_id AND role = 'admin' AND enabled AND NOT must_change_password;
  IF NOT FOUND THEN
    RAISE insufficient_privilege USING MESSAGE = 'An active administrator is required';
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
    INSERT INTO audit.events(actor, action, subject)
    VALUES (actor_id::text, CASE WHEN set_enabled THEN 'developer.enabled' ELSE 'developer.disabled' END, developer::text);
  END IF;
  RETURN true;
END
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION management.set_developer_enabled(uuid, bool, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION management.set_developer_enabled(uuid, bool, uuid) TO sona_server;

-- +goose StatementBegin
CREATE FUNCTION gateway.check_access(
  application_key uuid, api_key uuid, upstream_key uuid, credential_key uuid, token_key uuid
) RETURNS TABLE (ip_allowlist text[])
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT a.ip_allowlist
  FROM management.applications a
  JOIN management.developers d ON d.id = a.developer_id
  JOIN management.application_apis scope ON scope.application_id = a.id AND scope.developer_id = a.developer_id
  JOIN management.developer_api_permissions grant_row ON grant_row.developer_id = a.developer_id AND grant_row.api_id = scope.api_id
  JOIN management.apis api ON api.id = scope.api_id
  JOIN management.upstreams upstream ON upstream.id = upstream_key
  JOIN auth.credentials c ON c.application_id = a.id
  WHERE a.id = application_key AND api.id = api_key
    AND c.id = credential_key AND c.revoked_at IS NULL
    AND a.enabled AND d.enabled AND api.enabled AND upstream.enabled
    AND NOT EXISTS (SELECT 1 FROM auth.revocations r WHERE r.jti = token_key AND r.expires_at > now());
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid) TO sona_gateway;

-- +goose StatementBegin
CREATE FUNCTION gateway.upstream_credential(upstream_key uuid)
RETURNS TABLE (id uuid, ciphertext bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT c.id, c.ciphertext
  FROM management.upstream_credentials c
  JOIN management.upstreams u ON u.id = c.upstream_id
  WHERE u.id = upstream_key AND u.enabled AND c.state = 'active';
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION gateway.upstream_credential(uuid) FROM PUBLIC;
-- +goose StatementBegin
CREATE FUNCTION gateway.portal_session_developer(session_digest bytea)
RETURNS TABLE (developer_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT session.developer_id
  FROM auth.browser_sessions session
  WHERE session.digest = session_digest AND session.client_id = 'sonaops-portal'
    AND session.role = 'developer' AND session.expires_at > now();
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION gateway.portal_session_developer(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.portal_session_developer(bytea) TO sona_gateway;
GRANT USAGE ON SCHEMA gateway, audit TO sona_gateway;
GRANT EXECUTE ON FUNCTION gateway.upstream_credential(uuid) TO sona_gateway;
GRANT SELECT ON gateway.versions, gateway.active TO sona_gateway;
GRANT INSERT ON audit.calls TO sona_gateway;
GRANT USAGE ON SEQUENCE audit.calls_id_seq TO sona_gateway;

-- +goose Down
DROP SCHEMA audit CASCADE;
DROP SCHEMA gateway CASCADE;
DROP SCHEMA auth CASCADE;
DROP SCHEMA management CASCADE;
