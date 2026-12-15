# 从上游接口到对外发布

平台运营人员按以下顺序完成首次开放。开始前先完成[平台初始化](DEPLOYMENT.md)和[上游系统接入](UPSTREAM.md)。示例使用通用协议回显，部署目标名为 `fixture`。在实际部署中替换为已登记的目标和业务契约。

```mermaid
sequenceDiagram
    participant U as 上游负责人
    participant O as 平台运营
    participant G as 网关
    participant D as 下游开发者
    U->>O: 确认目标、字段、权限和错误样本
    O->>G: 注册上游，保存草稿并发布完整快照
    O->>D: 发送门户地址和一次性邀请
    D->>O: 创建应用，申请目标 API
    O->>D: 审批应用与 API 的授权关系
    D->>G: 携带应用令牌调用
    G->>U: 映射参数并签发上游身份
    U-->>G: 返回 HTTP 状态和 JSON
    G-->>D: 返回公开字段和请求 ID
```

## 1. 在运营后台建立 API 草稿

1. 「Upstreams → Register upstream」填写上游名称 `Fixture`，选择部署目标 `fixture`。列表为空时请部署人员核对目标是否已加载。已注册的上游可以供多个接口使用。
2. 「API groups → New group」创建 `Protocol`。分组方便开发者查找接口，授权粒度为单个 API。
3. 「APIs → New API」按下表填写，并在接口说明中写明用途、参数边界、调用限制和错误处理。

| 项目 | 示例 |
| --- | --- |
| API 名称、所属分组 | `Protocol Echo`、`Protocol` |
| 公开方法、公开路径 | `POST`、`/openapi/v1/protocol/{type}` |
| 上游、上游方法、上游路径 | `Fixture`、`POST`、`/protocol/{segment}` |
| 超时 | 3000 毫秒，可填 100 至 10000 |
| 每应用限流 | 100 次/分钟，可填 1 至 60000，按应用与 API 分别计数 |

公开路径以 `/openapi/` 开头。支持 GET、POST、PUT、PATCH、DELETE。查询参数在字段映射中单独配置。仅改变占位符名称仍然属于同一个路由模板。

### 请求字段映射

点击「Add request field」，逐行填写。

| 来源 | 目标 | 类型 | 必填 |
| --- | --- | --- | --- |
| `path.type` | `path.segment` | `string` | 是 |
| `query.in` | `query.out` | `string` | 是 |
| `body.input` | `body.value` | `integer` | 是 |

网关将公开请求 `POST /openapi/v1/protocol/plain?in=protocol` 和 `{"input":12}` 转成上游请求 `POST /protocol/plain?out=protocol` 和 `{"value":12}`。

- 每个上游路径变量必须有必填映射。映射过的同名查询参数只能出现一次。
- 路径和查询字符串可按类型转换。JSON 体中的整数请传 `12`，字符串 `"12"` 会触发类型错误。
- 嵌套对象用点路径，如 `body.meta.tag`。对象和数组仅支持请求体到请求体的整体映射。目标路径需唯一，避免同时写入 `body.meta` 和 `body.meta.tag`。

### 响应字段白名单

「Add response field」的来源从上游 JSON 根对象开始，公开字段相对于响应中的 `data`。

| 来源 | 公开字段 |
| --- | --- |
| `result.type` | `type` |
| `result.value` | `value` |
| `result.query` | `query` |

只选择允许公开的叶子字段。选择整个对象或数组会连同其内部字段一起公开。上游缺失的字段会被略过，白名单为空时成功响应的 `data` 为 `{}`。配置映射时要求上游返回 JSON 对象。204 和 205 转换为 200 和空对象。

### 错误映射

点击「Add error mapping」，按上游 HTTP 状态配置公开错误。请求、响应和错误映射各最多 64 条。

| 上游状态 | 公开状态 | 错误码 | 消息 |
| --- | --- | --- | --- |
| 409 | 422 | `FIXTURE_CONFLICT` | `Conflict` |

未匹配规则的上游非 2xx 响应统一返回 502 和 `UPSTREAM_ERROR`。保存草稿后，核对路径、映射和状态。写入操作的副作用与重试约束应写进接口说明。

### 已有 OpenAPI 文档时

从「APIs → Import OpenAPI」选择分组、上游，导入 OpenAPI 3.x JSON 或 YAML。使用文档内部引用，文件最多 512 KiB，每次最多 100 个操作。选择手工创建或导入其中一条路径，避免重复创建同一方法和路径。

导入会生成草稿。通常会为原路径补上 `/openapi` 前缀，上游路径采用原路径。检查路径版本、参数位置、请求体、成功响应字段、错误规则和限流。尤其要逐个审阅自动生成的公开字段，删除内部信息，再发布。

## 2. 发布并检查生效范围

**一次发布会收录全平台所有已启用且上游已启用的 API 草稿。** 编辑现有接口后，列表中的「Published」表示该 API ID 存在于活动版本，仍需确认最新编辑已发布。发布前与其他运营人员核对待发布的变更。

1. 记录当前版本号，检查是否有其他未完成的启用草稿。新草稿暂缓开放时可先停用。停用已有线上 API 会立即影响授权检查。
2. 「Publish release → Publish release」填写说明，如 `首次开放 Protocol Echo`。单个版本最多 2000 个接口。发布冲突时检查同方法同模板路由和未登记目标。
3. 确认当前版本和路由数量。网关收到通知后更新，每 3 秒也会轮询。网关加载失败时会保留此前已加载的快照。
4. 用门户账号在「API documentation」查看方法、路径和字段，下载 OpenAPI。再实际调用一次，确认网关使用了这一版。运维可从 Gateway 内部的 `/metrics` 核对 `sonaops_gateway_release_version` 与 `sonaops_gateway_release_load_failures_total`。

## 3. 邀请下游并批准应用

1. 运营后台「Developers → Invite developer」，填写个人或组织名称、邮箱、类型。通过可信渠道交付一次性邀请令牌，有效期 24 小时。过期或遗失时对待激活账号选择「Invite again」。
2. 交付门户地址、API 基地址、公开路径与方法、参数和错误示例、限额、支持渠道，以及[下游接入指南](DEVELOPER.md)。确认调用方的实际出口 IP。测试与生产各自邀请、申请及签发凭证。
3. 开发者在门户创建应用后，从「API documentation」选择接口申请权限。运营后台「Access requests」核对应用、目标 API 和用途，选择「Grant」或「Reject」，记录原因。也可通过「Grant access」为指定应用授予接口权限。
4. 开发者在「Access history」确认「Granted」。开发者自己生成并保管 AppSecret。运营人员排查问题只需要应用 ID、请求 ID 和时间等信息。

## 4. 首次联调验收

在独立测试部署中按[下游调用示例](DEVELOPER.md)操作。示例的冲突路径是测试服务约定，实际系统按上游约定准备测试数据。

| 验证动作 | 预期结果 |
| --- | --- |
| 使用有效但未获接口授权的应用令牌 | HTTP 403，`ACCESS_DENIED` |
| 授权后调用 `plain`，传数字 12 | HTTP 200，`data` 仅有 type、value、query，上游私有字段未暴露 |
| 去掉 `input` 或改为字符串 | HTTP 400，分别为 `MISSING_FIELD` 和 `INVALID_FIELD` |
| 将路径变量改成 `conflict` | 上游 409 经映射得到 HTTP 422 和 `FIXTURE_CONFLICT` |
| 通过「Request logs」核对请求 | 匹配响应中的 `request_id`、状态、应用和耗时。日志异步写入 |
| 撤销权限后使用原有效令牌重试 | 新请求返回 403。需要继续联调时再授权 |

仓库内可运行 `./tests/acceptance.sh` 自动演练这条链路。脚本使用独立临时栈并在结束时清理，测试额外映射了应用和开发者 ID 以检查身份传递。完整步骤见[测试与验收](VERIFICATION.md)。

## 5. 变更、回滚和下线

| 需求 | 操作与复核 |
| --- | --- |
| 兼容性调整 | 编辑草稿，保存并发布。用已有应用核对参数及响应 |
| 不兼容变更 | 新建独立 API，例如路径使用 `/openapi/v2/`。逐个授权，迁移调用方后下线旧接口 |
| 发布异常 | 「Publish release → Roll back to this release」，核对受影响的全部路由。回滚切换整份快照，当前草稿保持原样，再次发布前修正草稿 |
| 撤销单个应用的访问 | 「Access requests → Revoke」，用原令牌验证 403，检查「Audit log」。快照回滚不会恢复已撤销权限 |
| 暂停 API 或上游 | 在对应列表停用，活动路由的新授权检查会拒绝访问。停用上游影响所有关联接口 |
| 正式下线 | 通知调用方及替代版本，核对近期流量，撤销相关授权，停用并发布。确认门户已移除、旧路径返回 404 后再安排清理上游 |
