# Sonaops Connect

**English** · [简体中文](README.zh-CN.md)

[![Verify](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml/badge.svg)](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml)

**Sonaops Connect is a self-hosted API gateway and management platform.** Share existing HTTP services with partners while controlling which applications can call each API, how requests reach your services and which fields leave them.

[Quick start](#quick-start) · [Publish your first API](docs/guides/getting-started.md) · [Deployment](docs/operations/deployment.md) · [All docs](docs/README.md)

## How it works

![Providers publish APIs and grant access in the console. Developers create apps and issue credentials in the portal. The gateway checks access, routes calls and filters responses.](docs/assets/diagrams/product-overview.svg)

### Share stock levels without revealing costs

Suppose your inventory service returns `{"quantity":7,"cost":12}` from `GET /stock.json`. A partner only needs the number of units available.

1. **The provider** defines `GET /api/v1/stock` in the [console](docs/guides/api-publishing.md) and maps only `quantity`. After testing and review, the provider publishes the API and grants the partner access.
2. **The partner** reads the docs in the [developer portal](docs/guides/developer-guide.md), creates an application and selects the API. The application backend exchanges its credentials for an access token at `POST /oauth/token`.
3. **The application** requests stock with the token. The [gateway](docs/reference/gateway-runtime.md) checks permissions and rate limits, then calls the inventory service. The partner receives `{"quantity":7}` as the business data. The `cost` field stays private.

[Follow the tutorial to publish and test this API →](docs/guides/getting-started.md)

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

On the **Overview** page, select **Create product** to start the guided setup for your first API.

![The console guides you through product creation, service registration, grouping, API design, testing and publication.](docs/assets/screenshots/console-setup.png)

Use `./scripts/preview.sh stop` and `./scripts/preview.sh start` to pause and resume with the same data.

## Explore the platform

- [Service integration](docs/guides/service-integration.md) · Organize services by product and configure authentication, backup nodes and health checks.
- [API design and publishing](docs/guides/api-publishing.md) · Import OpenAPI, map fields with schemas and CEL, reuse test cases and roll back releases.
- [Protocols and transfers](docs/reference/api-contracts.md) · Work with SSE, NDJSON, WebSocket, webhooks, file transfers and asynchronous tasks.
- [Operations and automation](docs/reference/management-api.md) · Inspect request logs, manage APIs through REST or MCP and promote Bundles across environments.
- [System architecture](docs/development/architecture.md) · Explore service boundaries, releases and [private metrics](docs/reference/metrics-api.md).

Commercial plans, subscriptions, billing and metering are outside the project’s scope.

## Development and community

Start with the [contribution guide](CONTRIBUTING.md) and [test suites](docs/development/testing.md). Follow the [code of conduct](CODE_OF_CONDUCT.md). For suspected vulnerabilities, use the [security policy](SECURITY.md).

## License

No license has been declared for this repository.
