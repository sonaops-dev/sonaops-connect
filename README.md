# Sonaops Open API

面向第三方开发者的 HTTP/JSON API 管理平台。运营员注册受信上游、配置 API 和发布版本。开发者创建应用、申请单个 API 的权限、轮换应用凭证并使用在线调试台。三个 Go 服务和两个 Vue 3 + TypeScript + Vite + Arco Design Vue 应用分别构建，通过 Docker Compose 部署。应用 Edge 使用回环 HTTP 端口，正式 HTTPS 由宿主机代理管理。

- [架构与公开协议](docs/ARCHITECTURE.md)
- [Docker Compose 部署与运维](docs/DEPLOYMENT.md)
- [测试与验收](docs/VERIFICATION.md)

## 从接入到开放

| 角色 | 操作指南 |
| --- | --- |
| 上游开发与运维 | [准备 HTTP 接口、验证网关身份、登记连接目标](docs/UPSTREAM.md) |
| 平台运营 | [配置字段映射、发布版本、审批应用、联调和回滚](docs/PUBLISHING.md) |
| 下游开发者 | [开通应用、获取令牌、调用 API、排障和轮换凭证](docs/DEVELOPER.md) |

三份指南使用同一个协议回显示例。空白部署从登记上游开始，已有授权的开发者可直接查看下游指南。

## 本地预览

需要 Docker Engine 或 Docker Desktop、Docker Compose v2.24.4 及以上和 OpenSSL。在项目根目录运行。

```sh
./scripts/preview.sh up -d --build --wait
./scripts/preview.sh ps
```

| 入口 | 地址 |
| --- | --- |
| 运营后台 | <http://127.0.0.1:28401> |
| 开发者门户 | <http://127.0.0.1:28402> |
| API 与认证 | <http://127.0.0.1:28403> |

在运营后台选择「创建首个管理员」，使用你选择的邮箱和至少 14 字节的密码。初始化令牌保存在项目内受权限保护的 `.local/preview-config/secrets/bootstrap_token` 文件中。初始化后通过同一入口登录。初始数据库只含迁移和平台设置，可以从后台创建开发者邀请和配置 API。

已有预览可按[端口迁移步骤](docs/DEPLOYMENT.md#升级回滚与恢复)更新 origin，继续使用原有卷和凭证。

```sh
curl -i http://127.0.0.1:28403/openapi/unknown
./scripts/preview.sh stop
./scripts/preview.sh start
```

## 开发

Go 1.27.5。前端使用 Node.js 24 LTS 和仓库 `packageManager` 固定版本的 pnpm。安装 sqlc v1.31.1 后使用 `sqlc generate` 重新生成类型化 SQL。

```sh
go test ./...
go vet ./...
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```
