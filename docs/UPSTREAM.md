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

## 1. 让上游验证网关身份

网关按映射重建请求，并为每次转发签发专用 JWT。上游读取 `Authorization: Bearer <JWT>` 和 `X-Request-ID`。调用方的 AppSecret 只用于向平台换令牌。后台注册时生成上游专用的签名密钥。管理员将一次性展示的密钥交给上游负责人。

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

使用 HTTP 状态以及可选的 JSON 业务码或布尔结果表达成功与失败。例如上游 409，或 HTTP 200 且 `error.code` 匹配已配置的业务错误，都可以映射为公开 422。上游可用 `X-Api-Param-*` 读取受控业务头。XML、gRPC 或多接口编排由上游适配为 HTTP/JSON。

运营后台真实测试会签发 `typ=sonaops-upstream-test+jwt`、`test=true` 的专用短期令牌。此时 `sub` 为测试操作者 ID，`developer_id` 为空。上游应按单独的测试权限处理，普通应用授权逻辑继续校验 `typ=sonaops-upstream+jwt` 和开发者身份。

## 2. 从运营后台登记并发布

1. 确认网关可访问上游地址。HTTPS 服务使用有效证书，证书名称匹配主机名。
2. 在「Upstreams → Register upstream」填写名称、服务地址和可选描述。后台自动生成稳定标识和签名密钥。高级区的 CIDR 默认为空，需要缩小目的网段时再填写。超时和熔断默认继承平台设置。
3. 点击「Test connection」。网关默认向 `/` 发送无认证 HEAD 来确认传输连通性，显示上游返回状态。配置专用健康路径后，探针要求该路径返回 2xx。
4. 通过受控渠道交付一次性展示的密钥、`kid` 和稳定标识。上游配置验证器后，管理员启用密钥。遗失待启用密钥时丢弃该版本并重新生成。
5. 在详情页核对变更、点击发布，检查网关实际加载代次。随后在 API 配置中选择上游并发布 API。 [配置与授权](PUBLISHING.md)

发布上游产生不可变修订并更新后续选择的默认修订。已有 API 继续绑定各自的上游修订。迁移已有调用需要选择具体 API、更新修订绑定并审核发布，共享同一上游的其他 API 保持原目标。

## 3. 修改、轮换和退出

- 修改地址、超时或熔断参数时，先保存草稿、测试，再预览差异并发布。发布后观察实例加载代次。选择目标 API 切换修订并发布，再验证真实调用结果。
- 轮换时生成待启用密钥。上游先通过不同 `kid` 同时接受两个版本，然后启用新密钥。确认新签发使用新 `kid` 后，等至少 30 秒的令牌有效期、时钟容差和在途请求结束，再从上游移除旧密钥。数据库实时决定签发版本。
- 停用上游会立即阻止新调用。详情页显示发布与草稿中的引用。选择历史配置进行回滚时会产生新代次，必要时另行启用上游。审计保留操作与相关上游的 ID。
