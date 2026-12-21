# Database schema and queries

- Keep `migrations/00001_platform.sql` as the single schema baseline for new deployments. Apply schema changes there and update SQL queries, models, fixtures, and downstream consumers in the same change.
- Keep configuration revisions and release evidence immutable. Preserve transaction boundaries around publication and scoped mutations. Verify service grants and row visibility alongside changes to tables, queries, or views.
- Generate the store from `db/queries/` and `sqlc.yaml`. Do not hand-edit `internal/platform/store/`. Include the generated changes when inputs change.

## Verification

Run from the repository root. Use the pinned sqlc version from CI. The lifecycle suite uses an isolated database and requires all four integration scenarios to execute.

```sh
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
./tests/release-lifecycle.sh
```

[SQL test notes](../docs/development/testing.md#database-lifecycle) / [CI workflow](../.github/workflows/verify.yml)
