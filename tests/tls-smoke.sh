#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/tls.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

compose() {
  docker compose -p "$project" --env-file "$test_dir/settings.env" \
    -f compose.yaml -f tests/compose.tls.yaml "$@"
}

cleanup() {
  status=$?
  trap - EXIT
  if [ -f "$test_dir/settings.env" ]; then
    if [ "$status" -ne 0 ]; then
      compose ps -a >&2 || true
      compose logs --tail=20 edge >&2 || true
    fi
    compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  fi
  rm -rf -- "$test_dir"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

scripts/init-config.sh "$test_dir/config"
mkdir "$test_dir/tls"
cat > "$test_dir/cert.conf" <<'CERT'
[req]
distinguished_name = dn
x509_extensions = cert
prompt = no
[dn]
CN = api.sonaops.fixture.invalid
[cert]
subjectAltName = DNS:console.sonaops.fixture.invalid,DNS:developers.sonaops.fixture.invalid,DNS:api.sonaops.fixture.invalid
CERT
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -config "$test_dir/cert.conf" \
  -keyout "$test_dir/tls/privkey.pem" -out "$test_dir/tls/fullchain.pem" 2>/dev/null

python3 - "$test_dir" <<'PY'
import secrets
import socket
import sys
from pathlib import Path

directory = Path(sys.argv[1])
sockets = [socket.socket() for _ in range(2)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
http_port, https_port = [sock.getsockname()[1] for sock in sockets]
net = "172.31." + str(secrets.randbelow(250))
settings = {
    "CONSOLE_ORIGIN": "https://console.sonaops.fixture.invalid",
    "PORTAL_ORIGIN": "https://developers.sonaops.fixture.invalid",
    "AUTH_ISSUER": "https://api.sonaops.fixture.invalid",
    "CONFIG_DIR": directory / "config",
    "TLS_DIR": directory / "tls",
    "INGRESS_SUBNET": f"{net}.0/28",
    "PROXY_IP": f"{net}.10",
    "RELEASE_TAG": "acceptance",
    "TLS_TEST_HTTP_PORT": http_port,
    "TLS_TEST_HTTPS_PORT": https_port,
}
(directory / "settings.env").write_text("".join(f"{k}={v}\n" for k, v in settings.items()))
PY

compose config --quiet
compose up -d --build --wait
. "$test_dir/settings.env"
fetch() {
  hostname=$1
  shift
  curl --silent --show-error --noproxy '*' --cacert "$test_dir/tls/fullchain.pem" \
    --connect-to "$hostname:443:127.0.0.1:$TLS_TEST_HTTPS_PORT" "$@"
}

for origin in "$CONSOLE_ORIGIN" "$PORTAL_ORIGIN"; do
  fetch "${origin#https://}" "$origin/" | grep -q 'Sonaops'
done
api_host=${AUTH_ISSUER#https://}
fetch "$api_host" -D "$test_dir/headers" \
  "$AUTH_ISSUER/.well-known/openid-configuration" | grep -Fq "$AUTH_ISSUER"
grep -qi '^Strict-Transport-Security:' "$test_dir/headers"
fetch "$api_host" "$AUTH_ISSUER/openapi/unknown" | grep -q API_NOT_FOUND
fetch "${CONSOLE_ORIGIN#https://}" -D "$test_dir/headers" "$CONSOLE_ORIGIN/auth/login" > /dev/null
grep -qi '^Set-Cookie: __Host-sonaops_flow_.*Secure' "$test_dir/headers"
grep -qi "^Location: $AUTH_ISSUER/oauth/authorize" "$test_dir/headers"
redirect=$(curl --silent --show-error --noproxy '*' --output /dev/null --write-out '%{http_code} %{redirect_url}' \
  --connect-to "$api_host:80:127.0.0.1:$TLS_TEST_HTTP_PORT" "http://$api_host/openapi/unknown")
test "$redirect" = "308 $AUTH_ISSUER/openapi/unknown"
echo "PASS TLS certificate validation, host routing, HTTPS redirects, HSTS and secure cookies"
