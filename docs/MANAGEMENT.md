# 管理 API、MCP 与跨环境发布

## 启用管理入口

在部署环境设置 `MANAGEMENT_ORIGIN` 和 `MANAGEMENT_PORT`。生产使用独立的 HTTPS 域名。宿主机反向代理将该域名转发到对应的回环端口，保留请求的原始 Host。

| 地址 | 用途 |
| --- | --- |
| `https://management.example.com/v1/openapi.json` | 管理 API 的 OpenAPI 3.1 契约 |
| `https://management.example.com/v1` | REST API |
| `https://management.example.com/mcp` | MCP Streamable HTTP |
| `https://management.example.com/oauth/management/token` | 管理应用换取访问令牌 |

管理请求同时校验操作 Scope 和明确的资源权限。管理员可通过 PUT /manage/admin/resource-permissions 分配调用主体的资源集合。列表只返回主体获准读取的对象，创建 API 需要目标分组和服务的资源权限。

在内置控制台打开 **Management applications**，创建仅拥有所需 Scope 的应用，选中 REST 或 MCP，并签发凭证。Client Secret 只展示一次。用综合后台的密钥管理系统保存凭证，由后端调用 Sonaops。测试、生产和自动化任务分别使用独立的管理应用。可同时保留两套有效凭证用于轮换，禁用应用、修改授权策略或吊销凭证会立即影响现有令牌。

控制台在凭证签发期间阻止离开，并在关闭或离开当前展示的一次性密钥时要求确认。再次签发也需要先确认放弃当前展示的密钥。用户可主动复制显示的值；若浏览器不允许访问剪贴板，可手动选中并复制。Webhook 签名密钥默认遮蔽，手动复制时先选择显示密钥，再使用复制快捷键。浏览器刷新会提示保护，复制不代表密钥已经安全保存。

管理应用凭证或服务签名密钥签发结果不明时，密钥可能已创建但不能再次查看。先刷新并核对凭证状态，撤销或丢弃无法确认的密钥后再生成；刷新失败时需先重试刷新。

服务注册或 Webhook 目标创建、签名密钥轮换结果不明时，操作可能已经生效而未收到的一次性密钥无法再次查看。请先刷新并核对目标；如需使用签名密钥，丢弃无法获取的服务待激活密钥后重新生成，或重新轮换 Webhook 密钥并更新接收方。Webhook 轮换可能立即影响后续投递。

## 请求日志

`GET /v1/logs` 以及内置控制台和门户的日志入口接受 `application` 和 `api`，用于按当前可见名称查询。`api` 也匹配可见路径。两个字段都接受完整 ID。需要精确匹配时可传入 `application_id`、`api_id` 或 `request_id`。时间条件 `from` 和 `to` 使用 RFC 3339，包含起点、排除终点。`status` 筛选 HTTP 状态。

成功的列表响应包含 `Sonaops-Log-Retained-From` 响应头，给出连续留存区间的起点。列表和分析只使用该时间之后的记录。分析响应的 `requested_from` 给出要求的起点，`retained_from` 给出留存起点，`from` 至 `to` 给出用于统计和分桶的交集。交集为空时 `from` 等于 `to`。

结果按时间和内部记录顺序倒序返回，`limit` 默认 50，最大 200。使用同一筛选条件并将最后一条记录的 `cursor` 传给 `before`，可以读取更早的记录。返回数组仅代表本批数据。应用名称、API 名称及路径来自当前授权可见的资源，空字符串表示该元数据不可用。门户使用已发布且当前可见的 API 契约。执行终态 `outcome`、HTTP 状态 `status` 与公开结果码 `code` 独立表达。

### 请求耗时详情

控制台从调用日志打开单条详情。管理 API 使用 `GET /v1/logs?request_id=<完整请求ID>`，保留原有的数组、过滤、排序、分页与 `logs:read` 资源限制。管理端只有按完整请求 ID 查询时才包含 `diagnostics`。普通列表及门户响应均省略该字段。控制台按记录游标核对结果，避免错配相同请求 ID 的记录。

- `diagnostics.trace_id` 是 32 位小写十六进制追踪 ID，`diagnostics.span_id` 是 16 位网关 Span ID。在运营控制台展开高级筛选，或使用 `GET /v1/logs?trace_id=<完整追踪ID>` 精确检索有权查看的记录。开发者门户拒绝追踪 ID 筛选。外部追踪系统的关联方式见[部署说明](DEPLOYMENT.md#gateway-分布式追踪)。
- `diagnostics.version_id` 是 Gateway 为此请求取得的发布版本。未取得已发布快照时为 null。在途请求不会随配置刷新切换版本。
- `diagnostics.timing` 内的阶段和尝试使用微秒。null 表示未测到，0 表示实测不足 1 微秒。详情中短横线表示缺失。总耗时 `latency_ms` 单独记录。
- `attempts[]` 按实际出站顺序排列。每次尝试的 `offset_us` 从网关开始处理请求计时。`first_byte_us`、`headers_us` 和 `duration_us` 从该次尝试开始计时。前两者分别表示首个响应字节和完整响应头。第三项止于收到响应头或传输失败，不包含读取响应正文的时间。`retry_wait_us` 记录本次尝试结束后实际等待的退避时间。
- `reused` 为连接复用状态。没有连接观测时为 null。`result=response` 表示收到 HTTP 响应，`status` 是该次服务状态。`result=transport_error` 表示传输失败，没有服务状态。业务是否成功由原有 `outcome` 判定。

例如，第一次请求返回 503，退避后第二次返回 200，随后流中断。详情保留两次尝试和原始等待时长。最终结果仍需检查 `termination_reason`。详见[网关计时边界](RUNTIME_CONSISTENCY.md#请求计时边界)。

## 控制台运营账号

控制台的全权管理员在 **Console operators** 中创建受限运营账号，分配明确的操作 Scope 和资源 ID。初始密码只展示一次，账号首次登录必须改密。空 Scope 集合表示无操作权限。运营账号与管理客户端分别使用 `operator_account` 和 `management_client` 资源权限主体，外部员工身份使用 `external_operator`。管理员负责账号和权限管理，运营账号不能授予自己权限或创建管理客户端。

创建运营账号或开发者账号及重置密码时，等待生成请求完成并通过安全渠道保存或交付临时密码。生成期间页面会阻止导航，并在刷新时请求浏览器确认。密码显示时关闭窗口或离开页面会提示确认，因为关闭后无法再次查看。

如果创建账号或重置密码的请求因连接中断或服务错误而结果不明，账号可能已经创建或密码可能已重置，但未收到的临时密码无法再次查看。请先核对账号；账号存在时重新重置密码以获取新的临时密码，避免盲目重复创建。

编辑运营账号的操作范围、资源权限，或开发者资料和直接 API 授权时，关闭编辑窗口或离开页面会在存在未保存更改时请求确认。刷新页面时浏览器也会提示。授权预览尚未提交，仍需保存才能生效。

运营会话每次请求复核当前 Scope 与资源权限。修改 Scope、禁用、改密或撤销会话后，旧会话失效。控制台按权限显示导航和按钮，服务端对列表、单项及批量操作执行相同检查。编辑、模拟、真实联调、审核和发布使用独立 Scope。真实联调默认使用所选服务的当前已应用配置。有权限时可选择待应用配置执行联调，两种目标分别记录配置摘要。

控制台对操作员的启停、密码重置与全端会话撤销显示目标账号及会话失效提示，确认后才提交。密码重置后的临时密码仅展示一次，需安全保存。

API 编辑器的内嵌工作台和独立测试入口使用已保存的 API 契约。模拟测试需要 `apis:simulate`，使用应用中的服务配置做离线兼容检查。尚未应用服务时，模拟可用已保存的待应用配置，证据随测试目标一起记录。模拟请求由系统选择配置，提交 `service_target` 会被拒绝。真实测试需要 `apis:test` 和发送前确认，默认选择 `applied`。只有存在已保存的待应用连接更改且操作者有对应服务的 `services:test` 权限时，才可明确传 `pending`。读取目标连接详情还需要服务读取权限。连接测试在服务中执行。

控制台在离开含测试输入或结果的工作台前要求确认，刷新也会提示；测试进行中需等待完成，真实流式联调可以主动停止。保存 API 草稿时，已有测试输入和结果会留在编辑器中。

切换请求或响应格式可能移除不兼容的正文、映射和策略。编辑器会在应用这类更改前列出受影响的配置，取消时保留当前草稿；确认后再切回原格式不会恢复已移除的配置。

## 产品、服务与授权

- 管理员在运营后台创建产品。通过 `/v1/products` 查询和维护当前主体获准管理的产品。创建 API 分组时提交 `product_id`，注册服务时提交 `owner_product_id`。同一产品内的分组或服务显示名称要求唯一，稳定键和服务标识全局唯一。
- 产品和 API 分组的显示名称最长 120 个 Unicode 码点，描述最长 4,000 个。读取结果包含 `generation`。更新名称和描述时提交所读代次，代次过时返回 409。结构化字段错误包含 `code`、`field`、`message`，超长时还包含 `limit`。
- 使用 `PUT /v1/products/{id}/services/{serviceID}` 共享服务。运营人员需要两个产品的共享权限和服务读取权限。移除共享前，先处理依赖该服务的草稿及活动发布。
- 使用 `POST /v1/developers/{id}/apis/preview` 预览变更。提交 `add` 或 `remove`，各自可以包含 `product_ids`、`group_ids`、`api_ids` 和可选的 `exclude_api_ids`。服务端按活动发布展开产品及分组，按 API 核验授权范围。
- 核对 `added`、`removed` 和 `affected_applications` 后，将预览的 `revision` 提交给 `PUT /v1/developers/{id}/apis`。Server 重新核验目录、权限和受影响的应用分配，再在事务中写入变更。撤销开发者的 API 权限会同步移除其应用中的对应 API。

## 服务间调用

使用 OAuth 2.0 Client Credentials 和 HTTP Basic 请求管理令牌。下方变量应由服务端密钥管理系统注入。

```sh
curl --fail-with-body --silent --show-error \
  -u "$SONAOPS_CLIENT_ID:$SONAOPS_CLIENT_SECRET" \
  --data-urlencode grant_type=client_credentials \
  --data-urlencode "resource=$SONAOPS_MANAGEMENT_ORIGIN/v1" \
  --data-urlencode 'scope=apis:read' \
  "$SONAOPS_MANAGEMENT_ORIGIN/oauth/management/token"
```

访问令牌有效期为五分钟。在管理请求的 `Authorization` 头中使用 `Bearer <access_token>`。MCP 自动化应将 `resource` 改为 `$SONAOPS_MANAGEMENT_ORIGIN/mcp`。客户端可以通过受保护资源元数据发现授权服务器。使用支持 Client Credentials 的 MCP 客户端，或由内部 Agent 运行时定期换取和注入短期令牌。

如果综合后台或桌面客户端代表员工发起操作，可配置企业 OAuth 授权服务器。服务端接受资源受众为 `/v1` 或 `/mcp` 完整 URL 的 RFC 9068 JWT 访问令牌，校验签名、`auth_time`、授权客户端与 Scope。为员工客户端注册授权码与 PKCE，确保 IdP 仅向实际获得权限的员工签发对应 Scope。通过 `MANAGEMENT_IDP_ISSUER`、`MANAGEMENT_IDP_JWKS_URL`、`MANAGEMENT_IDP_CLIENT_IDS` 和 `MANAGEMENT_IDP_SCOPES` 配置此功能。使用标准 Compose 部署且企业 JWKS 位于外部网络时，通过 `-f deploy/compose.management-idp.yaml` 为 Server 启用出站连接。审计同时记录真实操作主体、客户端和请求 ID。

## 消费者版本迁移影响

管理 API 列表 `GET /v1/apis` 返回 `items` 和可选的 `next_cursor`。按稳定标识排序，下一页原样传入 `cursor` 并保留其他筛选项。默认每页 25 条，`limit` 最大 100。支持 `search`、`product_id`、`group_id`、`service_id`、`method` 和 `publication_status`。服务筛选匹配草稿或活动发布中的服务。恢复已选条目的标签时，可单独传 `selected_ids`，使用逗号分隔 1–100 个不同的 API UUID。两种查询都只返回许可范围内的摘要。读取完整草稿、校验结果和最新测试证据时使用 `GET /v1/apis/{id}`。

列表返回最近一次测试的 `test_status`，有证据时同时返回 `test_mode`。普通工作稿测试按当前 API 定义、服务配置修订、编译环境和活动策略核对。待应用服务配置按草稿代次核对。发布候选证据标为 `candidate`，详情里的证据 `status` 使用同一规则。`publish_blocker` 提示已知的 API 或服务停用、服务未应用或草稿未变。是否可以发布由相应变更集的配置校验、审核和候选证据决定。

REST 使用 `GET /v1/apis/{id}/migration-impact`。MCP 使用只读工具 `get_api_migration_impact`，以 `key` 选择原版 API。两者共享[观测规则](CONSUMER_CONTRACTS.md#迁移影响)。

- 需要 `apis:read`、`applications:read`、`logs:read`。受限主体对原版 API 要同时拥有 API 和日志读取权限，应用需要逐个授予读取权限。替代版执行相同的 API 和日志检查，缺少任一权限时省略替代版本及其活动。仅应用级日志权限不足以读取整项 API 迁移报告。
- 省略时间窗时查询最近 7 天。也可同时传入 UTC 时间 `from` 与 `to`，例如 `2026-11-01T00:00:00Z` 至 `2026-11-08T00:00:00Z`，左闭右开，最多 30 天。每页 `limit` 默认为 50，上限 100。
- 返回 `base_version`、时间窗、操作系列、版本、`applications` 和 `unassigned`。先按应用 UUID 排序，再列出持有原版授权且未分配给任何**可见**应用的开发者。后一组还要求 `developers:read` 和对应资源权限，不能由此推断隐藏应用的分配情况。两组共用分页上限。没有跨权限总数和批量导出。
- 下一页将 `next_cursor` 作为 `cursor` 传入，保留同一 API 和身份，无需重传时间窗。每页使用单独的只读一致性快照并重新核权。迟到日志、授权调整和清理可能改变结果。发布版本变化返回 409，需重新查询。无已发布消费者版本返回 404。

## 用 AI 配置 API

1. 在 AI 客户端建立指向测试环境 `/mcp` 的连接，授予 `api-groups:read`、`services:read`、`apis:read`、`apis:write` 和 `apis:simulate`。导出与导入使用各自的 Scope。
2. 提供 OpenAPI 文档或脱敏样例，告诉 AI 应公开的接口和字段。使用 `analyze_api_document` 提取候选配置，再用 `plan_api_draft` 校验完整的请求、响应、映射和错误规则。
3. 用 `apply_api_draft` 保存草稿。更新需要提交已读的草稿 generation 和 revision。用 `simulate_api` 提交夹具并检查公开响应。
4. 使用 `test_api_live` 联调公开方法和服务方法均为 GET 的草稿。该工具需要 `apis:test`。控制台和 REST 提供其他方法的真实联调。

## 导出测试版本并发布到生产

版本的 API 清单和 Bundle 导出分别在单个只读事务中按发布和当前授权查询。清单只列出具备 `bundles:export` 资源权限的 API。直接导出包含无权访问的已发布 API 时，整个请求返回拒绝。

在测试和生产为对应服务设置相同的服务 `identifier`。服务地址、网络限制和签名凭证分别在各环境维护。测试与生产使用不同服务标识时，可在导入计划中提交 `service_bindings`，把源标识绑定到已发布且启用的本地服务。

1. 在测试控制台 **API bundles** 选择发布版本和 API，下载 `.sonaops.json`。REST API 和 MCP 使用同一版本化契约，也接受人工或 AI 编写的结构化 JSON。
2. 在生产上传同一个文件并预览。预览会校验配置结构、映射、服务依赖和路由冲突，并显示新增、更新、公开字段变化和已有授权的影响范围。
3. 有 apis:simulate 权限的调用者先通过 POST /v1/change-sets/{id}/test 断言候选样例，有 releases:review 权限的调用者通过 POST /v1/change-sets/{id}/review 取得审核 revision，再由 releases:publish 权限调用者提交。确认绑定服务端保存的预览和 revision，只原子发布包内 API。普通发布先 POST /v1/publish/plan 选择 api_ids，再通过同一个 /v1/change-sets/{id}/publish 提交。历史回滚先 POST /v1/versions/{id}/plan。目标已有 API 保留原 UUID、授权和启停状态。如果预览已过期，或目标版本和相关配置已变化，重新生成预览。
4. 确认网关加载目标版本并执行只读冒烟验证。发布历史可用于回滚。

原生配置包包含产品清单、分组归属、请求及响应契约、映射、成功条件、错误规则和 API 的限流与超时。目标环境通过稳定键绑定已配置的产品、分组和服务。目标环境管理服务网络地址、密钥、共享配置、账号、运行时授权与全局平台配置。普通 OpenAPI 文件用于接口文档和生成候选配置。

### Bundle 导入诊断

控制台在选择目标服务后执行预览。REST 使用 `POST /v1/bundles/plan`，MCP 使用 `plan_bundle_import`。只传原生 Bundle 和可选的 `service_bindings`。修改文件或目标映射会清除上次诊断，需要重新预览。包内不能携带测试记录、环境地址或凭证。

| 结果 | 如何处理 |
|---|---|
| 400 | 先修正结构、稳定键、包内引用、Schema 摘要或敏感内容。此时不做目标解析 |
| 403 | 调用者缺少入口权限 |
| 422 · `BUNDLE_UNRESOLVED` | 处理 `diagnostics` 后重试。没有变更集 ID，不会写入配置 |
| 201 | 已生成目标端预览。逐个核对变更、草稿覆盖和本地依赖，再进行本地测试 |
| 409 | 基础版本、目标状态或预览摘要已变化。重新预览并验证受影响的候选 |

每条诊断以 `resource_key` 和 `path` 定位。路径相对报告中的资源，修正动作由 `action` 标识。结果按资源键、路径、错误码排序并去重，最多显示 100 项。`truncated` 为真时先修复已显示的问题。MCP 的错误内容使用同样的诊断字段。

| 错误码 | 修正方式 |
|---|---|
| `SERVICE_UNAVAILABLE`、`SERVICE_INCOMPATIBLE` | 核对目标标识、可用性、权限和认证契约 |
| `PRODUCT_UNAVAILABLE`、`GROUP_PRODUCT_MISMATCH` | 核对目标产品稳定键、读取权限和现有分组的产品归属 |
| `SERVICE_NOT_AVAILABLE_FOR_PRODUCT` | 在目标环境为该产品配置服务共享，再生成导入预览 |
| `GROUP_UNAVAILABLE`、`GROUP_NAME_CONFLICT` | 核对稳定键和目标权限，避免用相同名称指代不同分组 |
| `SCHEMA_UNAVAILABLE` | 核对精确修订和读取权限。受限主体追加修订还需要该 Schema 的发布权限 |
| `API_UNAVAILABLE`、`ROUTE_CONFLICT` | 核对 API 稳定键、资源权限以及方法和路径是否冲突 |
| `DRAFT_CONFLICT` | 先处理目标端独立编辑的草稿。未发布的工作草稿同样受保护 |
| `PUBLIC_CONTRACT_CONFLICT` | 保留现有公开契约，或使用独立的 API 版本 |
| `INVALID_CANDIDATE` | 核对合并后的契约、版本及关联接口 |
| `NOT_CHECKED` | 服务依赖、分组或 Schema 尚未解析。先修复依赖，再查看下游结果 |

成功响应中，`changes[].changed_fields` 展示配置差异，`overwritten_draft_fields` 展示会被替换的既有导入草稿字段。`source_service`、`target_service` 和 `service_revision` 标识本地绑定。`schemas[]` 包括嵌套依赖的稳定键与精确修订，动作分别为本地创建（`create`）、新增修订（`publish`）和复用（`reuse`）。授权影响以开发者和应用数量显示，不在报告中列出账号。

目标端新 API 使用内联候选样例。发布后可在[本地用例库](#api-测试用例库)保存同一份合成定义。仅导入包内选中的 API。重复发布相同配置不产生新的活动版本。

## 自动化导入和发布

变更集列表 `GET /v1/change-sets` 需要 `releases:read`。可传 `kind=bundle` 仅查看 API 配置包变更集，也可选 `selected` 或 `rollback`。页码 `page` 从 1 开始，默认 1。每页 `page_size` 默认 10，允许 1–100。服务端先应用类型、可见期和资源权限筛选，再按创建时间与 ID 降序分页，返回 `{rows, total}`。已过期的待发布预览不计入总数，已发布记录仍可查询。列表只提供识别变更集和状态所需的摘要，审核时通过 `GET /v1/change-sets/{id}` 获取候选项、差异和完整审核版本。

REST 使用 `POST /v1/bundles/plan` 提交 `{"bundle": {...}}`，可选附带 `service_bindings`。对有变化的候选先提交断言样例并验证通过，再调用 `POST /v1/change-sets/{id}/review` 绑定预览摘要与测试证据。最后将审核返回的 `revision` 交给 `POST /v1/change-sets/{id}/publish`，请求体为 `{"revision": "...", "note": "..."}`。MCP 对应 `plan_bundle_import`、`test_change_set_candidate`、`review_change_set` 和 `publish_change_set`。预览、测试、审核、发布分别需要 `bundles:import`、`apis:simulate`、`releases:review`、`releases:publish`，并逐项验证目标资源权限。

可移植文件使用 `api_version`、`kind`、`name`、`products`、`groups`、`schemas` 和 `apis`。api_version 固定为 sonaops.io/v11，schemas 必填（无依赖时为空数组），每项包含稳定 key、sha256 修订和定义。`products` 提供目标环境的稳定键和展示元数据。新建的分组携带名称与描述，已存在的产品或分组保留本地名称和描述。展示名称及描述按 Unicode 码点计数。结构定义见管理 OpenAPI 的导入请求模型。服务端从导入内容和目标状态计算校验摘要。保存的预览可重复提交。同样内容再次导入时，服务端会报告无变化并返回当前发布版本。

本版本使用唯一的 PostgreSQL 空库初始化基线。使用独立的 Compose 项目和数据库部署测试与生产环境。

## 公共 Schema 管理

REST 使用以下入口；控制台与 MCP 共用相同应用服务及资源权限。

| 操作 | REST | Scope | MCP |
| --- | --- | --- | --- |
| 列表 | GET /v1/schemas | schemas:read | list_schemas |
| 创建 | POST /v1/schemas | schemas:write | create_schema |
| 更新草稿 | PUT /v1/schemas/{id} | schemas:write | update_schema |
| 发布修订 | POST /v1/schemas/{id}/publish | schemas:publish | publish_schema |
| 修订历史 | GET /v1/schemas/{id}/versions | schemas:read | list_schema_versions |
| 引用影响 | GET /v1/schemas/{id}/impact | schemas:read | get_schema_impact |

schema 为独立资源权限类型。拥有 API 的权限不会自动获得任意 Schema 的权限，读取、编译和导入均核验依赖。Bundle 使用稳定 key 与摘要跨环境传输，目标保留本地资源 ID。导入须具备创建或使用各依赖的权限，缺失、冲突、循环和摘要篡改都拒绝。

引用影响返回当前可读的 `apis`（每项包含 `id`、`name`）和 `schema_keys`。无 `apis:read` Scope 或资源权限时隐藏对应 API。控制台直接展示这些引用，无需遍历 API 目录。

在 Schema 编辑器中，更改类型或切换内联定义和公共引用会在即将删除已有内容时要求确认；取消会保留原定义和控件选择。空白定义可直接切换。

## 服务连接配置

API 定义保存稳定的 `service_id`。`PUT /v1/services/{id}` 和 MCP `save_service_configuration` 要求提交读取时看到的 `edit_generation`。名称、描述或连接配置的更改会推进编辑代次，过期编辑返回冲突。名称和描述分别最多为 120 和 4,000 个 Unicode 码点，修改后立即显示并记入审计。只有连接、认证或治理草稿内容变化才推进 `draft_generation`。读取配置也提供 `pending_changes`、`can_apply`、实例部署摘要及当前有权读取的关联 API。服务归属和稳定标识在注册时确定。

| 操作 | REST | Scope | MCP |
| --- | --- | --- | --- |
| 查看配置 | GET /v1/services/{id} | services:read | get_service_configuration |
| 保存待应用配置 | PUT /v1/services/{id} | services:write | save_service_configuration |
| 测试连接 | POST /v1/services/{id}/test | services:test | test_service_connection |
| 自动检查并预览 | POST /v1/services/{id}/preview | services:apply | plan_service_apply |
| 确认应用 | POST /v1/services/{id}/apply | services:apply | apply_service_configuration |
| 查看变更记录 | GET /v1/services/{id}/history | services:read | list_service_history |
| 恢复为待应用配置 | POST /v1/services/{id}/restore | services:restore、services:write | restore_service_configuration |
| 查看部署状态 | GET /v1/services/{id}/deployment | services:read | get_service_deployment |

预览把当前 `draft_generation` 作为 `generation` 提交，返回受影响的已发布 API 及有效治理配置。仅编辑名称和描述不会使配置预览失效。连接设置变化时，网关执行探测并返回类别、结果、HTTP 状态和耗时。连接检查失败返回 HTTP 200，且不创建可应用的预览。纯策略变化只执行已发布 API 兼容性检查。确认应用提交 `preview_id` 和可选的 `note`，成功返回发布 ID 和代次。预览有效期为 15 分钟。同一操作者重复确认同一预览会返回上次提交结果。

操作者需要目标服务的应用权限，以及全部已发布引用的 `apis:read`、`services:apply` 资源授权。确认时复核活动快照、配置代次与摘要、关联权限以及探测绑定的活动凭证。连接探测和业务 API 联调各有独立用途。普通 API 契约发布仍要求样例证据及审核。REST 可用 `GET /v1/change-sets?kind=service` 筛选服务预览。

服务的 `referenced_apis` 仅包含调用者有权读取的 API。每个 API 在同一服务只有一行，字段为 `id`、`name`、`method`、`path`、`service_path` 和 `status`。`published` 和 `pending_switch` 行显示已发布的名称和路径，后者表示工作草稿已改用其他服务。`unpublished` 和 `pending_attach` 行显示草稿内容，后者表示已发布 API 的草稿计划切换至当前服务。

从历史恢复时提交 `record_id` 并将当前 `draft_generation` 作为 `generation` 提交。恢复只保存历史连接配置，当前名称、描述、运行配置和凭证状态继续有效。恢复造成配置草稿变化时，编辑代次和配置草稿代次均会推进。服务部署状态按各在线网关实际加载的服务配置评估，各发布的首次确认结果可在发布记录中查看。

## 服务认证配置管理

GET /v1/services/{id}/auth-profiles 需要 services:read，仅返回元数据。以下操作需要 credentials:rotate，并受目标服务资源权限约束：

- POST /v1/services/{id}/auth-profiles：创建不可变 kind 的配置。
- PATCH /v1/services/{id}/auth-profiles/{profileID}：更名或启停。
- POST /v1/services/{id}/auth-profiles/{profileID}/credentials：加密暂存新秘密版本。
- POST /v1/services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/activate：激活。
- POST /v1/services/{id}/auth-profiles/{profileID}/credentials/{credentialID}/revoke：撤销。

秘密写入后不能读取。签名调用身份继续使用专用签名密钥操作，不能把服务凭证当作身份密钥。运行修订绑定配置引用，激活、撤销与停用即时影响执行，业务回滚不恢复旧秘密。

控制台在停用服务认证或入站 Webhook 配置、激活或撤销其凭证前，显示目标和运行时影响并要求确认。入站 Webhook 的激活确认包含重叠时间。

服务认证和入站 Webhook 的配置及凭证输入在关闭、切换配置或离开页面时受未保存保护。提交期间不可切换或编辑凭证；为减少秘密在浏览器中的停留，提交后无论成功或失败都会清空秘密，失败时需重新输入后重试。

## 异步任务模板

控制台的导入候选审核和任务模板属于尚未创建的工作。关闭、切换页面或刷新时会提示确认，取消离开可保留当前输入和预览；返回导入候选列表时，尚未保存的候选审核也需要确认丢弃。

API 配置包的文件、服务映射、导出配置和审核样例在提交前保存在当前页面。关闭、替换文件、切换页面或刷新时会保护尚未提交的内容。导入预览成功后变更集保存在服务端，可从变更集列表重新打开；审核样例和发布备注仍需在离开前确认。下载或发布成功后，相应表单不再提示未保存。

API 分组和发布审核中的未保存输入也受离开保护。发布预览后选择保持固定，需更改 API 时使用“更改 API 选择”并重新预览；若已填写审核样例，放弃前需确认。

服务与公共 Schema 的编辑抽屉同样保护未保存的草稿，包括关闭、切换页面及刷新。保存成功后可直接离开。

| 操作 | REST | Scope | MCP |
| --- | --- | --- | --- |
| 预览确切模板 | POST /v1/task-templates/plan | apis:write | plan_task_template |
| 原子创建草稿 | POST /v1/task-templates | apis:write | create_task_template |

预览输入包括 name、key、group_id、service_id、public_base_path、service_base_path、include_events 和 result_format（json/raw）。返回 revision 和全部草稿定义；创建传入原 input 与 revision。MCP 创建返回 items，REST 返回 API 数组。摘要绑定当前服务配置记录与编译器，内容变化时需重新预览。

Scope 和对应分组/服务资源权都必须满足。创建继承权限交集，冲突整体回滚，不发布或扩大调用权。随后沿用普通变更集的样例测试、审核及发布。模板协议、错误和持久化责任见 [异步任务](ASYNC_TASKS.md)。

## API 测试用例库

用例仅在本部署、指定 API 下可见。下表省略管理 REST 的 `/v1`。读取同时要求 `apis:read` 和 `apis:simulate`，变更额外要求 `apis:write`，每个操作都检查对应 API 的资源权限。控制台走同一服务。

| 方法与路径 | MCP 工具 | 行为 |
|---|---|---|
| `GET /apis/{id}/test-cases` | `list_api_test_cases` | 按键列出当前用例的标识、编辑代次和修订摘要 |
| `GET /apis/{id}/test-cases/{key}` | `get_api_test_case` | 返回当前定义 |
| `GET /apis/{id}/test-cases/{key}/history` | `compare_api_test_case` | 取最近 50 条非当前内容修订，传 `against` 摘要时与当前修订比较，最多返回 32 条差异路径。历史修订仅供查看 |
| `PUT /apis/{id}/test-cases/{key}` | `save_api_test_case` | 请求包含 `generation` 和 `definition`。创建传 0，更新传读取的代次，冲突后重新加载 |
| `DELETE /apis/{id}/test-cases/{key}` | `archive_api_test_case` | JSON 请求体提供 `generation`。归档后标识保留，历史修订不可修改 |

MCP 使用 `api_id` 和 `case_key` 表示路径参数。用例键由小写字母开头，允许小写字母、数字、点、横线和下划线，最多 80 个字符。每个 API 最多 256 条活跃用例，合计 JSONB 文本最多 16 MiB，单条序列化定义不超过 1 MiB。只保存合成数据。禁止真实个人数据、凭证、原始文件等内容。系统会拦截部分可识别秘密，无法自动识别所有敏感信息。需要原始文件的断言仅内联执行。定义与测试证据不随 Bundle 导出。

`POST /change-sets/{id}/test` 只接收 `api_id`、`case_key` 与 `source`。MCP 的 `test_change_set_candidate` 使用 `id` 和 `sample` 包装该请求。以下是内联测试一个无请求正文且公开结果为空的接口的例子。

```json
{
  "api_id": "00000000-0000-4000-8000-000000000004",
  "case_key": "empty-result",
  "source": {
    "kind": "inline",
    "definition": {
      "input": {},
      "fixture": { "status": 200 },
      "expectation": {
        "kind": "exchange",
        "service": { "path": {}, "query": {}, "headers": {}, "has_body": false },
        "response": { "status": 200, "code": "OK", "data": null }
      }
    }
  }
}
```

测试已保存用例时，将整个 `source` 换成 `{"kind":"revision","revision":"<读取的完整修订摘要>"}`，且用例键必须与库中相同。不能同时传定义与摘要。Query 和 Header 的值是字符串数组。若预期公开输入被拒绝，省略 `fixture`，将期望改为 `{"kind":"validation_error","validation":{"field":"body","message":"required request body is missing"}}`。Mock 的 `samples` 使用同一请求结构，仍须匹配本变更集的通过记录。

同一变更集、API 和用例键按服务端登记顺序取最新一次，未返回、执行超时、失败、修订已替换或归档均不能凭先前结果提交。成功断言至少覆盖一条成功路径。结果中的 `mismatches` 最多返回 32 个 JSON Pointer 路径。对于字段映射失败，先检查服务请求差异，再检查公开输出。

## 服务变更回归

服务预览的 `revision` 是本次预览摘要。存在已发布引用时，`service.regression` 给出清单摘要、用例数量、无用例的 API ID 和测试部署可联调的 API ID。预览和执行要求服务的 `services:apply`，以及所有已发布引用的 `services:apply`、`apis:read` 和 `apis:simulate`。只允许创建预览的主体操作。以下路径相对管理 REST 的 `/v1/change-sets/{id}/regressions`，MCP 的 `id` 为预览 ID。

| 方法与相对路径 | MCP 工具 | 请求与语义 |
|---|---|---|
| POST 根路径 | `start_service_regression` | 传 `revision`。重复提交返回同一个运行，响应中的 `id` 是运行 ID |
| GET `/{run}?offset=0` | `get_service_regression` | 按 API ID 和用例键排序，返回最多 50 条。汇总覆盖整个运行 |
| POST `/{run}/batches` | `run_service_regression` | 每次传新的 `batch_id` UUID。网络重试沿用原值，同键不同内容返回冲突。MCP 只执行离线批次 |
| DELETE `/{run}` | `cancel_service_regression` | 取消后不能继续执行或应用，需重新预览 |

每个离线批次最多领取 16 个用例，租约 30 秒且不超过预览期限。继续提交批次直至 `status` 不再是 `running`。若剩余数未减少，先查询进度，等待正在执行的批次完成或租约过期。离线任务可以重新领取，真实联调失去租约显示 `unknown`，不会自动重发。只有整个运行达到 `passed` 才可沿原服务应用入口提交。运行结果的 `uncovered` 列出尚未通过成功路径的 API。

测试部署中，控制台或 REST 可对已通过离线成功断言的单条用例发起真实验证。批次请求额外传入 `"live":{"api_id":"<API UUID>","case_key":"success"}`，需要 API 的 `apis:test` 与服务的 `services:test`。客户端不能传 URL、环境、凭证或替代样例。结果只包含状态及差异路径。测试部署的启用条件见[服务指南](SERVICE.md#共享服务变更回归)。

## 服务节点池

`PUT /v1/services/{id}` 与 MCP `save_service_configuration` 的 `configuration` 使用同一输入。下例为保存现有草稿的完整请求体，请填写读取到的 `edit_generation`。创建服务时提交 `owner_product_id`、可选 `identifier` 和服务设置。单节点服务也使用 `nodes` 数组。连接和治理规则见[服务配置](SERVICE.md#节点池配置)。

```json
{
  "edit_generation": 1,
  "name": "Orders",
  "description": "Order lookup",
  "scheme": "https",
  "nodes": [
    {"host": "orders-a.example.org", "port": 443, "weight": 2, "role": "primary"},
    {"host": "orders-b.example.org", "port": 443, "weight": 1, "role": "primary"},
    {"host": "orders-c.example.org", "port": 8443, "weight": 1, "role": "backup"}
  ],
  "balance": "weighted_round_robin",
  "health_path": "/ready",
  "health_interval_ms": 10000,
  "health_timeout_ms": 2000,
  "unhealthy_threshold": 3,
  "healthy_threshold": 2,
  "authentication": {"type": "none"},
  "caller_identity": {"type": "none"},
  "allow_cidrs": [],
  "breaker_failures": 0,
  "breaker_cooldown_ms": 0
}
```

- `scheme` 为 `http` 或 `https`，`balance` 为 `weighted_round_robin` 或 `least_connections`。
- `health_interval_ms` 为 1000 到 300000，`health_timeout_ms` 为 100 到 10000，且不超过间隔。连续失败与恢复成功阈值各为 1 到 100。
- `POST /v1/services/{id}/test` 和 `test_service_connection` 返回总体结论。拥有服务读取权限时，`results` 按配置顺序列出各启用节点的 `host`、`port`、`code`、`latency_ms` 及可用的 `status`。探测前失败或没有读取权限时数组为空。
- `GET /v1/services/{id}/deployment` 和 `get_service_deployment` 的 `instances[].loaded_addresses` 按各实例实际加载的快照列出全部节点地址，包含停用节点。该列表仅用于核对配置版本，节点实时状态另行观测。

## API 依赖关系

在运营后台的已发布 API 详情、服务引用 API 页签或公共 Schema 历史修订下打开「API 依赖关系」。从服务或精确 Schema 修订反查 API，按名称、方法、路径筛选，点击 API 或服务名称进入对应工作区。点击 Schema 键可反查引用相同修订的 API，包含嵌套引用。编辑中的草稿不会改变此视图。

管理 REST `GET /v1/dependencies` 和 MCP `get_dependencies` 使用同一查询。传入 `kind`（`api`、`service` 或 `schema`）和资源 UUID `id`。也可以传 `kind=global`，此时不得传 `id` 和 `revision`，按当前发布的 API 名称、方法、路径、ID，可见的服务标识、Schema 键及修订、当前分配的可见应用名称或 ID 查找关联 API。仅 `schema` 必须传入完整 `revision`。返回 `base_version`、可见的 `apis`（含服务修订、Schema 修订）和 `applications`。可选 `search` 在 API 入口按应用名称搜索，在服务和 Schema 入口按 API 名称、方法、ID 或公开路径搜索。`limit` 默认 10，最大 50。下一页沿用筛选，传 `after=next` 及原 `base_version`。活动发布变化返回 409，需要重新查询。授权与最近调用会在每页重新读取。

操作需要 `apis:read`，入口还需对应资源读取权限。服务端逐项限定可见 API、服务、Schema 及应用后再分页，不返回全局总数。仅 API 入口列出具有 `applications:read` 权限的当前分配应用。还具备该 API 的 `logs:read` 时，合并最近七天有审计记录的可见应用，并按 API ID 跨发布版本报告最近终态。历史调用可能发生在不同服务或修订上。撤权不会清除历史，已分配也无法保证应用已启用。日志延迟、清理和未结束的长连接均可能造成观测缺口。

独立数据库验收覆盖受限资源隔离、撤权后历史可见性、反查与跨版本翻页拒绝。单元测试检查精确嵌套修订。Safari 中文模拟数据检查覆盖依赖详情、已撤权应用的最近成功终态、发布对比窗口及日志高级追踪筛选入口。真实后台端到端浏览器、英文、窄屏与暗色模式仍待手工验证。

## 应用有效权限诊断

在运营后台打开应用详情，点击「诊断 API 权限」，选择 API。检查使用已保存的开发者、应用、授权和开关，按活动发布快照取服务，忽略草稿里的目标。未发布时不显示服务状态且配置不允许访问。已弃用 API 在截止时间前仍可通过已有授权调用，截止或退役后拒绝。诊断和 Gateway 共用数据库函数 `management.access_checks`，不会签发令牌、调用服务或修改授权。结果只代表读取时刻的配置判断。实际调用还受令牌和凭证有效性、来源 IP、实例加载、流量策略及服务可用性影响。

REST `GET /v1/applications/{id}/access/{apiID}` 和 MCP `diagnose_application_access`（`application_id`、`api_id`）要求 `applications:read`、`apis:read`、`developers:read`、`services:read`，并逐项检查应用、API、所属开发者及已发布服务的资源权限。权限不足时整份报告拒绝返回。

### 授权盘点

应用列表中的「授权盘点」、管理 REST `GET /v1/grant-inventory` 与 MCP `get_grant_inventory` 共用只读查询。要求 `apis:read`、`logs:read`、`developers:read` 和 `applications:read`。按 API 的资源读取与日志权限、开发者权限筛选授权。只关联有读取权限的应用；没有可见分配只显示开发者授权，无法从该行推断是否存在其他应用。查询不改变授权。

- `days` 支持 7、30（默认）、60、90；`search` 按资源名称和 ID 搜索。按 `reason` 筛选，`limit` 默认 25、最多 100，下一页传 `after=next`。每页重新读取当前权限、发布状态和滚动窗口。响应的 `requested_from` 给出所选起点，`retained_from` 给出可用留存的起点，`from` 至 `to` 是实际统计区间。留存策略、历史清理和 UTC 分区缺口会缩短观察区间。所选区间覆盖不足时不会推断长期未用。

授权盘点的查询计划在独立 PostgreSQL 18 数据库验证，夹具包含 1,000 条已授权应用/API 组合及 90 天内 200,000 条调用记录。每页读取 25 项及一个后续游标判定项。共用本机同时运行长稳场景，轮流测量三次。无结果过滤时 PostgreSQL 执行时间为 64–79 毫秒，此前为 6.03–6.81 秒。按连续失败筛选时为 565–880 毫秒，此前为 6.97–10.05 秒。测量只覆盖调用聚合和分页，使用合成可见集合，未包括 HTTP 处理与真实权限加载。
- 可选的 `product_id` 按产品 UUID 筛选，需要 `products:read` 和指定产品的读取权限。已发布 API 使用当前发布版本中的产品，未发布 API 使用草稿分组的所属产品。控制台打开盘点时选中当前产品，盘点窗口内可以调整筛选。
- 本次分配和开发者授权较晚的时间是证据起点。最近一次调用、最近一次成功均使用此后留存的终态日志。重新授权后不会沿用此前证据。窗口内次数仅统计起点之后的调用。
- `unassigned` 表示没有可见分配，`unobserved` 表示本次分配无记录，`no_success` 表示有记录但未观察到成功，`idle` 要求有早于窗口的历史调用且窗口内没有调用，`failing` 要求窗口内最后三次调用均为错误或拒绝。缺失、清理或延迟入库的日志会影响结论，不能据此推断从未使用。
- `developer_disabled`、`application_disabled`、`api_disabled`、`deprecated`、`retired`、`unpublished` 独立描述资源停用、发布版本弃用、退役或超过日落时间、未发布。单行可同时符合多项，实际运行权限请在应用详情诊断。

## 请求与响应处理契约

控制台、REST、MCP、快照和 Bundle 的 API 定义均须提供顶层 `request_mode` 与 `response_mode`。参见[正文处理模式](PUBLISHING.md#正文处理模式)。传输格式继续由 `public_request.format`、`service_request.format` 以及 `public_response.mode`、`public_response.format` 声明。

- 直接 JSON 请求只在 `public_request` 定义路径、查询、业务头和 `body_required`。校验模式填写 `body` Schema，禁止填写默认值。透传模式不提供 `body`。服务请求仅填写 `{"format":"json"}`，两侧路径参数同名，`bindings` 为空数组。
- 直接 JSON 响应使用 `single`、`json`，无 `mapping`。仅校验模式填写 `schema`。在 `outcome.success_statuses` 填写 1 到 16 个明确的 2xx 状态，不允许 206。`public_response.status` 与首项一致。可选 `outcome.error_statuses` 最多声明 64 个 4xx 或 5xx 状态。禁止配置业务谓词或映射错误规则。204、205 不带正文。
- 用例断言保留诊断结构。成功使用 `code=OK`，允许的服务错误使用 `code=SERVICE_BUSINESS_ERROR`，`status` 匹配实际状态，`data` 填完整业务正文。204 和 205 的夹具省略正文，预期数据填 `null`。离线执行会验证输入与转发字节、夹具与直接响应字节分别一致。用例内容按结构化 JSON 保存，不保证存储时保留空白和原始排版。
- 门户使用顶层 `request_mode`、`response_mode`，直接响应另附 `success_statuses` 及可选 `error_statuses`。OpenAPI 以 `x-sonaops-request-mode`、`x-sonaops-response-mode`、`x-sonaops-success-statuses`、`x-sonaops-error-statuses` 表明这些约束。导入时不会从普通 HTTP 错误文档推断错误正文可公开。

## Webhook

入站端点具有独立资源权限和发布修订。详见[接收、签名、收据和跨环境导入](WEBSOCKET_AND_WEBHOOKS.md#webhook-接收)。事件授权、订阅、投递和重放详见[出站事件与投递](OUTBOUND_EVENTS.md)。


### 授权选择目录

`POST /v1/developers/api-choices` 为创建开发者加载可授权的 API。`POST /v1/developers/{id}/api-choices` 为现有开发者加载可授权的 API 或查找已有授权的标签。`POST /v1/applications/{id}/api-choices` 在目标应用和所属开发者的现有授权内查询排障可选项。控制台路径使用 `/manage/admin` 前缀。

浏览请求支持 `search`、`product_id`、`group_id`、`cursor` 和 `limit`。默认返回 25 项，最多 100 项。响应包含 `items` 和可选的 `next_cursor`。继续读取时将游标原样提交，活动发布改变时服务端要求重新查询。新增授权候选需要 API 的读取和授权权限，以及该开发者对应的管理权限。产品与分组批量选择仍通过授权预览展开。

回显已选项时仅提交 `selected_ids`，每请求最多 100 个 UUID。响应省略当前主体无权查看的条目。目录仅返回选择器需要的名称、路径、归属和状态。列表不会改变现有授权。
