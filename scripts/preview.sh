#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ ! -f .local/contract-preview.env ]; then
  umask 077
  mkdir -p .local
  cat > .local/contract-preview.env <<'SETTINGS'
CONSOLE_ORIGIN=http://127.0.0.1:28412
PORTAL_ORIGIN=http://127.0.0.1:28413
AUTH_ISSUER=http://127.0.0.1:28414
CONSOLE_PORT=28412
PORTAL_PORT=28413
API_PORT=28414
MANAGEMENT_ORIGIN=http://127.0.0.1:28415
MANAGEMENT_PORT=28415
SETTINGS
fi

exec ./scripts/compose.sh -p sonaops-contract-preview --env-file .local/contract-preview.env "$@"
