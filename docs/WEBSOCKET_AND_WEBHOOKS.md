# WebSocket 与 Webhook

## WebSocket 会话

在控制台选择 WebSocket 响应模式，分别编写客户端到上游、上游到客户端的输入 Schema、输出 Schema 和投影。操作对两侧使用 GET，成功握手返回 101。公开应用通过 Authorization Bearer 认证，网关独立为上游注入身份与凭证。浏览器或代理给出 Origin 时必须命中精确配置。门户的已授权 API 文档提供两侧公开消息格式和命令行连接示例。[RFC 6455](https://www.rfc-editor.org/rfc/rfc6455)

每条消息承载一个 UTF-8 JSON 值。消息按方向验证并投影。单条消息、累计字节、消息数、持续时间、写期限和空闲均有上限。运行时复核授权并传递连接关闭。协议拒绝、撤权和断流会释放两侧连接与租约。候选证据要求以 HTTP 101 验证双向样例。真实联调用原生 WS 或 WSS 客户端。

## Webhook 接收

在上游管理页创建签名配置，暂存并激活标准 `whsec_` 密钥。可在有界重叠期内接受新旧两个版本，也可立即撤销。绑定固定的 `POST /api/webhooks/...`，配置时间偏差、正文上限、接收记录保留期和公开到上游的 JSON 映射。发布和回滚会核对新绑定的有效签名配置。密钥保留在目标环境。

发送方用 Standard Webhooks 的 `webhook-id`、`webhook-timestamp` 和 `webhook-signature`。网关在解析前检查准确原始字节的签名。已确认事件重试返回 204。相同 ID 和不同正文返回 409。事件正处理时返回可重试的 503。上游凭可信签名身份和同一事件 ID 持久去重，只有上游确认才完成接收记录。续投按原 ID 处理，签名时间戳按每次发送更新。[Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md)

## Webhook 可靠主动投递

管理员创建稳定目标键与 HTTPS URL。管理 REST 使用 `/v1/webhook-delivery`，控制台提供目标、凭证轮换、事件入队、投递历史与人工重放。管理 MCP 提供已授权目标列表、入队及重放。目标授权显式绑定目标 UUID，事件身份与认证来源绑定。持久接收事件和全部目标投递后返回 202。

Server 通过 PostgreSQL 持有投递租约，各次投递重新解析和校验目标地址，使用活跃签名密钥和新的时间戳。HTTPS 目标校验包含连接地址、TLS 主机和禁止重定向。响应丢失或下游临时失败可触发有限次数的退避重试。接收方按 `webhook-id` 去重。超过重试期限或遇到永久失败时保留失败状态，获授权人员可按原事件身份重放。审计记录状态和操作者，私有指标保留有界的状态和原因。

投递历史通过 `GET /v1/webhook-delivery/targets/{key}/deliveries` 查询，需要 `webhooks:read` 及目标资源授权。`page` 从 1 开始，默认 1，上限 1000000。`page_size` 默认为 10，接受 1–100。返回对象包含 `rows` 和 `total`。记录按创建时间降序、内部投递 ID 升序排列，当前页与总数来自同一次数据库快照。页码超出范围时，`rows` 为空，`total` 仍为该目标的实际记录数。列表使用发送方提交的事件键 `event_key`，`event_id` 与投递 ID `id` 用于核对详情。尝试详情保留状态码和原始失败原因。列表和详情仅返回投递元数据。
