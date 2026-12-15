#!/bin/sh
set -eu
secret_dir=${SONAOPS_DB_SECRETS_DIR:-/run/secrets}
: "${POSTGRES_USER:?Set the PostgreSQL provisioning account}"
: "${POSTGRES_DB:?Set the application database name}"

for role in migrate server auth gateway; do
  password=$(cat "$secret_dir/db_$role")
  case "$password" in *[!0-9a-f]*|'') echo "invalid secret for $role" >&2; exit 1;; esac
  test "${#password}" -ge 32
  psql -X -v ON_ERROR_STOP=1 -v role="sona_$role" -v password="$password" -v database="$POSTGRES_DB" \
    --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
CREATE ROLE :"role" LOGIN PASSWORD :'password';
GRANT CONNECT ON DATABASE :"database" TO :"role";
SQL
done
psql -X -v ON_ERROR_STOP=1 -v database="$POSTGRES_DB" --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
REVOKE CONNECT, TEMPORARY ON DATABASE :"database" FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE, CREATE ON SCHEMA public TO sona_migrate;
GRANT CREATE ON DATABASE :"database" TO sona_migrate;
ALTER ROLE sona_migrate IN DATABASE :"database" SET search_path = public;
ALTER ROLE sona_server IN DATABASE :"database" SET search_path = pg_catalog;
ALTER ROLE sona_auth IN DATABASE :"database" SET search_path = pg_catalog;
ALTER ROLE sona_gateway IN DATABASE :"database" SET search_path = pg_catalog;
SQL
