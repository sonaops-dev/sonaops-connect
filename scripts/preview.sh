#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ ! -f .local/dynamic-preview.env ]; then
  umask 077
  mkdir -p .local
  scripts/init-config.sh .local/dynamic-preview-config
  cat > .local/dynamic-preview.env <<'SETTINGS'
CONSOLE_ORIGIN=http://127.0.0.1:28404
PORTAL_ORIGIN=http://127.0.0.1:28405
AUTH_ISSUER=http://127.0.0.1:28406
CONFIG_DIR=.local/dynamic-preview-config
CONSOLE_PORT=28404
PORTAL_PORT=28405
API_PORT=28406
INGRESS_SUBNET=172.29.61.0/28
PROXY_IP=172.29.61.10
DATA_SUBNET=172.29.61.16/28
CONTROL_SUBNET=172.29.61.32/28
EDGE_SUBNET=172.29.61.48/28
EGRESS_SUBNET=172.29.61.64/28
IDENTITY_SUBNET=172.29.61.80/28
RELEASE_TAG=dynamic-preview
SETTINGS
fi

exec docker compose -p sonaops-dynamic-preview --env-file .local/dynamic-preview.env  \
  -f compose.yaml "$@"
