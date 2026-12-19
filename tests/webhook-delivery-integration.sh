#!/bin/sh
# Exercise delivery using the empty baseline, the Server role and a local TLS recipient.
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
webhook_test_dir=$(mktemp -d .local/webhook-delivery.XXXXXX)
webhook_test_container="sonaops-$(basename "$webhook_test_dir" | tr '[:upper:].' '[:lower:]-')"
webhook_test_image="postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328"

cleanup_webhook_test() {
  webhook_test_status=$?
  trap - EXIT
  docker rm -f "$webhook_test_container" >/dev/null 2>&1 || true
  rm -rf "$webhook_test_dir"
  exit "$webhook_test_status"
}
trap cleanup_webhook_test EXIT

webhook_test_arch=$(docker version --format '{{.Server.Arch}}')
GOOS=linux GOARCH="$webhook_test_arch" CGO_ENABLED=0 go test -c \
  -o "$webhook_test_dir/webhook.test" ./internal/webhook
GOOS=linux GOARCH="$webhook_test_arch" CGO_ENABLED=0 go build -o "$webhook_test_dir/migrate" ./cmd/migrate
docker run -d --network none --name "$webhook_test_container" \
  -e POSTGRES_USER=sona_admin -e POSTGRES_HOST_AUTH_METHOD=trust "$webhook_test_image" >/dev/null
webhook_test_tries=0
until docker exec "$webhook_test_container" sh -c 'test "$(cat /proc/1/comm)" = postgres && pg_isready -U sona_admin' >/dev/null 2>&1; do
  webhook_test_tries=$((webhook_test_tries + 1))
  if [ "$webhook_test_tries" -ge 30 ]; then
    docker logs "$webhook_test_container"
    exit 1
  fi
  sleep 1
done
docker exec "$webhook_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
  -c "CREATE ROLE sona_migrate LOGIN; CREATE ROLE sona_server LOGIN; CREATE ROLE sona_gateway LOGIN; CREATE ROLE sona_auth LOGIN; ALTER ROLE sona_server SET search_path=pg_catalog;" >/dev/null
docker exec "$webhook_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
  -c "CREATE DATABASE outbound OWNER sona_migrate" >/dev/null
docker cp "$webhook_test_dir/migrate" "$webhook_test_container:/tmp/migrate"
docker exec -e "DATABASE_URL=postgresql://sona_migrate@/outbound?host=/var/run/postgresql&sslmode=disable" \
  "$webhook_test_container" /tmp/migrate
docker exec -i "$webhook_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d outbound <<'SQL'
INSERT INTO management.developers(name,kind) VALUES ('one','organization'),('two','organization');
INSERT INTO management.applications(name,developer_id) SELECT name,id FROM management.developers;
INSERT INTO management.products(name,key) VALUES ('Fixture','fixture');
INSERT INTO management.api_groups(name,key,product_id)
SELECT 'Orders','orders',id FROM management.products WHERE key='fixture';
INSERT INTO management.clients(name,enabled,allow_rest,allow_mcp,scopes,requests_per_minute)
VALUES ('Orders',true,true,false,ARRAY['events:publish'],600);
SQL
docker cp "$webhook_test_dir/webhook.test" "$webhook_test_container:/tmp/webhook.test" >/dev/null
docker exec \
  -e "SONAOPS_TEST_WEBHOOK_DB=postgresql://sona_server@/outbound?host=/var/run/postgresql&sslmode=disable" \
  "$webhook_test_container" /tmp/webhook.test -test.v -test.run '^TestDurableWebhookRecoveryAndReplay$'
