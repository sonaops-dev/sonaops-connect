#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ ! -f .local/minimal-preview.env ]; then
  umask 077
  mkdir -p .local
  cat > .local/minimal-preview.env <<'SETTINGS'
CONSOLE_ORIGIN=http://127.0.0.1:28407
PORTAL_ORIGIN=http://127.0.0.1:28408
AUTH_ISSUER=http://127.0.0.1:28411
CONSOLE_PORT=28407
PORTAL_PORT=28408
API_PORT=28411
SETTINGS
fi

exec ./scripts/compose.sh -p sonaops-minimal-preview --env-file .local/minimal-preview.env "$@"
