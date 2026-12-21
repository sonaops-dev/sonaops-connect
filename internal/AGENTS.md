# Go services and contracts

- Keep identity issuance and lifecycle in Auth, resource management and publication in Server, and public request execution in Gateway. Share application logic and authorization between management REST and MCP.
- Enforce resource permissions on the server. Resolve product and group grant selections from the active release, then store grants as explicit API IDs. Catalog membership changes must never grant access, and each application's access must remain within its developer's grants.
- Derive API product affiliation from its group. Validate service ownership or explicit sharing before saving or publishing an API. Treat product ownership and service sharing as independent of management permissions and runtime API grants.
- Keep public and service contracts separate. Validate public input, rebuild service requests from declared bindings, and project public output through explicit field allowlists. Reuse `internal/contract` for compilation, bounded CEL evaluation, preview, verification, and execution.
- Treat API and service configuration records as immutable. Resolve API routes by stable service ID in a complete snapshot. Validate the complete candidate for ordinary releases, Bundle imports, rollbacks, and snapshot loading. Bind release evidence to the reviewed revision and dependencies. A rollback republishes reviewed business content through the same release path.
- Keep public OpenAPI and portal representations based on the public contract. Limit diagnostics and audit data to safe metadata. Exclude credentials, cookies, bodies, and arbitrary service headers.

## Verification

Run `gofmt` on changed Go files. Start with affected packages and run the repository checks for changes that affect runtime or shared behavior.

```sh
go test -race ./...
go vet ./...
```

[Architecture](../docs/development/architecture.md) / [Publishing](../docs/guides/api-publishing.md) / [Verification](../docs/development/testing.md)
