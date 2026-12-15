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
      compose logs --tail=24 migrate server gateway edge fixture >&2 || true
      compose logs --tail=24 auth | sed '/Initial password/d' >&2 || true
    fi
    compose down --volumes --remove-orphans >/dev/null 2>&1 || true
    if [ -f "$test_dir/restore.dump" ]; then
      compose -p "$project-restore" -f "$test_dir/restore.yaml" down --volumes --remove-orphans >/dev/null 2>&1 || true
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
    "DATA_SUBNET": f"{net}.64/28",
    "CONTROL_SUBNET": f"{net}.80/28",
    "EDGE_SUBNET": f"{net}.96/28",
    "EGRESS_SUBNET": f"{net}.112/28",
    "IDENTITY_SUBNET": f"{net}.144/28",
    "FIXTURE_SUBNET": f"{net}.16/28",
    "FIXTURE_IP": fixture_ip,
    "FIXTURE_SECONDARY_IP": f"{net}.27",
    "FIXTURE_KEYS_DIR": (directory / "fixture-keys").resolve(),
    "UPSTREAM_EGRESS_CIDRS": f"{net}.16/28",
    "UPSTREAM_EGRESS_PORTS": 8080,
    "UPSTREAM_ALLOW_HTTP": "true",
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
            for hostname, port in zip(hosts, (28401, 28402, 28403), strict=True)
        )
    )
    settings.update({
        "CONSOLE_ORIGIN": "https://" + hosts[0], "PORTAL_ORIGIN": "https://" + hosts[1],
        "AUTH_ISSUER": "https://" + hosts[2], "PROXY_SUBNET": f"{net}.32/28",
        "EDGE_TRUSTED_PROXY": f"{net}.42", "PROXY_HTTP_PORT": ports[3], "PROXY_HTTPS_PORT": ports[4],
        "PROXY_CONFIG": config.resolve(), "PROXY_CERT": cert.resolve(), "PROXY_KEY": key.resolve(),
    })
(directory / "settings.env").write_text("".join(f"{k}={v}\n" for k, v in settings.items()))
(directory / "fixture-keys").mkdir()
(directory / "restore.yaml").write_text(
    f"networks:\n  data:\n    ipam: !override\n      config:\n        - subnet: {net}.128/28\n"
)
PY

compose config --format json | python3 -c '
import json
import sys
from pathlib import Path

settings = dict(line.split("=", 1) for line in Path(sys.argv[1]).read_text().splitlines())
services = json.load(sys.stdin)["services"]
edge_ports = {
    (binding["host_ip"], str(binding["published"]), binding["target"], binding["protocol"])
    for binding in services["edge"]["ports"]
}
assert edge_ports == {
    ("127.0.0.1", settings[name], target, "tcp")
    for name, target in (("CONSOLE_PORT", 28401), ("PORTAL_PORT", 28402), ("API_PORT", 28403))
}
for name, service in services.items():
    if name not in {"edge", "tls_proxy"}:
        assert not service.get("ports"), name
print("PASS three loopback Edge mappings and private service ports", flush=True)
' "$test_dir/settings.env"
compose up -d --build --wait edge
compose exec -T edge nginx -t
compose up -d --build --wait
compose exec -T edge wget -q -O /dev/null http://127.0.0.1:28409/edge-ready
for service in server auth gateway; do
  compose exec -T "$service" wget -q -O /dev/null http://127.0.0.1:28410/readyz
done
compose exec -T gateway wget -q -O /dev/null http://auth:28410/.well-known/jwks.json
echo "PASS Edge and Go readiness probes and internal JWKS routing"
if [ "${BROWSER:-0}" = 1 ]; then
  compose logs --no-color --no-log-prefix auth | pnpm test:browser "$test_dir/settings.env"
else
  compose logs --no-color --no-log-prefix auth | python3 tests/acceptance.py "$test_dir/settings.env" "$project"
fi
