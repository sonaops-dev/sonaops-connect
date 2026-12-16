# 异步任务接口模板

网关提供契约和 HTTP 生命周期，不执行后台业务、不保存任务或结果文件。任务 API 必须使用启用 signed_jwt 调用身份的明确上游修订；共享服务凭证本身不能识别任务归属。上游必须先持久化任务和幂等记录，再返回提交成功，并使用可信开发者和应用身份校验每次任务、幂等键、结果和事件访问。

## 操作约定

设公开基础路径为 `/api/exports`：

| 操作 | 方法及路径 | 行为 |
| --- | --- | --- |
| submit | POST /api/exports | JSON 输入，必需 Idempotency-Key；成功 202 |
| status | GET /api/exports/{id} | 读取任务身份、状态和进度 |
| lookup | GET /api/exports/requests/{key}/task | 用原幂等键恢复未知结果 |
| cancel | DELETE /api/exports/{id} | 上游执行持久、幂等的取消状态转换 |
| result | GET /api/exports/{id}/result | 返回已完成结果；支持 JSON 或 raw 文件 |
| events | GET /api/exports/{id}/events | 可选有限 SSE，progress 和终态 done |

幂等查询采用不同深度的路径，避免与 `{id}/result`、`{id}/events` 产生歧义。公开状态固定为 queued、running、succeeded、failed、cancelled；上游内部状态可通过显式映射转换。后三者为终态，失败、取消和未完成结果应由上游给出声明的错误，不能返回虚假的成功文件。

模板生成 JSON `{input: string}` 和 `{task_id, state, progress}`（进度 0–100），开发者需按真实业务调整请求和结果白名单。模板提供起点，不推断上游协议或任务实现。默认结果 JSON，也可选择受控 PDF 下载并在草稿内调整获准媒体和限额。

## 提交、轮询与恢复

网关根据已声明的本地状态路径和受校验任务 ID 生成 Location，不转发上游任意 Location。未完成任务返回有界 Retry-After（1–300 秒），终态不提供继续轮询间隔。所有数据仍遵守平台 JSON 信封和字段白名单。

提交要求两侧显式幂等、原始键、请求摘要和上游持久去重；模板约定保留 24 小时且默认不自动重试。同主体同键不同摘要必须冲突。504 OUTCOME_UNKNOWN 表示副作用可能已发生，客户端应查询 `requests/{key}/task`，禁止换键重发。声明幂等不会替上游实现持久化。

取消是明确的业务请求。关闭浏览器、超时、取消 HTTP 或断开 SSE 都只释放传输资源，不取消业务任务。重复取消必须稳定；取消响应丢失时先查询同一任务状态，再决定是否重发取消，不要求凭空生成幂等键。已成功或已失败任务是否可取消由声明的冲突响应表达。SSE 每次订阅从当前状态开始，首期不支持游标续传；断线后使用原任务 ID 重新查询或订阅。done 事件必须包含终态，progress 必须包含未完成状态。

## 配置、权限和发布

控制台“异步任务模板”先预览确切操作，再原子创建五个或六个草稿。REST 使用 `POST /v1/task-templates/plan` 和 `POST /v1/task-templates`（input + revision）；MCP 使用 plan_task_template、create_task_template。三种入口复用同一服务，要求 apis:write 及对应分组、上游资源权限。摘要绑定确切定义、上游修订和编译器；内容变化后预览冲突，任何键或路由冲突整体回滚。

创建不自动发布或授予调用权。每个 API 按明确 ID 单独授权，应用仍为开发者范围子集；创建者只继承已有资源范围与 token scope 的交集。同组任务 API必须共享标识、路径规则、轮询约定和技术上游。发布验证完整目标快照，缺失必要角色、重复角色或不一致关系均拒绝；修改关联路径时应一起选择受影响成员。单个实现更新可保留其它已发布成员。

样例必须断言映射输入、公开结果以及任务 Location/Retry-After。测试证据、审核、发布和多实例加载使用现有变更集流程。Bundle 保存完整关联，门户目录与 OpenAPI 只列出调用者已授权的关系，不泄露未授权成员。门户调试支持幂等键、读取响应头和在任务操作之间带入 ID；发送取消仍需明确操作。

## 验证

```sh
SONAOPS_TASKS_ONLY=1 BROWSER=0 ./tests/acceptance.sh
SONAOPS_TASKS_ONLY=1 BROWSER=0 PROXY_TLS=1 ./tests/acceptance.sh
```

实际持久上游夹具覆盖提交、状态、幂等冲突、丢失响应恢复、SSE 断开后继续、进程重启、取消、终态、PDF 结果及跨主体隔离。数据库生命周期专项验证受限身份的原子创建和权限不扩张。网关不拥有任何任务队列或文件存储表。

设计参考 [Azure 异步请求应答模式](https://learn.microsoft.com/en-us/azure/architecture/patterns/asynchronous-request-reply) 和 [HTTP 202 语义](https://www.rfc-editor.org/rfc/rfc9110#section-15.3.3)。当前唯一快照格式 schema 7，唯一配置包格式 sonaops.io/v4。

## 固定修订与公开任务身份

同组全部操作固定相同 UpstreamID 和 UpstreamRevision，并保持基础路径、角色、轮询和恢复约定一致。单成员实现变更可独立发布；修订切换须同步受影响成员。完整候选校验适用于发布、Bundle 合并、回滚和快照。status/cancel 的 task_id 必须与公开路径 id 一致，每一条事件也如此；lookup 用请求键关联上游任务，不把 key 当作 task_id。运行、模拟、联调及发布证据共用同一校验。

完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。
