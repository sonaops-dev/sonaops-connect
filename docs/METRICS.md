# 运行指标 API

平台仅提供自身指标 API。仓库不包含外部监控、看板、告警规则、告警通知服务或其部署。指标可供部署方的系统采集、展示和判断告警。

## 访问与隔离

Auth、Server、Gateway 的内部监听地址均提供 `GET /metrics`，返回 `text/plain; version=0.0.4`，并设置 `Cache-Control: no-store`。使用部署内部网络访问，示例：

```sh
./scripts/compose.sh exec gateway wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec server wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec auth wget -qO- http://127.0.0.1:28410/metrics
```

这些地址不经 Edge 对外路由。不要将内部 Go 端口直接发布到公网。每个实例提供自己的计数，采集方负责区分实例。Counter 在进程重启后归零，不能用相邻原值差直接判断失败量。

标签只使用固定服务、格式、认证类型、结果和错误分类。应用、开发者、请求 ID、路由、服务地址、令牌和正文不进入指标。需要定位具体请求时，使用有资源权限约束的审计查询。

## 三个服务共用的指标

| 指标 | 类型与含义 |
| --- | --- |
| sonaops_service_ready | Gauge，1 表示依赖和本服务配置均满足就绪要求 |
| sonaops_dependency_up | Gauge，按 service 和 postgres/redis 分类；1 为连通 |
| sonaops_process_heap_bytes | Gauge，Go 堆已分配字节 |
| sonaops_process_goroutines | Gauge，当前 Go 协程数量 |

依赖探测并发执行，总时限为一秒。依赖故障时指标 API 仍返回 200 并报告 0，避免丢失故障原因；业务请求仍遵循既定拒绝策略。不要把指标端点的 HTTP 200 当作业务服务就绪。

## Gateway 请求与认证

| 指标 | 类型与含义 |
| --- | --- |
| sonaops_gateway_requests_active | Gauge，在途业务请求数量 |
| sonaops_gateway_requests_total | Counter，按 json/sse/ndjson/raw/websocket/unmatched 分类 |
| sonaops_gateway_request_results_total | Counter，按固定格式与结果原因分类 |
| sonaops_gateway_request_duration_seconds | Histogram，完整请求时长；流包含其连接寿命 |
| sonaops_gateway_stage_duration_seconds | Histogram，按固定的 `stage` 分阶段统计，缺失值不采样 |
| sonaops_gateway_response_bytes_total | Counter，实际写给下游的字节数 |
| sonaops_gateway_service_authentication_total | Counter，六种认证的成功与失败次数，包含受控联调和探针 |
| sonaops_gateway_oauth_fetches_total | Counter，实际令牌获取成功/失败次数，缓存命中不算获取 |
| sonaops_gateway_oauth_cache_hits_total | Counter，令牌缓存命中次数 |

结果原因直接使用固定的 `termination_reason`，例如 `completed`、`business_rejected`、`service_timeout` 和 `transfer_budget`。配置的业务公开码只作诊断。SSE 握手后的失败仍记录真实原因。

Histogram 的 bucket 为累积计数，单位为秒，包含 +Inf、count 与 sum。普通 JSON 延迟应单独选择 json；不要把长订阅寿命合并为 JSON 请求延迟。

### 网关阶段直方图

仅通过私网指标 API 暴露。请求终止时，`authentication`、`authorization`、`admission`、`request_mapping`、`response_mapping`、`downstream_write` 各按实际进入的阶段累计一次。`service_first_byte`、`service_headers`、`service_attempt`、`retry_wait` 按各次尝试中实际发生的事件分别采样，因此样本数可以不同。桶上界从 0.0001 秒至 30 秒，另有 +Inf。实测为零的阶段会进入首个桶。

除直方图桶的 `le` 外仅有 `stage` 标签。不附加应用、API、请求 ID、版本、URL 或错误文本。指标与审计异步落库独立，排查单条记录缺失时同时检查 `sonaops_gateway_audit_dropped_total` 和队列深度。

### Gateway 连接池等待

私网指标 `sonaops_gateway_pool_waits_total` 和 `sonaops_gateway_pool_wait_seconds_total` 分别累计驱动记录的等待次数与秒数。唯一标签 `dependency` 取 `postgres` 或 `redis`。PostgreSQL 使用 pgxpool 空池后成功获取连接的次数和等待时间，Redis 使用 go-redis 的 WaitCount 和 WaitDurationNs。按同一进程相邻采样求增量。采集健康检查本身也可能使用连接。等待累计值不能直接解释为单请求耗时。

## 发布、证书和审计

| 指标 | 含义 |
| --- | --- |
| sonaops_gateway_desired_generation | 实例已观察到的目标代次，不代表已成功加载 |
| sonaops_gateway_release_generation | 已加载代次 |
| sonaops_gateway_release_pending_seconds | 处于加载失败或等待收敛状态的时间，正常为 0 |
| sonaops_gateway_release_load_failures_total | 快照校验或编译失败次数 |
| sonaops_gateway_certificate_health_available | 是否成功读取证书汇总；为 0 时，其余证书指标不可据此判定健康 |
| sonaops_gateway_certificates_active | 已启用服务与配置中处于 active 状态的客户端证书数 |
| sonaops_gateway_certificates_expired | 上述 active 证书中已经过期的数量 |
| sonaops_gateway_certificate_earliest_expiry_timestamp_seconds | 最早证书失效时间的 Unix 秒数；没有 active 证书时不返回该序列 |
| sonaops_gateway_audit_written_total | 成功写入数据库的调用记录数 |
| sonaops_gateway_audit_dropped_total | 队列满、关闭或数据库写入失败导致的丢弃数量 |
| sonaops_gateway_audit_queued | 等待写入的记录数 |

证书汇总视图只提供数量与时间，不暴露配置 ID、密文或证书私钥。证书指标表示凭证状态，业务回滚不会恢复已撤销的秘密。

部署方可根据依赖为 0、持续不就绪、发布未收敛、证书到期、认证失败、审计丢弃及容量拒绝等信号实现告警。具体阈值应以业务服务目标、采集间隔和实际负载为依据。

SSE 单独提供握手、按流类型标注的终止原因、首事件、连接寿命、事件数、活跃连接及旧代次连接指标。SSE 请求数与响应字节从同一套请求指标读取。详情见 [部署和流式排障](DEPLOYMENT.md)。

## 验证

```sh
go test -race ./internal/gateway ./internal/platform
./tests/acceptance.sh metrics
```

专项从空库启动真实服务，验证三个服务的指标、实际请求计数与耗时、内部端点隔离、数据库和 Redis 失效时的可观察性及恢复，不部署任何外部监控组件。

## 传输终态与服务观察

`sonaops_gateway_execution_outcomes_total{format,outcome}` 与 `sonaops_gateway_service_observations_total{format,result}` 使用固定枚举标签。前者区分完成、拒绝、取消、断开、撤权、过期、资源限制、服务/依赖/内部故障；后者仅 success、failure、ignored。JSON、SSE、NDJSON、Raw 共享执行分类，在公开响应写出结束后记录。实际成功写出的响应字节与 HTTP 提交状态分别统计。控制台请求日志 API 提供必填的 `outcome`、`termination_reason`、`service_observation` 和 `write_outcome_unknown`，界面和概览直接读取执行结果。取消、下游写失败、撤权、过期、资源限制及依赖故障不清空也不累加服务失败数，半开探测忽略后可重新探测。

### 两端工作台与请求日志

Server 的 `internal/server/statistics` 包集中处理滚动窗口、调用聚合和排行。HTTP 入口负责复核主体和资源访问，并按模块返回查询可用性。

工作台的调用统计返回 `retained_from` 和 `comparison_complete`。趋势图标记留存之前的区间，控制台和门户仅在所选区间和上一等长区间均受留存覆盖时显示变化比例。

Server 通过 `GET /manage/admin/overview/workspace` 和 `GET /manage/portal/overview` 聚合 PostgreSQL 审计数据。控制台应用概览授权范围，排行使用活动发布对应的名称、方法和路径。管理员可见网关当前状态与历史发布确认。门户只统计所属应用对当前已发布、已授权公开 API 的访问，可按 `application_id` 筛选。门户概览和 API 文档共用数据库的授权目录，概览在数据库内读取统计需要的元数据。Gateway 在调用判定为成功后立即尝试合并写入该应用最早成功请求的开始时间，处理器最多等待 200 毫秒确认。已记录且无需回填更早时间的调用不参与写入。调用日志与这条独立写入路径各有自己的生命周期。

`range` 采用滚动 UTC 窗口，1h 为 12 × 5 分钟，24h（默认）为 24 × 1 小时，7d 为 28 × 6 小时。当前窗口和紧邻的等长上一窗口均为左闭右开区间。空桶计数为零，成功率和分位数无样本则缺省。

`audit.call_category` 将调用互斥归组，HTTP 状态独立记录。success 且以 completed 或 stream_closed 结束计成功。cancelled、disconnected 计客户端中断。rejected、revoked、expired、resource_limit 计拒绝，包含业务拒绝、参数、权限和限制。其余计系统异常，包括服务、依赖和内部故障。未成功包含后三组。

按网关写入的历史协议计算离散分位数 P50、P95、P99。普通 HTTP 取 JSON 和 Raw 请求总耗时，SSE 和 NDJSON 只取实际产生事件的首事件耗时（可为 0 ms）。WebSocket 与未匹配请求单列。协议及首次成功字段随空库基线创建。

控制台 `top_apis` 分别按请求量、拒绝数、系统异常数和 HTTP P95 排序，每组最多五条。`rejected` 计拒绝数，`http_count` 为普通 HTTP 分位样本数。概览仅通过未成功请求区进入日志，保留 UTC 区间 [from,to)、result_group=unsuccessful 及所选应用。日志独立鉴权，保留协议、结果、终止原因和耗时筛选。门户日志行的 can_debug 要求所属应用已启用、当前公开 API 仍获授权且历史与当前协议都支持调试。

控制台工作台可指定单个 module（traffic、resources、deployment 或 changes）重试该模块，响应仅包含对应字段。流量重试重新计算所选范围及同期。部署仅管理员可读，变更要求管理员或 audit:read。未知、空或重复模块返回 400，越权返回 403，所请求模块全部失败返回 503。

日志查询独立鉴权，支持 RFC 3339 的 `from`、`to`、应用和 API 条件，以及 `result_group`（success、rejected、canceled、errors、unsuccessful）、`outcome`、`termination_reason`、`protocol`（http、stream、websocket、unmatched）和 `min_latency_ms`。流式耗时阈值仅匹配有事件的请求。门户不返回内部服务观测。

完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。

## 日志留存

| Server 私网指标 | 含义 |
|---|---|
| `sonaops_server_call_partition_coverage_seconds` | 从当前时刻至首个缺失 UTC 日分区的秒数。当前分区缺失时为 0 |
| `sonaops_server_call_retention_overdue_seconds` | 最旧的过期调用记录超过已配置截止时间的秒数。无过期记录时为 0 |
| `sonaops_server_retention_failures_total` | 本进程的分区维护、日志清理和临时管理记录清理失败次数 |

运行策略或数据库不可用时省略两项查询指标。Server 每分钟检查分区，每次最多移除一份已完全过期的分区。滚动截止日的分批删除有时间与批次上限，数据库竞争和大幅调整保留日数均可能暂时产生积压。清理与最早可完整观察时间的更新在同一事务执行。授权盘点采用配置、连续 UTC 分区和已执行清理中最严格的起点，延长保留期不会恢复被删除的区间。调用审计队列丢弃须另查 Gateway 的 `sonaops_gateway_audit_dropped_total`。

Gateway 私网的 `sonaops_gateway_application_first_success_pending` 统计本实例待确认的应用数。队列最多保留 4,096 个应用，每批最多写入 128 个。`sonaops_gateway_application_first_success_retries_total` 统计失败后仍保留的写入批次，失败结束后等待一秒再尝试。`sonaops_gateway_application_first_success_deferred_total` 统计部分确认批次中需要延后重试的应用项。数据库跳过被其他事务锁住的应用，这些应用留在队列尾部，一秒后可再次写入，其他可写应用继续处理。`sonaops_gateway_application_first_success_wait_timeouts_total` 统计处理器等待确认超时的次数，`sonaops_gateway_application_first_success_dropped_total` 统计集合已满或关闭时丢弃的候选。处理器等待计入总耗时和活跃请求数，协议各阶段的耗时口径独立。

PostgreSQL 确认后的首次成功时间在 Gateway 崩溃、重启和清理调用日志后仍保留。若 Gateway 在确认前退出，特别是流式响应已经输出、数据依赖异常或等待超时的情况，未写入的候选仍可能丢失。后续成功调用可继续记录进度，写入重试只处理时间标记。

## 服务节点池

每个 Gateway 按当前快照汇总，停用节点不参与统计。以下均为即时值，查询不触发探测。负载均衡只使用本实例的节点状态。

| 指标 | 含义 |
|---|---|
| `sonaops_gateway_service_nodes{state}` | 可选主节点 `primary_ready`、可选备用节点 `backup_ready`、摘除或熔断中不可选的节点 `unavailable` 数量 |
| `sonaops_gateway_services_on_backup` | 无可选主节点且至少有一个可选备用节点的服务数 |
| `sonaops_gateway_services_exhausted` | 所有节点都不可选的服务数 |

可选表示调度器可以接纳新请求。冷却到期且尚未占用半开探测资格的节点可以接纳一次请求。地址、服务标识和凭证不进入标签。定位具体节点可在有权限的服务详情中执行连接测试，结果反映测试时刻的连通性。

## 运营首页的发布变化与服务健康

管理员的部署面板以当前活动快照和紧邻的上一个发布快照为准，分别统计 API 新增、修改、移除数量与服务定义变更数量。按发布快照中稳定 ID 进行比对，单纯的服务变更不会计作 API 定义修改。

展开「当前版本服务健康分析」查看所选时段当前发布版本中已结束的调用。仅将记录了实际执行版本的调用映射到该版本的服务。按失败次数、观测总数、服务 ID 排序显示前五项，并展示失败记录中最常见的终止原因。忽略项不参与服务健康判断。缺失日志、版本切换和在途流会影响可见样本。此处为调用观测，节点实时健康仍由各 Gateway 独立维护。

### Gateway 追踪质量

仅通过私网指标读取。按实例计算相邻采集点的增量，重启后计数归零。指标不包括地址、追踪 ID 或错误文本。

- `sonaops_gateway_trace_sample_ratio` 为实际采样比例配置。无接收端时为 0。
- `sonaops_gateway_trace_requests_total{sampled="true|false"}` 按根请求分类。一个采样请求可产生多个 Span。
- `sonaops_gateway_trace_batches_total{result="success|failure"}` 记录接收端确认与失败批次。
- `sonaops_gateway_trace_spans_total{result="delivered|unconfirmed|dropped"}` 区分确认导出、发送但未完整确认、满队列或停机时未发送。部分确认归入未完整确认，不能据此断言整批丢失。采样排除、尚未结束或待发送的 Span 不计为丢弃。

Server 私网提供全局 `sonaops_webhook_backlog{state="due|waiting_for_endpoint|failed_over_day"}` 和 `sonaops_webhook_oldest_backlog_seconds`，均为瞬时值。`waiting_for_endpoint` 统计已到期、正在等待同端点释放或接管发送租约的待处理投递，属于 due 的子集。空队列的最早积压年龄为 0。结合 pending 和 sending 总数区分无积压及刚入队。`sonaops_webhook_deliveries{state}` 和 `sonaops_webhook_attempts{state}` 分别统计保留期内各状态的投递与尝试，均为 gauge。授权失效等取消记录计入 cancelled。无端点或事件标识。口径见[积压和持续失败](OUTBOUND_EVENTS.md#积压和持续失败)。

`sonaops_webhook_oldest_expired_seconds` 表示存留事件超过到期时间的最长秒数，空积压为 0。`sonaops_webhook_cleanup_removed_events_total` 和 `sonaops_webhook_cleanup_failures_total` 分别记录本实例清理的事件数和失败批次数。
