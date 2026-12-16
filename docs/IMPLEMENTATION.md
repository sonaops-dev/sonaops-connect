# 首期交付与验收映射

首期范围为非商业 HTTP/JSON 与 SSE 网关。采用一份空库基线和严格契约，工作草稿、不可变修订、样例证据、审核、变更集和活动快照分开管理。设计与开发计划位于项目本地 `.docs/ARCHITECTURE.md`、`.docs/DEVELOPMENT_PLAN.md`，运行文档位于 `docs/`。

2026-12-16，M1–M6 首期交付完成。完整 HTTP、HTTPS、Chromium、双 Gateway、空库生命周期、最小部署、外置数据源及跨环境 Bundle 验收均以退出码 0 通过，Go race、vet、sqlc 可复现生成、前端 9 项单元测试、类型检查与构建通过。测试入口由 CI 固化。

## 里程碑交付

| 里程碑 | 实现入口 |
|---|---|
| M1 契约与数据 | `internal/contract`、`db/migrations/00001_platform.sql`、`db/queries`、生成的 store |
| M2 转换与编译 | 请求绑定、响应白名单、类型化 CEL、逐事件映射与累计预算、隔离纯函数接口边界 |
| M3 修订与发布 | `api_changes`、`candidate_review`、`test_evidence`、`rollback_plan`、`release_deployment`，三种管理入口共享权限 |
| M4 数据面与 SSE | `internal/gateway`，四层治理、持久化幂等语义、租约、撤权、代理与有界排空 |
| M5 控制台与门户 | 四步创建、复制、导入、可视化映射、CEL、目标明确的联调、断言审核、选择发布、受限运营账号和流式调试 |
| M6 验收与运维 | 空库、真实 HTTPS、Chromium、故障注入、多实例、备份恢复、跨环境 Bundle、混合负载及运行手册 |

## 验收与自动化入口

| 场景 | 证据入口 |
|---|---|
| A01 空库与冷启动 | `tests/minimal-deploy.sh`、`tests/acceptance.sh`、`tests/release-lifecycle.sh` |
| A02 严格格式与路由 | contract 单元测试、管理 Schema 测试、SQL 不变量 |
| A03–A04 转换与预算 | expression、evaluation_budget、public_validation 和 public_output 测试，真实请求映射与业务错误夹具 |
| A05–A08 草稿、选择发布、过期、回滚 | `TestSelectedReleaseLifecycle`、候选审核测试、`snapshot_acceptance.py`、普通及 Bundle 集成 |
| A09 增量可见 | 61 秒 POST 有限流须先得到客户端首事件确认，91 秒静默 GET 订阅，控制台和门户 Chromium 流式调试 |
| A10–A11 事件边界与错误 | SSE 解析/预算/握手单元测试，真实未知事件和截断流，无原始响应回退 |
| A12 取消与资源回收 | 真实 TCP 慢读写截止测试、60 秒真实令牌到期、撤权推送与周期复核、Redis 故障、`drain_acceptance.py` |
| A13 并发、异常进程与快照切换 | Redis 租约、旧新代次并存、寿命排空、SIGKILL 后租约到期恢复，流式指标断言 |
| A14 创建与复制导入 | `web/browser-acceptance.mjs`、字段匹配及编辑器前端单元测试 |
| A15 联调目标 | `authz_target_acceptance.py` 实际访问不同上游，核对已发布修订与草稿摘要、隔离证据，Chromium 切换与重绑定 |
| A16 授权文档与调试 | 目录/OpenAPI/门户隔离，真实 JSON/SSE 调用与浏览器调试 |
| A17 分组变化不扩权 | `authz_target_acceptance.py` 和浏览器联合筛选、多选、分组新增与移动验证 |
| A18 对象、事件、游标 | `tenant_acceptance.py` 使用上游签名身份校验跨主体与跨应用访问 |
| A19 共享上游独立发布 | 数据库生命周期与实际 R1/R2 两目标并存，密钥轮换和紧急停用同时约束两条路由 |
| A20 多实例收敛 | `multi_gateway_acceptance.py` 两个实际 Gateway 进程、暂停后部分失败及恢复，失效快照实际就绪撤回与 30 秒自拒绝 |
| A21 结果未知与业务幂等 | `idempotency_acceptance.py` 在上游 SQLite 提交后丢响应，验证持久去重、摘要冲突和有界重试 |
| A22 静默订阅 | 91 秒上游保活后才发业务事件，有限流首事件期限另行验证 |
| A23 依赖故障 | `dependency_acceptance.py` 停止并恢复 Auth、PostgreSQL、Redis，验证调用、已有流及配置写入 |
| A24 策略及重试预算 | governance、idempotency 单元测试、有效策略来源 UI 与真实故障夹具 |
| A25 三种管理入口权限 | 真实受限运营会话及 REST/MCP 客户端、跨资源批量整批拒绝、无部分写入、禁止自授权、密码和 Scope 撤销会话 |

普通 `go test` 会跳过需要专用数据库的集成测试。`tests/release-lifecycle.sh` 创建隔离空库，执行生命周期与运营账号 SQL 检查，强制四项数据库集成用例全部运行且无跳过。不能用普通单元测试的成功替代该入口。

## 复现命令

```sh
go test -race ./...
go vet ./...
sqlc generate
pnpm test:web-unit
pnpm typecheck
pnpm build
./tests/release-lifecycle.sh
./tests/minimal-deploy.sh
BROWSER=0 ./tests/acceptance.sh
BROWSER=0 ./tests/tls-smoke.sh
BROWSER=1 ./tests/acceptance.sh
SONAOPS_MULTI_GATEWAY_ONLY=1 BROWSER=0 PROXY_TLS=1 ./tests/acceptance.sh
./tests/bundle-transfer.sh
./tests/external-data.sh
```

短时容量目标、环境与测量结果见 [CAPACITY.md](CAPACITY.md)。这些数据用于回归与首轮部署预算，生产最大容量需在目标硬件与真实流量分布下测量。现场证书、网络与上游业务对象授权仍须按部署环境验收。文件、表单、NDJSON、异步任务、Webhook、WebSocket 及隔离 JavaScript 按开发计划的实际需求条件独立立项。

外部 OpenID Foundation 正式认证、生产现场证书和网络验收、长期稳态与生产极限容量测试未在本机执行。它们在相应目标环境开展，不能由本机短时结果替代。
