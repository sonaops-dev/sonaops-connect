#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/external-data.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

fixtures() {
  docker compose -p "$project-fixtures" --env-file "$test_dir/fixtures.env" \
    -f compose.yaml "$@"
}
app() {
  COMPOSE_PROFILES='*' docker compose -p "$project" --env-file "$test_dir/app.env" \
    -f compose.yaml -f deploy/compose.external-data.yaml \
    -f "$test_dir/fixture-network.yaml" "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [ -f "$test_dir/fixture-network.yaml" ]; then
    if [ "$status" -ne 0 ]; then
      app ps -a >&2 || true
      app logs --tail=24 migrate server gateway edge >&2 || true
      app logs --tail=24 auth | sed '/Initial password/d' >&2 || true
      fixtures ps -a >&2 || true
    fi
    app down --remove-orphans >/dev/null 2>&1 || true
    fixtures down --volumes --remove-orphans >/dev/null 2>&1 || true
  fi
  find "$test_dir" -depth -delete
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

scripts/init-config.sh "$test_dir/fixtures"
scripts/init-config.sh "$test_dir/app"

python3 - "$test_dir" "$project" <<'PY'
import secrets
import socket
import sys
from pathlib import Path

directory = Path(sys.argv[1])
project = sys.argv[2]
sockets = [socket.socket() for _ in range(3)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
ports = [sock.getsockname()[1] for sock in sockets]
net = "172.30." + str(secrets.randbelow(250))
settings = {
    "CONSOLE_ORIGIN": f"http://127.0.0.1:{ports[0]}",
    "PORTAL_ORIGIN": f"http://127.0.0.1:{ports[1]}",
    "AUTH_ISSUER": f"http://127.0.0.1:{ports[2]}",
    "CONSOLE_PORT": ports[0],
    "PORTAL_PORT": ports[1],
    "API_PORT": ports[2],
    "INGRESS_SUBNET": f"{net}.0/28",
    "PROXY_IP": f"{net}.10",
    "RELEASE_TAG": "acceptance",
    "DATA_SUBNET": f"{net}.16/28",
    "CONTROL_SUBNET": f"{net}.32/28",
    "EDGE_SUBNET": f"{net}.48/28",
    "EGRESS_SUBNET": f"{net}.64/28",
    "IDENTITY_SUBNET": f"{net}.80/28",
}

for profile in ("fixtures", "app"):
    settings["CONFIG_DIR"] = directory / profile
    (directory / f"{profile}.env").write_text("".join(f"{key}={value}\n" for key, value in settings.items()))

data_secrets = directory / "fixtures/secrets"
app_secrets = directory / "app/secrets"
for role in ("migrate", "auth", "server", "gateway"):
    secret = data_secrets / f"db_{role}"
    password = secret.read_text().strip()
    target = app_secrets / f"external_db_{role}"
    target.write_text(f"postgresql://sona_{role}:{password}@postgres:5432/sonaops?sslmode=disable\n")
    target.chmod(0o444)
password = (data_secrets / "redis_password").read_text().strip()
target = app_secrets / "external_redis"
target.write_text(f"redis://:{password}@redis:6379/0\n")
target.chmod(0o444)
for name in ("db_admin", "db_migrate", "db_auth", "db_server", "db_gateway", "redis_password"):
    (app_secrets / name).unlink()

(directory / "fixture-network.yaml").write_text(
    f"networks:\n  data:\n    external: true\n    internal: !reset null\n    ipam: !reset null\n    name: {project}-fixtures_data\n"
)
PY

app config --format json | python3 -c '
import sys, json
model = json.load(sys.stdin)
assert set(model["services"]) == {"migrate", "auth", "server", "gateway", "edge"}
assert not model.get("volumes")
assert set(model["secrets"]) == {
    "external_db_migrate", "external_db_auth", "external_db_server",
    "external_db_gateway", "external_redis", "upstream_master_key", "upstream_control_token", "identity_control_token"
}
for service in ["migrate", "auth", "server", "gateway"]:
    definition = model["services"][service]
    assert definition["environment"]["DATABASE_URL_FILE"] == "/run/secrets/db_connection"
    assert not {"postgres", "redis"} & definition.get("depends_on", {}).keys()
'
fixtures up -d --wait postgres redis
app up -d --build --wait
migration_count=$(fixtures exec -T postgres psql -X -U sona_admin -d sonaops -Atc \
  'SELECT count(*) FROM public.goose_db_version WHERE version_id>0 AND is_applied')
test "$migration_count" -ge 1
app logs --no-color --no-log-prefix auth | python3 tests/external_data.py "$test_dir/app.env" "$project"

app down --remove-orphans
fixtures restart postgres redis
fixtures up -d --wait postgres redis
app up -d --wait
python3 tests/external_data.py "$test_dir/app.env" "$project" verify

echo "PASS external data topology, real migration, OIDC, Redis, credentials and persistence across independent stack restarts"
