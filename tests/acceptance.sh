#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/acceptance.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

compose() {
  docker compose -p "$project" --env-file "$test_dir/settings.env" \
    -f compose.yaml -f deploy/compose.preview.yaml -f tests/compose.acceptance.yaml "$@"
}

cleanup() {
  status=$?
  trap - EXIT
  if [ -f "$test_dir/settings.env" ]; then
    if [ "$status" -ne 0 ]; then
      compose ps -a >&2 || true
      compose logs --tail=24 migrate auth server gateway edge fixture >&2 || true
    fi
    compose down --volumes --remove-orphans >/dev/null 2>&1 || true
    if [ -f "$test_dir/restore.dump" ]; then
      compose -p "$project-restore" down --volumes --remove-orphans >/dev/null 2>&1 || true
    fi
  fi
  rm -rf -- "$test_dir"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

scripts/init-config.sh "$test_dir/config"
python3 - "$test_dir" <<'PY'
import json
import secrets
import socket
import sys
from pathlib import Path

directory = Path(sys.argv[1])
sockets = [socket.socket() for _ in range(3)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
ports = [sock.getsockname()[1] for sock in sockets]
net = "172.30." + str(secrets.randbelow(250))
fixture_ip = f"{net}.26"
settings = {
    "CONSOLE_ORIGIN": f"http://127.0.0.1:{ports[0]}",
    "PORTAL_ORIGIN": f"http://127.0.0.1:{ports[1]}",
    "AUTH_ISSUER": f"http://127.0.0.1:{ports[2]}",
    "PREVIEW_CONSOLE_PORT": ports[0],
    "PREVIEW_PORTAL_PORT": ports[1],
    "PREVIEW_API_PORT": ports[2],
    "CONFIG_DIR": directory / "config",
    "TLS_DIR": directory / "tls",
    "INGRESS_SUBNET": f"{net}.0/28",
    "PROXY_IP": f"{net}.10",
    "FIXTURE_SUBNET": f"{net}.16/28",
    "FIXTURE_IP": fixture_ip,
    "UPSTREAM_NAMES": "fixture",
    "RELEASE_TAG": "acceptance",
}
(directory / "settings.env").write_text("".join(f"{k}={v}\n" for k, v in settings.items()))
targets = directory / "config/gateway/targets.json"
targets.chmod(0o600)
targets.write_text(json.dumps({"fixture": {
    "url": "http://fixture:8080", "identity_key": secrets.token_urlsafe(32), "cidrs": [fixture_ip + "/32"],
}}))
targets.chmod(0o444)
PY

compose config --quiet
if [ "${UPGRADE:-0}" = 1 ]; then
  compose build
  compose up -d --wait postgres redis
  compose run --rm --no-deps migrate sonaops -to 2
  compose up -d --wait
else
  compose up -d --build --wait
fi
if [ "${BROWSER:-0}" = 1 ]; then
  pnpm test:browser "$test_dir/settings.env"
else
  python3 tests/acceptance.py "$test_dir/settings.env" "$project"
fi
