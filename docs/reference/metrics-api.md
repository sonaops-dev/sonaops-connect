# Private metrics API

**English** · [简体中文](../zh-CN/reference/metrics-api.md)

Auth, Server and Gateway expose `GET /metrics` on the internal listener. Responses use `text/plain; version=0.0.4` and `Cache-Control: no-store`. Edge does not route metrics. Keep port 28410 private. Use the deployment’s Compose options.

```sh
./scripts/compose.sh exec gateway wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec server wget -qO- http://127.0.0.1:28410/metrics
./scripts/compose.sh exec auth wget -qO- http://127.0.0.1:28410/metrics
```

Collect every replica separately. Counters reset on restart. Gauges describe current state. Aggregate histogram buckets across compatible instances before computing percentiles. Use the emitted TYPE and label sets for each series. Avoid request IDs, tokens and payloads as labels. External monitoring and alerts are managed by operators.

## Service health

- `sonaops_service_ready` is 1 when dependencies and local configuration are ready. `sonaops_dependency_up` isolates PostgreSQL and Redis connectivity by service.
- `sonaops_process_heap_bytes` and `sonaops_process_goroutines` report allocated Go heap bytes and current goroutines.

## Gateway series

Prefix each name below with `sonaops_gateway_`. For example, compare `sonaops_gateway_desired_generation` to `sonaops_gateway_release_generation` on the same instance.

| Suffix | Interpretation |
| --- | --- |
| `requests_active`, `requests_total`, `request_results_total` | In flight, cumulative by format, results by format and reason |
| `request_duration_seconds`, `response_bytes_total` | Full lifetime including streams and actual bytes written |
| `stage_duration_seconds` | Observed stages only. Attempts and retry waits can yield several samples per call |
| `pool_waits_total`, `pool_wait_seconds_total` | Driver wait count and time by `dependency` |
| `execution_outcomes_total`, `service_observations_total` | Delivery classification and separate circuit observations |
| `service_authentication_total`, `oauth_fetches_total`, `oauth_cache_hits_total` | Authentication including probes, actual fetches and cache hits |
| `release_pending_seconds`, `release_load_failures_total` | Time awaiting convergence and failed snapshot loads |
| `service_nodes`, `services_on_backup`, `services_exhausted` | Nodes by state, services on backups and services without eligible nodes |
| `certificate_health_available`, `certificates_active`, `certificates_expired`, `certificate_earliest_expiry_timestamp_seconds` | Check availability first. Earliest Unix expiry is absent without active certificates |
| `audit_written_total`, `audit_dropped_total`, `audit_queued` | Persisted, lost and queued audit records |
| `streams_active`, `streams_old_generation` | Active and earlier-generation streams during drain |
| `stream_handshakes_total`, `stream_outcomes_total`, `stream_events_total` | Separate acceptance from completion and event volume |
| `stream_first_event_seconds`, `stream_duration_seconds` | First business event and full stream lifetime |
| `trace_sample_ratio`, `trace_requests_total`, `trace_spans_total`, `trace_batches_total` | Sampling, request and export activity |

For `application_first_success_` inspect `pending`, `retries_total`, `deferred_total`, `wait_timeouts_total` and `dropped_total`. Confirmed first successes survive log cleanup. An unconfirmed entry can be lost on process exit.

## Server and delivery

- `sonaops_server_call_partition_coverage_seconds` measures time until the first missing UTC partition. Zero means the current one is missing. `sonaops_server_call_retention_overdue_seconds` measures the oldest overdue row. Both can disappear during database or policy failures. Check `sonaops_server_retention_failures_total`.
- `sonaops_webhook_backlog` includes `due`, its subset `waiting_for_endpoint` and `failed_over_day`. Check `sonaops_webhook_oldest_backlog_seconds` alongside `sonaops_webhook_deliveries` and `sonaops_webhook_attempts` (retained counts by state). These global gauges repeat across Server replicas.
- Compare `sonaops_webhook_oldest_expired_seconds` with per-process `sonaops_webhook_cleanup_removed_events_total` and `sonaops_webhook_cleanup_failures_total`. Check [runtime outcomes](gateway-runtime.md) before interpreting HTTP success rates.
