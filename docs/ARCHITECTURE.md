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
    Server -->|"私网探测与状态"| Gateway
    Server -->|"私网账号管理"| Auth
    Gateway --> Upstream["后台注册的上游"]
```

| 服务 | 职责 | 进程停止后的影响 |
| --- | --- | --- |
| `openapi-server` | 管理接口、门户数据、授权决策、草稿和发布、统计审计 | 暂停管理操作。已发布调用和应用换令牌继续工作 |
| `openapi-auth` | OIDC 账号登录和会话、OAuth 客户端凭证、JWT 和 JWKS | 暂停认证和换令牌。已缓存公钥仍可在网关校验有效令牌 |
| `openapi-gateway` | 公开路由、校验、实时授权、映射、上游身份、限流和调用审计 | 暂停 API 调用。管理和认证照常工作 |
| `migrate` | 通过独立 DDL 账号执行 Goose 迁移 | Compose 等待成功退出后启动常驻服务 |

每套部署使用自己的硬件或计算节点、网络、域名、上游、PostgreSQL、Redis、登录与签名信任、密钥和日志。部署参数固定在进程外。UI、API、请求头、调试台和存储层均无环境切换入口。宿主机代理终止 HTTPS，项目 Edge 在回环地址提供控制台、门户、公开 API 及可选的管理 HTTP 入口。Edge 可独立于后端启动，按入口端口与公开 Host 校验请求并路由。Go 各进程独立构建，数据服务只在内部网络监听，网关有独立出站网络。

## 数据与发布

开发者是个人或组织，关联一个登录账号和多个应用。管理员创建开发者时可以直接选择具体 API。开发者在自己的授权集合内为各应用独立选择 API，默认空集合。应用范围通过复合外键绑定应用归属与主体授权。撤销主体授权时同一事务级联删除应用范围，后续重新授权时由开发者重新勾选。分组仅用于展示和查找。API 属于分组并引用受控上游。

管理 REST 与 MCP 通过独立管理入口接入 Server，并共享 API 配置、导入预览与发布逻辑。Server 管理主体资料和授权，Auth 生成初始密码、写入口令哈希并管理登录会话。开户通过受限事务写入主体、账号、API 授权和审计。邮箱由 Auth 唯一持有，Server 读取限定字段的视图。初始密码 24 小时到期，一次性交付，首次使用需改密。登录账号单独停用、改密和强制退出会清理会话及授权码，应用凭证与调用继续按主体状态工作。主体停用会同时阻止登录、应用换令牌与调用。

PostgreSQL 使用 `management`、`auth`、`gateway`、`audit` 四个 schema。sqlc 生成实时权限、会话和版本查询。网关通过固定 `search_path` 的窄权限数据库函数检查应用授权及启停状态，另取当前有效的上游加密签名密钥。网关只能读取发布表、调用窄查询及追加调用日志。授权查询异常时以 503 拒绝。

上游是可复用的管理实体，API 通过 UUID 引用。稳定标识是上游身份令牌的 audience。PostgreSQL 存放草稿、发布版本、运行指针和 AES-256-GCM 加密的签名密钥。库外主密钥绑定上游和密钥 UUID，发布快照只引用上游的密钥集合。签名密钥分阶段生成和启用。发布、撤权和轮换有审计记录。

上游发布在事务中把指定草稿和当前已发布路由组合成完整快照。API 全量发布应用 API 草稿与指定的已发布上游。快照保存发布 ID、活动代次和独立的 `schema_version`。当前格式 4 封装上游、路由和运营设置，使用规范 JSON 的 SHA-256 检验一致性。保存运营设置在同一事务创建发布与审计记录，沿用当前已发布路由和上游。Auth 通过窄视图单独读取并校验设置摘要，Server 和 Auth 也订阅更新并定时补偿。每个服务保留最后一份有效配置。Redis 发布通知，PostgreSQL 定期检查补足漏通知。网关核对快照，构造好所需路由和连接池，再原子切换。未通过校验时，已加载的有效代次继续服务，实例通过内部状态接口及指标报告加载结果。冷启动从 PostgreSQL 加载活动快照，如有损坏则等待修复。

历史回滚也写入新的不可变发布记录及更高活动代次，继续使用当前运营设置。禁用、授权、令牌和签名密钥状态由运行时数据库决定。上游地址回滚只替换该实体的已发布配置，API 继续使用稳定引用。

上游支持可路由业务网络、HTTP/HTTPS 和自定义端口。上游目的网段与应用来源网段都默认不限，每处可按需收窄 CIDR。探针和转发共享网关出站策略，连接前验证所有解析地址，再直连已验证的地址。HTTPS 校验原 Host 的证书，网关禁止跟随重定向并阻断平台和保留地址。探针固定为无凭证、无正文的短时 HEAD，诊断只含结果代码、耗时和可用的状态码。

可复用上游、熔断和动态分发的设计参考 [Azure APIM Backends](https://learn.microsoft.com/en-us/azure/api-management/backends) · [Apigee Target Servers](https://docs.cloud.google.com/apigee/docs/api-platform/deploy/load-balancing-across-backend-servers) · [Kong Gateway Hybrid Mode](https://developer.konghq.com/gateway/hybrid-mode/) · [OWASP SSRF Prevention](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)。


## API 契约与执行

公开业务路径固定为 `/api/…`。API 的标识、公开方法和路径、启停状态及授权关系由 PostgreSQL 关系字段管理。JSONB 草稿定义分开保存公开请求、上游请求、来源绑定、公开响应投影和结果判断。发布时编译并验证规则，Gateway 加载版本时验证并重新构建执行计划，所有实例按活动代次原子切换。

Gateway 先鉴权，再校验并重建上游请求。固定值、可信上下文和凭证引用仅存在于内部绑定。收到响应后先按 HTTP 状态和业务谓词判定结果，再逐项投影已选择的结构。上游类型不符时安全失败。门户只取得单独构造的公开 DTO，用于文档、OpenAPI 3.1 和调试。运营模拟和真实测试共用同一套编译及映射逻辑，真实测试的身份类型独立且会审计。契约子集和操作流程见[发布手册](PUBLISHING.md)。

## 认证与调用

- 登录使用 OIDC 授权码及 S256 PKCE，浏览器状态绑定一次性事务，并检查 state、nonce、issuer 和注册回调。浏览器使用 HttpOnly 会话 cookie。开发者使用管理员交付的初始密码登录并设置正式密码。密码采用 Argon2id 存储。 [OWASP Password Storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) · [NIST Digital Identity Guidelines](https://pages.nist.gov/800-63-4/sp800-63b.html)
- 应用通过 HTTP Basic 在 `POST /oauth/token` 使用 `grant_type=client_credentials`。访问令牌使用 Ed25519 签名，默认五分钟。运营设置仅调整新签发的期限，最大十五分钟。每应用最多保留两套有效凭证以便轮换，AppSecret 仅在生成时返回。
- 网关以公钥本地验证应用 JWT，使用 PostgreSQL 检查令牌、凭证及权限状态。随后执行应用 IP 白名单、Redis 限流、JSON 校验和字段映射。网关根据活动快照选择上游，并用当前有效的独立密钥签发短期应用身份。上游校验签名和受众，再基于验证后的开发者和应用执行数据权限。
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

公开 API 保留有意义的 HTTP 状态，在需要时附加结构化 `details`。OAuth、OIDC 和 JWKS 使用其标准协议。门户文档按主体授权、活动快照和启停状态过滤。在线调试使用同一网关路径，并同时核对门户会话和应用令牌的开发者归属。

OIDC 目前面向两个固定的一方客户端，登录端点适配本项目账号和权限库。JWT 使用 jwt/v5 和标准库 Ed25519，OAuth/OIDC 协议端点参加项目回归测试。OpenID Foundation 一致性套件和认证尚未执行。

更多信息见 [OpenID Foundation 一致性套件](https://openid.net/certification/about-conformance-suite/)、[Arco Design Vue](https://arco.design/vue/docs/start)、[Go 稳定版下载](https://go.dev/dl/)、[OAuth 安全最佳实践 RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html)和 [OAuth 元数据 RFC 8414](https://www.rfc-editor.org/rfc/rfc8414.html)。
