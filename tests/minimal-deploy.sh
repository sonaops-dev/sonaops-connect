#!/bin/sh
# Exercise the production launcher with the three-value settings file.
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/minimal-deploy.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"
export CONFIG_DIR="$test_dir/config"

compose() {
  ./scripts/compose.sh -p "$project" --env-file "$test_dir/settings.env" "$@"
}

cleanup() {
  result=$?
  trap - EXIT
  if [ -f "$test_dir/settings.env" ]; then
    if [ "$result" -ne 0 ]; then
      compose ps -a >&2 || true
      compose logs --tail=24 migrate server gateway edge >&2 || true
    fi
    compose down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
    ./scripts/compose.sh -p "$project" remove-networks || true
  fi
  rm -rf -- "$test_dir"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Use the standard loopback ports when the host has all three available.
ports=$(python3 - <<'PY'
from contextlib import ExitStack
from socket import socket

def bind(ports):
    with ExitStack() as stack:
        sockets = [stack.enter_context(socket()) for _ in ports]
        for listener, port in zip(sockets, ports, strict=True):
            listener.bind(("127.0.0.1", port))
        return [listener.getsockname()[1] for listener in sockets]

try:
    ports = bind((28401, 28402, 28403))
except OSError:
    ports = bind((0, 0, 0))
print(*ports)
PY
)
set -- $ports
if [ "$1 $2 $3" != "28401 28402 28403" ]; then
  export CONSOLE_PORT=$1 PORTAL_PORT=$2 API_PORT=$3
fi
cat > "$test_dir/settings.env" <<SETTINGS
CONSOLE_ORIGIN=http://127.0.0.1:$1
PORTAL_ORIGIN=http://127.0.0.1:$2
AUTH_ISSUER=http://127.0.0.1:$3
SETTINGS

compose up -d --build --wait
curl -fsS "http://127.0.0.1:$1/" >/dev/null
curl -fsS "http://127.0.0.1:$2/" >/dev/null
curl -fsS "http://127.0.0.1:$3/.well-known/openid-configuration" >/dev/null

admin_id() {
  compose exec -T postgres psql -X -U sona_admin -d sonaops -Atc \
    "SELECT id FROM auth.accounts WHERE role='admin'"
}

# Persist hashes of randomized credentials locally without exposing the file contents.
fingerprint() {
  find "$CONFIG_DIR" -type f -exec openssl dgst -sha256 {} + | LC_ALL=C sort
}
before=$(admin_id)
test -n "$before"
fingerprint > "$test_dir/credentials.before"
compose stop
compose up -d --wait
test "$before" = "$(admin_id)"
fingerprint > "$test_dir/credentials.after"
cmp -s "$test_dir/credentials.before" "$test_dir/credentials.after"

mv "$CONFIG_DIR" "$test_dir/backup"
if compose up -d --wait > "$test_dir/missing.log" 2>&1; then
  echo "Expected missing credentials to prevent startup against existing volumes" >&2
  exit 1
fi
grep -q 'Restore the original credentials' "$test_dir/missing.log"
test ! -e "$CONFIG_DIR"
mv "$test_dir/backup" "$CONFIG_DIR"
test "$before" = "$(admin_id)"

printf '%s\n' "PASS three-setting deployment, stable data and credentials across repeated startup, missing-key guard"
