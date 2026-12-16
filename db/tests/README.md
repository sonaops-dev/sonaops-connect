# Lifecycle database verification

Initialize a dedicated empty PostgreSQL database using the single baseline in
`db/migrations/00001_platform.sql`, with `sona_server`, `sona_auth`, and
`sona_gateway` roles created by the test harness. Run the transactional checks
with the database owner.

```sh
psql "$SONAOPS_TEST_DB" -v ON_ERROR_STOP=1 -f db/tests/lifecycle.sql
```

The checks cover work-draft generations, immutable API and upstream revisions,
immutable test evidence and reviewed change sets, immutable release snapshots,
application scopes constrained by developer grants, cascading revocation,
instance readiness, and service role privileges. Fixtures roll back after the
checks. This file is intended only for a dedicated test database.

Regenerate the lifecycle query types after schema edits.

```sh
sqlc generate
go test ./internal/platform/store ./db
```
