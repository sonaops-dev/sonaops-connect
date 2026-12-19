# Sonaops Connect

Sonaops Connect 是一个可自托管的 API 网关和发布管理平台。平台运营人员可以把现有 HTTP 服务接入网关，定义对外契约，经测试和审核后发布。第三方开发者通过门户查看获授权的 API、管理应用和凭证，并使用在线调试台验证调用。

## 主要功能

- **API 契约与转换**。支持 HTTP/JSON、Server-Sent Events（SSE）、受控表单和文件传输。可视化配置请求映射和响应字段白名单，使用 CEL 处理计算与条件，复用发布后的 Schema 修订，并为已授权的接口提供 OpenAPI 文档。
- **异步任务**。从模板生成提交、状态查询、幂等恢复、取消、结果获取和可选的 SSE 事件接口。服务负责持久化任务与结果。
- **测试与发布**。可手工建草稿，也可从 OpenAPI 或 JSON 样例生成候选。支持模拟测试、真实联调、样例审核、版本回滚与网关生效状态跟踪。可用 API Bundle 在环境之间迁移接口配置。
- **产品与服务**。按产品管理服务和 API 分组，支持显式共享服务。开发者授权可以按产品、分组或 API 选择。
- **授权与运行保护**。开发者在已有授权范围内为应用分配接口。应用通过 OAuth 2.0 Client Credentials 换取短期令牌。网关执行实时授权、限流、并发和传输限制。
- **运营与自动化**。提供运营后台、开发者门户，以及可单独启用的管理 REST API 和 MCP 入口。运营账号和管理客户端均可按操作和资源限定权限。

## 快速开始

本地预览需要 Docker Engine 或 Docker Desktop、Docker Compose v2.33.1 或更新版本，以及 OpenSSL。

```sh
git clone https://github.com/sonaops-dev/sonaops-connect.git
cd sonaops-connect
./scripts/preview.sh up -d --build --wait
```

| 入口 | 本地地址 |
| --- | --- |
| 运营后台 | <http://127.0.0.1:28412> |
| 开发者门户 | <http://127.0.0.1:28413> |
| 公开 API 与认证 | <http://127.0.0.1:28414> |
| 管理 REST API 与 MCP | <http://127.0.0.1:28415> |

首次初始化时，认证服务创建管理员 `admin@sonaops.local`。从 `.local/sonaops-contract-preview/config/secrets/admin_password` 读取初始密码，打开运营后台登录。

用下面的命令检查容器状态和认证入口。

```sh
./scripts/preview.sh ps
curl -fsS http://127.0.0.1:28414/.well-known/openid-configuration
```

预览使用独立的 Compose 项目和数据卷。使用 `./scripts/preview.sh stop` 停止服务，使用 `./scripts/preview.sh start` 恢复服务。

## 发布和调用第一个 API

1. 在运营后台概览中按接入步骤新建第一个产品。
2. 在该产品下创建 API 分组，登记网关可访问的 HTTP 服务，配置服务认证并应用服务修订。[服务接入指南](docs/SERVICE.md)
3. 选择分组和服务，定义公开路径、请求映射和响应字段。完成样例测试和审核后发布，在版本页面确认网关已生效。[配置、测试和发布](docs/PUBLISHING.md)
4. 管理员开通开发者账号并授予该 API。开发者登录门户后创建应用、选中接口并生成应用凭证。[开发者接入指南](docs/DEVELOPER.md#1-开通应用和权限)
5. 使用 AppKey 和 AppSecret 向 `POST /oauth/token` 换取访问令牌，再携带 `Authorization: Bearer <access_token>` 请求已发布的 `/api/` 路径。也可在门户中查看 OpenAPI 文档并在线调试。[令牌和调用示例](docs/DEVELOPER.md#2-用应用凭证换令牌)

## 部署

在项目根目录复制配置模板。

```sh
cp .env.example .env
```

将 `CONSOLE_ORIGIN`、`PORTAL_ORIGIN` 和 `AUTH_ISSUER` 改为实际 HTTPS 地址。需要开放管理接口时，配置 `MANAGEMENT_ORIGIN` 和 `MANAGEMENT_PORT`。由宿主机反向代理终止 TLS，并将请求转发到 Edge 在回环地址暴露的对应端口。

```sh
./scripts/compose.sh up -d --build --wait
```

默认部署内置 PostgreSQL 和 Redis，也可同时接入外置 PostgreSQL 和 Redis。首次启动使用空库初始化基线。生产入口配置、数据备份和恢复见[部署与运维手册](docs/DEPLOYMENT.md)。[外置数据服务配置](docs/DATA-SERVICES.md)

## 架构与目录

| 目录 | 内容 |
| --- | --- |
| `cmd/auth/` | Auth 服务，处理登录、会话、应用凭证和令牌 |
| `cmd/server/` | Server 服务，处理资源管理、契约编译、测试、审核和发布 |
| `cmd/gateway/` | Gateway 服务，执行鉴权、运行策略、请求转换和服务调用 |
| `web/console/`、`web/portal/` | 运营后台和开发者门户，使用 Vue 3、TypeScript、Vite 和 Arco Design Vue |
| `db/` | PostgreSQL 迁移、SQL 查询和数据库验证 |
| `deploy/`、`scripts/` | 容器镜像、Nginx Edge 配置与 Compose 启动脚本 |
| `tests/` | Compose 集成与验收测试 |

[架构与公开协议](docs/ARCHITECTURE.md)

## 开发与贡献

后端使用 Go 1.27.5，前端使用 Node.js 24 LTS 和 pnpm 10.33.0。修改数据库查询时，使用 sqlc v1.31.1 运行 `sqlc generate`，并提交更新后的生成代码。

```sh
go vet ./...
go test -race ./...
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```

提交问题时请附上项目版本、复现步骤和脱敏日志。提交 Pull Request 时请描述改动及已运行的验证。涉及部署或协议的改动可运行相应的 Compose 验收。涉及界面的改动需验证相关页面和流程。[测试与验收](docs/VERIFICATION.md) · [CI 工作流](.github/workflows/verify.yml)

## 更多文档

- [管理 REST API、MCP 与跨环境发布](docs/MANAGEMENT.md)
- [表单与文件传输](docs/RAW_BODIES.md)
- [异步任务模板](docs/ASYNC_TASKS.md)
- [私网运行指标 API](docs/METRICS.md)

## 许可证

当前仓库尚未声明许可证。
