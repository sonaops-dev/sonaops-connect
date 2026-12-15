#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
test_dir=$(mktemp -d .local/acceptance.XXXXXX)
project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

compose() {
  if [ "${PROXY_TLS:-0}" = 1 ]; then
    set -- -f tests/compose.tls.yaml "$@"
  fi
  docker compose -p "$project" --env-file "$test_dir/settings.env" \
    -f compose.yaml -f tests/compose.acceptance.yaml "$@"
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
python3 - "$test_dir" "${PROXY_TLS:-0}" <<'PY'
import json
import secrets
import socket
import subprocess
import sys
from pathlib import Path

directory = Path(sys.argv[1])
tls = sys.argv[2] == "1"
sockets = [socket.socket() for _ in range(5 if tls else 3)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
ports = [sock.getsockname()[1] for sock in sockets]
net = "172.30." + str(secrets.randbelow(250))
fixture_ip = f"{net}.26"
settings = {
    "CONSOLE_ORIGIN": f"http://127.0.0.1:{ports[0]}",
    "PORTAL_ORIGIN": f"http://127.0.0.1:{ports[1]}",
    "AUTH_ISSUER": f"http://127.0.0.1:{ports[2]}",
    "CONSOLE_PORT": ports[0],
    "PORTAL_PORT": ports[1],
    "API_PORT": ports[2],
    "CONFIG_DIR": directory / "config",
    "INGRESS_SUBNET": f"{net}.0/28",
    "PROXY_IP": f"{net}.10",
    "FIXTURE_SUBNET": f"{net}.16/28",
    "FIXTURE_IP": fixture_ip,
    "UPSTREAM_NAMES": "fixture",
    "RELEASE_TAG": "acceptance",
}
if tls:
    hosts = ["console.sonaops.fixture.invalid", "developers.sonaops.fixture.invalid", "api.sonaops.fixture.invalid"]
    names = " ".join(hosts)
    san = ",".join("DNS:" + hostname for hostname in hosts)
    (directory / "cert.conf").write_text(
        "[req]\ndistinguished_name=dn\nx509_extensions=extensions\nprompt=no\n"
        f"[dn]\nCN={hosts[2]}\n[extensions]\nsubjectAltName={san}\n"
    )
    cert = directory / "proxy-cert.pem"
    key = directory / "proxy-key.pem"
    subprocess.run(
        ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
         "-config", str(directory / "cert.conf"), "-keyout", str(key), "-out", str(cert)],
        check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    config = directory / "proxy.conf"
    config.write_text(
        "server { listen 80 default_server; return 421; }\n"
        f"server {{ listen 80; server_name {names}; return 308 https://$host$request_uri; }}\n"
        "server { listen 443 ssl default_server; ssl_reject_handshake on; return 421; }\n"
        + "".join(
            f"server {{ listen 443 ssl; server_name {hostname};\n"
            "  ssl_certificate /run/tls/cert.pem; ssl_certificate_key /run/tls/key.pem;\n"
            '  add_header Strict-Transport-Security "max-age=31536000" always;\n'
            f"  location / {{ proxy_pass http://edge:{port}; proxy_set_header Host $http_host;\n"
            '    proxy_set_header X-Forwarded-Proto https; proxy_set_header X-Real-IP $remote_addr;\n'
            '    proxy_set_header X-Forwarded-For ""; proxy_set_header Forwarded ""; }\n}\n'
            for hostname, port in zip(hosts, (8081, 8082, 8083), strict=True)
        )
    )
    settings.update({
        "CONSOLE_ORIGIN": "https://" + hosts[0], "PORTAL_ORIGIN": "https://" + hosts[1],
        "AUTH_ISSUER": "https://" + hosts[2], "PROXY_SUBNET": f"{net}.32/28",
        "EDGE_TRUSTED_PROXY": f"{net}.42", "PROXY_HTTP_PORT": ports[3], "PROXY_HTTPS_PORT": ports[4],
        "PROXY_CONFIG": config.resolve(), "PROXY_CERT": cert.resolve(), "PROXY_KEY": key.resolve(),
    })
(directory / "settings.env").write_text("".join(f"{k}={v}\n" for k, v in settings.items()))
targets = directory / "config/gateway/targets.json"
targets.chmod(0o600)
targets.write_text(json.dumps({"fixture": {
    "url": "http://fixture:8080", "identity_key": secrets.token_urlsafe(32), "cidrs": [fixture_ip + "/32"],
}}))
targets.chmod(0o444)
PY

compose config --quiet
compose up -d --build --wait edge
compose exec -T edge nginx -t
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
