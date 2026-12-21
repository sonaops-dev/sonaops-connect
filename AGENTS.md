# Sonaops Connect contributor instructions

Sonaops Connect is a non-commercial API gateway. Keep Auth, Server, and Gateway as separate Go services backed by PostgreSQL and Redis. The core resources are Product, Service, API Group, API, Developer, and Application. Product organizes software products and their API catalogs. Keep commercial plans, subscriptions, billing, and metering outside the project. Expose operational metrics through the private metrics API. Keep external monitoring and alerting deployments out of the repository. [Architecture](docs/development/architecture.md) / [Metrics API](docs/reference/metrics-api.md)

## Working agreements

- Work on `main` unless the user directs otherwise. Group commits by completed milestones and preserve unrelated work.
- Do not add or generate repository-owned `.mjs` files.
- Keep code, templates, and SQL readable and consistently formatted. Limit formatting changes to the files and sections you touch.
- Maintain a single strict format for each resource and a single empty-database baseline. Update affected producers, consumers, generated code, fixtures, and docs together. Avoid legacy readers, dual writes, aliases, transitional migrations, and compatibility flags.
- Use disposable databases and Compose projects for acceptance. Preserve existing preview instances, volumes, and user data. Keep secrets and local test artifacts out of commits.
- Update the relevant reference under `docs/` when behavior changes. Run checks for the affected paths and report which checks ran and which remain unverified.

## Documentation

- Use English by default. Pair public root pages with `.zh-CN.md` and mirror English topics under `docs/zh-CN/`. Keep AI instructions in English only.
- Update both languages together, including same-language navigation and matching examples. Run `python3 scripts/check-docs.py`.
- Give each topic one authoritative home. Describe current behavior. Keep plans, implementation diaries and historical acceptance reports out of the documentation tree.

## Scoped instructions

Read the instructions for each area you edit. When working from the repository root, open the relevant files explicitly. Codex discovers nested instructions along the path to its working directory. [Codex AGENTS.md guide](https://learn.chatgpt.com/docs/agent-configuration/agents-md)

| Area | Guidance |
| --- | --- |
| Go services and shared contracts | [internal/AGENTS.md](internal/AGENTS.md), also relevant to service entry points under `cmd/` |
| Gateway runtime | [internal/gateway/AGENTS.md](internal/gateway/AGENTS.md) |
| Console, developer portal, and shared UI | [web/AGENTS.md](web/AGENTS.md) |
| Database schema, queries, and integration checks | [db/AGENTS.md](db/AGENTS.md) |
| Deployment and acceptance tests | [tests/AGENTS.md](tests/AGENTS.md) |
