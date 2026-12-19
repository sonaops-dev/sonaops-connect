# WebSocket 与 Webhook

## WebSocket 会话

在控制台选择 WebSocket 响应模式，分别编写客户端到上游、上游到客户端的输入 Schema、输出 Schema 和投影。操作对两侧使用 GET，成功握手返回 101。公开应用通过 Authorization Bearer 认证，网关独立为上游注入身份与凭证。浏览器或代理给出 Origin 时必须命中精确配置。门户的已授权 API 文档提供两侧公开消息格式和命令行连接示例。[RFC 6455](https://www.rfc-editor.org/rfc/rfc6455)

每条消息承载一个 UTF-8 JSON 值。消息按方向验证并投影。单条消息、累计字节、消息数、持续时间、写期限和空闲均有上限。运行时复核授权并传递连接关闭。协议拒绝、撤权和断流会释放两侧连接与租约。候选证据要求以 HTTP 101 验证双向样例。公开握手可用文档中的原生 WS 或 WSS 客户端命令验证。

### 门户调试

在 API 的 `allowed_origins` 中填写完整的 HTTPS 门户来源，包含非默认端口，不含路径。外层 TLS 代理需向门户透传原始 Host、Origin 和 WebSocket 升级头。开发者从已授权 API 文档进入调试器，确认环境与应用，填写路径参数、查询、业务头和短期应用令牌。点击连接会访问当前物理环境的真实上游。调试器不会跨环境调用。

收到「可以发送消息」后，每次发送一个符合公开客户端契约的 JSON 值。「本地已排队」表示浏览器已接收发送操作，业务结果以服务端消息为准。浏览器有待发送字节时暂停下一次发送。历史最多保留最近 100 条、合计 1 MiB 的消息正文。切换 API、切换应用或离开页面会关闭连接并清空调试数据。连接异常中断、未收到终帧时，结果显示为未确认。不会自动重连或重发。

调试台支持按方向和本地关键字筛选保留的消息。格式化 JSON 仅改变显示空白，保留数字原文及重复键。超过 65536 个 UTF-16 码元、嵌套超过 32 层或格式化后过长时保持原格式。「导出脱敏记录」仅保存筛选结果的本地时间、方向和原消息字节数。导出文件不含正文、字段名、查询词、请求标识、应用标识、URL 或令牌。

### 门户协议边界

- 仅门户的 `wss://<门户主机>/debug/websocket` 接受调试。网关在升级前检查可信代理、HTTPS 来源、Host、精确 Origin 和登录会话，拒绝查询串、Authorization 头和子协议。每个 Gateway 实例最多同时等待 256 个首帧，同一登录会话最多 2 个，同一来源 IP 最多 8 个。
- 传输升级后 5 秒内发送不超过 16 KiB 的 UTF-8 JSON 文本。首帧的六个必填字段为 `type`（固定为 `open`）、`api_id`、`path`（字符串字典）、`query`（字符串数组字典）、`headers`（仅声明的业务头）和 `access_token`。无参数的字典传空对象。令牌只用于本次应用鉴权，不传给上游，不放入 URL、Cookie、子协议或审计。
- 101 只说明传输已升级。网关按活动快照重建公开请求，核对 API、Origin、应用所有者、授权和治理限制。上游握手成功并复查授权后才发送 `ready`，携带 `request_id` 和本连接随机生成的 `channel`。客户端的 `message` 必须带回此 `channel` 和公开 JSON 值 `data`，封装开销最多 128 字节。服务端的 `message` 仅包含 `type` 与投影后的 `data`。消息预算按解封后的业务内容计算。
- 终帧 `closed` 包含请求 ID 与受控代码。网关持续复查登录会话、令牌、实时权限和并发租约，失效时关闭上下游。公开 `/api/` 保持 Bearer 握手和原始 JSON 消息格式，不接受门户调试封装作为鉴权方式。

## Webhook 接收

运营人员在 Webhook 模块创建独立接收端点。每个端点有唯一稳定键、固定的 `POST /api/webhooks/...` 字面路径、内部 POST 路径和上游连接池。键、接收路径和上游首次保存后不可更换。普通 API、应用授权和门户调试均不提供此入口。编辑草稿须提交当前 generation。发布会创建不可变修订，原子更新活动快照，并通知各网关加载；尚未加载新修订的网关不能再用旧修订接收。停用、撤销和轮换在数据库实时生效，已进入上游的请求可能继续完成。普通 API 回滚保留当前接收修订。

### 验签与上游边界

发送方遵循 [Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md) 的对称签名协议。请求必须是未压缩 JSON，不得带查询串。网关要求唯一的 `webhook-id`、`webhook-timestamp`、`webhook-signature` 头。事件 ID 允许 1 至 128 个英文字母、数字、下划线及连字符。使用 `whsec_` 后标准 Base64 解码的密钥，对事件 ID、点、Unix 秒、点、原始正文按顺序做 HMAC-SHA256。签名为 `v1,` 和标准 Base64 编码结果，轮换期间可按空格分隔多枚签名。

- 每个端点单独暂存 24 至 64 字节密钥，密文绑定端点和版本，同一密钥禁止跨端点或版本复用。仅返回版本元数据。激活新版本可指定 0 至 3600 秒重叠期，撤销立即阻止后续验签。
- 允许时间偏差为 30 至 300 秒，正文上限为 1 至 1048576 字节。先验签原始字节，再按请求契约处理。透传只检查 JSON 语法，校验模式执行声明的 Schema 并保持原始字节，转换模式执行字段映射。签名未覆盖的路径参数、查询和请求头不能成为公开输入。
- 内部调用复用已发布上游的独立凭证、签名调用身份、负载均衡、故障保护、治理和审计。上游必须启用 `signed_jwt`，校验网关签发的 `sonaops-upstream-webhook+jwt` 身份和事件 ID。外部验签密钥和签名不转发。上游按端点 ID 和事件 ID 联合幂等，签名身份中的 `api_id` 为端点 ID，`webhook_event_id` 对应 `X-Sonaops-Webhook-ID` 和 `Idempotency-Key`。

### 确认和重试

[PostgreSQL 冲突处理](https://www.postgresql.org/docs/current/sql-insert.html)与行锁按端点和事件 ID 协调并发。验签或契约校验失败不写入收据。收据仅保存摘要和状态元数据，保留 3600 至 2592000 秒。重试请保留事件 ID 和原始正文，使用新时间戳重新签名。

| 条件 | 调用方结果 |
| --- | --- |
| 上游返回完整成功状态（2xx，排除 206），且确认已落库 | 204 无正文；保留期内重复请求仍返回 204，不再访问上游 |
| 同一端点、同一 ID 但原始正文摘要不同 | 409 |
| 相同事件正在处理 | 503，按 Retry-After 重试 |
| 上游明确拒绝 | 502，不公开内部正文；允许相同事件重试 |
| 超时、写入结果未知或无法持久化确认 | 不返回成功。45 秒租约内阻止重复投递，租约过期后相同事件可重新取得处理权 |

接收记录可查询最近 100 条未过期事件的最近请求 ID、修订、尝试次数和状态。pending 表示租约占用，accepted 表示已确认，failed 表示已明确失败，unknown 表示租约结束后仍未确认。若网关在内部写入成功后断线，下次投递可能再次到达内部服务，需由内部服务落实业务幂等。

### 管理与跨环境

管理 REST 以 `/v1/webhooks/inbound-endpoints` 为根路径，控制台使用 `/manage/admin/webhooks/inbound-endpoints`。限定操作员及管理客户端需持有对应作用域和端点资源权限。创建、更新、发布以及 Bundle 操作还须持有对应上游的读取权限。

| 操作 | 路径 | 权限 |
| --- | --- | --- |
| 列表、收据、导出已发布版本 | GET 根路径、`/{id}/receipts`、`/{id}/bundle` | inbound:read |
| 创建、编辑、启停 | POST 根路径、PUT 或 PATCH `/{id}` | inbound:write |
| 预览、导入 | POST `/bundle/preview`、`/bundle/import` | inbound:write |
| 发布 | POST `/{id}/publish` | inbound:publish |
| 暂存、激活、撤销 | POST `/{id}/credentials`、`/{id}/credentials/{credentialID}/activate`、`/{id}/credentials/{credentialID}/revoke` | inbound:credentials |

管理 MCP 可列出端点和接收记录、保存和发布草稿、导出及预览导入，密钥仅通过受控 REST 或控制台配置。仅当上游和端点均已启用、上游已发布且验签密钥已激活时允许发布。更换上游配置还须有所有已发布接收端点的读取与发布权限。

独立 `InboundEndpointBundle` 使用 `sonaops.io/v9`、上游稳定标识 `upstream_identifier` 和可移植 `definition`。预览和导入均检查本地上游、权限、格式和键或路径冲突；导入只创建停用草稿，不能覆盖现有资源。上游连接、接收密钥、授权、收据、启停状态及本地修订 ID 不随包传输。请在目标环境设置本地密钥、启用后单独发布。

## Webhook 主动投递

参阅[出站事件与投递](OUTBOUND_EVENTS.md)。
