# Sonaops Connect

**English** · [简体中文](README.zh-CN.md)

[![Verify](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml/badge.svg)](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml)

**A self-hosted API gateway and management platform.**

Publish an existing HTTP service under a stable public contract. Providers define exactly which fields cross the gateway, test a revision and review it before release. Developers discover authorized APIs in the portal and call them with application credentials.

[First API](docs/guides/getting-started.md) · [Documentation](docs/README.md) · [Deployment](docs/operations/deployment.md) · [Contributing](CONTRIBUTING.md)

## Quick start

Install Docker Engine or Docker Desktop, Docker Compose v2.33.1 or later, Git and OpenSSL. Run the local preview from a terminal.

```sh
git clone https://github.com/sonaops-dev/sonaops-connect.git
cd sonaops-connect
./scripts/preview.sh up -d --build --wait
./scripts/preview.sh ps
curl -fsS http://127.0.0.1:28414/.well-known/openid-configuration
```

Expect a JSON discovery document. On a new database, sign in to the console as `admin@sonaops.local`. Read the initial password privately from `.local/sonaops-contract-preview/config/secrets/admin_password`.

| Preview | Address |
| --- | --- |
| Management console | <http://127.0.0.1:28412> |
| Developer portal | <http://127.0.0.1:28413> |
| Public API and OAuth | <http://127.0.0.1:28414> |
| Management REST and MCP | <http://127.0.0.1:28415> |

The catalog starts empty. [Publish and call your first API](docs/guides/getting-started.md). Use `./scripts/preview.sh stop` and `./scripts/preview.sh start` to pause and resume with the same data.

## What you can do

- **Organize services** by product, share them explicitly and group related APIs.
- **Define contracts** from OpenAPI or examples, map requests with CEL and allowlist response fields.
- **Review changes** with stored test cases, publish immutable revisions and track each gateway instance.
- **Protect access** with OAuth client credentials, API grants, source restrictions and concurrency limits.
- **Handle streams and files** with SSE, NDJSON, WebSocket, bounded transfers, asynchronous tasks and webhooks.
- **Automate operations** through management REST, MCP and cross-environment Bundles.

The project focuses on API delivery. Commercial plans, subscriptions, billing and metering are outside its scope.

## Architecture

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

Auth issues identities, Server manages configuration and releases, and Gateway executes public requests. The diagram shows logical dependencies. Edge routes inbound traffic. See the [architecture](docs/development/architecture.md) for trust boundaries.

## Documentation

| Goal | Guide |
| --- | --- |
| Connect a provider | [Service integration](docs/guides/service-integration.md) |
| Expose a route | [API publishing](docs/guides/api-publishing.md) |
| Call an API | [Developer guide](docs/guides/developer-guide.md) |
| Operate a deployment | [Deployment](docs/operations/deployment.md) · [Private metrics](docs/reference/metrics-api.md) |
| Automate administration | [Management API](docs/reference/management-api.md) |

## Development and community

Start with the [contribution guide](CONTRIBUTING.md) and [test suites](docs/development/testing.md). Follow the [code of conduct](CODE_OF_CONDUCT.md). For suspected vulnerabilities, use the [security policy](SECURITY.md).

## License

No license has been declared for this repository.
