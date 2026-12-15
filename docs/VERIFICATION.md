# 测试与验收

## 静态检查

```sh
go test -race ./...
go vet ./...
sqlc generate
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
docker compose --env-file .env.example config --quiet
```

## 可重复运行的 Compose 验收

使用独立的本地配置、端口、网络和命名卷。协议验收会演练 PostgreSQL 文件备份并向第二组独立卷恢复。浏览器验收使用安装在宿主机的 Chromium，验证 Arco Design Vue 的真实页面。TLS 验收用独立代理测试三个 HTTPS 域名、OIDC 回调、安全 Cookie 和真实客户端 IP 白名单。外置数据源验收将应用和数据分别运行在两个 Compose 项目中。

```sh
./tests/acceptance.sh
UPGRADE=1 ./tests/acceptance.sh
pnpm exec playwright install chromium
BROWSER=1 ./tests/acceptance.sh
./tests/tls-smoke.sh
./tests/external-data.sh
```

CI 定义见 `.github/workflows/verify.yml`。OpenID Foundation 一致性认证和目标规模的压力测试留待正式上线验收。

## 部署验收

使用独立 Compose 项目和独立配置目录，确保目标端口和内网子网均未被占用。开始前确认 PostgreSQL 和 Redis 卷属于当前验收项目。

1. 检查 Compose 只将三路 Edge 入口发布到回环地址。确认容器内 Edge `28409` 和 Go `28410` 探针正常，以及 Gateway 能通过 `auth:28410` 获取 JWKS。随后检查迁移退出码、服务健康、运营后台、开发者门户、OIDC 元数据和 JWKS，以及未匹配请求的 JSON 404。
2. 从 Auth 容器输出获取默认管理员的初始密码，通过登录页改密后进入运营后台。创建开发者并使用一次性邀请完成账号设立，通过门户创建应用。
3. 登记通用 HTTP/JSON 夹具，创建分组和带字段映射的 API，发布后检查门户目录与 OpenAPI 文档。
4. 开发者用应用申请目标 API。运营后台批准。使用 AppKey/AppSecret 换取 Bearer，检查调用成功、映射、响应字段白名单、上游收到的签名应用身份和异步调用日志。
5. 停止管理服务后重新创建 Edge，验证已发布 API 和应用令牌签发仍可用。恢复管理服务，撤销权限并用原 JWT 重试，确认即时拒绝。回滚发布配置并确认权限维持撤销。
6. 核对 Edge、网关审计、上游、响应头和 JSON 的请求 ID，验证入口覆盖外部提交的 ID。检查 Edge 404、413、502、504。
7. 停止并启动 Compose 服务，检查账号、权限、发布记录和配置是否保留。保持持久卷进行后续核验。

运营后台和门户均通过浏览器检查真实账号、表单、导航和空状态。生产交付还需要验证现场 DNS、证书、可信网络、上游签名校验及物理隔离。只有实际验证的环境和拓扑能计入验收。
