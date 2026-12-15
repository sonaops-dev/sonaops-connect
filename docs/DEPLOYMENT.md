# Docker Compose 部署与运维

## 主机与配置

使用 Docker Engine 及 BuildKit、Docker Compose v2.24.4 或更新版本、OpenSSL 和具备三条域名证书的 TLS 终止配置。镜像使用 Go 1.27.5、Node.js 24 LTS、PostgreSQL 18.7、Redis 8.12.2 和 Nginx 1.30.9。Compose 和 Dockerfile 固定上游 OCI 镜像摘要。生产和测试使用各自独立的主机、实际网络、DNS、TLS 证书、身份签名密钥、数据库、Redis、上游和日志。Compose 项目名用于标识单台主机上的部署资源。跨环境隔离通过基础设施落实。

部署前将运营后台、开发者门户、公开 API 三个域名解析到 Nginx。建议从管理网段或 VPN 访问运营后台。配置三个不同的 HTTPS origin，省略末尾斜线。Nginx 监听 80 做 HTTPS 跳转，443 提供服务。PostgreSQL 5432、Redis 6379、Go 9201 和 Nginx 的本地健康端口 8090 都只在容器内部使用。

```sh
cp .env.example .env
./scripts/init-config.sh /srv/sonaops-openapi/config
mkdir -p /srv/sonaops-openapi/tls
```

编辑 `.env`，填写三个域名、独立的内部服务子网及 Nginx 固定地址。将涵盖三个域名的证书链和私钥放入 `TLS_DIR` 的 `fullchain.pem` 与 `privkey.pem`。证书更新后执行 `docker compose -p sonaops-openapi exec edge nginx -s reload`。对外入口前有其他负载均衡器时，须按运维方明确的可信代理和 NAT 拓扑配置 Nginx 源 IP 解析。在原生 Compose 配置里，Nginx 从 TCP 对端取客户端地址并覆盖请求头，应用只信任配置的 Nginx IP。

`CONFIG_DIR` 由 `init-config.sh` 生成，各文件内容使用随机值。外层目录权限为 `0700`，只授予部署进程和受控运维帐号。单个密钥文件由 Docker 只读挂载到指定容器，容器内非 root 进程可读自己的密钥。Redis 和数据库使用各自服务账号的随机凭证。数据库超级用户用于初始化和受控运维，DDL 使用 `sona_migrate`，三个常驻进程使用独立最小权限账号。密钥目录和证书私钥应进入受控备份和保管系统。

上游为空时保留 `gateway/targets.json` 的 `{}` 和空的 `UPSTREAM_NAMES`。接入时由部署人员更新这两处配置，再重建网关和管理服务容器。在网关文件中为每个上游填入固定的 HTTPS origin、独立的 base64url 无填充随机密钥及目标 CIDR。上游须验证网关签名、受众、有效期和应用身份，并在该身份下执行自身数据权限。实际配置不得包含通配目标。网关在 `egress` 网络出站，主机防火墙只开放批准的上游地址，证书由系统信任根校验。

## 安装和验收

```sh
docker compose -p sonaops-openapi config --quiet
docker compose -p sonaops-openapi up -d --build --wait
docker compose -p sonaops-openapi ps -a
docker compose -p sonaops-openapi logs --tail=40 migrate
```

Goose 迁移成功退出后，Compose 启动三个常驻 Go 服务。它们和 Nginx 均有健康检查及自动重启，Redis AOF 和 PostgreSQL 按项目使用命名卷。Docker 日志按容器轮转。业务调用日志和审计由 PostgreSQL 保留策略清理。

在运营后台输入 `CONFIG_DIR/secrets/bootstrap_token` 的值，创建管理员账号并通过统一登录入口登录。用管理员创建开发者邀请，门户使用邀请设置密码后创建应用。从安全终端验收公开入口。

```sh
curl -i https://api.openapi.example.invalid/openapi/unknown
curl -fsS https://api.openapi.example.invalid/.well-known/openid-configuration
curl -fsS https://api.openapi.example.invalid/.well-known/jwks.json
```

首个管理员创建后初始化入口关闭。配置管理员、开发者和应用凭证时使用密码保管系统。上线前按 [测试与验收](VERIFICATION.md) 跑完整调用和停机检查。

## 统一选择 PostgreSQL 和 Redis 的部署方式

默认由 `compose.yaml` 同时部署 PostgreSQL 和 Redis。已有数据服务时，叠加一份配置同时切换两者。后续的 `config`、`up`、`logs` 等命令使用同一组配置文件。

| 数据源 | Compose 参数 |
| --- | --- |
| 两者均内置 | `-f compose.yaml` |
| 两者均外置 | `-f compose.yaml -f deploy/compose.external-data.yaml` |

外置模式将两个内置服务放入默认停用的 `bundled-data` 配置档。按表中参数启动即可。迁移容器仍会执行，常驻服务的就绪检查仍检查实际连接的 PostgreSQL 和 Redis。

外部 PostgreSQL 使用专属数据库和四个独立账号 `sona_migrate`、`sona_server`、`sona_auth`、`sona_gateway`。在目标专属数据库首次部署前，由 DBA 参照 `deploy/postgres-init.sh` 建立角色和权限。该脚本支持传入 `POSTGRES_USER`、`POSTGRES_DB` 和 `SONAOPS_DB_SECRETS_DIR`，并使用标准 libpq 环境变量连接。角色已存在时由 DBA 检查并补齐所需授权。运行时连接账号仅获得相应服务权限，数据库管理账号由运维保管。

在 `CONFIG_DIR/secrets/` 下为外部 PostgreSQL 创建 `external_db_migrate`、`external_db_server`、`external_db_auth`、`external_db_gateway` 文件，每个文件写入对应账号的一行连接 URI。生产使用 `postgresql://账号:凭证@主机:5432/数据库?sslmode=verify-full`，数据库证书应由容器信任的 CA 签发。外部 Redis 在同一目录建立 `external_redis`，使用 `rediss://账号:凭证@主机:端口/0` 连接受保护的实例。URI 中的保留字符需百分号编码。每个文件应位于受保护的配置目录，并可由容器内 UID 10001 读取。为每个物理环境分配独立的 Redis 实例，确认 Redis 支持普通单主连接、限流脚本和配置通知命令。

切换模式时安排维护窗口，停止写入后完成 PostgreSQL 备份并恢复到已准备好角色的目标库。用原配置执行 `docker compose down` 保留旧命名卷，再用相同项目名和新的配置文件执行 `up -d --build --wait` 并验收。旧卷保留到回滚窗口结束。Redis 可以从空实例开始，限流计数和 Redis 中的短期状态会重新建立。外部 PostgreSQL 使用 DBA 工具或托管服务备份恢复，以下容器内备份命令仅用于内置模式。

## 运行、排错与停止

```sh
docker compose -p sonaops-openapi ps -a
docker compose -p sonaops-openapi logs --tail=100 postgres migrate auth server gateway edge
docker compose -p sonaops-openapi exec gateway wget -qO- http://127.0.0.1:9201/metrics
docker compose -p sonaops-openapi stop
docker compose -p sonaops-openapi start
```

迁移失败时先查 PostgreSQL 日志、角色权限及 Goose 版本表。网关快照拒绝时查看网关日志中的版本代数并核对上游配置，修正后重新发布。401 检查令牌有效期、签发者、凭证状态和时钟，403 检查权限和 IP 白名单，429 检查流量策略，502 或 504 检查上游、映射和超时设置。日常停止和重启保留命名卷。备份、恢复和升级使用同一固定的项目名及配置目录。

## 升级、回滚与恢复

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
