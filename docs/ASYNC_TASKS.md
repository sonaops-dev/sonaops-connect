# 异步任务接口模板

网关提供契约和 HTTP 生命周期，不执行后台业务、不保存任务或结果文件。任务 API 必须使用启用 signed_jwt 调用身份的明确上游修订；共享服务凭证本身不能识别任务归属。上游必须先持久化任务和幂等记录，再返回提交成功，并使用可信开发者和应用身份校验每次任务、幂等键、结果和事件访问。

## 操作约定

以下以公开基础路径 `/api/exports` 为例。

| 操作 | 方法及路径 | 条件与行为 |
| --- | --- | --- |
| submit | POST /api/exports | 必需。接收任务声明的 JSON 或 Raw 正文和 Idempotency-Key，持久接受后返回 202 |
| status | GET /api/exports/{id} | 必需。返回任务身份、状态和可用进度 |
| lookup | GET /api/exports/requests/{key}/task | 声明按原键恢复时必需。按原幂等键查证 |
| cancel | DELETE /api/exports/{id} | 可选。执行持久、幂等的取消状态转换 |
| result | GET /api/exports/{id}/result | 仅 resource 模式提供。返回 JSON 或受控 Raw 文件 |
| events | GET /api/exports/{id}/events | 可选。发送有限 SSE，progress 表示未完成，done 表示终态 |

公开状态固定为 queued、running、succeeded、failed、cancelled。上游内部状态可通过显式映射转换。独立结果接口对未完成、失败、取消分别返回 `TASK_NOT_READY`、`TASK_FAILED`、`TASK_CANCELLED`。上游核验归属并确认过期后可返回 410 `TASK_EXPIRED`。

模板默认生成 JSON 输入 `{input: string}`，任务表示包含 `task_id`、`state` 和可选整数 `progress`（0–100）。选择 `none` 时只公开任务状态，`inline` 在成功状态中投影结果，`resource` 提供独立 JSON 或 Raw 路径。开发者按业务调整字段白名单、媒体和限额。

## 文件任务

- `file_input: reference` 采用两步流程。客户端先上传文件，再通过 JSON 提交不可变的 `file_id` 与 64 位小写十六进制 `content_sha256`。网关原样映射两字段，上游核验引用归属、用途、有效期和已保存文件的摘要。
- `file_input: raw_sha256_atomic` 要求上游承诺独立校验完整正文并原子创建任务及幂等记录。模板同时要求配置 `request_media_types` 和 `max_upload_bytes`。客户端发送普通 `Idempotency-Key` 及唯一的 `Content-Digest: sha-256=:BASE64:`。摘要覆盖实际上传的 HTTP 正文字节，Multipart 包括边界和分段头。客户端重试时沿用原键和原正文。 [RFC 9530 Content-Digest](https://www.rfc-editor.org/rfc/rfc9530.html#section-2)

网关在转发时增量计算 SHA-256，确认完整正文后才允许公开 202 和 Location。缺少或无效的摘要在出站前拒绝。完整正文摘要不一致时返回 400 `CONTENT_DIGEST_MISMATCH`。传输截断或中止时，上游丢弃未验证的上传。写入结果仍有不确定性时，客户端沿用原键查证。原始文件指纹包含内容摘要、媒体及已声明的公开请求元数据。网关通过流式读取限制缓存，文件存储和持久去重由上游完成。

## 提交、轮询与恢复

网关根据已声明的本地状态路径和受校验任务 ID 生成 Location，不转发上游任意 Location。未完成任务返回有界 Retry-After（1–300 秒），终态不提供继续轮询间隔。所有数据仍遵守平台 JSON 信封和字段白名单。

提交要求两侧显式幂等。上游将键和请求摘要绑定到开发者、应用及操作版本，同键同摘要稳定关联既有任务，同键不同摘要返回冲突。状态、结果和幂等键分别声明保留窗口。声明按键恢复时，状态保留期覆盖键恢复窗口。内联结果的窗口可短于状态窗口，结果过期后仍可读取成功状态。

504 `OUTCOME_UNKNOWN` 表示副作用可能已发生。支持按键恢复时，用同一应用和原幂等键查询 `requests/{key}/task`，无需任务 ID。未声明恢复路径时，由上游运营者人工核实。结果未知时网关不自动重放，客户端不要换键重发。

取消是明确的业务请求。关闭浏览器、超时、取消 HTTP 或断开 SSE 都只释放传输资源，不取消业务任务。重复取消必须稳定；取消响应丢失时先查询同一任务状态，再决定是否重发取消，不要求凭空生成幂等键。已成功或已失败任务是否可取消由声明的冲突响应表达。SSE 每次订阅从当前状态开始，首期不支持游标续传；断线后使用原任务 ID 重新查询或订阅。done 事件必须包含终态，progress 必须包含未完成状态。

## 配置、权限和发布

控制台先预览选中的操作，再原子创建草稿。REST 使用 `POST /v1/task-templates/plan` 和 `POST /v1/task-templates`（input + revision），MCP 使用 `plan_task_template`、`create_task_template`。三种入口复用同一服务，要求 `apis:write` 及对应分组、上游资源权限。摘要绑定完整定义、上游修订和编译器，内容变化后需重新预览。键或路由冲突时整体回滚。

创建草稿后须单独审核、发布和授权。开发者及应用各自按明确 API ID 授权。新增 submit 权限时须明确选择 status，声明按键恢复时还须选择 lookup。撤销依赖立即阻止新提交，仍获授权的状态查询继续可用。重新授权后，应用也须重新选择依赖。发布新增依赖时校验已获 submit 权限的开发者及应用。

同一任务组版本共享分组、基础路径、轮询及保留约定，并固定同一技术上游及上游修订。发布、Bundle 合并、回滚和快照加载验证完整候选。切换上游修订或其他共享设置时一起发布受影响成员。单成员实现变化可独立更新。

样例必须断言映射输入、公开结果以及任务 Location/Retry-After。测试证据、审核、发布和多实例加载使用现有变更集流程。Bundle 保存完整关联，门户目录与 OpenAPI 只列出调用者已授权的关系，不泄露未授权成员。门户调试支持幂等键、读取响应头和在任务操作之间带入 ID；发送取消仍需明确操作。

## 验证

```sh
SONAOPS_TASKS_ONLY=1 BROWSER=0 ./tests/acceptance.sh
SONAOPS_TASKS_ONLY=1 BROWSER=0 PROXY_TLS=1 ./tests/acceptance.sh
SONAOPS_TASKS_ONLY=1 SONAOPS_FILE_TASKS=1 BROWSER=0 ./tests/acceptance.sh
```

持久上游夹具覆盖同键并发、键冲突、首个响应丢失后查证、独立保留窗口、进程重启、取消、终态、PDF、跨主体隔离和权限撤销。数据库生命周期专项验证受限身份的原子创建和权限边界。

当前快照格式为 schema 10，配置包格式为 sonaops.io/v7。[Azure 异步请求应答模式](https://learn.microsoft.com/en-us/azure/architecture/patterns/asynchronous-request-reply) · [HTTP 202 语义](https://www.rfc-editor.org/rfc/rfc9110#section-15.3.3)

## 公开任务身份

status、cancel、每条进度事件以及包含可见 task_id 的结果必须与公开路径 ID 一致。lookup 使用原始请求键找到任务，返回上游分配的 task_id。运行、模拟、联调及发布证据共用身份校验。

完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。
