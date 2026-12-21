# 接入上游服务

[English](../../guides/service-integration.md) · **简体中文**

准备服务地址、允许的目标、方法、成功和失败样例、可公开字段、超时与重试限制及凭证负责人。明确每类业务对象允许哪些调用方访问。

## 登记和探测

1. 选择所属产品。其他产品需使用该服务时显式共享。共享允许绑定服务，不赋予管理权限或应用访问权。
2. 为同一业务服务添加 1 至 32 个节点。填写小写域名或规范 IP、端口及主备角色。节点共用协议、凭证、调用身份、目标限制和健康路径。可用 CIDR 收窄出口。检查 Gateway 的 DNS 和防火墙可达性。
3. 设置服务超时上限 `governance.timeout_ms`。API 可在此范围内覆盖平台默认值。分别配置认证和调用身份。测试全部节点。默认向 `/` 发送 HEAD，专用健康路径须返回 2xx。
4. 应用修订，核对每个实例加载的配置和节点可用性，再[发布路由](api-publishing.md)。连接测试仅反映测试时刻的状态。

## 服务认证

| `authentication.type` | 服务收到的内容 |
| --- | --- |
| `none` | 无 HTTP 凭证 |
| `signed_identity` | 短期 Bearer JWT，要求 `signed_jwt` |
| `basic` | HTTPS 上的 HTTP Basic |
| `bearer` | HTTPS 上的固定 Bearer 令牌 |
| `api_key` | HTTPS 上的指定请求头 |
| `oauth2_client_credentials` | 通过 HTTPS 令牌端点获取 Bearer，指定 Scope、允许网段及 `client_secret_basic` 或 `client_secret_post` |

双向 TLS 使用 `client_tls` 引用 `client_certificate` 配置，提供证书链、私钥和可选信任 CA。Gateway 验证服务端证书链和主机名。凭证由网关独立注入，公开映射和 CEL 无权访问。

## 校验调用身份

开启 `caller_identity.type=signed_jwt` 时，`signed_identity` 从 `Authorization` 取 JWT，其他认证方式从 `X-Sonaops-Identity` 取。将一次性签名密钥安全交给服务负责人。选择 `none` 时没有签名调用声明。

- 使用维护中的 JWT 库。按 `kid` 查找无填充 Base64URL 解码后的 32 字节密钥。固定 HS256 和 `typ=sonaops-service+jwt`。验证签名、`iss=sonaops-gateway` 和 `aud` 中的服务稳定标识。
- 检查 `iat`、`exp`（有效期 30 秒），核对 `request_id` 与 `X-Request-ID`。保持时钟同步，拒绝无效身份。按 `sub`（应用）、`developer_id` 和 `api_id` 校验对象权限。每次转发都有独立的 `jti`，业务去重使用稳定的业务键。

## 变更与退出

暂存新凭证，确认目标接受后激活，核实真实流量再撤销旧版本。跨产品检查依赖 API，执行已有回归用例，单独核查未覆盖的路由。停用共享服务前先替换绑定并确认发布生效。
