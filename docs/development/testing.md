# Testing and verification

**English** · [简体中文](../zh-CN/development/testing.md)

Run from the repository root. Use disposable projects and empty databases. Keep previews, persistent volumes and user data isolated. Retain sanitized evidence under `.local/`. See [CI](../../.github/workflows/verify.yml) for the checks run on push and pull requests.

## Local checks

```sh
python3 scripts/check-docs.py
go vet ./...
go test -race ./...
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```

After query, contract or management API changes regenerate affected outputs and inspect the diff. Commit generated changes with their inputs.

```sh
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
go generate ./internal/contract
./scripts/generate-management-api.sh
git diff -- internal/platform/store web/shared/src
```

Use `gofmt` on touched Go files. Check changed Vue files with `pnpm dlx prettier@3.6.2 --check path/to/file.vue` and Python with `uvx --from ruff==0.17.7 ruff format --check path/to/file.py`. Check affected [UI workflows](ui-guidelines.md) manually.

## Database lifecycle

Run `./tests/release-lifecycle.sh`. It creates four databases in a private container, runs transactional lifecycle and operator invariants and must execute all four Go integration scenarios. Check immutable revisions, release evidence, grants, cascading revocation, role privileges, operator scope and session revocation.

For SQL-only diagnosis use an isolated database owner with the harness roles and [single baseline](../../db/migrations/00001_platform.sql) already initialized. Run `psql "$SONAOPS_TEST_DB" -v ON_ERROR_STOP=1 -f db/tests/lifecycle.sql`. Fixtures roll back.

## Compose scenarios

```sh
./tests/acceptance.sh core
./tests/acceptance.sh tls-smoke
./tests/acceptance.sh metrics
```

Select additional scenarios with `./tests/acceptance.sh SCENARIO`. Check service effects, audit, grants and released leases alongside HTTP responses.

| Area | Scenarios |
| --- | --- |
| Contracts | `schema`, `body-modes`, `raw`, `tasks`, `mock`, `bundle-transfer` |
| Streaming | `sse`, `cursor`, `ndjson`, `websocket` |
| Identity | `service-auth`, `authz`, `tenant`, `idempotency` |
| Events | `inbound-webhook`, `webhook-delivery` |
| Recovery | `recovery`, `dependency`, `node-pool`, `multi-gateway`, `drain` |

Use `./tests/minimal-deploy.sh` for installation, `./tests/external-data.sh` for external stores and `./tests/webhook-delivery-integration.sh` for delivery integration. Validate production TLS and DNS separately.

## Capacity and shutdown

Alternate HTTP and TLS runs under identical resources. The default `capacity` scenario warms up with five calls, compares 100 baseline calls to 100 mixed calls at concurrency 10 with 20 streams, and checks JSON and first-event P95 below 1,000 ms and release within 15 seconds. See [thresholds](../../tests/capacity_acceptance.py). Use `drain` for shutdown, `staircase` for load steps, `publication-load` for overlapping releases, `runtime-comparison` for comparisons and `soak` for sustained load. Report failed rounds, errors, P99 and audit loss alongside successes.
