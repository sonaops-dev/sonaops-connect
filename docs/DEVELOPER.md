# 下游开发者接入指南

适用于使用服务端应用调用开放 API 的个人或组织。先向平台运营人员取得**开发者门户地址、API 基地址、登录邮箱和初始密码**。使用同一套部署的地址和凭证。文中路径是通用联调示例，实际方法、参数和响应以门户中该接口的 OpenAPI 文档为准。

## 1. 开通应用和权限

1. 使用平台管理员交付的邮箱和临时密码登录。临时密码有效期为 24 小时，验证后设置至少 8 个字符的新密码即可进入门户。遗失或过期时请联系平台管理员重置。
2. 在「我的工作台」选择「创建应用」，或在「My applications」新建应用，填写名称、说明和 IP 白名单。每行一个 CIDR，例如 `192.0.2.10/32`。从工作台进入时，应用和可选 API 加载成功后才会打开表单，加载失败可重试。勾选该应用使用的接口，保存后立即生效。创建成功后可直接选择「生成应用凭证」。如果没有选择 API，先在应用的 API 范围中添加授权，再调用接口。

   应用范围中如有当前目录不可用的 API，列表会标注不可用并提供标识复制入口，编辑时也会保留该选择。请联系管理员核对接口的发布和启用状态，或明确移除不再需要的选择。
3. 在「API documentation」按产品和 API 分组查看当前获授权的接口和 OpenAPI 文档。如果账号暂无可用 API，请联系平台管理员配置访问权限。为应用配置调用范围时，也可以按产品或分组批量选择账号已有权限的 API。
4. 在应用详情生成凭证，保存 AppKey、AppSecret 和凭证 ID。AppSecret 只显示一次，存入服务端密钥管理系统。可主动复制显示的值，复制并不代表已安全保存；若浏览器拒绝剪贴板操作，可手动选中并复制。生成请求进行时请等待结果。关闭凭证窗口、生成另一凭证或撤销凭证前会提示保存尚在显示的 AppSecret，生成中或显示密钥时刷新或离开页面会受到保护。浏览器端和移动端通过自己的服务端调用。

如果生成或撤销凭证时连接中断或服务返回网关错误，操作可能已经完成。门户会重新加载凭证列表并提示核对。若生成结果不明，未收到的 AppSecret 无法再次查看，请先检查并撤销无法确认的凭证，再生成新凭证；撤销结果不明时，先检查该凭证状态再决定是否重试。

### 从工作台开始

「我的工作台」按实际接入进度展示下一步。没有可用 API 时，先联系平台管理员确认发布与授权。创建应用后选择可调用的 API、生成应用凭证并换取访问令牌。右侧请求示例仅使用已授权的公开契约，优先选择只读接口。切换 HTTP 或 cURL 可复制相应格式，发送前务必替换示例值并检查环境。示例不包含真实令牌、密钥或请求日志中的数据。WebSocket 接口保留原生客户端命令示例，也可以在 HTTPS 门户中[连接并调试](WEBSOCKET_AND_WEBHOOKS.md#门户调试)。

首次成功调用后，工作台显示调用趋势、应用和常用接口。Gateway 在成功结束调用后异步记录首次成功时间。调用日志缺失或清理不会移除已记录的进度。可按近 1 小时、24 小时或 7 天查看数据，拥有多个应用时可按应用筛选。应用总数保留账号范围，API 数和请求统计随筛选变化。「最近调用」取自现存的可见日志，不限所选时段。没有调用样本时，成功率显示为「—」。最近未成功请求分别列出执行结果、HTTP 状态和公开结果码，可从单条请求或选定趋势时段进入日志排查。

API 文档与调试器的地址栏会保留所选 API 和从工作台带入的应用，可在刷新后恢复。文档搜索只筛选接口列表，选择接口后才切换当前内容。令牌和请求内容不会放入链接。窄屏导航打开后可以使用 Tab 切换菜单项，按 Escape 关闭并返回导航按钮。

OpenAPI 可导出当前账号可见的全部接口，也可按产品或 API 分组缩小范围。门户下载接口支持 `product_id` 和 `group_id`，同时提交时按两个条件筛选已经授权并发布的接口。

调试器的刷新按钮重新加载当前可用 API 和应用，同时保留正在编辑的请求、令牌、结果和进行中的请求。加载失败时可重试；如果接口已不可用，原有内容仍可查看，但不能继续发送。接口定义变化时，旧请求与结果保持隔离，确认切换到新定义会清除旧上下文。应用停用、接口未获授权或令牌与指定应用不匹配时无法发送。切换应用时会清空令牌和之前的请求内容。有未保存输入时，切换应用、接口或离开调试器会提示丢弃相关内容。离开时停止浏览器请求不代表服务端一定停止处理。

门户账号设有修改密码和全端退出入口。应用凭证继续按开发者主体、应用和 API 各自状态工作。

AppKey 是应用 ID。应用凭证用于换取令牌，令牌有效和接口已授权是两个独立检查。换取令牌成功后仍可能因权限或来源 IP 返回 403。

## 2. 用应用凭证换令牌

向 **API 基地址** 的 `POST /oauth/token` 发送 HTTP Basic 认证，用户名为 AppKey，密码为 AppSecret。请求体为表单 `grant_type=client_credentials`，省略 `scope`、`client_id` 和 `client_secret` 表单字段。门户「快速入门」使用身份服务发现文档提供的令牌地址，无法获取时显示错误并允许重试。详见 [OAuth 2.0 客户端凭证授权](https://www.rfc-editor.org/rfc/rfc6749.html#section-4.4)。

下面的命令使用 Bash、curl 和 Python 3。先将 `API_BASE` 改为运营人员提供的实际地址，省略末尾斜线。在同一个 Bash 会话依次执行。curl 会交互式提示输入 AppSecret，令牌保存在当前 Shell 变量中。

```bash
API_BASE='https://api.example.invalid'
read -r -p 'AppKey: ' APP_KEY
TOKEN=$(
  curl -fsS --user "$APP_KEY" \
    --data 'grant_type=client_credentials' \
    "$API_BASE/oauth/token" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])'
)
test -n "$TOKEN" && echo '已取得应用令牌'
```

令牌端点的成功响应如下。若命令未取得令牌，先检查 AppKey 与 AppSecret 是否属于同一应用，以及应用和凭证状态。

```json
{
  "access_token": "<短期应用令牌>",
  "token_type": "Bearer",
  "expires_in": 300
}
```

服务端可按应用及凭证缓存令牌，按 `expires_in` 提前少量时间重新获取，合并并发刷新任务。门户登录会话和 ID Token 仅用于用户登录。

## 3. 调用 API

假设门户中已发布并授权 `POST /api/v1/protocol/{type}`。请先确认此次调用允许使用测试数据，在线调试也会访问真实服务。

```bash
printf 'Authorization: Bearer %s\n' "$TOKEN" |
  curl -sS -i --header @- \
    -H 'Content-Type: application/json' \
    --data '{"input":12}' \
    "$API_BASE/api/v1/protocol/plain?in=protocol"
```

对应「API debugger」的输入如下。

| 输入项 | 值 |
| --- | --- |
| API | `Protocol Echo` |
| Bearer 令牌 | 填入 access_token 原值，页面自动添加 Bearer 前缀 |
| 路径参数 type | `plain` |
| 查询参数 | `in=protocol` |
| JSON 请求体 | `{"input":12}` |

点击「Send request」，核对 HTTP 状态、响应头 `X-Request-ID`、响应体的 `request_id` 与 `data`。调试完成后点击「Clear token」。若浏览器出口与服务端出口不同，应分别确认是否符合应用 IP 白名单。

HTTP 200 示例

```json
{
  "code": "OK",
  "message": "Success",
  "timestamp": "2026-12-15T02:30:00Z",
  "request_id": "a670570e-e379-4f5c-82eb-dffa59d8e2cc",
  "data": {"type": "plain", "value": 12, "query": "protocol"}
}
```

程序按 HTTP 状态和 `code` 判断结果，`message` 用于展示。请求体有内容时发送单个符合契约的 JSON 值，最大 1 MiB。查询字符串最多 8192 字节。示例中 `input` 为必填整数，发送空对象时会得到以下 HTTP 400 响应。

```json
{
  "code": "INVALID_FIELD",
  "message": "input: required property is missing",
  "timestamp": "2026-12-15T02:31:00Z",
  "request_id": "ed378e81-a96b-4502-8daa-650ab1d5705f",
  "data": null,
  "details": {"field": "body"}
}
```

## 4. 排查失败调用

先判断失败发生在换令牌还是调用 API。令牌端点用 `error` 表示协议错误，公开 API 用 `code` 表示平台或接口错误。

| 状态与错误 | 建议处理 |
| --- | --- |
| 换令牌 401 `invalid_client` | 检查 HTTP Basic、应用状态和凭证是否已撤销 |
| 换令牌 400 `invalid_scope` | 省略 scope，检查门户中的应用授权 |
| 400 `INVALID_FIELD` | 查看 `details.field`，核对必填项、类型和重复查询参数 |
| 401 `INVALID_TOKEN` | 检查令牌类型、有效期和 API 基地址，重新换取应用令牌 |
| 403 `ACCESS_DENIED` | 核对当前应用及授权、凭证状态、API 是否停用，联系运营人员排查服务状态 |
| 403 `IP_NOT_ALLOWED` | 确认实际公网出口或受控网络出口 CIDR |
| 404 `API_NOT_FOUND` | 核对请求方法、版本、路径及是否已发布 |
| 413 / 415 | 检查请求体大小和 Content-Type |
| 422 `FIXTURE_CONFLICT` | 示例接口映射的冲突，按当前 API 文档处理 |
| 429 `RATE_LIMITED` | 根据 `Retry-After` 等待，减少并发或调用频率 |
| 502 `SERVICE_ERROR` / `SERVICE_RESPONSE_INVALID` | 交由运营人员核对连接、返回状态、媒体类型及 JSON 结构 |
| 503 / 504 | 记录错误码、时间和请求 ID。写入超时后先核实服务执行结果，只有具备幂等保障时才重试 |

在「Request logs」按应用 ID、API ID 或 HTTP 状态码过滤，刷新后核对最近记录的 Request ID。页面最多显示符合条件的最近 100 条，时间按浏览器本地时区显示。HTTP 状态、执行结果和结果代码分别展示。日志异步写入。未识别出应用的请求可能只在运营侧可查。提交工单时附上调用时间及时区、方法、脱敏路径、HTTP 状态、错误码和请求 ID，移除令牌、密码与敏感内容。

## 5. 轮换、撤销和退出

- **例行轮换**。每个应用最多同时有两套有效凭证。在门户生成新凭证，先用新凭证换取令牌并验证调用，再切换所有实例，最后按凭证 ID 撤销旧凭证。AppKey 保持相同，AppSecret 随凭证变化。
- **凭证泄漏**。在「My Applications → Application credentials」立即撤销受影响的凭证，检查调用日志。该凭证签出的令牌后续访问会被拒绝。按需联系运营人员暂停应用。
- **单个令牌退出**。可向 `POST /oauth/revoke` 提交同一应用的 Basic 认证及表单字段 `token`。命令再次提示输入 AppSecret。撤销后可用原令牌调用已授权接口验证，未过期令牌应收到 HTTP 403。
- **停止接入**。停掉计划任务及请求，联系运营撤销对应 API 权限，撤销闲置凭证并清理本地密钥和缓存。

```bash
read -r -s -p 'AppSecret: ' APP_SECRET
printf '\n'
printf 'user = "%s:%s"\ndata-urlencode = "token=%s"\n' "$APP_KEY" "$APP_SECRET" "$TOKEN" |
  curl -sS -i --config - "$API_BASE/oauth/revoke"
unset TOKEN APP_KEY APP_SECRET
```

### 参数缺省与业务错误

只传门户文档中列出的参数。缺失可选值时平台按声明补默认值，显式空值仍接受类型和格式校验。未知参数或重复标量、以及请求体中未声明的成员会返回 HTTP 400。收到 4xx 或 5xx 时根据公开 `code` 处理，排查时提供 `request_id`。服务业务失败可能由平台转换为公开 4xx，实际状态和消息见门户文档。

## 表单、文件和异步任务

以门户公开契约为准：raw 请求直接发送获准媒体的正文；Multipart 使用客户端生成的 boundary，禁止自行改写为 JSON。下载直接读取响应字节，不能当成平台 JSON 信封。失败发生在正文开始后可能表现为截断或连接中断，须检查传输完成；门户在线下载调试限制 16 MiB，生产上限以契约为准。[正文传输](RAW_BODIES.md)

异步提交携带稳定 Idempotency-Key，成功返回 202、Location 和未完成时的 Retry-After。保存原键与任务 ID；结果未知先按原键查询，不能换键再次提交。按约定轮询 queued/running，succeeded/failed/cancelled 为终态；取消必须显式调用 DELETE。断开 SSE 或关闭页面不会取消任务。结果与事件 API 仍须单独获得应用权限。门户调试台可在任务操作间带入 ID，取消需要再次明确发送。[任务生命周期](ASYNC_TASKS.md)

## 凭证轮换与使用记录

应用凭证和管理客户端凭证列表显示每个凭证最近一次成功签发访问令牌的 UTC 时间。签发服务在签名后、返回前按凭证记录时间，不保留令牌内容。记录写入失败时拒绝签发。暂无记录表示没有观测到该凭证成功换取令牌。它不能证明客户端收到了令牌、已经切换完成或业务调用成功。两套凭证有效时会提示检查轮换进度，确认全部调用方切换后再撤销旧凭证。

应用凭证本身没有配置到期日。管理客户端凭证和服务 mTLS 证书在剩余有效期不足或等于 30 天时显示到期提示。证书信息来自录入时读取的证书有效期，区分待启用与已启用版本，无法由业务请求量推断具体证书的使用情况。

### 从授权契约生成示例

开发者门户的帮助页和 API 文档都提供 cURL、Python、Node.js、Go、Java 21+ 和 C# (.NET 10) 示例。帮助页只能选择当前账号有权查看的已发布 API。应用仍须具备该 API 的调用范围。示例只采用公开契约，按必填字段生成占位值，不读取默认值、调试内容、调用日志或真实凭证。

- 将短期令牌放入本地环境变量 `ACCESS_TOKEN`。设置 `API_ORIGIN` 或 WebSocket 的 `WEBSOCKET_ORIGIN`，仅含协议、主机及必要的端口。核对目标域名与路径，替换路径参数、业务头、请求体和幂等键，再决定是否执行。示例不会自动发起请求。
- 普通调用的 Python 使用 `requests`，Node.js 使用支持顶层 await 的 ES 模块及内置 fetch。流响应按字节块读取，应用层仍需按协议解析事件或记录。若上传原始文件，请准备完整 `body.bin`，并按实际内容配置媒体类型、表单分隔符。需要幂等键时设置环境变量 `IDEMPOTENCY_KEY`，仅同一操作的重试可复用。原始文件任务按实际字节计算 SHA-256，cURL 需要 OpenSSL。示例将上传文件读入内存，适合小样本。下载二进制时请将标准输出重定向到文件。
- WebSocket 示例使用 Python `websocket-client`、Node.js `ws`、Go `github.com/coder/websocket`、Java 或 .NET 标准库，按公开客户端消息结构生成一条示例，读取一次响应后关闭。实际收发顺序遵循接口文档。


帮助页可选择当前开发者的应用进行只读接入自检。检查应用状态、该 API 是否在应用范围中、是否有未撤销凭证和签发记录，并提醒核对来源 IP。凭证元数据读取失败显示未知。它不读取密钥、不申请令牌、不调用业务接口，无法判定当前令牌有效性、客户端实际 IP 或服务可用性。请在应用或授权变更后刷新。

本地示例验证可运行 `python3 tests/client_examples.py`。安装上述语言工具、Node 25、Python 的 `requests websocket-client websockets` 以及 `npm install --prefix .local/clients ws`。脚本在回环端口核对合成的请求、幂等键、文件摘要、事件流和 WebSocket 单次收发，不使用部署环境。


门户的应用授权选择器通过 `POST /manage/portal/api-choices` 查找当前获授权、已发布并可用的 API。浏览支持名称或路径搜索、产品与分组筛选以及分页，每页最多 100 项。回显已选项时单独提交 `selected_ids`。已撤权或脱离可见目录的 API 标签不会返回。
