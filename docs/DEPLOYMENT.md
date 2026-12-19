# Docker Compose 部署与运维

## 主机与配置

使用 Docker Engine、BuildKit、Docker Compose v2.33.1 或更新版本，以及 OpenSSL。Go 1.27.5、Node.js 24 LTS、PostgreSQL 18.7、Redis 8.12.2 和 Nginx 1.30.9 的镜像固定 OCI 摘要。生产和测试使用各自独立的主机、网络、DNS、TLS 证书、签名密钥、数据库、Redis、服务和日志。

```sh
cp .env.example .env
```

编辑 `.env` 中的 `CONSOLE_ORIGIN`、`PORTAL_ORIGIN` 和 `AUTH_ISSUER`。正式部署填写公开 HTTPS 地址，使用小写域名并省略末尾斜线。然后在项目目录运行。

```sh
./scripts/compose.sh up -d --build --wait
```

启动器默认使用项目 `sonaops-connect`，从专用的 10.240.0.0/12 范围为各网桥分配 /28 子网，创建时由 Docker 检查地址重叠并重选候选，保留 Edge 的固定内部地址并据此建立精确信任。生成的数据源密码、认证签名文件、服务加密主密钥及私网凭证默认保存在权限受限的 `.local/sonaops-connect/config`，按服务只读挂载。重复启动复用文件和数据卷。发现已有内置数据卷却缺少凭证时，启动器要求从备份恢复。地址池管理与冲突排查参见 [Docker Compose 网络说明](https://docs.docker.com/compose/how-tos/networking/)。

## 部署前选择数据源

默认同时部署内置 PostgreSQL 和 Redis。已有数据服务时，同时选择外置 PostgreSQL 和 Redis。两种模式的初始化、权限、启停及迁移命令见 [数据源部署](DATA-SERVICES.md)。该选择在首次 `up` 前完成。

## 宿主机 HTTPS 入口

由宿主机反向代理或负载均衡器管理证书、续期、80/443、HTTP 升级到 HTTPS 及 HSTS。项目 Edge 用 HTTP 接收同机代理的请求，只在 `127.0.0.1` 发布三个可配置端口。

| 对外入口 | 传给 Edge 的 Host | 宿主机代理的 HTTP 服务 | Edge 容器端口 |
| --- | --- | --- | --- |
| 运营后台 | `console.connect.example.invalid` | `127.0.0.1:${CONSOLE_PORT}`，默认 `28401` | `28401` |
| 开发者门户 | `developers.connect.example.invalid` | `127.0.0.1:${PORTAL_PORT}`，默认 `28402` | `28402` |
| 公开 API、OAuth 和 OIDC | `api.connect.example.invalid` | `127.0.0.1:${API_PORT}`，默认 `28403` | `28403` |
| 管理 API 和 MCP | `management.connect.example.invalid` | `127.0.0.1:${MANAGEMENT_PORT}`，建议 `28404` | `28404` |

项目自有端口使用 TCP `28400–28419`，生产和测试使用同一编号规则。端口变量只覆盖宿主机回环映射。修改映射时，正式部署要同步宿主机代理目标，本地 HTTP 预览要同步相应的 `CONSOLE_ORIGIN`、`PORTAL_ORIGIN`、`AUTH_ISSUER` 或 `MANAGEMENT_ORIGIN`。Edge 容器的监听端口固定。

上线前确认目标主机上的监听和临时端口范围。Linux 上可用 `ss -ltn` 和 `sysctl net.ipv4.ip_local_port_range net.ipv4.ip_local_reserved_ports` 检查。所选范围位于 IANA 的 TCP 未分配段 `28241–28588`。 [IANA 端口登记表](https://www.iana.org/assignments/service-names-port-numbers/) · [Linux 临时端口配置](https://docs.kernel.org/networking/ip-sysctl.html#ip-variables)

每个域名应转发到所属端口，保留请求的公开 Host、路径和查询串。Edge 对端口与 Host 不匹配的请求返回 421。在宿主机 TLS 虚拟主机中，把下列服务和首部设置应用到对应入口。此处以公开 API 为例。

```nginx
location / {
    proxy_pass http://127.0.0.1:28403;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    client_max_body_size 1g;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_read_timeout 60s;
    proxy_next_service off;
    gzip off;
    proxy_set_header Host $http_host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-For "";
    proxy_set_header X-Forwarded-Host "";
    proxy_set_header Forwarded "";
}
```

公开 API、管理测试台和门户调试经过的每一层代理都应使用这些流式设置。读取超时按相邻数据块之间的空闲时间计算，必须长于 Gateway 向下游发送心跳的间隔。编译器限定该间隔不超过 30 秒。服务保活应短于契约声明的服务空闲超时，该超时最大 300 秒；它与 Gateway 的下游心跳分别计时。重试由 Gateway 根据操作语义控制。验证时使用延迟输出夹具，确认首事件在流结束前可见。

若有更外层的受管负载均衡器，先在宿主机代理限定其可信地址并解析真实连接来源，再重新设置 `X-Real-IP`。项目只从 `EDGE_TRUSTED_PROXY` 指定的一个 TCP 对端接受该头。填写 Edge 容器实际看到的代理源地址。经 Docker NAT 时应先确认映射后的精确地址，避免将能直连 Edge 的共享桥接节点当成可信代理。将宿主机回环端口的访问范围限定在同机受信进程。未配置可信代理时，Edge 使用 TCP 对端的 IP。Edge 按固定配置重建转发协议，覆盖外部请求 ID，并清除其他转发头。Go 服务仅信任启动器为 Edge 保留的内部地址。启用 IP 白名单前，通过真实客户端完成一次允许和一次拒绝测试。

浏览器使用公开 HTTPS origin、Issuer 和安全 Cookie。三个 Go 容器在 Compose 网络内使用 `server:28410`、`auth:28410` 和 `gateway:28410`。Edge 探针为容器内 `127.0.0.1:28409/edge-ready`，Go 探针为各容器内 `127.0.0.1:28410/readyz`。内置 PostgreSQL 和 Redis 分别在私网使用 `5432` 和 `6379`，外置端口由连接 URI 指定。容器内数据库和服务连接各自按目标服务的 TLS 配置运行。真实地址处理参考 [NGINX Real IP 模块](https://nginx.org/en/docs/http/ngx_http_realip_module.html)。

Edge 定期从 Compose DNS 发现 Gateway 容器，并行检查各入口地址的 `/readyz`。每轮探测结束后等待两秒，单个探测超时为两秒。至少一个实例就绪时，公开 API、门户调试和 WebSocket 只选择就绪实例。就绪集合变化时，Edge 校验配置后平滑重新加载 NGINX，由原 worker 处理在途连接。全部实例未就绪或本轮 DNS 无结果时，Edge 改用 Docker DNS 选择一个 Gateway。仍可连接的实例可返回依赖故障或发布未收敛的受控响应。地址不可达或 DNS 无答案时由 Edge 返回上游错误。Edge 关闭上游重试。 [NGINX 平滑重新加载](https://nginx.org/en/docs/control.html#reconfiguration)

Edge 入口监督探测和 NGINX 进程。探测异常会记入容器日志，两秒后重启探测并校验和加载最新结果。重启期间继续使用上次生效的上游地址，期间变更的地址可能导致请求失败。连续三次短时故障会让 Edge 优雅退出，由 Compose 重启。正常退出将 `SIGQUIT` 转给 NGINX，Compose 最多等待 25 秒让在途连接结束。

## 服务网络和运营设置

在运营后台注册服务时填写名称和 HTTP 或 HTTPS 服务地址。可用自定义端口，HTTPS 校验原主机名与证书。公网、企业私网及 IPv4/IPv6 目标的可达性由部署现场 DNS、出站路由和防火墙决定。网关也需要解析三个公开域名和外置数据源域名，以排除这些平台地址。高级区可为空，按需通过 CIDR 收窄目标地址。应用来源 IP 白名单也默认允许。网关自动拒绝回环、云元数据、平台内部网桥、数据源及其他敏感地址，且会在每次新连接前验证解析结果、直连已验证的 IP 并禁用重定向。 [服务接入](SERVICE.md)

后台「Settings」保存平台名称、支持邮箱、会话和应用令牌时长、请求超时、限流及熔断默认值，以及调用和审计日志各自的保留日数。Auth 仅为新浏览器会话和新应用令牌使用修改后的有效期，原会话与令牌按其既有时长处理。API 可覆盖请求策略默认值，服务及其他治理上限约束最终策略。未配置熔断参数的服务继承平台默认值。Server 按已加载配置清理日志。调用日志使用 UTC 日分区，基线和每分钟维护任务预建当天至未来七天的分区，并确保前一天分区可接收迟到的记录。每轮移除一份完全过期的分区，并限时清理跨过滚动保留截止时间的分区。管理审计和临时管理记录由独立的每小时任务清理。通过私网指标检查未来覆盖和过期积压。 [运营设置与发布模型](ARCHITECTURE.md#数据与发布)

### 高级部署

- `./scripts/compose.sh -p <项目名> --env-file <配置文件> <Compose 命令>` 适用于独立项目。可用进程环境变量 `CONFIG_DIR` 指向独立配置目录。
- 需要特殊回环端口时，在实际使用的环境文件里加入 `CONSOLE_PORT`、`PORTAL_PORT` 或 `API_PORT`。需要透传真实客户端 IP 时，按上一节配置 `EDGE_TRUSTED_PROXY`。
- 移除容器并保留数据使用 `./scripts/compose.sh down`。归档数据且无需继续使用项目网桥后，可运行 `./scripts/compose.sh -p <项目名> remove-networks` 移除该项目已经断开连接的专用网桥。
- 外置 PostgreSQL 和 Redis 使用 `./scripts/compose.sh --external-data`。 [数据源配置](DATA-SERVICES.md)


## 安装和验收

以下命令以默认内置模式为例。外置模式在每条命令中传入 `--external-data`。 [数据源部署](DATA-SERVICES.md)

初始迁移一次创建完整约束。首次部署使用空白数据库和独立配置目录。

```sh
./scripts/compose.sh config --quiet
./scripts/compose.sh up -d --build --wait
./scripts/compose.sh ps -a
./scripts/compose.sh logs --tail=40 migrate
```

基线初始化程序成功退出后，Compose 启动三个常驻 Go 服务。Edge 可单独启动，通过 Docker DNS 动态发现各服务。管理服务不可用时，Auth 和 Gateway 继续签发令牌和处理已发布 API。各服务均有健康检查及自动重启，内置 Redis 和 PostgreSQL 使用独立命名卷。Docker 日志按容器轮转，业务调用日志和审计由 PostgreSQL 保留策略清理。

Server 每小时分批清理过期超过 1 天的未提交预览和附属审核、超过 30 天且未被审核引用的独立测试记录，以及超过 7 天没有心跳的实例。发布记录、部署确认历史和仍被引用的证据保留，审计继续遵循独立保留期。

初始化新数据库时，认证服务自动创建 `admin@sonaops.local`。启动器生成 24 字符的随机密码，保存在配置目录下的 `secrets/admin_password`（默认 `.local/sonaops-connect/config/secrets/admin_password`）。在受限终端读取该文件，然后打开 `CONSOLE_ORIGIN` 直接登录。开发者使用 24 小时有效的临时密码登录门户并设置自己的密码。 [账号开通和授权](PUBLISHING.md)

首次启动前如需指定密码，可先运行 `./scripts/init-config.sh .local/sonaops-connect/config`（外置数据源模式加 `--external-data`），然后在受限终端将 `secrets/admin_password` 替换为一行密码。密码至少 8 个字符，凭据文件须对容器内 UID 10001 可读，配置目录须限制宿主机访问。这个文件只用于创建初始账号。

在运营后台的「Settings → Administrator account」可单独修改登录邮箱或密码，也可以退出所有设备。保存修改后，已有会话和未使用的授权码同时失效，请用更新后的凭据重新登录。

```sh
curl -i https://api.connect.example.invalid/api/unknown
curl -fsS https://api.connect.example.invalid/.well-known/openid-configuration
curl -fsS https://api.connect.example.invalid/.well-known/jwks.json
```

启动过程通过受限的凭据文件交付管理员密码。上线前按测试与验收指南跑完整调用和停机检查。[测试与验收](VERIFICATION.md)

如果遗忘管理员密码，在受限终端执行重置命令。命令会撤销已有的管理员浏览器会话和未使用的授权码，并在当前终端输出可直接登录的新密码。

```sh
./scripts/compose.sh exec auth /usr/local/bin/go-entrypoint sonaops reset-admin-password
```

本地预览使用 `./scripts/preview.sh exec auth /usr/local/bin/go-entrypoint sonaops reset-admin-password`。

## 运行、排错与停止

```sh
./scripts/compose.sh ps -a
./scripts/compose.sh logs --tail=100 postgres migrate auth server gateway edge
./scripts/compose.sh exec gateway wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh stop
./scripts/compose.sh start
```

通过 `./scripts/compose.sh exec edge nginx -t` 校验实际加载的 Edge 配置。用响应 `X-Request-ID` 关联 Edge 访问行、网关调用审计和服务日志。Edge 自身返回的 404、413、502、504 使用统一 JSON 信封。基线验证失败时检查连接的数据库、角色权限和 `gateway.schema_baseline`。网关快照拒绝时查看网关日志中的版本代数并核对服务配置，修正后重新发布。401 检查令牌有效期、签发者、凭证状态和时钟，403 检查权限和 IP 白名单，429 检查流量策略，502 或 504 检查服务、映射和超时设置。日常停止和重启保留命名卷。备份、恢复和升级使用同一固定的项目名及配置目录。

### 发布收敛与连接排空

部署前在隔离环境复跑[故障与负载验收](VERIFICATION.md#m23-故障与负载验收)，按实例核对当前版本、摘要、就绪、连接池等待和审计丢弃。网关与数据网络失联后，检查有就绪副本的 Edge 摘除异常实例。恢复时核对活动版本与就绪状态。历史部署状态单独保留。自定义入口、数据库主备与 Redis 故障转移需要在实际部署拓扑另行验证。

发布提交后在版本页核对每个 Gateway 的目标代次、实际代次、就绪状态和最近心跳。`submitted`、`deploying`、`effective` 和 `partially_failed` 分别表示已提交、部署中、全部目标实例生效和部分失败。只有全部目标实例确认同一摘要才算生效。加载失败会立即使 `/readyz` 返回 503，持续未收敛超过 30 秒的实例也拒绝新业务请求。负载均衡器必须按就绪状态摘流。修复部署基线后确认实例重新收敛再恢复流量。剩余容量无法承担业务时，通过已审核的回滚变更集重新发布。

发布切换时，已开始的请求持有所属快照，新请求获取当前快照。流按原契约寿命与令牌到期时间结束，操作最大寿命上限为一小时，应用令牌最长 15 分钟。计划缩容前停止向目标实例分配新请求，观察 `sonaops_gateway_streams_active` 和 `sonaops_gateway_streams_old_generation`。进程收到 SIGTERM 后给予已接收请求 12 秒完成时间，再关闭剩余连接并等待最多 3 秒完成审计与租约释放。Compose 为 Go 服务保留 25 秒停止窗口。意外进程退出的并发租约最长 30 秒失效。

流式请求的 HTTP 200 只表示握手成功。调用日志另记终止码、事件数、字节数和首业务事件耗时。`/metrics` 提供按固定流类型和结果分类的握手、终止、首事件及持续时间直方图，标签不包含应用、请求或事件正文。有限流完成率使用 `outcome="completed"` 相对于已接收有限流的计数，并考虑测量窗口内仍活跃的流。长期订阅的正常关闭和客户端取消分别统计。

## 升级、回滚与恢复

项目采用一份完整的初始数据库定义。从空白数据库、独立 Redis 实例和新配置目录部署。数据库、镜像、契约编译摘要和配置文件共同组成一套交付基线。初始化程序将唯一 SQL 基线和其 SHA-256 指纹写入同一事务。再次启动时校验 SQL 指纹和逻辑结构。关系、列、约束、索引、视图、触发器、例程、平台角色或权限发生漂移时，程序输出首个发现不匹配的对象并中止。活动发布指针及其目录必须相互对应。日志子分区按运行时间维护，独立于静态结构校验。验证后补齐调用日志分区并检查当前 UTC 日的分区，避免长期停机后的请求先于日志准备进入。

部署前保留 Git 版本及当前镜像标识，完成 PostgreSQL 和配置备份。应用镜像由 Compose 构建命名，留档可为已验收的镜像另建标签。运行 `config --quiet`、`build`、`up -d --wait`，然后执行入口和服务验收。登记 Git 提交、镜像标签和 `./scripts/compose.sh images --format json` 的镜像标识。应用镜像和数据库备份以同一基线为单位保管。发布快照回滚从运营后台执行，实时权限和签名密钥继续按当前状态生效。

```sh
umask 077
./scripts/compose.sh exec -T postgres pg_dump -U sona_admin -Fc sonaops > sonaops.dump
./scripts/compose.sh exec -T postgres pg_restore --list < sonaops.dump
```

同时保存 `.env`、配置目录（默认 `.local/sonaops-connect/config`，尤其是当前加密主密钥和签名密钥）、证书或证书自动化所需配置和明确的 Git / 镜像标记。密钥和备份应在独立介质加密保存。恢复时先用原始角色凭证在新空卷初始化 PostgreSQL 角色，保持目标应用停止并执行恢复。

```sh
./scripts/compose.sh up -d --wait postgres
./scripts/compose.sh exec -T postgres \
  pg_restore -U sona_admin -d sonaops --exit-on-error --single-transaction < sonaops.dump
./scripts/compose.sh up -d --wait
```

PostgreSQL 是业务记录和发布状态的来源。Redis 可从空卷重建，登录事务和限流计数会重新开始。恢复后验证管理员登录、发布版本、OAuth 换令牌、一次调用和一次撤权。

### 签名密钥轮换

`auth/signing.json` 的 `active` 是当前 key ID，`seed` 是 32 字节 Ed25519 私钥种子，均使用部署提供的安全随机数。可用 `public` 保留其他 key ID 对应的 Ed25519 公钥，编码使用无填充 base64url。从现有 JWKS 得到旧公钥。多副本先向所有副本发布新公钥，确认每个网关已可取得它，再原子替换签名密钥文件并保留旧公钥。等待轮换前签发的最长令牌有效期和 JWKS 刷新缓冲后移除旧公钥。应用令牌最长 15 分钟。网关的服务身份密钥独立轮换，协调服务接受新旧密钥的交接窗口。

### 结构化契约基线

从空 PostgreSQL 数据库初始化结构化契约基线。首次联调使用独立 Compose 项目、数据卷和配置目录。公开业务入口统一使用 `/api/…`。生产和测试分别部署。应用恢复时，镜像必须与其数据库和快照格式配套。

运行指标 API 的字段、单位、隐私边界和故障语义见 [指标说明](METRICS.md)。平台仅提供指标，不包含外部监控或告警服务的部署。

## Gateway 分布式追踪

每个公开业务调用都从 Gateway 建立新的 Trace，向业务服务发送 W3C `traceparent`。在控制台的调用日志中展开单条记录的诊断信息，复制追踪 ID 到接收端检索。服务应用需要提取该头，配置自己的 OpenTelemetry SDK 和导出器，才能在同一 Trace 中看到应用内部调用。网关不部署追踪存储或监控系统。

- 默认 `GATEWAY_OTLP_TRACES_ENDPOINT` 为空。网关记录 Trace ID 和自身 Span ID，继续传播上下文，采样标志为 00，不向外导出。
- 启用时在 Gateway 的部署环境指定完整 HTTPS 接收地址，例如 `GATEWAY_OTLP_TRACES_ENDPOINT=https://collector.example.org:4318/v1/traces`。该地址由部署方维护，须使用网关信任的证书，不接受 URL 凭证、查询参数或片段。禁止重定向。网关以 OTLP/HTTP Protobuf 批量导出全部采样的业务请求，采样标志为 01，服务名为 `sonaops-gateway`。启用前确认接收端容量和数据保留要求。
- 设置 `GATEWAY_TRACE_SAMPLE_RATIO` 控制根请求采样比例，范围 0 到 1，默认 1。例如 0.1 表示约 10% 的根追踪。每次重试继承同一采样决定。比例为 0 或未配置接收地址时，追踪 ID 仍用于关联审计，出站采样标志为 00。非法比例将阻止 Gateway 启动。
- 每批最多 256 个 Span，队列最多 2048 个，每秒定时导出，单次超时 2 秒，不重试。停机最多等待 3 秒刷新队列。接收端不可用或队列满时可能丢失追踪，独立的数据库审计、运行指标和业务响应不等待导出。
- 公网入口遵循 [W3C Trace Context 的重建规则](https://www.w3.org/TR/trace-context/#mutating-the-traceparent-field)，即使经过 Edge 也不信任入站 Trace ID 和采样决策。忽略来访者的 `traceparent`、`tracestate` 和 `baggage`。业务认证头不能占用这些名称。
- `gateway.request` 覆盖至实际交付终态。固定属性包括请求 ID、API ID、已加载的版本、响应格式、状态、结果与终止原因。已观测的鉴权、授权、准入、请求和响应映射及下游写入分别汇总微秒数，长连接不逐消息创建 Span。每次业务出站生成独立的 `service.request` 子 Span，测量至收到响应头、WebSocket 升级或传输失败。重试共享 Trace ID，使用不同子 Span ID。服务应用看到的父 ID 对应该次出站 Span。配置探测、OAuth 令牌获取和控制面调试不属于业务尝试。
- 导出不携带 URL、凭证、任意头、正文或原始错误文本。追踪 ID 不能作为身份凭证。接收端和下游仍须独立配置访问权限及脱敏。参见 [OpenTelemetry Go 导出器](https://opentelemetry.io/docs/languages/go/exporters/)。
