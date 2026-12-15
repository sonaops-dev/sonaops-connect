#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ ! -f .local/preview.env ]; then
  umask 077
  mkdir -p .local
  scripts/init-config.sh .local/preview-config
  cat > .local/preview.env <<'SETTINGS'
CONSOLE_ORIGIN=http://127.0.0.1:42185
PORTAL_ORIGIN=http://127.0.0.1:42186
AUTH_ISSUER=http://127.0.0.1:9201
CONFIG_DIR=.local/preview-config
TLS_DIR=.local/preview-tls
INGRESS_SUBNET=172.29.60.0/28
PROXY_IP=172.29.60.10
RELEASE_TAG=preview
SETTINGS
fi

exec docker compose -p sonaops-rebuild-preview --env-file .local/preview.env   -f compose.yaml -f deploy/compose.preview.yaml "$@"
