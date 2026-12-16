# M8–M10 运行一致性定稿

本轮在 M8–M10 基础上统一任务关系、公开对象身份、传输预算、媒体协商及运行终态。平台边界保持为非商业 API 网关，Auth、Server、Gateway 三服务，五个核心实体 Upstream、API Group、API、Developer、Application。仅提供私网指标 API，不部署 Prometheus、Grafana、Alertmanager 或外部告警服务。

数据库直接维护唯一空库基线。快照仍只有 schema 7，ApiBundle 只有 sonaops.io/v4；解释器摘要随任务校验及必填 Raw 正文语义更新。不增加旧格式读取、双写、别名、透传降级、兼容开关或过渡迁移。真实数据和既有预览不参与空库验收或数据重置。

## 最终执行规则

### 任务组与固定修订

同一任务组的 UpstreamID、UpstreamRevision、公开基础路径及轮询间隔必须一致；角色不重复，完整目标快照必须包含 submit、status、lookup、cancel、result，可选 events。提交必须使用必填持久幂等键、202 及同组查询恢复路径。普通 API 仍可各自固定同一技术上游的不同修订。

只修改单个成员的实现而不改变共同约定，允许单独发布。切换上游修订、基础路径或共同轮询约定时，必须将受影响成员放入同一变更集。冲突信息列明任务组、角色和双方上游修订。普通发布、Bundle 合并后的完整候选、回滚及快照加载共用完整任务组校验；便携 Bundle 可以只导出获准成员，包内已有成员仍须一致，缺失成员由目标活动配置补齐后再次校验，不能发布半组。

### 公开任务身份

契约执行保留原始公开路径，独立于可重命名或转换的上游路径绑定。JSON 的 status、cancel 返回 task_id 必须等于公开路径 id；events 每条 progress、done 均执行同一检查，终态与 done 完成标记保持一致。

submit 和 lookup 检查合法任务 ID 与状态；lookup 的请求 key 是幂等请求键，不要求等于返回 task_id。由上游根据可信开发者、应用及请求键关联持久任务。所有生成 Location 均在校验后构造本地地址。结果文件没有可见 ID，由上游核验路径 ID 与文件归属。原始字节、任务、文件存储及幂等去重仍由上游负责。

运行调用、私网模拟/真实测试和候选证据使用相同响应及事件校验接口。错配数据不输出；流已提交时发送声明的错误事件或终止，不发送错配事件或拼接 JSON。任务身份在凭证脱敏后复核，避免脱敏改变标识后仍被输出。

### Raw 正文与双向预算

JSON、SSE、Raw 共用出站请求构建、可信身份和终态分类，分别保留契约投影、逐事件处理和原始字节处理器。Raw 仅对经过审核的整体公开媒体启用；路径、查询、业务头、授权、凭证注入和出站限制继续受控，正文不进入 CEL。

必填 Raw 请求若长度未知，在上游调用前只探测一个字节。空 EOF 拒绝；共享契约同样拒绝长度为零的必填 Raw 样例。非空通过有界重放进入普通上传读链，只计数一次。探测遵守取消、上传空闲和剩余总时限，不缓存完整正文。总时限从进入正文读取阶段开始，探测后不会重新获得完整时限。

上游可能在上传仍进行时提前返回响应头。网关必须先确认完整上传，再提交成功响应；未接收完整上传的提前成功被拒绝。上传计量稳定后，已知响应长度必须满足：

```text
response_length <= min(response_declared_max_bytes,
                       effective_bidirectional_max_bytes - consumed_upload_bytes)
```

相等允许，超出在提交成功响应前拒绝。已知响应违反声明属于上游契约错误；应用等治理层收紧的剩余额度不足属于资源限制，不计入上游失败。未知长度继续逐块计数、有界缓冲与背压，超限中止；已经提交成功响应后不追加 JSON。每次写出前检查取消状态。上传不完整、响应截断和读写失败均不能记录为完成。原始上传和已输出流不自动重放；上游必须正确处理不完整上传。

### 媒体协商

调用前对客户端 Accept 与公开获准媒体取交集；严格处理质量权重、最具体匹配、类型通配符和 q=0。无交集返回 406，不调用上游。Raw 出站 Accept 仅包含交集中的具体类型，并按客户端偏好排序，不转发客户端任意头。返回时同时复核声明、实际 Content-Type 和客户端可接受性。未知或不满足的媒体参数不能靠通配符绕过具体拒绝；无效、NaN、无穷或越界权重不被接受。

### 执行终态、熔断及观测

公开调用必须在下游传输结束后完成健康观察，不能在 JSON 解析成功或 HTTP 200 提交时提前记录成功。执行结果与原始 HTTP 状态分别记录；Raw、JSON、SSE 共用固定结果分类：

| outcome | 含义 |
| --- | --- |
| success | 声明的调用或流正常完成 |
| rejected | 请求、身份、调用权限或策略拒绝 |
| cancelled / disconnected | 客户端取消 / 下游写出或刷新失败 |
| revoked / expired | 实时撤权 / 令牌到期 |
| resource_limit | 字节、总寿命、上传空闲或计算资源边界 |
| upstream_failure | 连接、上游响应头/空闲超时、无效或不完整响应及上游 5xx |
| dependency_failure | 授权依赖、并发租约、凭证或治理依赖不可用 |
| internal_failure | 平台内部执行失败 |

熔断采用 success、failure、ignored 三态。客户端取消、断开、撤权、令牌过期、平台资源限制和依赖故障均 ignored，不增加也不清空已有上游失败数；半开探测忽略时释放探测资格，保留原有打开状态。有效成功才恢复健康。连接、超时、损坏响应及当前策略纳入的全部上游 5xx 记 failure。

授权检查保留具体取消原因：对象/API/应用调用权撤销、来源限制或凭证版本失效属于撤权；数据库查询/Redis 租约/策略解析失败属于依赖故障。有限流与长期订阅原有首业务事件、保活及完成规则保持独立。

审计记录 outcome、upstream_observation、终态 code 和实际成功写出的响应字节；控制台及门户按 outcome 展示完成结果，概览不再以 status >= 400 统计失败。指标增加固定标签的 execution_outcomes_total 与 upstream_observations_total，不带 API、应用、用户或请求 ID 标签，不存正文或凭证。HTTP 状态计数仍单独描述实际提交状态。

副作用操作响应未知仍返回 OUTCOME_UNKNOWN；任务按原幂等键恢复，取消按同一任务状态恢复，不伪造任务完成或创建重复任务。

## 回归与开发完成条件

| 编号 | 验收约束 | 主要入口 |
| --- | --- | --- |
| R01–R02 | 混用上游修订和仅切 submit 拒绝；单成员实现变更允许、全组修订切换允许 | TestTaskFamilyPinsUpstreamRevisionAndAllowsImplementationChanges；完整候选/快照校验 |
| R03 | status/cancel JSON ID 错配拒绝；lookup 不混淆请求键和任务 ID；样例不能成为成功证据 | contract 任务测试；TestR03CandidateEvidenceRejectsTaskIdentityMismatch |
| R04 | SSE 中途换 ID 不泄露错配事件，受控错误终止 | TestR04TaskStreamRejectsIdentityChangeWithoutExposingPayload |
| R05–R06 | 已知下载超有效额度、上传消耗额度后下载、恰好等值、提前响应计量一致 | Raw Go 回归；真实应用额度 HTTP/TLS 验收 |
| R07 | 未知长度必填空正文拒绝；首字节完整重放且只计数一次；空闲和取消有界 | Raw Go 回归；真实 chunked 空正文 |
| R08 | 权重、具体度、通配符、q=0、实际返回媒体复核，空交集不调用上游 | accept 测试；真实 406 |
| R09 | 连续取消不误熔断；保留既有失败数；半开探测取消释放；JSON 下游写失败不记录成功 | circuit/请求指标/实际取消回归 |
| R10–R11 | 撤权、依赖故障和令牌到期终止保留具体原因，不污染上游健康 | Raw/SSE 取消与令牌测试；完整部署撤权/过期验收 |
| R12 | 未知长度下载超限后终止，不追加 JSON，不记录完成 | Raw Go 与 HTTP/TLS 验收 |
| R13 | 任务提交结果未知按原键找回，同键重试不创建重复任务 | tasks HTTP/TLS 持久上游验收 |
| R14 | Raw/JSON/SSE 混合负载、字节完整、0 请求错误 | Raw 专项 36 次请求、并发 6；常规 JSON/SSE 容量门禁 |

源码检查包括受影响 Go 测试、全仓库 race/vet、四项无跳过真实 SQL 生命周期、前端单元/类型/构建以及格式检查。独立空库环境执行 M8 指标、M9/M10 HTTP/TLS、两项专项 Chromium 和原有部署/浏览器流程。结果和未验证边界应记录在开发计划中；开发机混合验收不替代目标环境生产容量压测。

## 最终验收结果（2026-12-16）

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

Raw 混合测试在 HTTP/TLS 各执行 36 次请求、并发 6，错误均为 0；JSON/raw/SSE 成功与应用预算失败的审计结果均与上游观察一致。生成 sqlc 后的存储代码无差异。实际网络回归区分首字节探测和后续上传的空闲超时、治理总寿命及客户端取消；连续 10 次 race 复验通过。SSE 上游累计字节预算超限同样属于 resource_limit，不能损坏上游健康。

验收期间曾有一次整套 TLS 退出检查未在原 3 秒窗口内观察到上游释放。独立 TLS 退出复验约 12.42 秒完成宽限和退出，随后整套 TLS 复验通过；未放宽阈值。原失败记录保留为 .local/opt-tls-drain-failure.log，独立复验为 opt-drain-tls.log。首次超时根因未再次复现，不把复验通过解释为已定位其根因。

未验证生产环境峰值、长期压力、目标网络及上游特定负载下的容量。初次退出超时的根因尚未定位。当前交付是本地独立空库的功能、故障和固定负载验收；不包含外部监控部署。
