# Contributing to Sonaops Connect

**English** · [简体中文](CONTRIBUTING.zh-CN.md)

Read the [code of conduct](CODE_OF_CONDUCT.md). Use the issue forms for reproducible bugs or proposals. Include versions, expected behavior and sanitized evidence. Report vulnerabilities through the [security policy](SECURITY.md).

## Set up a checkout

Use Git, Go 1.27.5, Node.js 24 LTS, pnpm 10.33.0 and Python 3.12+. See the [preview prerequisites](README.md) for Docker. Clone your fork, run `pnpm install --frozen-lockfile` and select checks from the [testing guide](docs/development/testing.md).

## Make a focused change

- Keep [service boundaries](docs/development/architecture.md) intact. Entrypoints live in `cmd/`, Go packages in `internal/` and Vue applications in `web/`. Preserve server-side authorization and the distinction between service and public contracts.
- Use a single strict resource format and one empty-database baseline. Update producers, consumers, SQL, generated clients, fixtures and documentation together. Avoid compatibility branches and repository-owned `.mjs` files.
- Keep unrelated formatting, secrets, local test data and external monitoring deployments out of changes. Use disposable Compose projects and databases.

## Write documentation

English is the default. Pair root pages with `.zh-CN.md` and mirror `docs/` paths under `docs/zh-CN/`. Use lowercase hyphenated topic filenames, one H1, a reciprocal language link, relative links in the reader’s language and identical executable examples. Keep AI instructions in English only. Describe current behavior in one authoritative topic. Leave historical plans and test runs in Git and PRs.

Use Product (产品), Service (服务), API Group (API 分组), API, Developer (开发者) and Application (应用) consistently. Preserve identifiers and error codes. Run `python3 scripts/check-docs.py` and review both pages for technical equivalence.

## Submit a pull request

Group related commits by completed change. Target `main`, link the issue, explain the user impact and list checks run, failures and remaining gaps. Include sanitized screenshots and manual checks for UI changes. Confirm the diff contains only intended files.
