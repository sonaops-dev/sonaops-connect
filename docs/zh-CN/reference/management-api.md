# 管理 REST 与 MCP

[English](../../reference/management-api.md) · **简体中文**

## 启用访问

同时设置 `MANAGEMENT_ORIGIN` 和 `MANAGEMENT_PORT`。使用独立 HTTPS 域名并在代理保留 Host。通过 `/v1/openapi.json` 读取当前实例的 OpenAPI 3.1 文档。REST 使用 `/v1`，MCP 在 `/mcp` 使用 Streamable HTTP。控制台通过会话认证访问 `/manage/admin`。

在后台为选定的传输方式创建管理应用。按任务与环境隔离客户端。将一次性密钥保存在后端密钥系统。以下示例申请 REST 读取权限，使用客户端 ID 并按提示输入密钥。

```sh
SONAOPS_MANAGEMENT_ORIGIN=https://management.example.invalid
curl --fail-with-body --silent --show-error \
  --user "$SONAOPS_CLIENT_ID" \
  --data-urlencode grant_type=client_credentials \
  --data-urlencode "resource=$SONAOPS_MANAGEMENT_ORIGIN/v1" \
  --data-urlencode 'scope=apis:read' \
  "$SONAOPS_MANAGEMENT_ORIGIN/oauth/management/token"
```

保护响应内容。仅向所申请的资源发送 Bearer 访问令牌。可同时保留两套有效凭证用于轮换。禁用客户端或撤销凭证可阻止对应令牌。外部身份提供方需配置签发者、JWKS 地址、允许的客户端 ID 和 Scope，见[环境模板](../../../.env.example)。

## 权限与资源

每个操作同时检查 Scope 与资源权限。创建 API 需要目标分组和服务权限。通过 `PUT /manage/admin/resource-permissions` 全量替换前须读取现有权限并保留无关授权。自动化仅分配必要操作。审核与生产发布交给指定运营人员。

- `PUT /v1/services/{id}` 和 `save_service_configuration` 使用相同配置。提交当前 `edit_generation`，单节点也使用 `nodes` 数组。`GET /v1/services/{id}/auth-profiles` 仅返回元数据。凭证变更需要 `credentials:rotate`。
- `POST /v1/developers/{id}/api-choices` 查询授权选项。`POST /v1/applications/{id}/api-choices` 将诊断限定在应用与开发者权限内。另行核实发布、启停、来源策略与凭证状态。
- `GET /v1/logs` 支持 `application`、`api`（包括路径）、精确 `application_id`、`api_id`、`request_id`、HTTP `status` 及 RFC 3339 时间 `from`（含）和 `to`（不含）。单独核对[执行结果](gateway-runtime.md)和 HTTP 状态。

## 更新节点池

用当前草稿的 `edit_generation` 替换示例值，然后通过 `PUT /v1/services/{id}` 提交。示例使用两个主节点和一个备用节点，服务无需凭证。写入服务的各节点须共享业务幂等状态。

```json
{
  "edit_generation": 1,
  "name": "Orders",
  "description": "Order lookup",
  "scheme": "https",
  "nodes": [
    {"host": "orders-a.example.org", "port": 443, "weight": 2, "role": "primary"},
    {"host": "orders-b.example.org", "port": 443, "weight": 1, "role": "primary"},
    {"host": "orders-c.example.org", "port": 8443, "weight": 1, "role": "backup"}
  ],
  "balance": "weighted_round_robin",
  "health_path": "/ready",
  "health_interval_ms": 10000,
  "health_timeout_ms": 2000,
  "unhealthy_threshold": 3,
  "healthy_threshold": 2,
  "authentication": {"type": "none"},
  "caller_identity": {"type": "none"},
  "allow_cidrs": [],
  "breaker_failures": 0,
  "breaker_cooldown_ms": 0
}
```

主机与端口组合须唯一，至少保留一个主节点。权重为 1 至 100。耗时差异较大时可选 `least_connections`，按活跃请求与权重之比调度。探测间隔为 1,000 至 300,000 毫秒，超时为 100 至 10,000 毫秒且不超过间隔。两个连续次数阈值均为 1 至 100。通过 `POST /v1/services/{id}/test` 探测启用的节点。通过 `GET /v1/services/{id}/deployment` 核对各实例的 `loaded_addresses`，该字段包含停用节点。

## API 版本与生命周期

`POST /v1/apis` 和 `PUT /v1/apis/{id}` 的 `path` 字段填写业务路径，例如 `demo/inventory/{id}`。MCP 草稿工具使用同样的写入格式。对于同一请求方法，如果路径与另一 API 的已保存草稿或当前发布地址重叠，服务端返回 409。固定段能匹配参数段时也算重叠。读取响应与发布候选展示完整的版本地址。`GET /v1/apis` 按 `family_id` 分页，并返回每个匹配系列的可见版本。

`GET /v1/apis/{id}/copy-preview` 需要 `apis:read`，返回所选版本的已发布修订或已保存的草稿修订，以及清理后的草稿模板。保存副本时填写名称和业务路径，再将编辑后的模板提交到 `POST /v1/apis`。把预览中的 `api_id`、`kind` 和 `revision` 放入 `copy_source`。服务端重新检查来源读取权限、目标写入权限、依赖和路由冲突。来源修订过期或路由冲突时返回 409。新草稿拥有独立 ID，从 `v1` 开始。参阅[复制 API](../guides/api-publishing.md#复制-api)。

`POST /v1/publish/plan`（`plan_api_publication`）接收 `api_ids`，并返回 `api_versions`。新版候选包含旧版的 `source_api_id`。针对候选的新 ID 提交测试，之后审核并发布变更集。草稿写入表单省略 `consumer_version`。

`GET /v1/apis/{id}/lifecycle`（`get_api_lifecycle`）需要 `apis:read`，返回发布状态和有权查看的替代版本。`PATCH /v1/apis/{id}/lifecycle`（`change_api_lifecycle`）需要 `apis:status`。弃用提交 `state: "deprecated"`、`sunset_at`、`migration_guide` 和可选的 `replacement_api_id`。退役提交 `state: "retired"` 和 `drain_evidence`。参阅[发布和生命周期](../guides/api-publishing.md)。

## 跨环境发布 Bundle

使用 `bundles:export` 从获授权版本导出选定 API 的 `.sonaops.json`。排除密钥、环境地址和测试记录。在目标环境绑定本地服务。Bundle 中包含版本系列及版本号。弃用、退役和启停由目标环境的管理员管理。以下路径均相对 `/v1`，使用 POST。

| REST | MCP | Scope |
| --- | --- | --- |
| `/bundles/plan` | `plan_bundle_import` | `bundles:import` |
| `/change-sets/{id}/test` | `test_change_set_candidate` | `apis:simulate` |
| `/change-sets/{id}/review` | `review_change_set` | `releases:review` |
| `/change-sets/{id}/publish` | `publish_change_set` | `releases:publish` |

1. 提交 `bundle` 和可选 `service_bindings`。400 检查结构和引用，403 检查权限。422 `BUNDLE_UNRESOLVED` 返回诊断，不创建变更集。核对产品共享、服务兼容性及精确 Schema 依赖。`truncated` 时先处理已显示项再重试。
2. 收到 201 后检查 `changed_fields`、`overwritten_draft_fields` 和 Schema 动作 `create`、`publish`、`reuse`。用 `api_id`、`case_key` 和 `source` 测试变更候选。通过 `GET /v1/change-sets/{id}` 核对证据。审核样例模拟使用 `POST /v1/change-sets/{id}/mock` 和一至八份匹配样例。
3. 审核当前摘要与测试证据。发布提交 `{"revision":"<reviewed revision>","note":"<reason>"}`。409 时重新预览。确认[部署生效](../guides/api-publishing.md)。通过 `GET /v1/change-sets?kind=bundle&page=1&page_size=10` 查询历史导入（每页最多 100 条）。
