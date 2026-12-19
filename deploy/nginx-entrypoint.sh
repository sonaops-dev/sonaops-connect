#!/bin/sh
set -eu

origin_authority() {
  scheme=${1%%://*}
  authority=${1#*://}
  case "$scheme" in
    https) pattern='^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[1-9][0-9]{0,4})?$' ;;
    http) pattern='^127\.0\.0\.1:[1-9][0-9]{0,4}$' ;;
    *) pattern='^$' ;;
  esac
  if [ "$authority" = "$1" ] || ! printf '%s' "$authority" | grep -Eq "$pattern"; then
    echo "Each origin must be a lowercase HTTPS origin or a local loopback HTTP origin" >&2
    exit 1
  fi
  printf '%s\n' "$authority"
}

console_host=$(origin_authority "$CONSOLE_ORIGIN")
portal_host=$(origin_authority "$PORTAL_ORIGIN")
api_host=$(origin_authority "$AUTH_ISSUER")
if [ "$console_host" = "$portal_host" ] || [ "$console_host" = "$api_host" ] || [ "$portal_host" = "$api_host" ]; then
  echo "The console, portal and API require distinct origin authorities" >&2
  exit 1
fi

management_host=
if [ -n "${MANAGEMENT_ORIGIN:-}" ]; then
  management_host=$(origin_authority "$MANAGEMENT_ORIGIN")
  if [ "$management_host" = "$console_host" ] || [ "$management_host" = "$portal_host" ] || [ "$management_host" = "$api_host" ]; then
    echo "The management origin requires a distinct authority" >&2
    exit 1
  fi
fi

{
  printf 'map "$server_port:$http_host" $ingress_scheme {\n    default "";\n'
  printf '    "28401:%s" %s;\n' "$console_host" "${CONSOLE_ORIGIN%%://*}"
  printf '    "28402:%s" %s;\n' "$portal_host" "${PORTAL_ORIGIN%%://*}"
  printf '    "28403:%s" %s;\n' "$api_host" "${AUTH_ISSUER%%://*}"
  if [ -n "$management_host" ]; then
    printf '    "28404:%s" %s;\n' "$management_host" "${MANAGEMENT_ORIGIN%%://*}"
  fi
  printf '}\n'
  if [ -n "${EDGE_TRUSTED_PROXY:-}" ]; then
    if ! printf '%s' "$EDGE_TRUSTED_PROXY" | grep -Eq '^([0-9]{1,3}\.){3}[0-9]{1,3}$|^[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]+$'; then
      echo "EDGE_TRUSTED_PROXY must be a single IPv4 or IPv6 address" >&2
      exit 1
    fi
    printf 'set_real_ip_from %s;\n' "$EDGE_TRUSTED_PROXY"
  fi
} > /etc/nginx/ingress.conf
cat > /etc/nginx/gateway-upstream.conf <<'EOF'
map $host $gateway_backend { default http://gateway:28410; }
EOF
nginx -t
sh /opt/sonaops/nginx/gateway-readiness.sh &
