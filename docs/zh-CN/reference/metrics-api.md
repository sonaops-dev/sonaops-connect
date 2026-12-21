# 私网指标 API

[English](../../reference/metrics-api.md) · **简体中文**

Auth、Server 和 Gateway 在内部监听地址提供 `GET /metrics`。响应为 `text/plain; version=0.0.4` 和 `Cache-Control: no-store`。Edge 不路由指标。保持 28410 端口私有。按实际部署附加 Compose 参数。

```sh
./scripts/compose.sh exec gateway wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec server wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec auth wget -qO- http://127.0.0.1:28410/metrics
```

分实例采集。计数器在重启后归零，仪表值反映当前状态。计算分位数前先合并兼容实例的直方图桶。以响应中的 TYPE 和标签为准。标签避免请求 ID、令牌和正文。外部监控与告警由部署方管理。

## 服务健康

- `sonaops_service_ready` 为 1 表示依赖和本地配置就绪。`sonaops_dependency_up` 按服务区分 PostgreSQL 和 Redis 连通性。
- `sonaops_process_heap_bytes` 和 `sonaops_process_goroutines` 分别表示 Go 堆已分配字节和当前协程数。

## Gateway 指标

以下名称均加前缀 `sonaops_gateway_`。例如比较同一实例的 `sonaops_gateway_desired_generation` 和 `sonaops_gateway_release_generation`。

| 后缀 | 含义 |
| --- | --- |
| `requests_active`、`requests_total`、`request_results_total` | 在途数、按格式累计数、按格式和原因分类的结果 |
| `request_duration_seconds`、`response_bytes_total` | 含流寿命的完整耗时和实际写出字节 |
| `stage_duration_seconds` | 仅统计实际阶段，尝试与重试等待每次调用可多次采样 |
| `pool_waits_total`、`pool_wait_seconds_total` | 按 `dependency` 统计驱动等待次数和秒数 |
| `execution_outcomes_total`、`service_observations_total` | 交付分类与独立熔断观测 |
| `service_authentication_total`、`oauth_fetches_total`、`oauth_cache_hits_total` | 含探测的认证、实际换令牌和缓存命中 |
| `release_pending_seconds`、`release_load_failures_total` | 等待收敛时间和快照加载失败数 |
| `service_nodes`、`services_on_backup`、`services_exhausted` | 各状态节点、使用备用节点及无可用节点的服务数 |
| `certificate_health_available`、`certificates_active`、`certificates_expired`、`certificate_earliest_expiry_timestamp_seconds` | 先核对汇总可用性，无活动证书时省略最早过期时间 |
| `audit_written_total`、`audit_dropped_total`、`audit_queued` | 已持久化、丢失和排队审计记录 |
| `streams_active`、`streams_old_generation` | 排空时的活跃流与旧代次流 |
| `stream_handshakes_total`、`stream_outcomes_total`、`stream_events_total` | 分别观察握手、终态和事件量 |
| `stream_first_event_seconds`、`stream_duration_seconds` | 首业务事件与完整流寿命 |
| `trace_sample_ratio`、`trace_requests_total`、`trace_spans_total`、`trace_batches_total` | 采样、请求与导出情况 |

对于 `application_first_success_`，查看 `pending`、`retries_total`、`deferred_total`、`wait_timeouts_total` 和 `dropped_total`。已确认的首次成功时间在日志清理后保留，尚未确认的记录可能随进程退出丢失。

## Server 与投递

- `sonaops_server_call_partition_coverage_seconds` 表示到首个缺失 UTC 分区的秒数，0 表示当前分区缺失。`sonaops_server_call_retention_overdue_seconds` 表示最旧记录逾期秒数。数据库或策略故障时两者可能缺失。检查 `sonaops_server_retention_failures_total`。
- `sonaops_webhook_backlog` 包含 `due`、其子集 `waiting_for_endpoint` 和 `failed_over_day`。结合 `sonaops_webhook_oldest_backlog_seconds`、`sonaops_webhook_deliveries` 与 `sonaops_webhook_attempts`（按状态留存的数量）判断。各 Server 副本重复报告全局值。
- 对照 `sonaops_webhook_oldest_expired_seconds` 和进程级 `sonaops_webhook_cleanup_removed_events_total`、`sonaops_webhook_cleanup_failures_total`。分析 HTTP 成功率前先核对[运行终态](gateway-runtime.md)。
