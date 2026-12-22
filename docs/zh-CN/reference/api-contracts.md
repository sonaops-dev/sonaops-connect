# API 契约

[English](../../reference/api-contracts.md) · **简体中文**

公开业务接口使用 `/api/v{major}/{business-path}`。主版本号从 `1` 开始，使用正整数。调用方使用发布后的完整版本地址。入站 Webhook 使用独立的 `/api/webhooks/` 路径。

## HTTP 与 JSON

以获授权的 OpenAPI 导出为准，核对公开方法、路径、媒体类型、必填参数、状态和响应结构。服务 Schema 可以含私有字段，消费者仅能看到显式投影的字段。为路径变量、查询值、请求头和正文字段绑定获准来源。认证头由网关管理。

导入 OpenAPI 定义会生成候选，并保留源接口的请求方法和服务路径。单独审核建议的 `v1` 公开业务路径。例如，`/api/orders` 和 `/v2/orders` 都可能建议使用 `/api/v1/orders`。同时导入时，先为草稿设置不同的公开路径。审核前检查不支持的特性、必填字段与枚举变化。已绑定的 Schema 修订保持固定，升级时由新修订显式引用。分别测试公开错误码和可选值缺失情形。

## 表单与文件

独立选择 `none`、`json` 或 `raw` 输入和响应格式。Multipart、表单、XML 或二进制输入的公开侧和服务侧均须声明 Raw。完整正文连同分段边界一起传输。同一侧的 Raw 禁止混用字段映射或 CEL。审核时检查完整正文的公开范围。

声明具体媒体类型、大小（最高 1 GiB）、空闲、总时限和写入时限。公开输入不得超过服务上限。上传与下载共享实际预算。用规范 Base64 样例（最高 64 KiB）、字节数、类型和 SHA-256 验证。下载仅公开获准成功媒体并提供安全附件名。丢弃不完整下载。

## 结构化流

- **SSE** — 区分带终止事件的有限操作和长期订阅。OpenAPI 3.2 的 `itemSchema` 将 `data` 表示为含 JSON 的字符串。`service_cursor` 要求双侧安全 GET 和签名身份。保存最后处理成功的 ID，重连只发送一个 `Last-Event-ID`。按操作约定去重并处理过期游标。
- **NDJSON** — 按 UTF-8 和 LF 或 CRLF 增量解析 `application/x-ndjson`。每行是一条投影记录。仅安全有限读取显式声明后允许 EOF 完成。写入或完整性保证需要终止记录。错误须使用声明的记录，否则中止连接。
- **WebSocket** — 使用 GET、Bearer 认证，存在 Origin 时要求精确匹配。验证 HTTP 101 和双向样例。每条消息是一个 UTF-8 JSON 值，按方向校验、投影并限制资源。门户调试需允许 HTTPS 门户来源，代理向 `/debug/websocket` 转发升级头。等待 `ready` 并在消息中带回 `channel`。公开 `/api/` 客户端直接发送 JSON。

## 异步任务

整组操作绑定同一稳定服务并启用 `signed_jwt`。服务每次访问都校验开发者和应用归属，持久化任务、幂等记录与结果。公开任务 ID 须与路径一致。以下以 `/api/v1/exports` 为例。

同一任务系列的操作共用公开主版本号。新操作从 `v1` 开始，任务升级时会一起升级已有操作。发布会拒绝将首次发布的操作直接加入后继版本。

| 请求 | 约定 |
| --- | --- |
| `POST /api/v1/exports` | 携带 `Idempotency-Key`，持久接受后返回 202 |
| `GET /api/v1/exports/{id}` | 查询状态和进度 |
| `GET /api/v1/exports/requests/{key}/task` | 声明按键恢复时用原键查证 |
| `DELETE /api/v1/exports/{id}` | 可选幂等取消 |
| `GET /api/v1/exports/{id}/result` | 资源模式返回 JSON 或 Raw |
| `GET /api/v1/exports/{id}/events` | 可选有限 SSE，使用 `progress` 和 `done` |

文件任务发送一个 `Content-Digest: sha-256=:BASE64:`，摘要覆盖实际 HTTP 正文，包括分段头和边界。保留原键与字节以便恢复。重新提交前先查证状态。

## Webhook 与事件投递

**入站。** 用稳定键和服务登记专用固定 `POST /api/webhooks/...` 端点。发送无查询参数的未压缩 JSON。`webhook-id`、`webhook-timestamp` 和 `webhook-signature` 各出现一次。每个端点和版本使用独立密钥。轮换重叠期为 0 至 3600 秒。撤销影响后续验签。

**出站。** 发布带版本的事件类型并授权开发者，另为来源授予对应类型和收件主体的 `events:publish` 权限。开发者在门户为应用端点选择版本，保存一次性 `whsec_` 密钥。验证 HTTPS 挑战签名后在五秒内返回 200，正文仅为 `{"challenge":"<value>"}`。安装密钥后可重试验证。启用端点并通过 `POST /v1/events` 提交已授权事件。

**接收方检查。** 检查 Unix 秒级时间戳的新鲜度。移除 `whsec_` 后按 Base64 解码密钥。解析前对 `id.timestamp.rawBody` 计算 HMAC-SHA256，以恒定时间比对 Base64 结果与 `v1,` 签名。按端点和消息 ID 去重，已处理的重复请求返回 2xx。测试事件不得触发真实业务。
