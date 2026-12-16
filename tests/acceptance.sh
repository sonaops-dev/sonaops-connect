#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
usage() {
  cat <<'EOF'
Usage: ./tests/acceptance.sh SCENARIO [--tls] [--browser] [--file-tasks]

Scenarios: core, tls-smoke, bundle-transfer, metrics, raw, tasks, ndjson,
  cursor, mock, websocket, inbound-webhook, webhook-delivery, upstream-auth,
  schema, authz, dependency, multi-gateway, idempotency, tenant, sse, capacity,
  drain, runtime-comparison.

--browser runs Chromium for core, raw, tasks, ndjson or webhook-delivery.
--file-tasks adds the file task checks to the tasks scenario.
--tls uses the TLS proxy and requires an HTTP-client scenario. Use tls-smoke
  for the core HTTPS checks. runtime-comparison requires --tls.
EOF
}

if [ "$#" -eq 1 ] && [ "$1" = --help ]; then
  usage
  exit 0
fi
scenario=${1:-}
case "$scenario" in
  core|tls-smoke|bundle-transfer|metrics|raw|tasks|ndjson|cursor|mock|websocket|inbound-webhook|webhook-delivery|upstream-auth|schema|authz|dependency|multi-gateway|idempotency|tenant|sse|capacity|drain|runtime-comparison) ;;
  *) usage >&2; exit 2 ;;
esac
shift

argument_error() {
  printf '%s\n' "$1" >&2
  exit 2
}
use_tls=0
browser=0
file_tasks=0
for option do
  case "$option" in
    --tls) use_tls=1 ;;
    --browser) browser=1 ;;
    --file-tasks) file_tasks=1 ;;
    *) argument_error "Unknown acceptance option: $option" ;;
  esac
done
case "$scenario:$use_tls" in
  core:1) argument_error "Use tls-smoke for the core HTTPS checks" ;;
  tls-smoke:0) use_tls=1 ;;
  runtime-comparison:0) argument_error "runtime-comparison requires --tls" ;;
esac
if [ "$browser" = 1 ]; then
  [ "$use_tls" = 0 ] || argument_error "--browser requires HTTP"
  case "$scenario" in
    core|raw|tasks|ndjson|webhook-delivery) ;;
    *) argument_error "--browser is unavailable for $scenario" ;;
  esac
fi
if [ "$file_tasks" = 1 ] && [ "$scenario" != tasks ]; then
  argument_error "--file-tasks requires the tasks scenario"
fi

run_deployment() (
  test_dir=$(mktemp -d .local/acceptance.XXXXXX)
  project="sonaops-$(basename "$test_dir" | tr '[:upper:].' '[:lower:]-')"

  compose() {
    if [ "$use_tls" = 1 ]; then
      set -- -f tests/compose.tls.yaml "$@"
    fi
    ./scripts/compose.sh -p "$project" --env-file "$test_dir/settings.env" \
      -f tests/compose.acceptance.yaml "$@"
  }

  cleanup() {
    status=$?
    trap - EXIT
    if [ "$status" -ne 0 ] && [ "${KEEP_FAILED_ACCEPTANCE:-0}" = 1 ]; then
      echo "Retained failed test project $project; settings: $test_dir/settings.env" >&2
      exit "$status"
    fi
    if [ -f "$test_dir/settings.env" ]; then
      if [ "$status" -ne 0 ]; then
        compose ps -a >&2 || true
        compose logs --tail=24 migrate server gateway edge fixture >&2 || true
        compose logs --tail=24 auth >&2 || true
      fi
      compose down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
      ./scripts/compose.sh -p "$project" remove-networks || true
      if [ -f "$test_dir/restore.dump" ]; then
        ./scripts/compose.sh -p "$project-restore" --env-file "$test_dir/settings.env" \
          down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
        ./scripts/compose.sh -p "$project-restore" remove-networks || true
      fi
    fi
    rm -rf -- "$test_dir"
    exit "$status"
  }
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  export CONFIG_DIR=$test_dir/config
  python3 - "$test_dir" "$use_tls" "$scenario" <<'PY'
import secrets
import socket
import subprocess
import sys
from pathlib import Path

directory = Path(sys.argv[1])
tls = sys.argv[2] == "1"
sockets = [socket.socket() for _ in range(6 if tls else 4)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
ports = [sock.getsockname()[1] for sock in sockets]
net = "10.201." + str(secrets.randbelow(250))
fixture_ip = f"{net}.26"
settings = {
    "CONSOLE_ORIGIN": f"http://127.0.0.1:{ports[0]}",
    "PORTAL_ORIGIN": f"http://127.0.0.1:{ports[1]}",
    "AUTH_ISSUER": f"http://127.0.0.1:{ports[2]}",
    "MANAGEMENT_ORIGIN": f"http://127.0.0.1:{ports[3]}",
    "CONSOLE_PORT": ports[0],
    "PORTAL_PORT": ports[1],
    "API_PORT": ports[2],
    "MANAGEMENT_PORT": ports[3],
    "FIXTURE_SUBNET": f"{net}.16/28",
    "FIXTURE_IP": fixture_ip,
    "FIXTURE_SECONDARY_IP": f"{net}.27",
    "FIXTURE_KEYS_DIR": (directory / "fixture-keys").resolve(),
    "M7_AUTH_IP": f"{net}.28",
    "M7_AUTH_DIR": (directory / "m7-auth").resolve(),
}
if tls:
    hosts = ["console.sonaops.fixture.invalid", "developers.sonaops.fixture.invalid",
             "api.sonaops.fixture.invalid", "management.sonaops.fixture.invalid"]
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
    compare = sys.argv[3] == "runtime-comparison"

    def forward(port, scheme):
        return (
            f"  location / {{ proxy_pass http://edge:{port}; proxy_set_header Host $http_host;\n"
            f"    proxy_set_header X-Forwarded-Proto {scheme}; proxy_set_header X-Real-IP $remote_addr;\n"
            '    proxy_http_version 1.1; proxy_set_header Upgrade $fixture_upgrade; proxy_set_header Connection $fixture_connection;\n'
            '    client_max_body_size 1g; proxy_request_buffering off; proxy_buffering off; proxy_read_timeout 60s; gzip off;\n'
            '    proxy_set_header X-Forwarded-For ""; proxy_set_header Forwarded ""; }\n'
        )

    redirect_hosts = " ".join(host for host in hosts if not compare or host != hosts[2])
    plaintext_api = (
        f"server {{ listen 80; server_name {hosts[2]};\n" + forward(28403, "http") + "}\n"
        if compare else ""
    )
    config.write_text(
        'map $http_connection $fixture_upgrade_requested { default 0; ~*(^|,)[[:space:]]*upgrade[[:space:]]*(,|$) 1; }\n'
        'map "$fixture_upgrade_requested:$http_upgrade" $fixture_upgrade { default ""; ~*^1:websocket$ websocket; }\n'
        'map $fixture_upgrade $fixture_connection { default ""; websocket upgrade; }\n'
        "server { listen 80 default_server; return 421; }\n"
        f"server {{ listen 80; server_name {redirect_hosts}; return 308 https://$host$request_uri; }}\n"
        + plaintext_api
        + "server { listen 443 ssl default_server; ssl_reject_handshake on; return 421; }\n"
        + "".join(
            f"server {{ listen 443 ssl; server_name {hostname};\n"
            "  ssl_certificate /run/tls/cert.pem; ssl_certificate_key /run/tls/key.pem;\n"
            '  add_header Strict-Transport-Security "max-age=31536000" always;\n'
            + forward(port, "https") + "}\n"
            for hostname, port in zip(hosts, (28401, 28402, 28403, 28404), strict=True)
        )
    )
    settings.update({
        "CONSOLE_ORIGIN": "https://" + hosts[0], "PORTAL_ORIGIN": "https://" + hosts[1],
        "AUTH_ISSUER": "https://" + hosts[2], "MANAGEMENT_ORIGIN": "https://" + hosts[3],
        "PROXY_SUBNET": f"{net}.32/28",
        "EDGE_TRUSTED_PROXY": f"{net}.42", "PROXY_HTTP_PORT": ports[4], "PROXY_HTTPS_PORT": ports[5],
        "PROXY_CONFIG": config.resolve(), "PROXY_CERT": cert.resolve(), "PROXY_KEY": key.resolve(),
    })
(directory / "settings.env").write_text("".join(f"{k}={v}\n" for k, v in settings.items()))
(directory / "fixture-keys").mkdir()
subprocess.run(
    [sys.executable, "tests/prepare_m7_auth.py", str(directory / "m7-auth"), settings["M7_AUTH_IP"]],
    check=True,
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
    for name, target in (("CONSOLE_PORT", 28401), ("PORTAL_PORT", 28402), ("API_PORT", 28403), ("MANAGEMENT_PORT", 28404))
}
for name, service in services.items():
    if name not in {"edge", "tls_proxy"}:
        assert not service.get("ports"), name
print("PASS four loopback Edge mappings and private service ports", flush=True)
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
  if [ "$scenario" = core ] && [ "$browser" = 1 ]; then
    pnpm test:browser "$test_dir/settings.env"
    node web/test-workbench-browser-acceptance.mjs "$test_dir/settings.env"
    node web/version-draft-browser.mjs "$test_dir/settings.env"
    node web/workspace-history-browser.mjs "$test_dir/settings.env"
    node web/operator-actions-browser.mjs "$test_dir/settings.env"
    node web/management-client-guard-browser.mjs "$test_dir/settings.env"
    node web/profile-confirm-browser.mjs "$test_dir/settings.env"
    node web/profile-draft-browser.mjs "$test_dir/settings.env"
    node web/schema-change-browser.mjs "$test_dir/settings.env"
  else
    python3 tests/acceptance.py "$test_dir/settings.env" "$project" "$scenario" "$browser" "$file_tasks" "$@"
  fi
)

mkdir -p .local
if [ "$scenario" = bundle-transfer ]; then
  transfer_dir=$(mktemp -d .local/bundle-transfer.XXXXXX)
  cleanup_transfer() {
    status=$?
    trap - EXIT
    if [ "$status" -ne 0 ] && [ "${KEEP_FAILED_ACCEPTANCE:-0}" = 1 ]; then
      printf 'Retained bundle transfer artifacts: %s\n' "$transfer_dir" >&2
    else
      rm -rf -- "$transfer_dir"
    fi
    exit "$status"
  }
  trap cleanup_transfer EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  run_deployment source "$transfer_dir"
  run_deployment target "$transfer_dir"
else
  run_deployment
fi
