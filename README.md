# Sonaops Connect

面向第三方开发者的非商业 API 网关，支持 HTTP/JSON、SSE、受控表单/文件正文与上游持久异步任务模板。运营员注册受信上游、配置 API 和发布版本。管理员开通开发者账号并直接分配 API。开发者在授权范围内配置应用、轮换应用凭证并使用在线调试台。三个 Go 服务和两个 Vue 3 + TypeScript + Vite + Arco Design Vue 应用分别构建，通过 Docker Compose 部署。应用 Edge 使用回环 HTTP 端口，正式 HTTPS 由宿主机代理管理。

- [架构与公开协议](docs/ARCHITECTURE.md)
- [管理 API、MCP 与跨环境发布](docs/MANAGEMENT.md)
- [Docker Compose 部署与运维](docs/DEPLOYMENT.md)
- [测试与验收](docs/VERIFICATION.md)
- [私网运行指标 API](docs/METRICS.md)
- [表单与文件传输](docs/RAW_BODIES.md)
- [异步任务模板](docs/ASYNC_TASKS.md)

## 从接入到开放

| 角色 | 操作指南 |
| --- | --- |
| 上游开发与运维 | [准备 HTTP 接口、验证网关身份、登记连接目标](docs/UPSTREAM.md) |
| 平台运营 | [配置字段映射、发布版本、开通开发者和授权、联调及回滚](docs/PUBLISHING.md) |
| 下游开发者 | [开通应用、获取令牌、调用 API、排障和轮换凭证](docs/DEVELOPER.md) |

三份指南使用同一个协议回显示例。空白部署从登记上游开始，已有授权的开发者可直接查看下游指南。

## 标准部署

将 `.env.example` 复制为 `.env`，填写后台、门户和公开 API 的地址。按需配置管理 API 和 MCP 地址。在项目目录运行以下命令。启动器分配内部网络、首次生成密钥、构建镜像、执行空库迁移并等待健康检查。

```sh
./scripts/compose.sh up -d --build --wait
```

日常运营配置集中在后台「Settings」。 [部署与恢复](docs/DEPLOYMENT.md)

## 本地预览

需要 Docker Engine 或 Docker Desktop、Docker Compose v2.33.1 及以上和 OpenSSL。在项目根目录运行。

```sh
./scripts/preview.sh up -d --build --wait
./scripts/preview.sh ps
```

| 入口 | 地址 |
| --- | --- |
| 运营后台 | <http://127.0.0.1:28412> |
| 开发者门户 | <http://127.0.0.1:28413> |
| API 与认证 | <http://127.0.0.1:28414> |

首次启动时，认证服务创建管理员 `admin@sonaops.local`。在受限终端读取 `.local/sonaops-contract-preview/config/secrets/admin_password`，然后打开运营后台直接登录。完成后即可创建开发者账号和注册上游。上游可直接填写可路由服务地址，按需在高级区限定 CIDR。 [上游接入指南](docs/UPSTREAM.md)

本地预览使用独立的 `sonaops-contract-preview` 项目、配置和卷。此版本使用全新数据库基线。 [部署与恢复](docs/DEPLOYMENT.md#升级回滚与恢复)

```sh
curl -i http://127.0.0.1:28414/api/unknown
./scripts/preview.sh stop
./scripts/preview.sh start
```

## 开发

Go 1.27.5。前端使用 Node.js 24 LTS 和仓库 `packageManager` 固定版本的 pnpm。安装 sqlc v1.31.1 后使用 `sqlc generate` 重新生成类型化 SQL。

```sh
go test ./...
go vet ./...
pnpm test:web-unit
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```
