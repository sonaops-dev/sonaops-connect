# 配置、测试和发布 API

先完成[部署](DEPLOYMENT.md)与[服务接入](SERVICE.md)。运营人员使用控制台按基本信息、请求转发、响应处理、运行策略、测试与发布五个工作区完成接入。

## 正文处理模式

每个 API 都要明确选择请求与响应的处理模式。普通单次 HTTP JSON 请求与响应可独立组合以下三种模式，共九种组合。

| 模式 | 请求 | 响应 |
|---|---|---|
| 透传 `passthrough` | 检查 JSON 语法、UTF-8 和大小，按原始字节转发 | 按允许的状态返回原始 JSON 字节，公开完整业务响应 |
| 校验 `validate` | 按公开请求 Schema 校验，保留原始字节 | 对所有允许返回的业务正文使用同一公开 Schema 校验，通过后原样返回 |
| 转换 `transform` | 按服务契约执行显式绑定与转换 | 按白名单投影并封装平台响应，保留业务错误映射 |

直接响应（透传或校验）不做字段过滤，新增服务字段可能直接暴露或导致 Schema 校验失败。发布和 Bundle 预览会显示完整正文公开的风险提示。若错误体与成功体结构不同，请使用转换，或不要公开该错误状态。切换响应模式、改变直接公开状态列表均按破坏性变化处理，另建消费者版本。

Raw 正文所在侧选透传，仍按原传输策略校验媒体与预算。无正文请求可以透传同名参数，也可以选择转换并显式绑定参数。SSE、NDJSON 与 WebSocket 响应选转换，遵循各自的逐条投影规则。任务、入站 Webhook 及 Raw 上传使用专用响应契约。直接 JSON 请求仅用于单次 JSON 操作，不能与请求正文幂等摘要、任务或入站 Webhook 组合。

## 建立工作草稿

1. 在基本信息中设置名称、分组、公开方法、路径与响应方式。入站 Webhook 使用固定 POST 路径、签名验证和必填 JSON，不提供公开路径变量、查询或业务请求头。WebSocket 双向固定 GET。
2. 在请求转发中切换路径、查询、请求头和请求体。路径变量自动生成必填参数。修改模板后检查失效参数，确认后移除对应约束与受影响的绑定。JSON 请求体可用字段树或受限 JSON Schema 编辑，示例仅供参考。
3. 在基本信息中选择已应用连接配置的服务，填写目标方法和路径。在请求转发中声明服务参数。检查同名同结构匹配建议再应用，补齐缺失的绑定。可在请求转发和响应处理页查看「HTTP 报文对照」，编辑样例并核对转发与投影结果。允许粘贴脱敏的 HTTP 请求，核对解析出来的参数和忽略的请求头后再应用。应用仅替换样例。点击对照下方的字段可定位映射。
4. 在响应处理中设置服务成功状态码，按需增加字段判断或布尔 CEL 表达式。选择允许公开的字段，检查来源、转换与错误映射。可按方向配置受控 Raw 正文，也可选择 SSE 或 NDJSON 响应。
5. 顶部保存草稿后留在当前工作区。配置未完成的草稿不能测试或发布。并发编辑冲突时重新读取并合并自己的修改。在测试与发布中核对测试目标并进入发布预览，实际发布仍需完成复核。

也可复制 API、导入 OpenAPI 或用 JSON 样例形成候选。异步任务模板先预览再原子创建成组草稿。

请求位置包括 Path、Query、X-Api-Param-* 业务 Header 和 JSON Body。未声明的业务参数、重复标量键和非法字段会被拒绝。默认值只处理缺失，null、空字符串、0、false 与空数组仍依照声明校验。

普通 JSON 使用公开信封，HTTP 状态保留业务意义。未定义成功数据时明确返回 data=null。未识别的错误、类型漂移或缺少必需输出会安全失败，不返回原始服务正文。

## 未保存配置的 HTTP 对照

已选择分组和服务时，可用普通 JSON API 的当前表单预览请求映射与响应投影。公开请求可无正文，或使用 JSON 正文。点击「编辑样例」可填写路径、查询、业务请求头和正文，响应页还可切换服务状态及样例。两列按文本行标出差异，长内容可展开。仅输入脱敏样例。视图展示声明的业务字段和映射结果，省略传输层细节，不代表网络抓包。

管理接口 `POST /apis/limits` 仅预估草稿限制。请求上限 8 KiB，包含 `service_id`、`timeout_ms`、`rate_per_minute`，可选 `governance` 和 `stream`（`max_bytes`、`max_duration_ms`）。操作者须有目标服务的 `apis:write` 权限。服务端使用当前生效的平台策略和已发布的服务修订，按网关的限制计算规则返回 `default_timeout_ms`、`default_rate_per_minute`、`effective.limits` 与 `effective.sources`。结果未计入待应用的服务改动或特定应用的限制。该请求不访问服务，不保存草稿，不生成测试证据。

管理接口 `POST /apis/preview` 接收 `route`、`input` 及可选 `fixture`（`status`、`body`）。请求和结果分别限制为 1 MiB。操作者须有 `apis:write`、`apis:simulate`，对选择的分组和服务有 API 写权限，且能读取引用的 Schema 修订。已有 API 同时检查该 API 两项权限。服务端用契约编译器、模拟身份、凭证占位值和受限表达式预算计算。不会读取实际服务连接配置、发送服务请求、保存草稿或产生测试证据。Raw、流式、WebSocket、入站 Webhook 仍走各自的测试路径。

测试页使用已保存版本。模拟测试的对照左侧来自操作者提交的样例，实测只显示可用的服务诊断摘要。执行状态、HTTP 状态和公开结果码分开。离开时仅切换预设或查看结果无需确认，自定义输入和文件仍有丢弃提醒。

在请求绑定的 CEL 输入字段中，可从当前公开请求路径提示中选择字段。**检查 CEL** 使用发布编译器的输入定义、表达式约束和类型环境，返回推断类型或诊断；条件必须返回布尔值。仅编译当前输入，不运行表达式或读取服务，引用是否存在、目标字段是否匹配仍以完整路由校验为准。管理接口为 `POST /v1/apis/expression-check` 和 MCP `check_api_expression`，要求 `apis:write`。

选择 **固定当前映射结果** 后，修改样例或未保存映射即可并排比较前后输出。切换方向、关闭预览或离开编辑器会清除临时结果。固定结果仅供观察，不提供发布证据。

## 表单、文件与异步任务

请求和响应分别选择 JSON/raw，可配置上传表单或 Multipart 请求并映射 JSON 响应，也可验证路径后下载 PDF。raw 必填具体媒体、字节和时限，同侧不能再使用字段映射。发布预览会提示整个正文公开边界，须与服务确认；文件解析和存储属于服务。[正文传输](RAW_BODIES.md)

“异步任务模板”创建 `submit`、`status` 和所选的恢复、取消、结果或事件草稿。按真实业务调整输入、状态和结果，逐个运行样例测试，再选择完整关联的 API 审核发布。创建模板不授予调用权。持久化、任务归属和幂等由服务实施。[任务协议和模板](ASYNC_TASKS.md)

## 复用公共 Schema

在 Schemas 中创建稳定 key、名称与类型草稿，保存时带上已读的 generation，发布后取得 sha256 修订。可引用其它已发布 Schema，依赖必须完整且无循环。API 请求、服务请求、JSON 响应及 SSE 事件可使用引用选择器，引用结构为：

```json
{
  "reference": {
    "key": "order-summary",
    "revision": "sha256:<完整修订摘要>"
  }
}
```

引用节点不能同时包含内联类型，不能填写 latest 或远程 URL。操作者需要读取精确依赖的权限。Schema 的影响页列出有权查看的引用；发布新 Schema 修订不会改变线上 API。只选择需要升级的 API，更新引用并检查新增公开字段，再按常规流程测试和审核。其余 API 保留原修订。

## 配置事件流

公开方法可为 GET 或 POST，服务返回 text/event-stream。逐个定义服务事件名、公开事件名、JSON 数据结构和投影。私有模型、成本和诊断字段默认不对外显示。

| 生命周期 | 配置要求 |
|---|---|
| 有限生成流 | 首业务事件时限、完成事件、错误事件和总寿命。提前 EOF 属于中断 |
| 长期订阅流 | 服务保活、读空闲、错误与重连规则。没有业务事件不会触发首事件超时 |

事件、单行、累计字节和事件数均有上限。客户端停止、应用令牌到期、授权撤销和配额失效都会取消服务。默认不提供续传，不自动重放 POST。需要断线后继续的任务应在服务持久化，再开放查询和订阅操作。

## 测试

模拟测试在工作台中按公开契约填入请求和响应示例，也可切换 JSON 编辑。模拟执行请求映射、响应投影和协议校验，全程离线。未能推导的服务响应字段可在模拟场景中补齐。真实测试需要联调权限和确认，使用独立服务测试身份。服务团队须识别测试身份并限制副作用。测试记录绑定实际执行的 API 定义、服务配置摘要和运行策略，并展示映射结果与脱敏诊断。

SSE 调试实时显示事件，支持主动停止。停止或断流不等于有限流业务完成。测试证据记录实际目标、编译器及策略摘要，检查结果是否对应准备发布的内容。

写操作启用幂等时，测试与调用都需要提供 Idempotency-Key。服务须持久化业务去重。返回 OUTCOME_UNKNOWN 时先用原键查询或核实状态，禁止改用新键重新执行。显式配置重试的幂等写入仅在确认未发送时可重试。

候选样例离线运行时使用固定测试身份。应用 ID 为 00000000-0000-4000-8000-000000000001，开发者 ID 末尾为 0002，请求 ID 末尾为 0003，来源 IP 为 192.0.2.1。凭证引用解析为 [credential]。这些值仅用于编写预期服务请求，真实调用仍由网关注入可信身份。

### 复用候选测试用例

在发布预览的候选测试区，填写用例标识和 JSON 定义，再选择“运行候选测试”。保存到用例库后，下一次预览可选择“加载用例库”，点击对应标识填入当前修订，或按 API 运行全部已保存用例。失败时查看字段差异路径和实际映射结果。不同键的失败各自保留，必须修正后按原键重跑。输入校验类用例通过不能代替成功路径。

编辑已加载的样例后选择保存可生成新修订。保存冲突时重新加载当前定义，避免覆盖其他人的修改。归档保留原标识和历史记录。临时测试、更新或归档均不自动发布。用例只在当前环境保存，跨环境导入新 API 时使用内联样例。[定义示例与权限](MANAGEMENT.md#api-测试用例库)

### 契约测试覆盖

在候选测试区点击 **查看契约测试覆盖**。每个候选单独显示成功、请求校验拒绝、映射、响应投影、有限 SSE 终止、非空 NDJSON、双向 WebSocket、Raw 及声明的错误映射。未配置相应能力时显示不适用。错误按服务状态、公开状态与错误码组合合并，不能推断同一输出下所有条件分支都已命中。诊断不计真实超时、断网等运行故障，不改变发布条件。

仅使用本变更集每个用例键的最近尝试。相同场景优先显示失败、通过、已失效、未执行完成、未编写，并展示当前状态最多 20 个键。通过要求完整断言成功、候选与策略、编译器、服务和输入摘要一致、变更集仍有效、引用修订仍为当前版本。数据集按整组判定。未保存且未执行的编辑内容不参与统计。更新、归档、撤权或重新预览后刷新结果。

管理 REST 为 `GET /v1/change-sets/{id}/coverage/{apiID}`，MCP 为 `get_candidate_coverage`。要求 `apis:read` 与 `apis:simulate`，同时校验变更集、现有 API、目标服务和分组的资源权限。

### 数据集与修订对比

在候选测试区将 `"dataset":[{"key":"first","values":{"id":"A"}},{"key":"second","values":{"id":"B"}}]` 加入用例定义，与 `input` 同级。在请求路径值、夹具正文、期望服务参数或公开响应正文等位置使用完整字符串 `"{{id}}"`。按行将 JSON 值代入一次，保留数字、对象等类型。仅可替换值，不能插入键名、字符串片段或替换原本要求数字类型的状态字段。

行键唯一，1 至 20 行，每行最多 64 个参数，须恰好覆盖所有引用。模板与代入值展开预算为 3 MiB。每行独立执行，失败路径带行键。一个用例的全部行共用一次候选尝试与证据，任一行失败则整组失败。Mock 按已验证数据集第一行复现，仍受原协议限制。

加载用例库后可按内容摘要对比当前修订与历史修订。只显示差异路径。重跑失败的已保存用例会按当前列表修订重新执行整条失败用例的所有行，修订变化时需重新加载。修改用例后按新修订完整运行，不能带入历史证据。

### 跨环境导入

选择配置包并绑定目标服务后，点击「预览导入」。先修复标有依赖问题的资源，再处理未检查的 API。对照已发布字段、草稿覆盖、本地服务和 Schema 修订，确认影响范围。目标环境的候选样例须在本地重新执行。已保存草稿即使改回原内容，代次也已变化，需要重新预览。详见[导入诊断](MANAGEMENT.md#bundle-导入诊断)。

## 授权

在开发者详情按服务和分组筛选、多选 API。预览新增、撤销与受影响应用，确认后提交明确 ID 集合。新加入分组的 API 不会自动授权，移动分组不改变原有授权。应用只能选择主体授权子集，撤销主体授权会级联移除应用范围，重新授权后须重新勾选。

## 发布与回滚

1. 选择当前 API 或勾选多个 API，生成发布预览。未选中的工作草稿不进入候选。
2. 审核新增、删除、协议、字段、服务、策略来源和授权影响，核对测试证据。改变消费者协议时建立独立操作，逐步迁移调用方。
3. 对每个变更候选提交明确的样例输入、服务夹具、预期映射请求及预期公开结果。至少一个成功用例通过，最新同名用例无失败后，执行审核取得发布令牌。联调成功本身不能代替这些断言。
4. 使用审核返回的 revision 提交变更集。基础版本、依赖或审核内容变化时重新预览，禁止绕过冲突。
5. 发布历史保留提交时各目标实例对该版本的确认结果，重启、扩缩容及后续发布会更新当前实例状态。首次提交没有目标实例时，历史记录显示已提交。实例上线后可在当前部署中看到实际加载结果。服务详情按每个实例实际加载的服务配置核对目标和运行地址，并列出网关正在服务、部署失败和失联情况。
6. 对历史业务修订发起回滚预览，用当前服务连接配置重新校验历史契约与映射，再测试及审核。与当前服务配置不兼容时阻止回滚。授权、启停和凭证继续由实时状态决定。

修改共享服务时，在服务详情保存连接配置并预览所有已发布引用，完成[共享服务变更回归](SERVICE.md#共享服务变更回归)后一次确认应用。预览按改动执行连接探测或静态检查，确认过程复核编辑代次、活动快照、目标权限与凭证，并为所有已发布引用提交同一个快照。密钥轮换和紧急停用由实时状态决定。

### 对比发布前后运行效果

在版本页面打开网关部署详情，选择 **对比发布前后运行效果**。默认各取 30 分钟，可选 15 或 60 分钟。API 和应用可组合筛选，选项展示窗口内按调用总量排名前 50 的可见资源、前后调用次数和 ID。名称使用当前记录。摘要包含所有符合条件的记录。点击刷新可补看延迟写入或刚刚结束的调用。

- 取选中发布和紧邻的上一次实际发布记录。以选中版本的创建时间为分界，前后均按左闭右开计时。遇到上次发布时间、下一次发布时间或当前时刻，两侧同步缩短。首次发布没有对照组。部署未获当时全部目标确认时会提示，不能假定全部流量已经切换。
- 只纳入有 API 和应用 ID 的已结束调用，要求请求开始时间在对应窗口内、网关实际加载的快照 ID 与该侧版本相符。切换期间仍走旧快照的新请求不计入新版。旧长连接按开始时间归属，结束后才可能出现在报告中。日志清理、丢弃、延迟写入和权限变化均影响观测。
- 成功率按成功终态数除以该侧全部可见调用数计算，变化以百分点表示。拒绝、取消或断开、系统异常沿用概览分类。超时单独计数，覆盖服务超时、服务空闲、首事件超时、上传空闲，可与终态分类重叠。HTTP 使用总耗时，SSE 和 NDJSON 仅对已收到事件的记录统计首事件耗时。按每组独立样本计算离散 P50、P95 和 P99。WebSocket 只计终态和数量。
- 任一侧无记录时隐藏变化值，无延迟样本或零分母显示 `-`。少于 100 次调用时提示样本不足。用户构成及流量变化也会影响指标，不能直接归因于发布。有权限且版本列表内的上一版可恢复时，可从这里进入原有 API 契约回滚预览，不会自动回滚。

管理 REST 使用 `GET /v1/versions/{id}/performance`，MCP 使用 `get_release_performance`，传入 `version_id`。可选 `minutes`、`api_id` 和 `application_id`。受限身份须具备 `releases:read`、`apis:read`、`applications:read` 和 `logs:read`。统计前逐项交集检查 API 的发布读取权、API 读取权、应用读取权及 API 或应用日志读取权。

## 跨环境交付

通过 API bundles 导出已发布内容。sonaops.io/v10 包含产品稳定键、分组归属和精确的 Schema 依赖闭包。目标环境先配置对应产品、服务及共享关系，再通过稳定标识绑定。服务地址、凭证、开发者和应用数据由各环境维护。Bundle 与普通发布共用审核、变更集和生效跟踪。具体管理入口见[管理 API 与 MCP](MANAGEMENT.md)。


### 离线配置包对比

在两个物理隔离的环境分别导出相同范围的 API，再通过受控文件移交，在配置包页选择 **离线对比**。依次加载基准包和对照包，每个文件最多 4 MiB。当前部署独立校验每份文件，浏览器按稳定键对比清单，无需环境互联，不连接服务，不写入草稿或变更集。

- 比较全部可移交定义的顶层字段摘要、产品、分组、服务标识与直接及间接 Schema 修订。展示仅一侧出现、已变化和一致的 API，支持按键、依赖、字段搜索。单侧缺失也可能来自导出范围差异。包名影响总摘要。
- 服务标识不同需要核对环境绑定。实际节点地址、密钥、授权和运行状态不随包移交，无法通过包对比验证。导入时仍需独立执行目标部署预览和测试。
- 管理 REST `POST /v1/bundles/manifest` 或 MCP `inspect_bundle_manifest` 接收单个完整 Bundle，要求 `bundles:read`。只返回资源标识、依赖、分类字段摘要及总摘要，不回显字段内容。文件和摘要仍应受控保管。

### Runtime quality and release evidence

`GET /apis/{id}/quality` (`get_api_quality`) requires API and log read
permission on the API. A null target means unconfigured. `PUT`
(`set_api_quality`) requires API read and write permissions, records an audit
event, and atomically replaces the target using its current generation
(0 for creation). Supply target_bps (1–10000), latency_ms (1–600000),
minimum_samples (1–1000000) and days (1, 7 or 30). This operational setting
is local to the API and environment. Saving it immediately evaluates retained
calls across releases without changing any published snapshot.

The objective is the proportion of terminal calls that **both** succeeded and
met the time limit, never a latency percentile. Rejections, cancellations and
failures remain in the denominator. Each protocol has seven consecutive equal
time intervals and its own verdict. HTTP uses elapsed time including transfer.
SSE and NDJSON use first event time, WebSocket uses first outbound message
delivery from request start. Successful sessions with no recorded output have
unknown timing. The lower bound counts only verified good calls, the upper
bound adds these unknowns. If fewer than minimum_samples can be evaluated the
verdict is insufficient. Otherwise the bounds determine met, missed or
uncertain. Missing logs and still-running requests do not count.

Release performance shows exclusions before and after the publication boundary
using the same visibility and optional API/application filters as the samples.
Each excluded call counts once, in order of missing API/application, absent
release ID, or different served release. Missing resources cannot qualify for
resource-scoped access. The sample status is empty if either window has no
included calls, small below 100 on either side, and sufficient otherwise. This
volume indicator does not establish statistical significance or confirm rollout.
Check shortened windows, protocol counts and deployment evidence separately.

### 离线签名和合成负例

签名方在离线受控工作区使用独立 Ed25519 PKCS#8 PEM 私钥。通过独立可信渠道将对应的 SPKI PEM 公钥交给目标方，核对公钥指纹。私钥不上传，不放入配置包或服务容器。用标准输入读取已导出的原生 Bundle，将独立文件与原包一同移交。

```sh
go run ./cmd/sign-bundle -key /secure/signing.pem < orders.sonaops.json > orders.cases.json
```

在目标 Server 只读挂载受信任公钥并设置 `BUNDLE_TRUSTED_PUBLIC_KEY_FILE` 为容器内路径。配置后所有 Bundle 导入均须验签，文件缺失、公钥不可用、错包、未知来源、断言被改都会拒绝。发布提交时重新验签，切换公钥可能使旧预览失效。未配置公钥时只接受未签名的原生配置导入，页面明确标为未验证。导入预览的验证结果仅表示预览当时的状态。签名不保证新鲜度，也不免除目标侧检查。

在 API Bundles 的导入第一步选择配置文件并附加签名文件。REST `POST /v1/bundles/plan` 与 MCP `plan_bundle_import` 的 `signed_cases` 为独立 JSON 文件的原始 UTF-8 文本，最大 256 KiB。签名覆盖完整规范化 Bundle 内容摘要（包括分组和 Schema 闭包）、签名公钥指纹、格式标识和有序断言。目标环境的本地服务映射仍在预览中单独核对。

签名工具只根据公开输入契约生成静态拒绝断言，不连接数据库，不读取用例库，不携带真实请求、响应、凭证或执行证据。支持单个必填参数缺失、未声明查询参数、未声明请求体、Raw 拒绝 JSON 和必填体缺失。多个必填参数可能导致不同的首个错误，此类契约不生成负例。没有适用断言时仍可验证来源，计数为零。仅变更的候选提供重跑按钮。重跑走目标变更集的常规内联测试，结果绑定该候选，不写入用例库，不替代成功用例。

### 映射路径和表达式引用

请求绑定及响应投影区可展开「映射路径」，按字段、变量、转换或目标路径筛选，选择路径后进入对应编辑项。拼接顺序、嵌套对象、数组项和条件分别显示。图中常量与凭证仅标记来源类别。路径展示基于当前编辑结构，实际结果通过映射预览核对。

CEL 检查成功后显示输入别名、来源与代码中的引用位置，点击可选中对应字符。位置来自类型检查后的 CEL 语法树，接口 `references[].offset` 按 Unicode 码点从零计数。字符串常量和循环内同名局部变量不计入外部引用。表达式内容或输入变更后需重新检查。

未声明参数的候选仍可拒绝未知参数或请求体。存在此类校验负例时，矩阵会启用「请求校验」并纳入统计。已验签的合成负例在目标候选首次执行前显示为未运行。
