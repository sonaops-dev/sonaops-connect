# Go services and contracts

- Keep identity issuance and lifecycle in Auth, resource management and publication in Server, and public request execution in Gateway. Share application logic and authorization between management REST and MCP.
- Enforce resource permissions on the server. Store grants as explicit API IDs. Group membership changes must never grant access, and each application's access must remain within its developer's grants.
- Keep public and upstream contracts separate. Validate public input, rebuild upstream requests from declared bindings, and project public output through explicit field allowlists. Reuse `internal/contract` for compilation, bounded CEL evaluation, preview, verification, and execution.
- Treat API and upstream configuration records as immutable. Resolve API routes by stable upstream ID in a complete snapshot. Validate the complete candidate for ordinary releases, Bundle imports, rollbacks, and snapshot loading. Bind release evidence to the reviewed revision and dependencies. A rollback republishes reviewed business content through the same release path.
- Keep public OpenAPI and portal representations based on the public contract. Limit diagnostics and audit data to safe metadata. Exclude credentials, cookies, bodies, and arbitrary upstream headers.

## Verification

Run `gofmt` on changed Go files. Start with affected packages and run the repository checks for changes that affect runtime or shared behavior.

```sh
go test -race ./...
go vet ./...
```

[Architecture](../docs/ARCHITECTURE.md) / [Publishing](../docs/PUBLISHING.md) / [Verification](../docs/VERIFICATION.md)
