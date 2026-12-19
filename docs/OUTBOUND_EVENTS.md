# 平台向开发者投递事件

业务来源先核定某条业务记录属于哪个应用，再提交事件。Server 只让该应用下已验证、启用且选择了对应版本的端点接收。两个合作方都订阅 `orders.ready` 时，向甲的应用发布只命中甲。业务方无法在消息中填写 URL 或一组目标。

## 发布定义与授权

1. 管理员创建受限管理客户端，授予 `events:publish`。源身份使用管理客户端的内部 UUID，凭据由 Auth 校验。建议每个业务系统使用独立客户端，仅启用实际需要的访问通道。
2. 管理员在控制台通过 `POST /manage/admin/event-types` 创建草稿。字段为 `key`、`version`、`group_id`、`source_id`、`schema`。例如稳定键 `orders.ready`，版本字符串 `v1`。版本以字母或数字开头，可用字母、数字、点、下划线、中划线，最多 40 字符。公开 Schema 使用平台内联契约，校验 `data`。每组键和版本唯一，定义不可变，修改时创建新版本。业务分组不赋权。
3. `POST /event-types/{id}/publish` 使用空对象发布。控制台接口以 `/manage/admin` 为前缀，管理 REST 以 `/v1` 为前缀。发布定义要求 `events:manage` 和对应 `event_type` 资源权限。管理员通过 `PUT /manage/admin/event-types/{id}/grants` 传入 `{"developer_ids":["开发者 UUID"]}` 全量设置接收授权。空数组撤销全部授权。撤权会清除端点选择，重新授权后需要重新选择。
4. 来源客户端还需要在 `events:publish` 下分别绑定 `event_type` 和目标 `application` 或 `developer` 的 UUID。管理员可先从 `GET /manage/admin/management-clients/{id}/resource-permissions` 读取现有权限，再通过 `PUT /manage/admin/resource-permissions` 全量替换，保留无关条目。事件来源、接收授权和 API 授权分别管理。
5. 管理员可通过 `GET /manage/admin/event-types/{id}/bundle` 离线导出 `api_version=sonaops.io/v11`、`kind=EventType`、`key`、`version` 和 `schema`。目标环境通过 `POST /manage/admin/event-types/import` 提交 `bundle` 及本地 `group_id`、`source_id`，仅创建新草稿。同键同版本冲突，未知字段拒绝。来源身份、权限、端点、密钥、投递和选择均留在本地。事件在 Server 数据库中即时生效，不进入 Gateway 快照。

## 我的应用和签名验证

门户接口前缀为 `/manage/portal`。通过 `GET /event-types` 查看已获授权的公开事件文档。通过 `POST /event-endpoints` 创建端点，填写本人的 `application_id`、`url` 和所选版本 UUID 数组 `event_type_ids`，每端点最多选择 128 项。创建及 `POST /event-endpoints/{id}/rotate` 仅在当次响应返回独立的 `whsec_` 密钥，平台加密保管。请及时保存并同步更新接收端。

创建和改址会自动发起签名 HTTPS POST 挑战。接收端验签后，从 `{"type":"webhook.challenge","challenge":"随机值"}` 读取挑战值，在 5 秒内返回 HTTP 200 和仅含该值的 `{"challenge":"随机值"}`，最多 1024 字节。原样反射请求无法通过。首次创建时接收端通常尚未安装密钥，端点会保留为未验证，安装后使用 `POST /event-endpoints/{id}/verify` 重试。仅验证成功才可启用。

- `PUT /event-endpoints/{id}` 提交完整地址和选择列表。改址递增地址修订并重新验证，改回旧地址也不能接收旧任务。相同地址轮换密钥后，下一次投递使用新密钥。
- `POST /event-endpoints/{id}/pause` 和 `resume` 暂停和恢复，恢复要求已验证。无参数动作使用空对象。
- `POST /event-endpoints/{id}/test` 提交 `event_type_id` 与合成 `data`，遵循同一 Schema 和接收授权。只发送至指定端点，正文额外标记 `test:true`，接收端应避免触发真实业务。

挑战和业务投递采用 [Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md) 的对称签名。去掉密钥的 `whsec_` 前缀后做标准 Base64 解码，以 `webhook-id`、点号、`webhook-timestamp`、点号和原始正文依次拼接为签名输入。计算 HMAC-SHA256 并用 Base64 编码，以恒定时间比较 `webhook-signature` 中的 `v1,` 签名。先校验秒级 Unix 时间戳的新鲜度和签名，再解析原文，按端点和消息 ID 幂等处理，已成功处理的重复请求应返回 2xx。门户提供多语言示例。

仅允许 HTTPS 域名和 443 端口，禁止 IP 字面量、用户信息、查询、片段、内部服务名和重定向。每次连接均使用独立 [HTTP Transport](https://pkg.go.dev/net/http#Transport)，检查全部 DNS 结果，拒绝私网、保留地址和平台受保护网段，直接连接已检查 IP 并按原始域名验证 TLS 证书。响应正文不写入日志。

## 提交与投递

使用面向管理 REST 的受限服务令牌请求 `POST /v1/events`。下例中的应用 UUID 应由受信业务系统依据订单归属确定。平台检查来源和收件主体权限，无法从自定义正文推断真实订单归属。

```json
{
  "event_key": "order_314_ready",
  "event_type": "orders.ready",
  "version": "v1",
  "recipient": {"kind": "application", "id": "6ceab0c8-8a50-47ae-8c34-805c959c6714"},
  "data": {"number": 314}
}
```

明确面向开发者全部相关应用时，才使用 `kind=developer` 并填写该开发者 UUID。没有合法目标返回 403。完整投递正文上限 64 KiB，单事件最多 64 个端点，队列最多 10000 个待投递或在途任务。超过容量返回 429。事件、投递记录与审计同事务提交后返回 202，表示已入队。管理 MCP 提供 `list_event_types`、`publish_event` 与 `replay_event_delivery`，使用独立的 MCP 令牌并遵循相同权限。

`event_key` 允许 1 至 128 个字母、数字、下划线或中划线，勿放入敏感数据。保留期内同来源和业务键重复提交相同内容返回已有记录，变更内容返回 409。重试请保持字段顺序和数值表示一致。事件与端点唯一，至少一次投递，消息 ID 在所有尝试中固定，每次重新取时间戳并签名。正文加密，7 天到期后停止发送，独立的清理循环分批删除事件及关联投递和尝试，跳过仍有效的发送租约。每批最多清理 100 个事件，本批达到上限时一秒后继续，其余情况每分钟检查。

Server 每实例 4 个 Worker 通过 PostgreSQL [FOR UPDATE SKIP LOCKED](https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE) 竞争任务。同一端点跨实例最多保有一份发送租约。慢端点的待发任务等候该租约，其他端点仍可并行投递。单端点吞吐取决于接收端响应时间，不承诺严格投递顺序。租约 30 秒，单次网络请求最长 10 秒，崩溃后其他 Worker 优先接管该端点的过期租约。每次派发前及手动重放时，重新核对来源、主体权限、应用及开发者启用状态、接收授权、选择记录、验证与地址修订。已撤权或到期时仍暂停的任务取消，无法重放。已通过派发检查的在途请求无法撤回。

2xx 成功。408、429、5xx 和临时网络异常按 30 秒、2 分钟、10 分钟、30 分钟、2 小时、6 小时、12 小时退避，每次增加不足 20% 的抖动，并考虑最长 1 小时的 Retry-After。每轮最多尝试 8 次。其他 HTTP 拒绝直接失败。仅保留期内仍获授权的失败记录可手动重放，每条最多 3 次。

## 积压和持续失败

运营人员使用 `events:read` 查看授权应用的端点和记录，重放需要该应用的 `events:replay`。开发者只能查看和重放自有应用的记录。

| 操作 | 结果 |
| --- | --- |
| `GET /event-endpoints` | 端点、地址修订、验证状态、选择列表 |
| `GET /event-endpoints/{id}/deliveries?page=1&page_size=10` | 分页记录、近 24 小时创建的投递统计和保留期积压 |
| `GET /event-deliveries/{id}/attempts` | 各次尝试时间、状态码和受控原因 |
| `POST /event-deliveries/{id}/replay` | 入队成功返回 202，已撤权或地址修订失效拒绝 |

成功耗时 P50/P95 从创建计至成功，包括退避和重放。积压包含 pending 与 sending，due 包括已到期重试和过期租约。failed_over_day 统计失败状态持续至少 24 小时的记录。授权失效、取消选择或地址修订不匹配会记录 `authorization_revoked`。私网只提供[汇总指标](METRICS.md)。审计记录变更动作及资源标识，排查时结合尝试历史，不记录密钥或正文。

隔离验证使用 `./tests/webhook-delivery-integration.sh` 和 `./tests/acceptance.sh webhook-delivery --tls`。
