-- +goose Up
CREATE SCHEMA management AUTHORIZATION CURRENT_USER;
CREATE SCHEMA auth AUTHORIZATION CURRENT_USER;
CREATE SCHEMA gateway AUTHORIZATION CURRENT_USER;
CREATE SCHEMA audit AUTHORIZATION CURRENT_USER;

CREATE TABLE management.developers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  email text NOT NULL UNIQUE,
  kind text NOT NULL CHECK (kind IN ('individual', 'organization')),
  enabled bool NOT NULL DEFAULT true,
  invite_digest bytea UNIQUE,
  invite_expires timestamptz,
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
  UNIQUE (developer_id, name)
);

CREATE TABLE management.api_groups (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL UNIQUE,
  description text NOT NULL DEFAULT ''
);
CREATE TABLE management.upstreams (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL UNIQUE,
  target text NOT NULL,
  enabled bool NOT NULL DEFAULT true
);
CREATE TABLE management.apis (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id uuid NOT NULL REFERENCES management.api_groups,
  upstream_id uuid NOT NULL REFERENCES management.upstreams,
  name text NOT NULL,
  method text NOT NULL,
  path text NOT NULL,
  enabled bool NOT NULL DEFAULT true,
  draft jsonb NOT NULL,
  UNIQUE (method, path)
);
CREATE TABLE management.permissions (
  application_id uuid NOT NULL REFERENCES management.applications,
  api_id uuid NOT NULL REFERENCES management.apis,
  state text NOT NULL CHECK (state IN ('pending', 'granted', 'rejected', 'revoked')),
  note text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (application_id, api_id)
);
CREATE TABLE management.settings (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton),
  title text NOT NULL DEFAULT 'Sonaops Open API',
  retention_days integer NOT NULL DEFAULT 30 CHECK (retention_days BETWEEN 1 AND 365),
  support_email text NOT NULL DEFAULT ''
);
INSERT INTO management.settings DEFAULT VALUES;

CREATE TABLE auth.accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL UNIQUE,
  password_hash text NOT NULL,
  must_change_password bool NOT NULL DEFAULT false,
  credential_version bigint NOT NULL DEFAULT 1,
  role text NOT NULL CHECK (role IN ('admin', 'developer')),
  developer_id uuid UNIQUE REFERENCES management.developers,
  CHECK ((role = 'developer') = (developer_id IS NOT NULL))
);
CREATE UNIQUE INDEX first_admin ON auth.accounts(role) WHERE role = 'admin';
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

CREATE TABLE gateway.versions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  snapshot jsonb NOT NULL,
  actor uuid NOT NULL,
  note text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE gateway.active (
  singleton bool PRIMARY KEY DEFAULT true CHECK (singleton),
  version_id bigint REFERENCES gateway.versions,
  generation bigint NOT NULL DEFAULT 0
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
WHERE NOT a.must_change_password AND (a.role = 'admin' OR d.enabled);

CREATE VIEW gateway.application_keys AS
SELECT c.id, c.application_id
FROM auth.credentials c WHERE c.revoked_at IS NULL;

GRANT USAGE ON SCHEMA management, auth, gateway, audit TO sona_server;
GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA management TO sona_server;
GRANT SELECT ON auth.browser_sessions TO sona_server;
GRANT SELECT, INSERT ON gateway.versions TO sona_server;
GRANT USAGE ON SEQUENCE gateway.versions_id_seq TO sona_server;
GRANT SELECT, UPDATE ON gateway.active TO sona_server;
GRANT SELECT, INSERT, DELETE ON audit.events TO sona_server;
GRANT SELECT, DELETE ON audit.calls TO sona_server;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_server;

GRANT USAGE ON SCHEMA management, auth, audit TO sona_auth;
GRANT SELECT ON management.developers, management.applications TO sona_auth;
GRANT UPDATE (invite_digest, invite_expires) ON management.developers TO sona_auth;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA auth TO sona_auth;
REVOKE UPDATE, DELETE ON auth.initialization FROM sona_auth;
GRANT INSERT ON audit.events TO sona_auth;
GRANT USAGE ON SEQUENCE audit.events_id_seq TO sona_auth;

GRANT USAGE ON SCHEMA gateway, management, auth, audit TO sona_gateway;
GRANT SELECT ON gateway.versions, gateway.active, gateway.application_keys TO sona_gateway;
GRANT SELECT (id, enabled, developer_id, ip_allowlist) ON management.applications TO sona_gateway;
GRANT SELECT (id, enabled) ON management.developers, management.apis TO sona_gateway;
GRANT SELECT ON management.permissions, auth.revocations TO sona_gateway;
GRANT INSERT ON audit.calls TO sona_gateway;
GRANT USAGE ON SEQUENCE audit.calls_id_seq TO sona_gateway;

-- +goose Down
DROP SCHEMA audit CASCADE;
DROP SCHEMA gateway CASCADE;
DROP SCHEMA auth CASCADE;
DROP SCHEMA management CASCADE;
