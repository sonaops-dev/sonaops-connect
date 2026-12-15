# PostgreSQL 与 Redis 部署方式

在部署时为同一套平台选择内置或外部数据服务。生产与测试各自使用专属数据库、独立 Redis 实例、账号凭证和备份。

| 部署方式 | Compose 文件 |
| --- | --- |
| 同时启动 PostgreSQL 与 Redis | `compose.yaml` |
| 连接已有的 PostgreSQL 与 Redis | `compose.yaml` 加 `deploy/compose.external-data.yaml` |

内置方式会初始化数据库角色，并由 Compose 管理 PostgreSQL、Redis 和各自的命名卷。外部方式的 Compose 服务只有 Nginx、迁移、认证、管理和网关。数据服务及数据卷由其各自的运维流程管理。迁移容器先运行，三个常驻服务的就绪检查会探测外部连接。

## 启动内置数据服务

```sh
docker compose -p sonaops-openapi -f compose.yaml config --services
docker compose -p sonaops-openapi -f compose.yaml up -d --build --wait
docker compose -p sonaops-openapi -f compose.yaml ps -a
docker compose -p sonaops-openapi -f compose.yaml stop
```

使用同组文件恢复启动。需要移除容器时使用 `down` 保留命名卷。内置 PostgreSQL 的备份和恢复命令见 [部署运维](DEPLOYMENT.md)。

## 准备外部数据服务并启动

1. 由 DBA 创建专属数据库及 `sona_migrate`、`sona_server`、`sona_auth`、`sona_gateway` 四个登录角色，参照 `deploy/postgres-init.sh` 配置权限。先确认数据库名和连接目标。首次创建角色时可设置 `PGHOST`、`PGPORT`、`PGSSLMODE` 等 libpq 连接参数，并让 `POSTGRES_USER`、`POSTGRES_DB`、`SONAOPS_DB_SECRETS_DIR` 指向运维账号、专属数据库及保存角色随机密码的受保护目录。已有角色由 DBA 核对权限。 [初始化脚本](../deploy/postgres-init.sh)
2. 在 `CONFIG_DIR/secrets` 建立对应五个连接文件，每个文件保存一行完整 URI。文件由 Docker 只读挂载，并需能被容器内 UID 10001 读取。父目录应限制为部署账号和受控运维账号可读。
3. 为容器配置到数据服务的 DNS、路由和防火墙许可。使用可信 CA 签发的证书。外部 Redis 实例需支持普通单主连接、限流脚本和发布订阅。

| 连接文件 | 连接账号或用途 |
| --- | --- |
| `external_db_migrate` | `sona_migrate`，只挂载到迁移容器 |
| `external_db_server` | `sona_server` |
| `external_db_auth` | `sona_auth` |
| `external_db_gateway` | `sona_gateway` |
| `external_redis` | 平台专属 Redis 账号或有认证的实例连接 |

生产 PostgreSQL URI 使用 `postgresql://账号:密码@主机:5432/数据库?sslmode=verify-full`，Redis URI 使用 `rediss://账号:密码@主机:6379/0`。连接 URI 中的保留字符需要百分号编码。连接文件应与应用签名密钥和上游主密钥一起纳入加密备份。外部部署的边缘代理与域名配置参见 [部署运维](DEPLOYMENT.md)。

```sh
docker compose -p sonaops-openapi -f compose.yaml -f deploy/compose.external-data.yaml config --services
docker compose -p sonaops-openapi -f compose.yaml -f deploy/compose.external-data.yaml up -d --build --wait
docker compose -p sonaops-openapi -f compose.yaml -f deploy/compose.external-data.yaml ps -a
docker compose -p sonaops-openapi -f compose.yaml -f deploy/compose.external-data.yaml stop
```

后续查日志、重启和停止都使用同一个项目名和同一组 Compose 文件。运行 `./tests/external-data.sh` 可在独立 Compose 项目中验证外部拓扑、空库迁移、登录与 OAuth、重启和数据持久化。该验证使用本机隔离容器的连接，生产 TLS 连接仍需在实际部署时验收。

## 同一数据库基线的数据源迁移

安排维护窗口并停止写入。先备份 PostgreSQL，再在已准备好角色的外部数据库演练恢复。使用原 Compose 文件执行 `down` 并保留原命名卷。更新连接文件和 Compose 参数，部署后核对管理员、发布版本、组件就绪状态及 OAuth 凭证。外部 PostgreSQL 由 DBA 或托管服务执行备份和恢复。外部 Redis 可从空实例开始，限流计数和登录事务随新请求建立。
