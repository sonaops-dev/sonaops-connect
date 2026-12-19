# Lifecycle database verification

Initialize a dedicated empty PostgreSQL database using the single baseline in
`db/migrations/00001_platform.sql`, with `sona_server`, `sona_auth`, and
`sona_gateway` roles created by the test harness. Run the transactional checks
with the database owner.

```sh
psql "$SONAOPS_TEST_DB" -v ON_ERROR_STOP=1 -f db/tests/lifecycle.sql
```

The checks cover work-draft generations, immutable API and service revisions,
immutable candidate test evidence, reviewed change sets and review records, immutable release snapshots,
application scopes constrained by developer grants, cascading revocation,
product ownership, service sharing across products, and published API affiliations,
instance readiness, and service role privileges. Fixtures roll back after the
checks. This file is intended only for a dedicated test database.

Run the complete fresh-baseline SQL and Go lifecycle integration checks without
external database setup.

```sh
./tests/release-lifecycle.sh
```

The runner initializes four databases in a private PostgreSQL container and
executes the lifecycle and operator SQL invariants before the four Go integration tests.
Operator checks cover setup gating, live scopes, resource boundaries, session
revocation, credential reset, identity constraints and service privileges. It publishes
no ports and removes its resources on exit.

Regenerate the lifecycle query types after schema edits.

```sh
sqlc generate
go test ./internal/platform/store ./db
```
