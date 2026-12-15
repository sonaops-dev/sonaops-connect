# 上游系统接入指南

适用于上游开发人员和部署人员。目标是让网关能找到上游、传入可信应用身份，并让运营人员能在后台注册和管理连接。完成后由运营人员[配置并发布公开 API](PUBLISHING.md)。

## 接入前交接

| 上游负责人提供 | 示例 |
| --- | --- |
| 稳定标识、服务地址、实际出站网段 | `fixture`、`https://provider.example.invalid`、`192.0.2.10/32` |
| 路径、方法、参数、成功与异常样本 | `POST /protocol/{segment}?out=protocol`，请求体为 `{"value":12}` |
| 允许公开的字段及数据授权规则 | 只公开 `result.type`、`result.value`、`result.query`，按应用身份限定数据范围 |
| 接口能力与联系人 | 超时预算、允许的每分钟调用量、写入能否安全重试、变更通知渠道 |

文中的域名和 IP 为文档占位值。路径与仓库的[协议测试服务](../tests/fixture.py)一致。测试服务由独立验收脚本启动，常规部署的初始 API 目录为空。

## 1. 让上游验证网关身份

网关按映射重建请求，并为每次转发签发专用 JWT。上游读取 `Authorization: Bearer <JWT>` 和 `X-Request-ID`。调用方的 AppSecret 只用于向平台换令牌。管理员在后台生成该上游专用的签名密钥，并将一次性返回的密钥交给上游负责人。

使用维护中的 JWT 库，依据[网关签发实现](../internal/gateway/upstream.go)和 [JWT 验证规范](https://www.rfc-editor.org/rfc/rfc8725.html#section-3)检查以下内容。

| 项目 | 上游检查 |
| --- | --- |
| 密钥和算法 | 按 JWT 头的 `kid` 查找 32 字节的密钥。将后台提供的值按无填充 Base64URL 解码，固定使用 HS256，验证签名和 `typ=sonaops-upstream+jwt` |
| 签发者与受众 | `iss=sonaops-gateway`，`aud` 包含本服务的稳定标识，如 `fixture`。兼容字符串和数组形式 |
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

错误用 HTTP 状态表达。例如上游 409 可映射为公开 422。网关按 HTTP 状态判断成功，HTTP 200 内部的业务错误字段无法触发错误映射。此类接口应先在上游或适配服务归一化。只有请求、响应里的显式映射生效。自定义 Header 鉴权、XML、gRPC 或多接口编排需由上游适配为本协议。

## 2. 从运营后台登记并发布

1. 运维先确认服务 DNS、实际解析网段、端口和协议落在本部署批准的范围内。为探针提供稳定路径，例如 `/health`。该路径应接受无认证 HEAD，并在适合接收流量时返回 2xx。 [部署网络边界](DEPLOYMENT.md)
2. 进入运营后台的「Upstreams → Register upstream」。填写名称、稳定标识、描述、协议、主机和端口。每行填写一个精确 CIDR，设置请求超时、健康路径、熔断失败阈值和冷却时间。正式 HTTPS 使用有效证书，证书名称匹配主机名。
3. 保存草稿，点击「Test connection」。由网关发起受限 HEAD，结果显示出站拒绝、DNS、超时、连接、证书或非成功状态等原因。业务 API 中的签名及字段映射在正式调用链另行验收。
4. 生成签名密钥。在界面关闭前通过受控渠道将密钥及 `kid` 交给上游负责人。上游先将密钥装入验证器，再由管理员启用。遗失待启用密钥时丢弃该版本并重新生成。
5. 在详情页核对变更、点击发布，检查网关实际加载代次。随后在 API 配置中选择上游并发布 API。 [配置与授权](PUBLISHING.md)

发布上游只更新该上游的活动配置和所用快照。其他 API 草稿从各自发布流程进入活动配置。

## 3. 修改、轮换和退出

- 修改地址、超时或熔断参数时，先保存草稿、测试，再预览差异并发布。发布后观察实例加载代次和通用协议调用结果。
- 轮换时生成待启用密钥。上游先通过不同 `kid` 同时接受两个版本，然后启用新密钥。确认新签发使用新 `kid` 后，等至少 30 秒的令牌有效期、时钟容差和在途请求结束，再从上游移除旧密钥。数据库实时决定签发版本。
- 停用上游会立即阻止新调用。详情页显示发布与草稿中的引用。选择历史配置进行回滚时会产生新代次，必要时另行启用上游。审计保留操作与相关上游的 ID。
