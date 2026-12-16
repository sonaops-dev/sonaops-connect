# Deployment and acceptance tests

- Use repository scripts with disposable Compose projects and isolated databases. Keep preview or production projects, user data, and persistent volumes out of test setup and cleanup.
- Assert behavior through the normal management or public entry points. Check the relevant effects in the upstream, audit, permissions, or lease state when a status code alone cannot prove correctness.
- Keep fixtures on the same strict format as production. Format changed Python using `ruff.toml` and the pinned formatter in the verification guide. Save evidence under `.local/` and identify skips, failures, and out-of-scope checks.
- Compare performance against the existing thresholds under matching resources and load. Alternate HTTP and TLS rounds and report both successful and failed observations.

## Common entry points

Run from the repository root. Use Chromium for console and portal workflows that depend on browser behavior.

```sh
./tests/acceptance.sh core
./tests/acceptance.sh tls-smoke
./tests/acceptance.sh core --browser
./tests/release-lifecycle.sh
```

Select the Raw, task, metrics, multi-instance, or performance scenario from the verification guide as needed. [Verification](../docs/VERIFICATION.md) / [Capacity and graceful shutdown](../docs/CAPACITY.md)
