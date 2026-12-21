# 部署与运维

[English](../../operations/deployment.md) · **简体中文**

## 准备主机

使用 Docker Engine、BuildKit、Compose v2.33.1 或更新版本和 OpenSSL。隔离生产与测试的主机、DNS、证书、数据源、密钥和日志。在新检出目录运行 `cp .env.example .env` 复制[模板](../../../.env.example)。升级时保留原配置。

设置小写 HTTPS 公开地址，末尾不加斜线。为各入口配置 DNS 和 TLS 反向代理。首次启动前选择数据模式。独立部署使用 `./scripts/compose.sh -p PROJECT --env-file FILE`，分开端口与配置目录。默认项目为 `sonaops-connect`。

| 入口 | 宿主机端口变量 | 回环端口 |
| --- | --- | --- |
| `CONSOLE_ORIGIN` | `CONSOLE_PORT` | 28401 |
| `PORTAL_ORIGIN` | `PORTAL_PORT` | 28402 |
| `AUTH_ISSUER` | `API_PORT` | 28403 |
| `MANAGEMENT_ORIGIN` | `MANAGEMENT_PORT` | 28404（可选） |

## 选择数据服务

**内置。** 从空 PostgreSQL 和 Redis 卷开始。启动器在 `.local/sonaops-connect/config` 生成受限文件。备份整个目录，包括服务加密主密钥。已有卷对应的文件丢失时，启动前恢复匹配的备份。

```sh
./scripts/compose.sh config --quiet
./scripts/compose.sh up -d --build --wait
./scripts/compose.sh ps -a
```

**外置。** 同时提供两种数据服务。建立专属数据库，按 [postgres-init.sh](../../../deploy/postgres-init.sh) 配置角色权限。使用支持脚本和发布订阅的专用单主 Redis。在容器侧核对 DNS、路由和可信证书。执行 `./scripts/init-config.sh --external-data .local/sonaops-connect/config`。在其 `secrets/` 下为每个 URI 创建一个文件，允许容器 UID 10001 读取，限制宿主机访问。

| 文件 | 角色 |
| --- | --- |
| `external_db_migrate` | `sona_migrate` |
| `external_db_server` | `sona_server` |
| `external_db_auth` | `sona_auth` |
| `external_db_gateway` | `sona_gateway` |
| `external_redis` | Redis |

每个文件仅一行，凭证中的保留字符使用百分号编码。格式示例为 `postgresql://user:password@db:5432/sonaops?sslmode=verify-full` 和 `rediss://user:password@cache:6379/0`。后续命令均带 `--external-data`。

```sh
./scripts/compose.sh --external-data config --services
./scripts/compose.sh --external-data up -d --build --wait
./scripts/compose.sh --external-data ps -a
```

## 配置代理并验收

宿主机负责 TLS 终止、HTTP 跳转 HTTPS 和证书续期。保留公开 Host、路径和查询。Host 与端口不匹配返回 421。API 虚拟主机的流式 HTTP 可使用以下 NGINX 设置。WebSocket 路由另行转发 Upgrade 和 Connection。

```nginx
location / {
    proxy_pass http://127.0.0.1:28403;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Connection "";
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-For "";
    proxy_set_header X-Forwarded-Host "";
    proxy_set_header Forwarded "";
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_next_upstream off;
    proxy_read_timeout 60s;
    client_max_body_size 1g;
    gzip off;
}
```

`EDGE_TRUSTED_PROXY` 仅信任 NAT 后 Edge 实际看到的精确代理地址。限制回环访问。依赖 IP 限制前用允许和拒绝的客户端分别验证。所有代理层都应用流式设置，包括门户与后台调试。读取超时须长于心跳间隔。

1. 核实迁移成功退出且常驻服务就绪。在容器内检查 Edge 的 `127.0.0.1:28409/edge-ready` 和各 Go 服务的 `127.0.0.1:28410/readyz`。检查公开 `AUTH_ISSUER` 下的 `/.well-known/openid-configuration`。
2. 使用 `admin@sonaops.local` 和配置目录中的初始 `secrets/admin_password` 登录。修改密码，验收门户登录、换令牌、授权调用与撤权。查看[私网指标](../reference/metrics-api.md)。
3. 异常时运行 `./scripts/compose.sh logs --tail=100 edge auth server gateway`。检查 DNS、代理头和就绪状态。Edge 优先使用已就绪的 Gateway。发现的实例均未就绪时，Edge 将请求转发给其中一个实例，由实例报告故障。Edge 发现没有实例地址后，新发往 Gateway 的请求返回 `502 BAD_GATEWAY`。按请求 ID 区分上游错误与超时。`stop` 停止服务，`down` 移除容器并保留命名卷。

## 发布与追踪

对比各目标代次与实际加载代次。加载失败立即使就绪检查失败，持续不一致超过 30 秒后拒绝新业务请求。停副本前先摘流，观察旧代次流。SIGTERM 后已接受请求有 12 秒完成，随后最多 3 秒清理。Compose 允许 25 秒。

Gateway 为公开请求创建新追踪并向服务传递 `traceparent`。默认关闭导出。将 `GATEWAY_OTLP_TRACES_ENDPOINT` 设为受信的 HTTPS OTLP/HTTP 地址，路径以 `/v1/traces` 结尾。`GATEWAY_TRACE_SAMPLE_RATIO` 范围 0 至 1，默认 1。按审计追踪 ID 关联 `gateway.request` 和每次尝试的 `service.request`。队列饱和时可能丢失 Span。

## 备份、升级与恢复

记录 Git 修订与 `./scripts/compose.sh images --format json`。在独立加密存储备份配置、证书和密钥。内置 PostgreSQL 使用新的私有备份目录和唯一文件名。

```sh
umask 077
BACKUP_DIR=$(mktemp -d)
./scripts/compose.sh exec -T postgres pg_dump -U sona_admin -Fc sonaops > "$BACKUP_DIR/sonaops.dump"
./scripts/compose.sh exec -T postgres pg_restore --list < "$BACKUP_DIR/sonaops.dump"
```

将核验过的备份移到加密存储。使用独立项目、空卷和对应角色凭证演练恢复。以下命令仅在全新目标环境执行，保持应用停止并将 `BACKUP_DIR` 指向恢复的文件。

```sh
./scripts/compose.sh up -d --wait postgres
./scripts/compose.sh exec -T postgres \
  pg_restore -U sona_admin -d sonaops --exit-on-error --single-transaction < "$BACKUP_DIR/sonaops.dump"
./scripts/compose.sh up -d --wait
```

外置数据库由 DBA 恢复。切换数据源前停止写入。空 Redis 会重置登录事务与限流计数。再次验收发布版本、OAuth 和撤权。唯一空库基线在重启时检查结构和指纹。遇到漂移应停止操作。兼容版本依次执行 `config --quiet`、`build` 和 `up -d --wait` 升级。基础设施回滚须同时恢复匹配的镜像、配置与数据库。

轮换 Auth 签名密钥时先向所有副本分发新公钥。确认 Gateway 可获取后原子替换 `auth/signing.json`，保留旧公钥。等待最长令牌有效期（最多 15 分钟）和 JWKS 刷新缓冲后移除。服务身份密钥独立轮换。
