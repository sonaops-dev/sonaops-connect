#!/bin/sh
# Verify the unified release lifecycle against freshly initialized databases.
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
release_test_dir=$(mktemp -d .local/release-lifecycle.XXXXXX)
release_test_container="sonaops-release-$(basename "$release_test_dir" | tr '[:upper:].' '[:lower:]-')"
release_test_image="postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328"
cleanup_release_test() {
  release_test_status=$?
  trap - EXIT
  docker rm -f "$release_test_container" >/dev/null 2>&1 || true
  rm -rf "$release_test_dir"
  exit "$release_test_status"
}
trap cleanup_release_test EXIT
release_test_arch=$(docker version --format '{{.Server.Arch}}')
GOOS=linux GOARCH="$release_test_arch" CGO_ENABLED=0 go test -c -o "$release_test_dir/server.test" ./internal/server
GOOS=linux GOARCH="$release_test_arch" CGO_ENABLED=0 go build -o "$release_test_dir/migrate" ./cmd/migrate
# This container has no external network and publishes no ports.
docker run -d --network none --name "$release_test_container"   -e POSTGRES_USER=sona_admin -e POSTGRES_HOST_AUTH_METHOD=trust "$release_test_image" >/dev/null
release_test_tries=0
until docker exec "$release_test_container" sh -c 'test "$(cat /proc/1/comm)" = postgres && pg_isready -U sona_admin' >/dev/null 2>&1; do
  release_test_tries=$((release_test_tries + 1))
  if [ "$release_test_tries" -ge 30 ]; then docker logs "$release_test_container"; exit 1; fi
  sleep 1
done
docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres   -c "CREATE ROLE sona_migrate LOGIN; CREATE ROLE sona_server LOGIN; CREATE ROLE sona_gateway LOGIN; CREATE ROLE sona_auth LOGIN; ALTER ROLE sona_server SET search_path=pg_catalog;" >/dev/null
docker cp "$release_test_dir/migrate" "$release_test_container:/tmp/migrate"
initialize_baseline() {
  docker exec -e "DATABASE_URL=postgresql://sona_migrate@/$1?host=/var/run/postgresql&sslmode=disable" \
    "$release_test_container" /tmp/migrate
}
test_sql() {
  docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d "$1" -Atc "$2"
}
for release_test_db in lifecycle source target deployment incomplete; do
  docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
    -c "CREATE DATABASE $release_test_db OWNER sona_migrate" >/dev/null
done
initialize_baseline lifecycle &
first_initializer=$!
initialize_baseline lifecycle
wait "$first_initializer"
for release_test_db in source target deployment; do
  initialize_baseline "$release_test_db"
done

test_sql incomplete 'CREATE SCHEMA management' >/dev/null
if initialize_baseline incomplete >"$release_test_dir/incomplete.log" 2>&1; then
  echo "Unexpectedly initialized a database with an incomplete baseline" >&2
  exit 1
fi
grep 'database does not match the Sonaops baseline' "$release_test_dir/incomplete.log"

test_sql lifecycle "UPDATE gateway.schema_baseline SET digest='sha256:' || repeat('0',64)" >/dev/null
if initialize_baseline lifecycle >"$release_test_dir/mismatch.log" 2>&1; then
  echo "Unexpectedly accepted a mismatched baseline" >&2
  exit 1
fi
grep 'database does not match the Sonaops baseline' "$release_test_dir/mismatch.log"
expected_digest=sha256:$(openssl dgst -sha256 -r db/migrations/00001_platform.sql | cut -d ' ' -f 1)
test_sql lifecycle "UPDATE gateway.schema_baseline SET digest='$expected_digest'" >/dev/null
initialize_baseline lifecycle
printf '%s\n' 'PASS atomic and concurrent baseline initialization, matching restart, and rejection of missing or invalid baseline'

today_partition=$(test_sql lifecycle "SELECT name FROM audit.call_partitions() WHERE utc_day=(now() AT TIME ZONE 'UTC')::date")
test_sql lifecycle "DROP TABLE audit.$today_partition" >/dev/null
initialize_baseline lifecycle
test "$(test_sql lifecycle "SELECT count(*) FROM audit.call_partitions() WHERE utc_day=(now() AT TIME ZONE 'UTC')::date")" -eq 1
printf '%s\n' 'PASS matching restart restores current call partition coverage'

expect_baseline_drift() {
  docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
    -c 'CREATE DATABASE drift OWNER sona_migrate TEMPLATE source' >/dev/null
  test_sql drift "$1" >/dev/null
  test "$(test_sql drift 'SELECT digest FROM gateway.schema_baseline')" = "$expected_digest"
  if initialize_baseline drift >"$release_test_dir/drift.log" 2>&1; then
    echo "Unexpectedly accepted same-fingerprint drift in $2" >&2
    exit 1
  fi
  grep -F 'database does not match the Sonaops baseline' "$release_test_dir/drift.log" >/dev/null
  grep -F "$2" "$release_test_dir/drift.log"
  docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
    -c 'DROP DATABASE drift' >/dev/null
}
expect_baseline_drift 'DROP TABLE management.release_api_catalog CASCADE' 'management.release_api_catalog'
expect_baseline_drift 'ALTER TABLE management.release_api_catalog ALTER COLUMN replacement_version DROP NOT NULL' 'management.release_api_catalog.replacement_version'
expect_baseline_drift 'ALTER TABLE management.application_apis DROP CONSTRAINT application_apis_developer_id_api_id_fkey' 'management.application_apis.application_apis_developer_id_api_id_fkey'
expect_baseline_drift 'ALTER TABLE management.release_api_catalog DISABLE TRIGGER immutable_release_api_catalog' 'management.release_api_catalog.immutable_release_api_catalog'
expect_baseline_drift 'REVOKE EXECUTE ON FUNCTION gateway.check_access(uuid,uuid,uuid,uuid,uuid,uuid[]) FROM sona_gateway' 'gateway.check_access'
expect_baseline_drift 'DELETE FROM gateway.active' 'active release pointer'
printf '%s\n' 'PASS matching fingerprints cannot bypass schema, authorization, or active-pointer validation'

docker exec -i "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d lifecycle < db/tests/lifecycle.sql
printf '%s\n' 'PASS fresh baseline SQL invariants, immutable evidence and review records, and service privileges'
docker exec -i "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d lifecycle < db/tests/retention.sql
printf '%s\n' 'PASS UTC call partition preparation, expiration boundary and grant preview maintenance'
docker exec -i "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d lifecycle < db/tests/operators.sql
docker exec -i "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_migrate -d lifecycle < db/tests/service_auth.sql
printf '%s\n' 'PASS limited operator identity, live scopes, resource boundaries, and account lifecycle SQL invariants'
docker cp "$release_test_dir/server.test" "$release_test_container:/tmp/server.test" >/dev/null
if ! docker exec   -e "SONAOPS_TEST_LIFECYCLE_DB=postgresql://sona_server@/lifecycle?host=/var/run/postgresql&sslmode=disable"   -e "SONAOPS_TEST_BUNDLE_SOURCE_DB=postgresql://sona_server@/source?host=/var/run/postgresql&sslmode=disable"   -e "SONAOPS_TEST_BUNDLE_TARGET_DB=postgresql://sona_server@/target?host=/var/run/postgresql&sslmode=disable"   -e "SONAOPS_TEST_DEPLOYMENT_DB=postgresql://sona_server@/deployment?host=/var/run/postgresql&sslmode=disable"   -e "SONAOPS_TEST_DEPLOYMENT_FIXTURE_DB=postgresql://sona_migrate@/deployment?host=/var/run/postgresql&sslmode=disable"   "$release_test_container" /tmp/server.test -test.v   -test.run 'TestSelectedReleaseLifecycle|TestPortableBundleAcrossDatabases|TestDeploymentAcknowledgementAcrossInstances|TestRestrictedOperationalViews' > "$release_test_dir/integration.log" 2>&1; then
  cat "$release_test_dir/integration.log"
  exit 1
fi
cat "$release_test_dir/integration.log"
python3 - "$release_test_dir/integration.log" <<'PYTHON'
from pathlib import Path
import re
import sys
output = Path(sys.argv[1]).read_text()
expected = {"TestSelectedReleaseLifecycle", "TestPortableBundleAcrossDatabases",
            "TestDeploymentAcknowledgementAcrossInstances", "TestRestrictedOperationalViews"}
passed = set(re.findall(r"^--- PASS: (\w+)", output, re.MULTILINE))
assert passed == expected, ("Expected every lifecycle scenario to execute", passed, expected)
assert "--- SKIP:" not in output and "--- FAIL:" not in output, output
print("PASS all four lifecycle scenarios executed without skips")
PYTHON

# A custom-format backup changes the database and relation OIDs and can reorder
# ACL entries. It must preserve the active release and structural identity.
docker exec "$release_test_container" pg_dump -U sona_admin -Fc deployment >"$release_test_dir/deployment.dump"
docker exec "$release_test_container" psql -X -v ON_ERROR_STOP=1 -U sona_admin -d postgres \
  -c 'CREATE DATABASE restored OWNER sona_migrate' >/dev/null
docker exec -i "$release_test_container" pg_restore -U sona_admin -d restored --exit-on-error --single-transaction \
  <"$release_test_dir/deployment.dump"
initialize_baseline restored
test "$(test_sql restored 'SELECT version_id FROM gateway.active')" = "$(test_sql deployment 'SELECT version_id FROM gateway.active')"
test "$(test_sql restored 'SELECT count(*) FROM management.release_api_catalog')" -gt 0
printf '%s\n' 'PASS custom-format backup restores the validated schema and active release projection'
