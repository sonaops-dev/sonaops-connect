#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/external-data.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

fixtures() {
  CONFIG_DIR="$test_dir/fixtures" ./scripts/compose.sh -p "$project-fixtures" \
    --env-file "$test_dir/settings.env" "$@"
}
app() {
  CONFIG_DIR="$test_dir/app" SONAOPS_DATA_NETWORK="$project-fixtures-data" \
    ./scripts/compose.sh -p "$project" --env-file "$test_dir/settings.env" --external-data "$@"
}
cleanup() {
  status=$?
  trap - EXIT
  if [ -f "$test_dir/settings.env" ]; then
    if [ "$status" -ne 0 ]; then
      app ps -a >&2 || true
      app logs --tail=24 migrate server gateway edge >&2 || true
      app logs --tail=24 auth >&2 || true
      fixtures ps -a >&2 || true
    fi
    app down --remove-orphans --rmi local >/dev/null 2>&1 || true
    fixtures down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
    ./scripts/compose.sh -p "$project" remove-networks || true
    ./scripts/compose.sh -p "$project-fixtures" remove-networks || true
  fi
  find "$test_dir" -depth -delete
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

scripts/init-config.sh "$test_dir/fixtures"
scripts/init-config.sh --external-data "$test_dir/app"

python3 - "$test_dir" <<'PY'
import socket
import sys
from pathlib import Path

directory = Path(sys.argv[1])
sockets = [socket.socket() for _ in range(4)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
ports = [sock.getsockname()[1] for sock in sockets]
settings = {
    "CONSOLE_ORIGIN": f"http://127.0.0.1:{ports[0]}",
    "PORTAL_ORIGIN": f"http://127.0.0.1:{ports[1]}",
    "AUTH_ISSUER": f"http://127.0.0.1:{ports[2]}",
    "MANAGEMENT_ORIGIN": f"http://127.0.0.1:{ports[3]}",
    "CONSOLE_PORT": ports[0],
    "PORTAL_PORT": ports[1],
    "API_PORT": ports[2],
    "MANAGEMENT_PORT": ports[3],
}

(directory / "settings.env").write_text("".join(f"{key}={value}\n" for key, value in settings.items()))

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

PY

fixtures config --quiet
app config --format json | python3 -c '
import sys, json
model = json.load(sys.stdin)
assert set(model["services"]) == {"migrate", "auth", "server", "gateway", "edge"}
assert not model.get("volumes")
assert set(model["secrets"]) == {
    "external_db_migrate", "external_db_auth", "external_db_server",
    "external_db_gateway", "external_redis", "upstream_master_key", "upstream_control_token", "identity_control_token", "admin_password"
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
CONFIG_DIR="$test_dir/app" python3 tests/external_data.py "$test_dir/settings.env" "$project"

app down --remove-orphans
fixtures restart postgres redis
fixtures up -d --wait postgres redis
app up -d --wait
python3 tests/external_data.py "$test_dir/settings.env" "$project" verify

echo "PASS external data topology, real migration, OIDC, Redis, credentials and persistence across independent stack restarts"
