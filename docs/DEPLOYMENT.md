# Docker Compose 部署与运维

## 主机与配置

使用 Docker Engine、BuildKit、Docker Compose v2.24.4 或更新版本，以及 OpenSSL。Go 1.27.5、Node.js 24 LTS、PostgreSQL 18.7、Redis 8.12.2 和 Nginx 1.30.9 的镜像固定 OCI 摘要。生产和测试使用各自独立的主机、网络、DNS、TLS 证书、签名密钥、数据库、Redis、上游和日志。

```sh
cp .env.example .env
./scripts/init-config.sh /srv/sonaops-openapi/config
```

编辑 `.env`，填写三个 HTTPS origin、独立的内部服务子网及 Edge 在该子网的固定地址 `PROXY_IP`。Origin 使用小写域名，省略末尾斜线。配置目录由部署帐号管理。运行进程通过 Docker 只读挂载读取各自的连接凭证和密钥。

## 部署前选择数据源

默认同时部署内置 PostgreSQL 和 Redis。已有数据服务时，同时选择外置 PostgreSQL 和 Redis。两种模式的初始化、权限、启停及迁移命令见 [数据源部署](DATA-SERVICES.md)。该选择在首次 `up` 前完成。

## 宿主机 HTTPS 入口

由宿主机反向代理或负载均衡器管理证书、续期、80/443、HTTP 升级到 HTTPS 及 HSTS。项目 Edge 用 HTTP 接收同机代理的请求，只在 `127.0.0.1` 发布三个可配置端口。

| 对外入口 | 传给 Edge 的 Host | 宿主机代理的 HTTP 上游 | Edge 容器端口 |
| --- | --- | --- | --- |
| 运营后台 | `console.openapi.example.invalid` | `127.0.0.1:${CONSOLE_PORT}`，默认 `28401` | `28401` |
| 开发者门户 | `developers.openapi.example.invalid` | `127.0.0.1:${PORTAL_PORT}`，默认 `28402` | `28402` |
| 公开 API、OAuth 和 OIDC | `api.openapi.example.invalid` | `127.0.0.1:${API_PORT}`，默认 `28403` | `28403` |

项目自有端口使用 TCP `28400–28419`，生产和测试使用同一编号规则。三个端口变量只覆盖宿主机回环映射。修改映射时，正式部署要同步宿主机代理目标，本地 HTTP 预览要同步相应的 `CONSOLE_ORIGIN`、`PORTAL_ORIGIN` 或 `AUTH_ISSUER`。Edge 容器的监听端口固定。

上线前确认目标主机上的监听和临时端口范围。Linux 上可用 `ss -ltn` 和 `sysctl net.ipv4.ip_local_port_range net.ipv4.ip_local_reserved_ports` 检查。所选范围位于 IANA 的 TCP 未分配段 `28241–28588`。 [IANA 端口登记表](https://www.iana.org/assignments/service-names-port-numbers/) · [Linux 临时端口配置](https://docs.kernel.org/networking/ip-sysctl.html#ip-variables)

每个域名应转发到所属端口，保留请求的公开 Host、路径和查询串。Edge 对端口与 Host 不匹配的请求返回 421。在宿主机 TLS 虚拟主机中，把下列上游和首部设置应用到对应入口。此处以公开 API 为例。

```nginx
location / {
    proxy_pass http://127.0.0.1:28403;
    proxy_set_header Host $http_host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-For "";
    proxy_set_header X-Forwarded-Host "";
    proxy_set_header Forwarded "";
}
```

若有更外层的受管负载均衡器，先在宿主机代理限定其可信地址并解析真实连接来源，再重新设置 `X-Real-IP`。项目只从 `EDGE_TRUSTED_PROXY` 指定的一个 TCP 对端接受该头。填写 Edge 容器实际看到的代理源地址。经 Docker NAT 时应先确认映射后的精确地址，避免将能直连 Edge 的共享桥接节点当成可信代理。将宿主机回环端口的访问范围限定在同机受信进程。未配置可信代理时，Edge 使用 TCP 对端的 IP。Edge 按固定配置重建转发协议，覆盖外部请求 ID，并清除其他转发头。Go 服务仅信任 `PROXY_IP` 对应的 Edge。启用 IP 白名单前，通过真实客户端完成一次允许和一次拒绝测试。

浏览器使用公开 HTTPS origin、Issuer 和安全 Cookie。三个 Go 容器在 Compose 网络内使用 `server:28410`、`auth:28410` 和 `gateway:28410`。Edge 探针为容器内 `127.0.0.1:28409/edge-ready`，Go 探针为各容器内 `127.0.0.1:28410/readyz`。内置 PostgreSQL 和 Redis 分别在私网使用 `5432` 和 `6379`，外置端口由连接 URI 指定。容器内数据库和上游连接各自按目标服务的 TLS 配置运行。真实地址处理参考 [NGINX Real IP 模块](https://nginx.org/en/docs/http/ngx_http_realip_module.html)。

上游为空时保留 `gateway/targets.json` 的 `{}` 和空的 `UPSTREAM_NAMES`。接入时由部署人员更新这两处配置，再重建网关和管理服务容器。在网关文件中为每个上游填入固定的 HTTPS origin、独立的 base64url 无填充随机密钥及目标 CIDR。上游须验证网关签名、受众、有效期和应用身份，并在该身份下执行自身数据权限。实际配置不得包含通配目标。网关在 `egress` 网络出站，主机防火墙只开放批准的上游地址，证书由系统信任根校验。

## 安装和验收

以下命令以默认内置模式为例。外置模式在每条命令中附带同一组 [Compose 配置文件](DATA-SERVICES.md)。

```sh
docker compose -p sonaops-openapi config --quiet
docker compose -p sonaops-openapi up -d --build --wait
docker compose -p sonaops-openapi ps -a
docker compose -p sonaops-openapi logs --tail=40 migrate
```

Goose 迁移成功退出后，Compose 启动三个常驻 Go 服务。Edge 可单独启动，通过 Docker DNS 动态发现各服务。管理服务不可用时，Auth 和 Gateway 继续签发令牌和处理已发布 API。各服务均有健康检查及自动重启，内置 Redis 和 PostgreSQL 使用独立命名卷。Docker 日志按容器轮转，业务调用日志和审计由 PostgreSQL 保留策略清理。

初始化新数据库时，认证服务自动创建 `admin@sonaops.local`，并将随机初始密码输出一次。使用有权限的终端查看输出。

```sh
docker compose -p sonaops-openapi logs auth
```

打开 `CONSOLE_ORIGIN` 登录。按页面提示再次输入初始密码并设置 14 至 72 字节的新密码。登录后可以创建开发者邀请，开发者通过门户接受邀请并创建应用。

在运营后台的「Settings → Administrator account」可修改登录邮箱或密码。保存时须输入当前密码。保存后使用更新后的凭据重新登录，已有会话和未使用的授权码同时失效。

```sh
curl -i https://api.openapi.example.invalid/openapi/unknown
curl -fsS https://api.openapi.example.invalid/.well-known/openid-configuration
curl -fsS https://api.openapi.example.invalid/.well-known/jwks.json
```

容器日志包含初始密码。限制日志的访问权限，并在转发到集中日志系统前过滤密码输出行。上线前按测试与验收指南跑完整调用和停机检查。[测试与验收](VERIFICATION.md)

如果错过初始输出或遗忘管理员密码，在受限终端执行重置命令。命令会撤销已有的管理员浏览器会话和未使用的授权码，并在当前终端输出新的临时密码。下次登录时需要再次改密。

```sh
docker compose -p sonaops-openapi exec auth /usr/local/bin/go-entrypoint sonaops reset-admin-password
```

本地预览使用 `./scripts/preview.sh exec auth /usr/local/bin/go-entrypoint sonaops reset-admin-password`。

## 运行、排错与停止

```sh
docker compose -p sonaops-openapi ps -a
docker compose -p sonaops-openapi logs --tail=100 postgres migrate auth server gateway edge
docker compose -p sonaops-openapi exec gateway wget -qO- http://127.0.0.1:28410/metrics
docker compose -p sonaops-openapi stop
docker compose -p sonaops-openapi start
```

通过 `docker compose -p sonaops-openapi exec edge nginx -t` 校验实际加载的 Edge 配置。用响应 `X-Request-ID` 关联 Edge 访问行、网关调用审计和上游日志。Edge 自身返回的 404、413、502、504 使用统一 JSON 信封。迁移失败时先查 PostgreSQL 日志、角色权限及 Goose 版本表。网关快照拒绝时查看网关日志中的版本代数并核对上游配置，修正后重新发布。401 检查令牌有效期、签发者、凭证状态和时钟，403 检查权限和 IP 白名单，429 检查流量策略，502 或 504 检查上游、映射和超时设置。日常停止和重启保留命名卷。备份、恢复和升级使用同一固定的项目名及配置目录。

## 升级、回滚与恢复

管理员初始化结构已纳入初始迁移。使用此前代码创建的本地预览数据库需要通过新卷部署，因为 Goose 按版本记录已执行的迁移。

从宿主机端口 `42185/42186/9201` 迁移时，在同一次部署更新 Edge 和全部 Go 容器，并将正式代理的 HTTP 目标改为 `28401/28402/28403`。正式域名、Issuer 和回调地址保持原值。本地预览修改 `.local/preview.env` 中的三个 origin 和已有的端口覆盖，再用原项目运行 `./scripts/preview.sh up -d --build --wait`。保留原有卷和配置目录。浏览器需重新登录，应用使用原凭证向新的本地 Issuer 换取令牌。

从旧版项目内终止 TLS 的部署升级时，先准备宿主机代理的证书与三个域名路由，再在维护窗口将 80/443 从旧 Edge 移交给宿主机代理。移除旧的 `TLS_DIR` 与 `PUBLIC_BIND` 配置。预览与正式部署均使用 `compose.yaml` 的 HTTP 入口配置。

升级前保留旧 Git 版本和镜像标记，完成 PostgreSQL 和配置备份。从新版本设置唯一的 `RELEASE_TAG`，运行 `config --quiet`、`build`、`up -d --wait`，检查迁移代码与数据库版本，再执行入口和授权验收。每次发布将 Git 提交、镜像标签和 `docker compose -p sonaops-openapi images --format json` 的镜像标识存入运维记录。升级依赖时更新对应的版本和 digest，先在物理隔离的测试设施跑回归。已发布 API 的配置回滚通过后台选择历史版本。快照格式升级先部署支持新旧格式的读取方，确认网关指标后再升级写入方。升级 PostgreSQL schema 使用后向兼容的新增迁移和后续收紧，在维护窗口内完成互不兼容的改动。服务镜像回滚要求旧程序与当前 schema 和活动快照兼容。需要恢复不兼容 schema 时，在维护窗口恢复升级前备份并回到对应代码和镜像，恢复演练使用另一个独立空栈。

```sh
umask 077
docker compose -p sonaops-openapi exec -T postgres pg_dump -U sona_admin -Fc sonaops > sonaops.dump
docker compose -p sonaops-openapi exec -T postgres pg_restore --list < sonaops.dump
```

同时保存 `.env`、`CONFIG_DIR`、证书或证书自动化所需配置和明确的 Git / 镜像标记。密钥和备份应在独立介质加密保存。恢复时先用原始角色凭证在新空卷初始化 PostgreSQL 角色，保持目标应用停止并执行恢复。

```sh
docker compose -p sonaops-openapi up -d --wait postgres
docker compose -p sonaops-openapi exec -T postgres \
  pg_restore -U sona_admin -d sonaops --exit-on-error --single-transaction < sonaops.dump
docker compose -p sonaops-openapi up -d --wait
```

PostgreSQL 是业务记录和发布状态的来源。Redis 可从空卷重建，登录事务和限流计数会重新开始。恢复后验证管理员登录、发布版本、OAuth 换令牌、一次调用和一次撤权。

### 签名密钥轮换

`auth/signing.json` 的 `active` 是当前 key ID，`seed` 是 32 字节 Ed25519 私钥种子，均使用部署提供的安全随机数。可用 `public` 保留其他 key ID 对应的 Ed25519 公钥，编码使用无填充 base64url。从现有 JWKS 得到旧公钥。多副本先向所有副本发布新公钥，确认每个网关已可取得它，再原子替换签名密钥文件并保留旧公钥。至少等待五分钟的令牌有效期和 JWKS 刷新缓冲后移除旧公钥。网关的上游身份密钥独立轮换，协调上游接受新旧密钥的交接窗口。
