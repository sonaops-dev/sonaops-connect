# 上游系统接入指南

适用于上游开发人员和部署人员。目标是让网关能找到上游、传入可信应用身份，并让运营人员能在后台注册和管理连接。完成后由运营人员[配置并发布公开 API](PUBLISHING.md)。

## 接入前交接

| 上游负责人提供 | 示例 |
| --- | --- |
| 服务地址及可选网络限制 | `https://provider.example.invalid:8443`，如需收窄可填 `192.0.2.10/32` |
| 路径、方法、参数、成功与异常样本 | `POST /protocol/{segment}?out=protocol`，请求体为 `{"value":12}` |
| 允许公开的字段及数据授权规则 | 只公开 `result.type`、`result.value`、`result.query`，按应用身份限定数据范围 |
| 接口能力与联系人 | 超时预算、允许的每分钟调用量、写入能否安全重试、变更通知渠道 |

文中的域名和 IP 为文档占位值。路径与仓库的[协议测试服务](../tests/fixture.py)一致。测试服务由独立验收脚本启动，常规部署的初始 API 目录为空。

## 1. 选择连接认证和调用身份

在上游草稿中显式配置 authentication 和 caller_identity。认证材料由网关独立注入，不能由公开请求、映射或 CEL 读取和覆盖。

| authentication.type | 上游收到的认证 | 配置 |
| --- | --- | --- |
| signed_identity | Authorization 中的短期签名 JWT | caller_identity 必须为 signed_jwt |
| none | 无 HTTP 认证 | 可独立开启签名调用身份 |
| basic | HTTP Basic | basic 类型凭证配置，HTTPS |
| bearer | 固定 Bearer | bearer 类型凭证配置，HTTPS |
| api_key | 指定的安全请求头 | api_key 类型凭证配置、明确 Header，HTTPS |
| oauth2_client_credentials | 换取的短期 Bearer | OAuth 凭证配置、HTTPS 令牌端点、允许网段、Scope 与 client_secret_basic 或 client_secret_post |

caller_identity.type 为 signed_jwt 或 none。signed_identity 使用 Authorization；其它认证模式下开启签名身份时，JWT 位于 X-Sonaops-Identity。上游持有的服务凭证与调用者身份各自校验，租户、对象和事件权限仍由上游负责。

client_tls 引用独立的 client_certificate 配置，可与任意 HTTPS 认证组合。配置包括客户端证书链、私钥及可选信任 CA。服务端证书链和目标主机名始终需要通过验证。

### 验证签名调用身份

开启签名调用身份后，网关按映射重建请求，并为每次转发签发专用 JWT。上游按所选认证模式读取身份头和 `X-Request-ID`。调用方的 AppSecret 只用于向平台换令牌。注册时选择签名身份，才生成上游专用的签名密钥。管理员将一次性展示的密钥交给上游负责人。

使用维护中的 JWT 库，依据[网关签发实现](../internal/gateway/upstream.go)和 [JWT 验证规范](https://www.rfc-editor.org/rfc/rfc8725.html#section-3)检查以下内容。

| 项目 | 上游检查 |
| --- | --- |
| 密钥和算法 | 按 JWT 头的 `kid` 查找 32 字节的密钥。将后台提供的值按无填充 Base64URL 解码，固定使用 HS256，验证签名和 `typ=sonaops-upstream+jwt` |
| 签发者与受众 | `iss=sonaops-gateway`，`aud` 包含本服务的稳定标识，以注册后界面显示的标识为准 |
| 时间 | 校验 `iat`、`exp`，当前签发有效期 30 秒。两端保持时钟同步 |
| 请求关联 | `request_id` 与 `X-Request-ID` 一致，`jti` 标识本次签发 |
| 数据授权 | `sub` 是应用 ID，`developer_id` 是开发者 ID，`api_id` 是公开接口 ID。校验应用能否执行目标操作并访问所请求的数据 |

身份验证失败时拒绝请求。按可信声明和上游自己的授权记录限定数据范围，尤其要检查调用者传来的资源标识。对于需要防重复处理的写入，双方另行约定稳定的业务幂等键，每次签发的 `jti` 只对应一次转发。

### 上游 HTTP 契约

```http
POST /protocol/plain?out=protocol HTTP/1.1
Host: provider.example.invalid
Authorization: Bearer <网关签发的短期身份>
X-Request-ID: <本次请求标识>
Content-Type: application/json
Accept: application/json

{"value":12}
```

成功时返回 HTTP 200 和 `Content-Type: application/json`。

```json
{
  "result": {"type": "plain", "value": 12, "query": "protocol"},
  "private": "internal-only"
}
```

使用 HTTP 状态以及可选的 JSON 业务码或布尔结果表达成功与失败。例如上游 409，或 HTTP 200 且 `error.code` 匹配已配置的业务错误，都可以映射为公开 422。上游可用 `X-Api-Param-*` 读取受控业务头。XML 可按明确媒体类型使用 raw 字节正文；网关不提供 SOAP 业务语义。gRPC 或多接口编排由业务适配服务提供受控 HTTP 接口。

运营后台真实测试会签发 `typ=sonaops-upstream-test+jwt`、`test=true` 的专用短期令牌。此时 `sub` 为测试操作者 ID，`developer_id` 为空。上游应按单独的测试权限处理，普通应用授权逻辑继续校验 `typ=sonaops-upstream+jwt` 和开发者身份。

## 2. 从运营后台登记并发布

1. 确认网关可访问上游地址。HTTPS 服务使用有效证书，证书名称匹配主机名。
2. 在「Upstreams → Register upstream」填写名称、服务地址和可选描述。后台自动生成稳定标识；显式选择认证模式与调用身份。需要签名身份时生成一次性签名密钥。高级区的 CIDR 默认为空，需要缩小目的网段时再填写。超时和熔断默认继承平台设置。
3. 点击「Test connection」。网关向 `/` 发送使用当前连接认证的 HEAD，显示上游返回状态。配置专用健康路径后，探针要求该路径返回 2xx。
4. 对签名身份，通过受控渠道交付一次性展示的密钥、kid 和稳定标识，上游配置验证器后启用密钥。其它认证在凭证配置中暂存并激活秘密版本；列表只展示元数据。mTLS 单独暂存并激活证书。遗失待启用签名密钥时丢弃并重新生成。
5. 在详情页核对变更、点击发布，检查网关实际加载代次。随后在 API 配置中选择上游并发布 API。 [配置与授权](PUBLISHING.md)

发布上游产生不可变修订并更新后续选择的默认修订。已有 API 继续绑定各自的上游修订。迁移已有调用需要选择具体 API、更新修订绑定并审核发布，共享同一上游的其他 API 保持原目标。

## 3. 修改、轮换和退出

- 修改地址、超时或熔断参数时，先保存草稿、测试，再预览差异并发布。发布后观察实例加载代次。选择目标 API 切换修订并发布，再验证真实调用结果。
- 轮换时生成待启用密钥。上游先通过不同 `kid` 同时接受两个版本，然后启用新密钥。确认新签发使用新 `kid` 后，等至少 30 秒的令牌有效期、时钟容差和在途请求结束，再从上游移除旧密钥。数据库实时决定签发版本。
- 停用上游会立即阻止新调用。详情页显示发布与草稿中的引用。选择历史配置进行回滚时会产生新代次，必要时另行启用上游。审计保留操作与相关上游的 ID。

## 4. 服务凭证生命周期

凭证配置绑定上游，kind 创建后不可改变。秘密版本按 pending → active → revoked 管理，同一配置最多一个 pending 和一个 active；撤销不可逆。暂存不影响当前调用。激活新版本时原有效版本撤销，禁用配置后新调用拒绝。进行中的 SSE 在收到失效通知或周期复核时停止，资源随之释放。需要切换认证类型时，创建另一个配置并通过明确的上游修订选择它。

OAuth 按令牌端点、Scope、客户端认证方式和凭证版本隔离缓存。并发刷新合并，缓存和获取并发均有上限。令牌端点超时、返回异常或试图重定向时拒绝；不会使用旧凭证继续请求。公开响应、联调和流事件均清除实际凭证及其编码形式。

mTLS 轮换后新请求使用新证书连接池，旧闲置连接关闭。过期证书、错配私钥、不受信任链和错误主机名均拒绝。用于生产的私钥和令牌秘密不应写入工作草稿、API 样例、Bundle 或日志。管理操作入口与权限见 [管理指南](MANAGEMENT.md)。

## 文件与持久任务

文件使用原始字节路径，网关保留获准 Content-Type 的 boundary 等必要参数，不解析文件部件或保存内容。上游负责类型、内容安全、业务大小和存储检查，以及客户端中断时处理未完成上传。下载须返回声明的成功状态与媒体，不依赖任意 Cookie 或响应头透传。[正文传输](RAW_BODIES.md)

异步任务在发送 202 前持久化任务、幂等键和摘要。每次状态、幂等查询、取消、结果和事件都基于可信 developer_id/sub 校验归属，不能因 API 已授权就直接读取任意任务。HTTP 断线只中止传输，不取消持久业务。重复键、摘要冲突、处理中、未知结果恢复、终态和取消按明确协议实现。[任务协议](ASYNC_TASKS.md)
