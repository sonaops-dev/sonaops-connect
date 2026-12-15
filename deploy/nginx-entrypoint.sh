#!/bin/sh
set -eu

read_host() {
  origin=$1
  scheme=$2
  case "$origin" in "$scheme"://*) authority=${origin#*://};; *) return 1;; esac
  if [ "$scheme" = https ]; then
    printf '%s' "$authority" | grep -Eq '^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$' || return 1
    printf '%s\n' "$authority" | tr '[:upper:]' '[:lower:]'
  else
    printf '%s' "$authority" | grep -Eq '^127\.0\.0\.1:[0-9]{1,5}$' || return 1
    printf '127.0.0.1\n'
  fi
}

require_distinct() {
  if [ "$1" = "$2" ] || [ "$1" = "$3" ] || [ "$2" = "$3" ]; then
    echo "The console, portal and API require distinct origins" >&2
    exit 1
  fi
}

templates=/opt/sonaops/nginx
conf=/etc/nginx/conf.d/default.conf
cp "$templates/common.conf" "$conf"

if [ "${EDGE_LOCAL_HTTP:-0}" = "1" ]; then
  CONSOLE_HOST=$(read_host "$CONSOLE_ORIGIN" http)
  PORTAL_HOST=$(read_host "$PORTAL_ORIGIN" http)
  API_HOST=$(read_host "$AUTH_ISSUER" http)
  export CONSOLE_HOST PORTAL_HOST API_HOST
  require_distinct "$CONSOLE_ORIGIN" "$PORTAL_ORIGIN" "$AUTH_ISSUER"
  SLIST='listen 8081;'
  PLIST='listen 8082;'
  ALIST='listen 8083;'
else
  CONSOLE_HOST=$(read_host "$CONSOLE_ORIGIN" https)
  PORTAL_HOST=$(read_host "$PORTAL_ORIGIN" https)
  API_HOST=$(read_host "$AUTH_ISSUER" https)
  require_distinct "$CONSOLE_HOST" "$PORTAL_HOST" "$API_HOST"
  export CONSOLE_HOST PORTAL_HOST API_HOST
  SLIST='listen 443 ssl; include /opt/sonaops/nginx/tls.inc;'
  PLIST="$SLIST"
  ALIST="$SLIST"
  envsubst '$CONSOLE_HOST $PORTAL_HOST $API_HOST' < "$templates/redirect.conf" >> "$conf"
fi
export SLIST PLIST ALIST
envsubst '$CONSOLE_HOST $PORTAL_HOST $API_HOST $SLIST $PLIST $ALIST' < "$templates/hosts.conf" >> "$conf"
nginx -t
