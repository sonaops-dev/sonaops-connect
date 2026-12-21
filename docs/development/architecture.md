# Architecture

**English** · [简体中文](../zh-CN/development/architecture.md)

## Service dependencies

Edge routes incoming traffic to the three Go services. Arrows point from each caller to the components it depends on.

```mermaid
flowchart LR
    Providers[Console] --> Server
    Developers[Portal] --> Server
    Providers --> Auth
    Developers --> Auth
    Apps[Applications] --> Auth
    Apps --> Gateway --> Upstream[HTTP services]
    Server --> PG[(PostgreSQL)]
    Auth --> PG
    Gateway --> PG
    Server --> Redis[(Redis)]
    Auth --> Redis
    Gateway --> Redis
```

## Resource ownership

A Product owns its catalog of API Groups. Each API belongs to one group and derives its product from it. A Service has one owner product and can be explicitly shared with others. Validate ownership or sharing at save and publish time. A Developer receives concrete API IDs. An Application can use only a subset of its developer’s grants.

## Trust boundaries

| Component | Responsibility |
| --- | --- |
| Edge | Route by host and port, replace untrusted forwarding metadata, assign request IDs and track ready gateways |
| [Auth](../../cmd/auth/) | OIDC, browser sessions, application credentials, token issuance and revocation |
| [Server](../../cmd/server/) | Authorize resource changes, compile contracts, retain evidence and publish snapshots through shared REST and MCP logic |
| [Gateway](../../cmd/gateway/) | Verify credentials and live access, enforce budgets, transform requests, project responses and record delivery |
| PostgreSQL | Authoritative identity state, grants, revisions, active release pointer, audit and event delivery records |
| Redis | Rate limits, renewable concurrency leases and release or permission notifications |

## From draft to request

1. Work drafts use edit generations to detect concurrent writes. [The contract package](../../internal/contract/) shares compilation, bounded CEL evaluation and projection across preview, tests and execution. Public OpenAPI and portal views expose only the public contract.
2. Server validates the complete candidate, binds tests and review to immutable revisions and dependencies, then publishes transactionally. Imports and rollbacks follow the same validation path. Routes resolve stable service IDs within a single snapshot.
3. Gateways receive notifications and poll for changes. Each validates the snapshot before switching. In-flight calls retain their snapshot. Live authorization still applies. [Readiness and recovery](../operations/deployment.md) handle divergence.
4. Gateway reconstructs the service request and injects credentials independently. Providers check object ownership and persist tasks and files. Diagnostics record controlled metadata only. See [runtime rules](../reference/gateway-runtime.md).
