# M8–M10 交付与验证映射

本阶段补齐平台可观察性、表单和文件正文传输、上游持久异步任务模板。控制台、门户、管理 REST/MCP、公开 OpenAPI、配置包、候选证据和发布使用一致的执行模型。数据库保持单一空库基线；唯一快照 schema 7，唯一 ApiBundle sonaops.io/v4，无兼容读取和降级透传。

## 功能边界

| 里程碑 | 最终行为 | 说明 |
| --- | --- | --- |
| M8 | 三个服务私网指标 API，固定标签与依赖故障信号 | [指标](METRICS.md)，不部署外部监控、规则或通知 |
| M9 | 分方向声明 raw，原始表单/Multipart/文件字节，受控下载与端到端取消 | [正文传输](RAW_BODIES.md)，上游解析和存储 |
| M10 | 原子任务草稿、完整关联发布、202 与本地轮询地址、幂等恢复、取消、文件结果和可选 SSE | [异步任务](ASYNC_TASKS.md)，上游持久化业务 |

调用者仍按明确 API ID 获权，任务与文件不旁路对象归属、身份、上游认证或治理限制。断线不取消持久任务，转换或传输失败不会回退原始透传。

## 验收入口

| 层次 | 检查 |
| --- | --- |
| Go | go test -race ./...、go vet ./...；契约、流、中断、权限、响应头和任务终态 |
| 数据库 | tests/release-lifecycle.sh，四项强制真实 SQL 场景；新增受限任务模板的中途冲突回滚及权限交集 |
| 前端 | 15 项单元测试、全项目 typecheck/build；Go、Prettier、Ruff 格式 |
| 指标 | `./tests/acceptance.sh metrics`，真实请求、内部路由、PostgreSQL/Redis 故障及恢复 |
| 正文 | `./tests/acceptance.sh raw`，表单、Multipart、二进制、JSON/raw/SSE 混合、错误、大小、取消和敏感头 |
| 任务 | `./tests/acceptance.sh tasks`，REST/MCP Scope 和资源权、原子创建、样例审核、完整关联、持久化重启、幂等丢失恢复、终态与跨开发者/应用拒绝 |
| Chromium | `./tests/acceptance.sh raw --browser` 的文件编辑/上传/下载；`./tests/acceptance.sh tasks --browser` 的模板、门户幂等提交、轮询导航及 PDF 下载 |
| 完整部署 | 常规 HTTP、外层 TLS、JSON/SSE、容量、依赖故障、发布收敛、数据备份恢复、管理 REST/MCP 和原浏览器流程 |

运行命令见 [测试与验收](VERIFICATION.md)。日志和临时账号位于 Git 排除的 .local，成功验收清理临时部署；项目不包含外部监控栈。既有用户预览不作为空库验收数据源。

## 运行一致性优化里程碑

七项静态评审修正收敛为同一执行模型，包含 JSON 下游写出失败的延后健康观察。设计、实现边界和 R01–R14 回归见 [定稿](RUNTIME_CONSISTENCY.md)。继续直接维护唯一空库基线，不增加兼容读取或数据迁移补丁。

R15–R25 补齐类型化终止原因、写入确定性、连续传输准入和多行媒体协商。审计、指标和控制台共用执行结果。性能对照及退出复验沿用原阈值。验收记录见 [最终设计和回归](RUNTIME_CONSISTENCY.md) 与 [容量记录](CAPACITY.md)。
