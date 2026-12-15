# Sonaops Open API 架构

## 服务、信任边界与隔离

```mermaid
flowchart LR
    Ops["运营员"] --> C["运营后台 / Vue"]
    Dev["第三方开发者"] --> P["开发者门户 / Vue"]
    Client["第三方应用"] --> TLS["宿主机代理 · HTTPS"]
    TLS --> Edge["项目 Edge · HTTP"]
    C --> Server["openapi-server"]
    P --> Server
    C --> Auth["openapi-auth"]
    P --> Auth
    P --> Gateway["openapi-gateway"]
    Edge --> Auth
    Edge --> Gateway
    Auth --> PG[("PostgreSQL")]
    Server --> PG
    Gateway --> PG
    Auth --> R[("Redis")]
    Server --> R
    Gateway --> R
    Gateway --> Upstream["部署时登记的上游"]
```

| 服务 | 职责 | 进程停止后的影响 |
| --- | --- | --- |
| `openapi-server` | 管理接口、门户数据、授权决策、草稿和发布、统计审计 | 暂停管理操作。已发布调用和应用换令牌继续工作 |
| `openapi-auth` | OIDC 账号登录和会话、OAuth 客户端凭证、JWT 和 JWKS | 暂停认证和换令牌。已缓存公钥仍可在网关校验有效令牌 |
| `openapi-gateway` | 公开路由、校验、实时授权、映射、上游身份、限流和调用审计 | 暂停 API 调用。管理和认证照常工作 |
| `migrate` | 通过独立 DDL 账号执行 Goose 迁移 | Compose 等待成功退出后启动常驻服务 |

每套部署使用自己的硬件或计算节点、网络、域名、上游、PostgreSQL、Redis、登录与签名信任、密钥和日志。部署参数固定在进程外。UI、API、请求头、调试台和存储层均无环境切换入口。宿主机代理终止 HTTPS，项目 Edge 在回环地址提供三个 HTTP 入口。Edge 可独立于后端启动，按入口端口与公开 Host 校验请求并路由。Go 各进程独立构建，数据服务只在内部网络监听，网关有独立出站网络。

## 数据与发布

开发者是个人或组织。应用归属开发者，直接申请单个 API。API 属于分组并绑定受控上游。权限使用应用和 API 的复合唯一键，支持待审、授权、拒绝、撤销。应用、开发者、API、上游与凭证均可禁用。

PostgreSQL 使用 `management`、`auth`、`gateway`、`audit` 四个 schema。独立登录角色提供最小权限，sqlc 生成运行时授权、会话查询和版本读取。网关访问判定使用窄接口 `gateway.check_access`，由固定 search_path 的数据库函数读取授权状态，只返回允许的来源网段。网关角色仅能执行该函数、读取版本及追加调用日志。数据库无法判定权限时以 503 拒绝调用。每次发布原子地将草稿固化为独立 JSON 快照并切换生效指针，活动代数单调递增。版本 ID 表示不可变发布记录，公开 API 版本由路径显式声明（例如 `/openapi/v1/…`），服务版本由各部署镜像标识。快照信封的 `schema_version` 独立演进，V1 使用规范 JSON 计算 SHA-256。读取方兼容旧数组，升级时先部署兼容读取方，再切换到 V1 写入。网关内部指标暴露实例加载的发布版本、代数、快照格式和失败次数。旧数组没有摘要，V1 校验可检测损坏和格式错误。滚动发布信号经过 Redis Pub/Sub，网关也定期从 PostgreSQL读取活动代数。网关完整校验快照后原子替换本地路由。一份无法验证的快照保留此前已加载的版本。回滚重新指向已保存的快照，权限、凭证及停用状态仍按当前数据库状态实时执行。

## 认证与调用

- 登录使用 OIDC 授权码及 S256 PKCE，浏览器状态绑定一次性事务，并检查 state、nonce、issuer 和注册回调。浏览器使用 HttpOnly 会话 cookie。开发者通过一次性邀请建立账号。
- 应用通过 HTTP Basic 在 `POST /oauth/token` 使用 `grant_type=client_credentials`。访问令牌使用 Ed25519 签名，有效期五分钟。每应用最多保留两套有效凭证以便轮换，AppSecret 仅在生成时返回。
- 网关以公钥本地验证应用 JWT，使用 PostgreSQL 检查令牌、凭证及权限状态。随后执行应用 IP 白名单、Redis 限流、JSON 校验和字段映射。网关从部署配置选择固定上游，并用独立上游密钥签发短期应用身份。上游校验签名和受众，再基于验证后的开发者和应用执行数据权限。
- API 支持显式配置 path、query、body 来源和目标字段。JSON 响应通过白名单映射，失败使用配置过的安全错误信息。主动防护包括出站 CIDR、禁跟随重定向、超时及熔断。
- 调用审计异步批量写入，存储请求 ID、应用、API、HTTP 方法、响应码和耗时。边缘入口生成 UUIDv4，网关仅从可信 Edge 接受该值，并将同一个 ID 用于响应头、JSON、调用审计和签名后的上游请求。直接到网关的请求由网关生成 ID。凭证、Cookie、查询参数和原始请求、响应主体不入日志。

## 对外 JSON 协议

```json
{
  "code": "NOT_FOUND",
  "message": "API not found",
  "timestamp": "2026-12-15T02:30:00Z",
  "request_id": "a670570e-e379-4f5c-82eb-dffa59d8e2cc",
  "data": null
}
```

公开 API 保留有意义的 HTTP 状态，在需要时附加结构化 `details`。OAuth、OIDC 和 JWKS 使用其标准协议。管理后台和门户支持发布后的 OpenAPI 文档，在线调试用开发者提供的短期应用令牌调用同一网关路径。

OIDC 目前面向两个固定的一方客户端，登录端点适配本项目账号和权限库。JWT 使用 jwt/v5 和标准库 Ed25519，OAuth/OIDC 协议端点参加项目回归测试。OpenID Foundation 一致性套件和认证尚未执行。

更多信息见 [OpenID Foundation 一致性套件](https://openid.net/certification/about-conformance-suite/)、[Arco Design Vue](https://arco.design/vue/docs/start)、[Go 稳定版下载](https://go.dev/dl/)、[OAuth 安全最佳实践 RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html)和 [OAuth 元数据 RFC 8414](https://www.rfc-editor.org/rfc/rfc8414.html)。
