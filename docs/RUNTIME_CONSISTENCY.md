# 网关运行一致性

本页说明发布收敛、任务关系、公开对象身份、传输预算、媒体协商及运行终态。产品通过 API 分组组织目录，通过服务归属与共享表达运行依赖。批量授权固化为明确的 API ID，应用授权始终受所属开发者约束。平台由 Auth、Server、Gateway 三个服务组成，包含 Product、Service、API Group、API、Developer、Application 六个核心实体。运行指标由私网指标 API 提供。

数据库直接维护唯一空库基线。快照使用 schema 14，ApiBundle 使用 sonaops.io/v11。解释器摘要覆盖任务校验、必填 Raw 正文和类型化响应校验。不增加旧格式读取、双写、别名、透传降级、兼容开关或过渡迁移。真实数据和既有预览不参与空库验收或数据重置。

## 执行规则

### 发布审核与网关部署

运营后台在独立工作页预览发布和恢复。恢复沿用当前服务配置和平台策略，按所选版本的 API 契约与映射生成新版本。预览只列出实际变更，移除的公开路由单独提示访问影响。只有服务端返回候选 API 时才要求填写样例和运行测试。纯移除仍须审核并明确确认，不能记作测试通过。活动版本改变或预览过期时须重新生成预览，旧审核不能复用。服务端在提交时复核权限、版本和依赖。

发布事务记录主体类别和发布时的显示名称。浏览器账号取当时邮箱，管理客户端取客户端名称，外部操作员取已验证的主体标识。版本列表返回 `actor_type`，仅管理员或同一类别的发布主体可读取 `actor_name`。其他用户看到主体类别。网关数据库角色仅能读取版本 ID 和快照。

网关启动时读取 `GATEWAY_INSTANCE_NAME`，未设置时使用主机名，长度限 1 至 120 个字符。运维可为各副本设置便于排查的名称。进程每次启动生成新的实例 ID，名称不参与身份匹配。心跳写入实例名称，发布事务将当时名称固化到目标记录。实例清理、重启或同名替换都不改写历史确认结果。

部署详情区分当前在线状态和发布确认结果。只有活动版本展示当前状态，范围为最近 15 秒内报告且未停止的进程。当前就绪要同时满足正在服务、已就绪、版本、代次和快照摘要匹配。发布确认只统计提交时选定的目标。提交时没有目标显示已提交，当前没有在线进程显示离线。展开诊断可核对进程 ID、加载代次和摘要。

Gateway 在请求共享状态之外编译完整候选，安装前复核数据库的活动代次。待编译候选被更新代次取代时释放候选资源，下次刷新读取当前活动发布。每个请求从同一份运行状态取得快照和收敛截止时间，候选编译期间仍可按当前计划服务。已进入请求继续持有原计划，旧连接池在请求释放后回收。收敛未完成时就绪检查返回失败，连续 30 秒未收敛后立即停止接收新业务请求。重复尝试延续首次未收敛时间。

每份 Gateway 快照在加载时建立按 HTTP 方法和路径段数组织的路由索引。静态路径直接查找，带参数的路径只解码一次，再从路径段索引取得处理计划和参数。发布验证拒绝同方法下可匹配同一请求的路径。`/api/webhooks` 保留给入站端点，常规 API 的路径参数不覆盖该命名空间。

应用调用的请求限流在一次 Redis 脚本中按固定顺序执行，依次计算应用与 API 的组合额度、应用总额度、API 总额度、服务总额度、网关实例总额度。每个额度从首次计数开始计时。请求只计入已检查的额度，包括首个拒绝它的额度。后续额度未检查时保持原计数。Redis 调用失败返回 `RATE_LIMIT_UNAVAILABLE`，不进入服务执行。

普通应用调用先验签并检查实时权限，再解析应用治理限制、获得限流准入并协商协议。各协议共用这些阶段。进入请求映射后，应用令牌有效期限制请求寿命。持续传输在实际调用和读取必填 Raw 正文前取得并发租约。续租、服务凭证有效性、权限和策略收紧分别复核，按具体终止原因结束传输。

### 任务组与共享服务

同一任务组的 服务 ID、公开基础路径及轮询间隔必须一致；角色不重复，完整目标快照必须包含 submit、status、lookup、cancel、result，可选 events。提交必须使用必填持久幂等键、202 及同组查询恢复路径。连接配置应用统一更新同一服务的已发布引用。

Gateway 在同一 PostgreSQL 查询中核对请求的应用、API、服务、凭证和令牌，以及任务声明的必要操作权限。主 API 拒绝返回 `ACCESS_DENIED`，已授权的提交缺少必要操作权限返回 `TASK_DEPENDENCY_REQUIRED`。持续连接复核使用相同查询，权限变更和存储故障仍按各自的运行终态处理。

只修改单个成员的实现而不改变共同约定，允许单独发布。切换服务 ID、基础路径或共同轮询约定时，必须将受影响成员放入同一变更集。冲突信息列明任务组、角色和双方服务。普通发布、Bundle 合并后的完整候选、回滚及快照加载共用完整任务组校验；便携 Bundle 可以只导出获准成员，包内已有成员仍须一致，缺失成员由目标活动配置补齐后再次校验，不能发布半组。

### 公开任务身份

契约执行保留原始公开路径，独立于可重命名或转换的服务路径绑定。JSON 的 status、cancel 返回 task_id 必须等于公开路径 id；events 每条 progress、done 均执行同一检查，终态与 done 完成标记保持一致。

submit 和 lookup 检查合法任务 ID 与状态；lookup 的请求 key 是幂等请求键，不要求等于返回 task_id。由服务根据可信开发者、应用及请求键关联持久任务。所有生成 Location 均在校验后构造本地地址。结果文件没有可见 ID，由服务核验路径 ID 与文件归属。原始字节、任务、文件存储及幂等去重仍由服务负责。

运行调用、私网模拟/真实测试和候选证据使用相同响应及事件校验接口。错配数据不输出；流已提交时发送声明的错误事件或终止，不发送错配事件或拼接 JSON。任务身份在凭证脱敏后复核，避免脱敏改变标识后仍被输出。

### JSON 请求与响应模式

普通 HTTP JSON 的 `request_mode` 与 `response_mode` 独立配置。每一侧只执行所选模式，调用仍经原有认证、授权、限流、节点调度、超时、追踪和审计路径。仅转换侧使用字段绑定或投影。

| 模式 | 请求 | 响应 |
|---|---|---|
| `passthrough` | 验证 UTF-8 和单个 JSON 值的语法，原样发送正文 | 返回已声明状态和原始 JSON 正文，不添加信封 |
| `validate` | 在相同字节上严格校验 Schema，拒绝未声明字段，随后发送原始字节 | 校验成功状态及允许公开的业务错误正文，满足同一 Schema 后返回原始字节 |
| `transform` | 按绑定、类型转换和表达式重建请求 | 只返回允许投影的字段和公开平台信封 |

直接转发的 JSON 每个方向上限 1 MiB。允许未压缩的 `application/json` 和 `application/…+json`，可带 UTF-8 字符集。路径、查询和业务头仍按声明校验并同名重建，Host 取调度结果，认证信息和请求 ID 由网关生成。拒绝通过 Connection 指定的业务参数。不会复制客户端凭证、Cookie、服务 Set-Cookie、重定向或连接管理字段。按已验证字节重新确定消息长度。参考 [Go net/http](https://pkg.go.dev/net/http)、[RFC 9110 §7.6.1](https://www.rfc-editor.org/rfc/rfc9110.html#section-7.6.1) 和 [RFC 9112 §6.3](https://www.rfc-editor.org/rfc/rfc9112.html#section-6.3)。

直接响应仅开放 `outcome.success_statuses` 和显式列出的 `outcome.error_statuses`。204、205 不发送正文。服务错误默认收敛，网关错误保留公开信封。写入已发送且无法确认结果时返回 `504 OUTCOME_UNKNOWN`。直接响应发现注入凭证回显时拒绝输出。两种直接响应模式均会公开整个合规业务正文，包括允许公开的错误内容。需要隐藏内部字段的接口应使用转换模式。私网测试返回诊断结构中的业务数据，公开端仅直接模式保留原始字节。Raw、任务、流式传输、Webhook 和 WebSocket 各自遵循专用协议。

### Raw 正文与双向预算

JSON、SSE、Raw 共用出站请求构建、可信身份和终态分类，分别保留契约投影、逐事件处理和原始字节处理器。Raw 仅对经过审核的整体公开媒体启用；路径、查询、业务头、授权、凭证注入和出站限制继续受控，正文不进入 CEL。

必填 Raw 请求若长度未知，先取得应用、API、服务和实例的并发租约，再在服务调用前探测一个字节。探测期间持续复核授权与续约，并受请求取消、令牌期限、上传空闲及传输总时限约束。EOF 拒绝，探测到的首字节进入普通上传读链，只计数一次。契约样例也拒绝长度为零的必填正文。总时限从处理正文元数据开始计算。

服务可能在上传仍进行时提前返回响应头。网关必须先确认完整上传，再提交成功响应；未接收完整上传的提前成功被拒绝。上传计量稳定后，已知响应长度必须满足：

```text
response_length <= min(response_declared_max_bytes,
                       effective_bidirectional_max_bytes - consumed_upload_bytes)
```

相等允许。客户端上传违反正文声明记为 `upload_limit`，服务下载违反响应声明记为 `service_response_limit`，双向治理额度耗尽记为 `transfer_budget`。未知长度使用同一归因，逐块计数、背压并在超限时中止。已提交的原始响应直接终止传输。上传不完整、响应截断和读写失败均记为未完成。服务须处理不完整的上传。

### 媒体协商

入口一次性协商完整 `Accept` 字段，合并多行，保留引号内逗号，再按媒体参数、具体度、通配符和合法 q 权重计算交集。具体的 q=0 排除优先于通配范围。无交集返回 406，且不调用服务。Raw 向服务发送规范化的获准类型、参数和偏好，并复核所选响应的实际 Content-Type。转换后的 JSON 和 SSE 的公开格式由网关生成，服务类型由各自契约校验。权重与具体度依据 [RFC 9110 的 Accept 规则](https://www.rfc-editor.org/rfc/rfc9110.html#name-accept)。

同等具体度的匹配项优先应用 q=0 排除。候选排序和实际媒体复核使用同一有效权重。字段或候选超过上限时在出站前返回 431。

### 执行终态、熔断及观测

公开调用在下游交付结束后定案一次。固定枚举 `termination_reason` 表示实际原因，`outcome` 用于聚合，三态 `service_observation` 供熔断和观测使用。配置中的公开业务错误码仅用于公开响应和诊断。编译预留 `OK` 和 `STREAM_CLOSED`，允许业务使用其他同名字符串，实际分类由契约结果类型决定。JSON 和 SSE 的 CEL 预算耗尽均记为资源限制。

| outcome | 含义 |
| --- | --- |
| success | 声明的调用或流正常完成 |
| rejected | 请求、身份、调用权限或策略拒绝 |
| cancelled / disconnected | 客户端取消 / 下游写出或刷新失败 |
| revoked / expired | 实时撤权 / 令牌到期 |
| resource_limit | 字节、总寿命、上传空闲或计算资源边界 |
| service_failure | 连接、服务响应头/空闲超时、无效或不完整响应及服务 5xx |
| dependency_failure | 授权依赖、并发租约、凭证或治理依赖不可用 |
| internal_failure | 平台内部执行失败 |

熔断采用 success、failure、ignored 三态。客户端取消、断开、撤权、令牌过期、平台资源限制和依赖故障均 ignored，不增加也不清空已有服务失败数；半开探测忽略时释放探测资格，保留原有打开状态。有效成功才恢复健康。连接、超时、损坏响应及当前策略纳入的全部服务 5xx 记 failure。 同一服务配置及其有效熔断参数在快照切换时保留熔断状态，在途请求继续记录同一熔断器。认证客户端和连接池按快照回收，已取得旧快照的请求结束后才释放。

授权检查保留具体取消原因：对象/API/应用调用权撤销、来源限制或凭证版本失效属于撤权；数据库查询/Redis 租约/策略解析失败属于依赖故障。有限流与长期订阅原有首业务事件、保活及完成规则保持独立。

审计将实际提交的 HTTP 状态、公开诊断码、终态、终止原因、服务观察及 `write_outcome_unknown` 分开记录。控制台、门户和指标直接使用同一执行结果。统一 ResponseWriter 记录实际写出字节。SSE 保留独立的握手、首事件、连接寿命、事件量、活跃连接和按流类型标注的终止计数。指标标签固定，审计只保留元数据。

首次成功记录仅在应用调用判定为成功后提交。PostgreSQL 可用时，Gateway 立即尝试写入并等待确认，处理器等待上限为 200 毫秒。多个实例并发报告或较早请求迟到时，保留最早成功请求的开始时间。已发送的响应数据与数据库提交之间仍有中断窗口，尤其是已开始输出的流。重试只写首次成功时间，沿用已确定的调用终态。 [首次成功指标](METRICS.md#日志留存)

### 节点调度、排空与故障转移

每个 Gateway 按服务修订维护独立节点池。新池从启用节点可选开始，停用节点不进入调度和探测。普通新调用优先主节点，主节点都被摘除或熔断时才选择备用节点。没有可选节点时返回 503 `SERVICE_UNAVAILABLE`。切换配置后旧快照停止定时探测，在途请求和已建立的 SSE、NDJSON、Raw、WebSocket 仍由原节点服务到结束。运维下线节点时，先将其停用并等待各网关加载新快照，再确认旧连接排空。

- `weighted_round_robin` 使用平滑加权轮询。`least_connections` 先选择活动请求数与权重之比最低的节点，同值时平滑加权。活动请求从取得节点计到最终结算，流式连接在整个会话内占用一次。权重控制一台 Gateway 内可选节点之间的相对分配，不能保证跨网关的短时比例。
- 定时探测在首个间隔后开始。每个启用节点独立发送 HEAD，同一节点的定时探测不重叠，每个 Gateway 与手动探测共享 16 个并发名额。同一修订跨快照保留下一次探测时间，发布其他 API 不会延后恢复。配置健康路径时必须返回 2xx，路径留空时访问根路径并接受低于 500 的状态。沿用连接测试的出口限制、认证和 TLS 策略，不跟随重定向。每次探测使用独立的请求 ID，签名探测的 JWT 逐节点签发。获取探测凭证失败及快照退役取消均不计入节点故障。
- 主动探测与实际调用分别累计连续失败，任一达到 `unhealthy_threshold` 即摘除。被动结果使用三态分类，ignored 保留原计数。摘除后必须连续 `healthy_threshold` 次主动成功才恢复，摘除前的迟到结果只归还占用。独立的节点熔断器仍遵守冷却时间及半开探测规则。
- 节点异常不增加重试次数。仅当已有请求策略、发送状态、正文可重建性和剩余预算允许时，才给上一尝试的节点记一次失败并优先改选其他节点。原始上传、已经开始的流及可能已发送的写入不靠切换节点重放。任务状态、幂等记录和业务数据必须由同一池中的所有节点共享。

### 请求计时边界

网关使用单调时钟计算相对耗时。在最终交付结果确定后封存数据，同一批次写入 `audit.calls`。时间线仅保留固定字段，最多三次业务出站尝试。复用既有客户端与连接策略，回调与请求线程同步封存，迟到的回调不能修改审计记录。出站 OAuth 取令牌、控制面调试和健康探测不作为业务尝试。

| 字段 | 观察范围 |
| --- | --- |
| `authentication_us` | Bearer 提取与验签。入站 Webhook 累计签名头解析、时窗复核与验签，排除等待正文的时间 |
| `authorization_us` | 门户调用校验、实时资源、任务依赖与 IP 检查。Webhook 不执行应用授权 |
| `admission_us` | 策略、限流与初始并发租约。Webhook 包含事件占用检查。流的续租不计入 |
| `request_mapping_us` | 公开请求读取和校验、声明绑定与幂等参数准备。Raw 流式传输时间不计入。WebSocket 累加客户端消息投影 |
| `response_mapping_us` | JSON 投影与结果校验、流式事件和 WebSocket 下行消息投影。未执行投影的透明下载为空 |
| `downstream_write_us` | 网关观察到的响应头、正文写入及刷新调用，包含失败写入和下行 WebSocket 数据消息。不能证明客户端收到全部字节 |

各阶段可能重叠，不能相加推算总耗时。长连接的 `latency_ms` 反映请求寿命。SSE 和 NDJSON 保留原有首事件计时，WebSocket 的 `event_count` 为成功写出的下行数据消息数，`first_event_ms` 从请求开始到首条下行数据消息写出。只有 `event_count > 0` 才存在首事件，握手与心跳不计入。

### 写请求确定性

JSON、Raw→JSON、Raw 下载和 SSE 握手按相同规则区分未发送、已确认和可能已执行。发送证据存在且无法确认业务结果时，保留真实终止原因和 `write_outcome_unknown`。下游响应尚未提交且仍可写时返回 `504 OUTCOME_UNKNOWN`。流已提交则维持已提交的 HTTP 状态，按已声明的流协议报错或终止。JSON 以校验后的映射结果确认业务结果，Raw 以完整上传及合规的成功响应头确认业务结果，有限 SSE 以有效完成事件确认业务结果。收到并校验完成事件后，即使下游写出失败，业务结果也已经确认。

Raw 成功响应头确认包含状态、内容编码、声明媒体和已知长度契约。确认后的剩余治理额度不足、实际协商失败或下游断开属于交付阶段。未知长度按小于两侧剩余额度的读块处理，并额外读取至多一个字节确定先触及的限制。相同边界优先归因到契约。错误正文也计入双向流量预算。

Raw 上传完成后开始计算服务响应头时限。有限 SSE 在握手成功且刷新后开始首业务事件时限。端到端首事件监测仍包含上传和握手。公开 OpenAPI 3.2 的流项 `data` 使用字符串类型并声明内嵌 JSON Schema，生命周期扩展标注完成事件、错误事件和续传约定。[OpenAPI 3.2 SSE](https://spec.openapis.org/oas/v3.2.0.html#special-considerations-for-server-sent-events)

提供幂等查询契约的操作使用原键恢复，任务提交查询原键对应的任务，取消查询同一任务 ID。其他写入提示先向服务核实结果。只有显式策略允许、有效请求可重建且写入已确认未发送时，才能有预算地重试写请求。安全读取可按显式预算重试。原始传输和已开始输出的流均不自动重放。

治理限制在契约层共用字段定义和收紧比较。任务表示的解析供身份判断和本地响应头共享，脱敏后复核公开输出。创建 API 集中复用请求绑定编辑器和同一个草稿打开流程。

## 回归与开发完成条件

| 编号 | 验收约束 | 主要入口 |
| --- | --- | --- |
| R01–R02 | 混用服务和仅切 submit 拒绝；单成员实现变更允许、全组服务切换允许 | TestTaskFamilySharesServiceAndAllowsImplementationChanges；完整候选/快照校验 |
| R03 | status/cancel JSON ID 错配拒绝；lookup 不混淆请求键和任务 ID；样例不能成为成功证据 | contract 任务测试；TestR03CandidateEvidenceRejectsTaskIdentityMismatch |
| R04 | SSE 中途换 ID 不泄露错配事件，受控错误终止 | TestR04TaskStreamRejectsIdentityChangeWithoutExposingPayload |
| R05–R06 | 已知下载超有效额度、上传消耗额度后下载、恰好等值、提前响应计量一致 | Raw Go 回归；真实应用额度 HTTP/TLS 验收 |
| R07 | 未知长度必填空正文拒绝；首字节完整重放且只计数一次；空闲和取消有界 | Raw Go 回归；真实 chunked 空正文 |
| R08 | 权重、具体度、通配符、q=0、实际返回媒体复核，空交集不调用服务 | accept 测试；真实 406 |
| R09 | 连续取消不误熔断；保留既有失败数；半开探测取消释放；JSON 下游写失败不记录成功 | circuit/请求指标/实际取消回归 |
| R10–R11 | 撤权、依赖故障和令牌到期终止保留具体原因，不污染服务健康 | Raw/SSE 取消与令牌测试；完整部署撤权/过期验收 |
| R12 | 未知长度下载超限后终止，不追加 JSON，不记录完成 | Raw Go 与 HTTP/TLS 验收 |
| R13 | 任务提交结果未知按原键找回，同键重试不创建重复任务 | tasks HTTP/TLS 持久服务验收 |
| R14 | Raw/JSON/SSE 混合负载、字节完整、0 请求错误 | Raw 专项 36 次请求、并发 6；常规 JSON/SSE 容量门禁 |
| R15 | 同名公开业务错误仍是业务拒绝，保留有效服务观察 | Gateway 响应归因回归 |
| R16 | 编译拒绝保留的成功码 | 契约编译与响应测试 |
| R17 | 完整上传后等待服务响应超时，保留结果未知和真实原因 | Gateway 响应头预算回归 |
| R18 | JSON、Raw→JSON、Raw 下载和 SSE 统一判断写结果与令牌到期 | Gateway 写入确定性回归 |
| R19 | JSON CEL 超预算，熔断状态不变 | 契约与 Gateway 预算回归 |
| R20 | 首字节等待占用并发租约，拒绝不调用服务，取消时回收 | 真实 HTTP/TLS Raw 专项 |
| R21 | 多行 Accept、带引号参数、q=0、无交集以及响应复核 | parser 回归与 HTTP/TLS |
| R22–R23 | 未知长度违反声明和超治理额度分别归因 | 真实 HTTP/TLS Raw 专项 |
| R24 | 同栈、同资源、预热后交替三轮对比 HTTP/TLS | [容量记录](CAPACITY.md) |
| R25 | 每轮三条长连接，三轮 HTTP 和三轮 TLS，验证服务、租约和审计释放 | [容量记录](CAPACITY.md) |

验证包括受影响的 Go 测试、全仓库 race 和 vet、四项真实 SQL 生命周期检查、前端类型检查与构建，以及格式检查。在独立空库环境按变更范围执行指标、HTTP/TLS、协议与部署验收。记录结果和未验证边界，并在目标环境执行生产容量压测。

## 上轮验收结果（2026-12-16）

上述 R01–R14 等价回归全部通过。独立环境使用空库，保留真实预览，完成后清理临时部署。

| 检查 | 本地日志（.local/） |
| --- | --- |
| 全仓库 Go race / vet | opt-race-final.log, opt-vet-final.log |
| 真实 SQL 四场景，无跳过 | opt-sql-final.log |
| 前端 15 项单元、类型、构建 | opt-web-unit-final.log, opt-web-types-final.log, opt-web-build-final.log |
| 完整 HTTP / TLS / Chromium | opt-http-final.log, opt-tls-final.log, opt-browser-final.log |
| Raw HTTP / TLS / Chromium | opt-raw-contract-final.log, opt-raw-contract-tls-final.log, opt-raw-browser-final.log |
| 任务 HTTP+Chromium / TLS | opt-task-browser-final.log, opt-task-tls-final.log |
| 指标与依赖故障恢复 | opt-metrics-final.log |
| 真实网络超时及 10 次 race 复验 | opt-wire-probe-final.log, opt-wire-probe-repeat.log |
| 格式及生成代码 | opt-format-final.log, opt-python-check-final.log, opt-python-format-final.log |

| 指标 | HTTP | HTTPS |
| --- | --- | --- |
| SSE 首事件 p95 / p99（ms） | 34.39 / 34.97 | 36.45 / 36.75 |
| JSON 基线 p95 / p99（ms） | 715.73 / 771.21 | 16.00 / 20.09 |
| 混合 JSON p95 / p99（ms） | 526.14 / 590.74 | 15.32 / 17.94 |
| 错误 | 0 | 0 |
| 资源释放（秒） | 0.90 | 0.78 |

Raw 混合测试在 HTTP/TLS 各执行 36 次请求、并发 6，错误均为 0；JSON/raw/SSE 成功与应用预算失败的审计结果均与服务观察一致。生成 sqlc 后的存储代码无差异。实际网络回归区分首字节探测和后续上传的空闲超时、治理总寿命及客户端取消；连续 10 次 race 复验通过。SSE 服务累计字节预算超限同样属于 resource_limit，不能损坏服务健康。

验收期间曾有一次整套 TLS 退出检查未在原 3 秒窗口内观察到服务释放。独立 TLS 退出复验约 12.42 秒完成宽限和退出，随后整套 TLS 复验通过；未放宽阈值。原失败记录保留为 .local/opt-tls-drain-failure.log，独立复验为 opt-drain-tls.log。首次超时根因未再次复现，不把复验通过解释为已定位其根因。

未验证生产环境峰值、长期压力、目标网络及服务特定负载下的容量。初次退出超时的根因尚未定位。当前交付是本地独立空库的功能、故障和固定负载验收；不包含外部监控部署。

## 本轮执行精简验收（2026-12-16）

R15–R25 补充主链路和真实部署回归。保留 R01–R14。对比数据及退出时序见 [容量复验](CAPACITY.md)。

| 验收 | 本地证据（.local/） |
| --- | --- |
| 全仓库 Go race、vet | runtime-final-race.log、runtime-final-vet.log |
| 真实网络首字节与跨格式写超时，连续 10 轮 | runtime-final-wire-repeat.log |
| 空库 SQL 四项生命周期，无跳过，sqlc 生成无差异 | runtime-consistency-sql.log |
| 前端 15 项单元、类型、构建 | runtime-final-web-unit.log、runtime-final-web-types.log、runtime-final-web-build.log |
| 完整 HTTP、TLS，及 60 秒增量 SSE、90 秒静默订阅、授权更新和进程退出 | runtime-final-full-http.log、runtime-final-full-tls.log |
| Chromium 基线、Raw 和任务专项以及写结果未知的审计详情 | runtime-final-browser.log、runtime-final-raw-browser.log、runtime-final-task-browser.log |
| 最终 Raw HTTP、TLS，两边各 36 次混合调用且零错误 | runtime-final-raw-http-last.log、runtime-final-raw-tls-last.log |
| 任务 TLS、幂等恢复、文件结果、归属 | runtime-final-task-tls.log |
| 私有指标、访问隔离、数据库和 Redis 故障恢复 | runtime-final-metrics.log |
| HTTP/TLS 三轮同栈交替对照及六轮优雅退出 | runtime-http-tls-exclusive.json、runtime-comparison-observer-final.log |

完整部署与浏览器验收先运行。最后发现的三个边界由最终代码的 Go race、vet 和 Raw HTTP/TLS 专项复验覆盖。边界分别为 SSE 已确认完成时下游断开、Raw 套接字超时的令牌归因，以及 Raw→SSE 读取错误正文的双向预算。审计和指标不重复分类。限额比较使用契约的统一字段定义，任务响应头共享任务解析，创建 API 复用请求绑定组件和草稿打开流程。

原完整 HTTP 夹具对两个写入响应漂移仍断言 502。按写结果未知规范改为 504，首轮失败保留在 `.local/runtime-full-http-original-assertion.log`。任务浏览器初次审计验证受日志分页影响，修正筛选后通过。两次退出观测超门槛和历史 TLS 服务活动异常分别留存，生产峰值及长期负载尚未测量。


## 服务连接池隔离

每个活动快照为每个服务分开维护普通 HTTP 和持续传输连接池。JSON 与探测沿用每主机 64 条连接的上限。SSE、NDJSON 和 Raw 使用持续传输池，其每主机连接上限取平台的单服务和单实例最大流数的较小值。WebSocket 继续使用独立的 HTTP/1.1 升级传输。实际持续请求在拨号前仍须取得应用、API、服务和实例四个维度的 Redis 租约。

两个池共用相同的出口校验、超时与重定向约束。每个客户端证书版本也分别持有两个池，轮换时关闭旧版本的闲置连接。快照被替换且最后一个使用者退出后统一释放。熔断状态仍按服务配置共享。评估部署资源时需计入两类连接及快照交接期间的在途连接。

### 分组诊断

运营调用日志可按发布版本 ID 与其他筛选条件组合查询，点击「调用分析」使用已应用条件。管理接口 `GET /v1/logs/analysis` 与日志列表共享可见性及筛选逻辑，不接受分页游标。未指定时间时取最近 24 小时，最多 30 天，默认按次数展示前 50 组。每组采用实际执行版本、协议、终止原因与公开结果码。非成功模式替换结果分类筛选，慢请求模式沿用已应用耗时下限或默认 1000 ms。

P95 采用离散分位数。流按有首事件记录的首事件耗时，WebSocket 按会话时长。授权、请求映射、服务尝试总时长和下游写出分别排除缺失样本，不同阶段可能重叠。点击样本追踪可按组内耗时最长记录的 Trace ID 继续查询，耗时全部缺失时取最大记录 ID。分组统计不受列表分页影响。门户不提供发布版本或追踪筛选及分组查询。

### Contract deviations and repeated failures

In the console, open call analysis and select contract deviations. The management
`GET /logs/analysis` operation accepts `deviations=true` and `service_id` in
addition to the time, API, release and terminal filters of the log list.
Gateway records the selected service ID at routing time and a bounded category
for rejected request fields, malformed queries and JSON bodies, unsupported input media, invalid
messages and invalid service responses/events. These are observed terminal
failures only. No request or response samples, validator messages, field names
or values are stored. A business code alone cannot create a deviation.

Groups expose first/last matches, six equal chronological counts over the
half-open requested interval, and a SHA-256 signature of the API, visible
service ID, protocol, terminal reason, public code and deviation. Release
is a grouping dimension outside the signature so the same failure can be
compared across releases. Names reflect current metadata. Missing service
read permission hides the service dimension and prevents matches by its ID.
Use signatures only within the same visibility scope. The limit applies after
grouping. The counts describe retained call logs, not traffic-adjusted rates.
