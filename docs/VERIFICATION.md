# 测试与验收

## 静态检查

```sh
go test -race ./...
go vet ./...
sqlc generate
go generate ./internal/contract
pnpm install --frozen-lockfile
./scripts/generate-management-api.sh
pnpm typecheck
pnpm build
./scripts/compose.sh -p sonaops-compose-model --env-file .env.example config --quiet
./scripts/compose.sh -p sonaops-compose-model remove-networks
```

前端 CI 执行冻结锁安装、类型检查和生产构建。发布类型、API 发布状态、测试证据状态及发布阻塞原因以 Go 契约为准。修改后执行 `go generate ./internal/contract`，提交生成的 `web/shared/src/managementContracts.generated.ts`，同时更新界面文案映射。CI 检查生成文件的差异及文案覆盖。仓库自有文件禁止新增或生成 `.mjs`，CI 检查 Git 跟踪的文件。界面改动按前端体验文档进行手动验证。[前端体验与验证](FRONTEND_UX.md)

控制台的 API 目录、服务保存与探测、发布列表、性能对照及提交使用 Server 管理 OpenAPI 生成的操作类型。修改这些操作后执行 `./scripts/generate-management-api.sh`，提交生成的 `web/shared/src/managementAPI.generated.ts`。脚本按实际接入的路径和方法导出规范，使用 YAML 锁文件固定的生成器。CI 检查生成结果，并通过 TypeScript 验证错误方法、路径参数、查询和请求体会被拒绝。

## 可重复运行的 Compose 验收

GitHub Actions 和本地专项都使用 `./tests/acceptance.sh <场景> [选项]`。运行 `./tests/acceptance.sh --help` 查看场景及选项。

使用独立的本地配置、端口、网络和命名卷。协议验收会演练 PostgreSQL 文件备份并向第二组独立卷恢复。TLS 验收用独立代理测试四个 HTTPS 域名、OAuth、MCP、OIDC 回调、安全 Cookie 和真实客户端 IP 白名单。配置包验收依次启动两套空库部署，在源部署导出并编辑原生 JSON，在目标部署验证预览、按范围发布、网关实际调用与回滚。外置数据源验收将应用和数据分别运行在两个 Compose 项目中。

```sh
./tests/release-lifecycle.sh
./tests/minimal-deploy.sh
./tests/acceptance.sh core
./tests/acceptance.sh tls-smoke
./tests/acceptance.sh multi-gateway --tls
./tests/acceptance.sh bundle-transfer
./tests/external-data.sh
```

sqlc 查询生成后必须与已提交结果一致。生命周期测试创建独立空库，先检查 SQL 不变量，再强制执行四项真实数据库场景，无跳过才通过。候选断言覆盖缺失样例、错误预期、失败用例、过期审核及审核后证据变化。SSE 验收验证 61 秒增量输出、91 秒静默订阅、取消、并发额度、授权推送与依赖故障恢复。纯 JSON 和混合负载的本机容量记录见 [容量验收](CAPACITY.md)。

CI 定义见 `.github/workflows/verify.yml`。OpenID Foundation 一致性认证和目标规模的压力测试留待正式上线验收。

### 网关重构验收记录

2026-12-19 在 macOS arm64、本机 Docker Linux arm64 上使用独立源码归档及一次性验收数据库。各轮使用独立 Compose 项目。

| 源码提交 | 命令 | 结果 |
| --- | --- | --- |
| `eb58317` | `go test -race ./internal/gateway ./internal/contract` | 通过。挂起候选构建时旧版路由继续响应，更早的候选完成后无法替换已安装的新一代。路由冲突、路径参数解码与入站命名空间有独立回归。 |
| `eb58317` | `go test ./internal/contract -run '^$' -bench '^BenchmarkRouteIndexMatch$' -benchmem -benchtime=120ms` | 参数路由末项命中在 10、100、1,000、5,000 条时分别约为 168、179、197、219 ns/op，均为 384 B/op。此处仅测路径查找。 |
| `7af5578` | `./tests/acceptance.sh dependency --tls` | 通过。核对首个拒绝前后的额度计数、Auth 与 PostgreSQL 故障处理、Redis 故障时的 `RATE_LIMIT_UNAVAILABLE` 及恢复。Docker 在清理时报告孤立的入口网络端点，验收容器及卷已移除。 |
| `7af5578` | `./tests/acceptance.sh multi-gateway --tls` | 通过。断开数据网络的实例在 34.310 秒后拒绝新业务请求。验证在途流持有原快照、实例恢复及其他副本持续接流。 |
| `6d61f36` | `./tests/release-lifecycle.sh` | 四项数据库集成场景全部通过。该提交首次执行任务 TLS 验收时，旧测试夹具仍按数组读取 API 列表，场景在任务检查前停止。分页夹具在 `87f0889` 更新。 |
| `f4a6824` | `./tests/acceptance.sh tasks --tls --file-tasks` | 通过。撤销任务查询权限后，提交与查询返回各自的授权错误。验证持久幂等、未知结果恢复、文件任务和传输。 |
| `f4a6824` | `./tests/acceptance.sh raw --tls` | 通过。涵盖首字节租约、上传和下载字节上限、取消、统一审计终态。36 个混合 JSON、Raw 与 SSE 请求在并发 6 时零错误。 |

## 部署验收

使用独立 Compose 项目和配置目录，并确保目标端口可用。内网由 Docker 地址池分配。开始前确认 PostgreSQL 和 Redis 卷属于当前验收项目。

1. 检查 Compose 只将 Edge 入口发布到回环地址。确认容器内 Edge `28409` 和 Go `28410` 探针正常，以及 Gateway 能通过 `auth:28410` 获取 JWKS。随后检查迁移退出码、服务健康、运营后台、开发者门户、OIDC 元数据和 JWKS，以及未匹配请求的 JSON 404。
2. 从配置目录的 `secrets/admin_password` 读取管理员初始密码并直接登录运营后台。开通开发者账号并选择 API。开发者在门户验证一次临时密码，设置至少 8 个字符的新密码后进入门户。
3. 从后台登记并测试使用私网和自定义端口的 HTTP/JSON 夹具。先留空 CIDR，再测试收窄范围。保存后使用一次性签发的密钥，启用后发布服务。创建分组和带字段映射的 API，发布后检查门户目录与 OpenAPI 文档。
4. 开发者为应用勾选已分配的 API，对比两个应用的可用范围。使用 AppKey/AppSecret 换取 Bearer，检查调用成功、映射、响应字段白名单、服务收到的签名应用身份和异步调用日志。
5. 更换服务地址及签名密钥，核对容器没有重建，未发布的 API 草稿还未生效。验证网关拒绝越界连接。停止管理服务后重新创建 Edge 和网关，验证已发布 API 和应用令牌签发仍可用。恢复管理服务，撤销权限并用原 JWT 重试，确认即时拒绝。回滚发布配置并确认权限维持撤销。
6. 核对 Edge、网关审计、服务、响应头和 JSON 的请求 ID，验证入口覆盖外部提交的 ID。检查 Edge 404、413、502、504。
7. 停止并启动 Compose 服务，检查账号、权限、发布记录、服务配置和密钥是否保留。模拟漏发 Redis 通知、快照版本未知及摘要损坏，观察网关状态、持续服务和恢复。保持持久卷进行后续核验。

部署验收时，手动检查运营后台和门户的真实账号、表单、导航和空状态。生产交付还需要验证现场 DNS、证书、可信网络、服务签名校验及物理隔离。只有实际验证的环境和拓扑能计入验收。

账号验收覆盖空授权账号、邮箱冲突整体回滚、初始密码过期及并发改密、重置和会话撤销、跨主体访问、门户文档和在线调试、应用范围隔离、撤权的级联效果和运行中令牌的实时拒绝。重新授权需重新勾选应用 API。

运营配置验收检查越界值拒绝、名称和支持邮箱更新、浏览器会话与应用令牌新旧有效期、API 默认值继承，以及配置摘要损坏时保留可用版本。

结构化契约验收覆盖公开 `/api` 路由、旧路径和相邻前缀返回 404、未知请求字段及伪造上下文、默认值和零值、数组逐项白名单、HTTP 200 中的业务错误、服务字段漂移、门户 OpenAPI 与目录隔离，以及运营模拟和真实调用的响应一致性。

## M7 专项与代码格式

常规 HTTP 和 TLS 验收包含真实六模式认证、OAuth、mTLS 和 Schema JSON/SSE。跨部署专项验证嵌套闭包、目标本地凭证、导入后实际调用与重复导入。

```sh
./tests/acceptance.sh service-auth
./tests/acceptance.sh schema
./tests/acceptance.sh bundle-transfer
```

Go 使用 gofmt。前端格式配置为 .prettierrc.json，Python 配置为 ruff.toml。修改文件后使用固定版本格式化并检查，保持代码、模板和 SQL 的分行结构。

```sh
gofmt -w path/to/file.go
pnpm dlx prettier@3.6.2 --write path/to/file.vue
pnpm dlx prettier@3.6.2 --check path/to/file.vue
uvx --from ruff==0.17.7 ruff format path/to/file.py
uvx --from ruff==0.17.7 ruff format --check path/to/file.py
```

M7 验收映射见 [交付说明](M7_IMPLEMENTATION.md)。本机日志保存在 .local 下，不包含在 Git 提交中。

## M9 正文传输

[正文传输说明](RAW_BODIES.md) 记录格式、边界和 HTTP/TLS 专项命令。私网指标专项使用 `./tests/acceptance.sh metrics`。项目不部署外部监控组件。

## M10 异步任务

[异步任务模板](ASYNC_TASKS.md) 记录持久化责任和协议。专项入口：

```sh
./tests/acceptance.sh tasks
./tests/acceptance.sh tasks --tls
```

重启场景先断开 SSE，再重启服务测试服务，查询和重复取消同一任务。该场景使用收到取消请求才结束的测试任务，避免容器重启耗时影响断言。

任务专项覆盖 REST/MCP 权限、原子创建、完整关系、不可绕过的测试审核、持久化及文件结果。受限资源创建的整体回滚与不扩权包含于四项强制 SQL 生命周期场景。

M8–M10 的实现和验收映射见 [阶段交付](M8_M10_IMPLEMENTATION.md)。

## 消费者契约和结构化流专项

以下专项使用独立 Compose 测试栈。TLS 专项使用临时证书验证协议调用。

```sh
./tests/acceptance.sh cursor
./tests/acceptance.sh ndjson
./tests/acceptance.sh ndjson --tls
./tests/acceptance.sh tasks --tls --file-tasks
./tests/acceptance.sh mock
```

[消费者契约与联调](CONSUMER_CONTRACTS.md)

## M17 用例库验收

- `./tests/release-lifecycle.sh` 在独立数据库中验证同一代次的并发修改只成功一次、修订变更使旧证据失效、过时代次不能归档、归档后列表不再返回该键。
- `./tests/acceptance.sh mock` 使用 MCP 客户端保存、读取和归档用例，并验证候选样例与 Mock 的绑定及公开入口隔离。
- 手工联调时，在发布预览中保存一个成功用例和一个输入拒绝用例。重新打开预览，加载用例库并运行全部用例。修改一个期望字段，确认失败路径与修改一致，按原键修正后重跑。另开窗口更新同一个用例，确认旧窗口无法覆盖新修订或凭旧证据提交。

## M18 共享服务回归验收

- `./tests/release-lifecycle.sh` 在三条已发布引用上检查正常、联调漂移和未覆盖三种结果。再扩展到 100 个引用，检查分页、并发去重、租约恢复、取消在途请求、迟到写回和重复提交。真实联调分支使用本地 HTTP 测试服务替代 Gateway。
- `./tests/acceptance.sh core` 在实际服务中切换共享服务。两个已发布 API 均无用例时应用应返回 409。保存本地用例、重新预览并完成回归后，两条路由一起切换，待发布草稿不进入活动快照。
- 手工打开服务应用预览，运行离线回归，核对每条用例的真实目标仍为未验证。在隔离的测试部署显式验证一条已允许的只读用例，模拟公开字段漂移，确认保留离线结论、标出差异路径并禁用应用。再次验证通过后才能应用。生产环境不设置真实联调清单。

## M23 故障与负载验收

1. 使用指定提交的独立源码归档和空数据库。记录主机与镜像，按[固定条件](CAPACITY.md#m23-固定实验条件)依次执行 `runtime-comparison --tls`、`staircase --tls`、`soak --tls`。使用 `./tests/acceptance.sh` 运行每个场景，分别保存退出状态和输出。单独执行 `capacity`、`capacity --tls`，不与故障轮混用。
2. `dependency` 分别停止 Auth、PostgreSQL 和 Redis。记录从发出停机指令到观察拒绝、从请求重启到应用调用成功的时间，包括编排和检查开销。单独核对回归批次被拒绝、旧预览不能提交、撤权后原令牌不可用以及重新选择授权后的恢复。
3. `multi-gateway --tls` 从两个独立进程分别探测公开结果和控制状态。验证暂停、单实例数据网络断开、旧快照停止接收流量、健康实例服务、在途 SSE 保持原发布版本、重启与摘要收敛。历史失败记录不能被当前健康状态覆盖。
4. `drain` 分开验证优雅退出和进程被杀后的租约过期。另跑 `idempotency` 检查不确定写入与恢复。故障仅作用于脚本创建的临时项目。原始日志置于 `.local/`，勿提交令牌或配置目录。

## M22 门户 WebSocket 调试验收

- `go test -race ./internal/gateway -run 'TestDebug|TestWebSocket'` 检查首帧字段、路径和来源约束、通道绑定、待认证额度、令牌到期、停机与双向转发退出。
- `./tests/acceptance.sh websocket` 对照公开 WS 行为与 HTTP 门户拒绝。加 `--tls` 后还要验证门户 WSS 的会话、来源、首帧超时与大小、错配令牌、双向投影、超限关闭和退出登录。通过夹具计数、Redis 并发租约、审计与容器日志核对副作用。另跑 `tls-smoke` 和 `drain`。
- 本轮浏览器手检使用真实调试组件和模拟传输。核对中英文、等待和发送积压期间禁发、积压解除后恢复、切换 API 和清除令牌后忽略旧回调、缺失令牌与无效 JSON 的错误焦点、键盘发送、方向、时间、关闭码和 390 像素布局。真实 WSS 由隔离 Compose 客户端验证。仍需在有浏览器信任证书的环境中完成端到端联调。

## M21 请求计时验收

- `go test -race ./...` 验证阶段零值、累计边界、迟到回调、真实延迟和连接复用、不可重放写、可重试请求的第二次尝试、慢读超时和队列溢出。`./tests/release-lifecycle.sh` 检查空库约束、受限日志及门户隔离。
- `./tests/acceptance.sh metrics` 检查私网直方图、鉴权失败、审计落库和依赖中断。`raw --tls` 核对相同请求的管理端与门户可见性。`sse` 验证切换版本、撤权和首事件后失败。`ndjson` 核对 200 后的中断。`websocket --tls` 核对 101、下行消息和撤权。`inbound-webhook` 核对验签与应用授权缺省。`idempotency` 验证写请求保护。
- 手工打开控制台日志详情，核对未观测值、0 微秒、传输失败、退避和复用连接，Esc 关闭后焦点返回原行。门户按相同请求 ID 搜索时没有内部时间线。
- 用相同的 `BenchmarkRejectedGatewayCall` 在基线和当前代码上交替运行，命令为 `go test ./internal/gateway -run '^$' -bench BenchmarkRejectedGatewayCall -benchmem -cpu 1`。该基准仅覆盖未携带令牌的 JSON 请求、401 写回和审计入队，不含数据库与真实网络。

本轮在独立临时部署通过上述七组专项及 `authz`、`tenant`、`tasks`。SSE 首轮撤权断言沿用了配额修改前的旧版本，改为在连接前读取实际版本后全组通过。HTTP 固定混合负载为 20 条流、100 次 JSON 调用、JSON 并发 10，错误数 0，JSON P95 为 682.55 ms，首事件 P95 为 130.24 ms。浏览器使用模拟接口核对展示及焦点，未跑全量 `core`。

验收容器退出后，在 Apple M5 上对 `e840021` 源码归档和 M21 使用相同的 401 基准交替执行五轮，每轮 1 秒、单 CPU。中位数从 1,769 ns/op 增至 2,066 ns/op，分配从 1,744 B/op 增至 1,784 B/op，分配次数从 23 增至 26。该差值仅反映这条短路径的开销，不能外推生产吞吐变化。

## M20 版本迁移验收

- `go test ./internal/server -run TestMigrationWindow` 覆盖默认窗口、上限、游标与 API 绑定和发布版本变化。
- `./tests/release-lifecycle.sh` 中的 `TestRestrictedOperationalViews` 从独立 PostgreSQL 读取两版快照，验证五种观测、同时间终态、101 失败、撤权历史、无替代版本、UTC 边界、单行分页和翻页撤权。覆盖运营账号、外部运营身份、管理客户端及 REST 和 MCP，检查未知导出和总数参数被拒绝。
- 控制台手工检查已发布 API 的迁移影响抽屉。核对双版本授权、调用与成功时间、未分配开发者、正反向分页。版本变化后应提示刷新，权限失效后不应显示旧记录。
- 在临时 PostgreSQL 18 库对 1,000 个应用、10 个 API、20 万条合成审计记录执行 7 天窗口的 `EXPLAIN (ANALYZE, BUFFERS)`。一次 51 行查询约 9 ms，命中 `api_calls_time` 与 `app_calls_time`。保留现有基线。此记录仅用于查询计划检查，不代表并发容量。

## M19 离线 Bundle 验收

- `./tests/release-lifecycle.sh` 的双库场景分别从两个已发布快照导出文件，调用清单接口，验证无目标绑定时仍能比较、同包重复检查结果一致、服务标识差异与业务字段分离，目标变更集、草稿代次、API 数量与活动版本保持不变。
- Node.js 22.18 或更高版本运行 `node --test tests/bundle_manifest.test.ts`，对纯清单比较函数核对两侧独有、字段变化、服务标识差异、Schema 依赖定位与无变化。此检查不启动浏览器。
- `go test -race ./internal/server -run 'TestPortableManifestIsolation|TestCheckExpressionType|TestPreviewAPIMapsWithoutPersistenceOrGateway'` 核对便携字段摘要、隐私边界、CEL 类型与未知别名诊断以及无服务映射预览。

- `./tests/acceptance.sh bundle-transfer` 在独立源端与目标端通过离线文件移交。核对嵌套 Schema、不同本地 UUID 与凭证、缺失绑定和另一条路径冲突同时出现、失败预览无写入、无变化重放、过期和回滚。
- `./tests/acceptance.sh authz` 验证控制台、REST、MCP 的受限主体。不可见分组下的 API 应标为未检查。分组可见而 API 无权时，不展示目标草稿及影响数量。
- `./tests/release-lifecycle.sh` 验证同名不同键、独立草稿保护、公开契约冲突、修改后还原导致旧代次失效和部分导入。单元测试验证 100 条上限、去重及稳定顺序。
- 手工选择有多个独立问题的配置包，确认界面停留在映射步骤且没有发布入口。修正映射后旧提示消失，重新预览后检查目标修订和 Schema 动作。

## M11–M16 同版验收记录

以下验证使用提交 `a16d863` 的独立源码归档、临时数据库和 Compose 部署。工具版本为 Go 1.27.5、Node 25.8.2、pnpm 10.33.0 和 Docker 29.1.3。日志保存在 `.local/m16-a16d863/`。

| 验收内容 | 结果 | 证据 |
| --- | --- | --- |
| Go race、vet、sqlc 生成一致性、空库 SQL 生命周期 | 通过。四个集成场景均执行 | `go-sql.log` |
| 前端安装、21 项单测、类型检查、生产构建 | 通过 | `web.log` |
| 完整 HTTP、TLS 和 Chromium | 通过 | `full-http.log`、`full-tls.log`、`chromium.log` |
| SSE 跨实例续传，跨作用域、过期和撤权 | 通过 | `cursor-http.log` |
| NDJSON 增量、终止记录、错误与截断 | TLS 协议和 HTTP Chromium 通过 | `ndjson-tls-protocol.log`、`ndjson-chromium-http.log` |
| 任务恢复、PDF 结果、文件摘要、去重 | TLS 协议和 HTTP Chromium 通过 | `tasks-file-tls.log`、`tasks-chromium-http.log` |
| 私有指标、Raw 媒体和字节传输 | 通过 | `metrics-http.log`、`raw-http.log` |
| 同栈容量、分段计时与进程退出 | 详见容量报告 | `paired-capacity-drain.log` |

TLS 和 Chromium 的联合 NDJSON 专项首次在浏览器解析临时域名时失败，记录保留在 `ndjson-tls.log`。随后使用同版源码分别执行 TLS 协议验收和 HTTP 浏览器验收。真实客户环境的证书与 DNS、生产峰值和长时持续负载留到目标环境验收。 [容量与退出记录](CAPACITY.md)

## D02–D04 协议验收

从实现提交 `6ae2bbe` 归档构建，使用一次性部署和受控接收目标。日志保存在 `.local/d02-d04-6ae2bbe/`。

| 内容 | 验收结果 | 证据 |
| --- | --- | --- |
| D02 WebSocket | WS 与 WSS 通过无效握手拒绝、双向投影、独立授权和实时撤权 | `ws.log`、`wss.log` |
| D03 Webhook 接收 | HTTP 与 TLS 验证了原始字节验签、并发去重、结果未知重试、跨进程接收记录、轮换和撤销 | `ingress-http-overlay.log`、`ingress-tls-overlay.log` |
| D04 可靠投递 | 空库 PostgreSQL、隔离 TLS 接收端、REST、MCP 资源授权、Chromium、审计及私有指标通过 | `delivery-sql.log`、`delivery-browser.log`、`delivery-mcp-overlay.log` |
| 项目检查 | Go race、vet、生成代码一致性、空库四项生命周期、21 项前端单测、类型检查和生产构建通过 | `go-sql.log`、`web.log` |
| 完整 HTTP 与 TLS 回归 | 两套部署均通过，涵盖授权撤销、依赖恢复、SSE、容量和优雅退出 | `full-http.log`、`full-tls.log` |

D03 首轮测试未采到并发处理窗口。复测保持生产源码，测试夹具改为仅限回环访问的显式暂停与释放。原始日志、夹具文件摘要和复测结果保留在同一目录。D04 的 MCP 复测替换了管理验收脚本，生产源码相同。

## M8–M10 运行一致性回归

R01–R14 覆盖同组共享服务、任务 ID 与证据、双向剩余额度、必填 chunked 正文、Accept、三态熔断、真实撤权/过期、截断及未知结果恢复。Raw 专项额外执行 36 次 JSON/raw/SSE 请求、并发 6，并断言公开审计中三种格式成功终态及应用预算失败的 ignored 服务观察。临时统计位于 `.local/runtime-mixed-http.json` 与 `.local/runtime-mixed-https.json`。

R15–R25 增加公开码冲突、CEL 预算、跨格式写入确定性、首字节并发准入、多行媒体协商、流中超限归因、受控 HTTP/TLS 对照和多轮优雅退出。

Gateway 停机验收通过服务夹具观察连接关闭，同时检查 Redis 租约和审计记录。夹具直接检测连接的 EOF，避免依赖后续心跳写入发现断开，保留停机后三秒的回收检查。

```sh
./tests/acceptance.sh runtime-comparison --tls
```

性能对照和多轮退出共用一组隔离服务。完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。

## 服务多节点调度与故障恢复

运行 `./tests/acceptance.sh node-pool`。在一次性 Compose 工程使用真实 Gateway、两个 HTTP 夹具和已发布的 POST 接口。每次更改均经连接探测、候选回归、应用和部署确认。用两个夹具记录的已验证请求 ID 核对 12 个请求按 2∶1 分配，且每个请求只到达一次。切换最少活动请求和主备角色后停止主节点，在没有业务请求的情况下等待私网指标显示接管，再验证新请求到达备用节点。重启后验证恢复主节点。最后停用主节点，将另一节点改为主节点并停止其服务，确认耗尽时返回 503、未访问停用节点、恢复后重新接收流量。

故障注入前校验当前临时项目与目标容器的 Compose 标签。此场景验证主动探测与切换，未模拟生产流量、跨机房网络或浏览器配置操作。

## 隔离恢复与异常退出

`./tests/acceptance.sh recovery` 创建独立临时项目、配置、数据库与业务夹具。先建立带签名的服务、API、授权、应用和凭证，并等待真实成功调用写入审计。再用 `pg_dump -Fc` 备份，向第二项目的全新数据库卷以单事务还原。源服务停止释放回环端口后，第二项目使用本轮生成的密钥和新的 Redis 卷启动。重新签发应用令牌，验证实际调用、服务签名、响应投影、活动发布及原请求审计。分别记录数据库还原与项目切换耗时。测试不读取现有预览的配置目录。只在临时项目清理测试产物。

`./tests/acceptance.sh drain` 覆盖正常退出和强制退出。强制退出后，等待遗留租约过期并重新接入，再检查测试应用租约、夹具活动流、网关活动请求和重启后审计丢弃均归零。崩溃前尚未写入的审计可能丢失，重启后的丢弃计数不包含该部分。

`da2522f` 上的 `./tests/acceptance.sh webhook-delivery` 通过，覆盖管理客户端授权前拒绝、授权后分页、OpenAPI 响应、限制目标失败聚合及重放后仅计算一条投递。另用 `./tests/webhook-delivery-integration.sh` 验证租约失效、临时失败、永久失败及人工重放成功后改计成功、延迟分位数与跨页一致性。Go 全仓 `go vet ./...`、`go test -count=1 -race ./...` 和 sqlc 重生成一致性检查通过。见本机 `.local/reliability-new/`。

## 网关运行治理与投递积压验收

本轮按提交隔离运行，日志保存在本机 `.local/runtime-governance/`。

- `468d121` 上执行 `./tests/acceptance.sh node-pool`，两真实服务按 2∶1 分配。无业务流量时停止主节点，部署详情出现探测摘除与备用接管，恢复后回到主节点。停用主节点并中断另一节点，详情分别显示停用与探测摘除。核对探测结果字段和历史条数。独立 `./tests/release-lifecycle.sh` 四场景通过，包含未获服务资源许可时不能读取部署详情。
- `7613d3d` 上执行 `./tests/acceptance.sh webhook-delivery`，验证授权、目标隔离、分页、重放、失败计数、OpenAPI、MCP 和私网指标。另用 `./tests/webhook-delivery-integration.sh` 验证持有租约、尚未到期的退避、待处理、失败超过 24 小时以及重放成功后移出积压。
- `2995d4b` 的独立客户端 HTTP 与 HTTPS 结果见[容量记录](CAPACITY.md#独立进程实测)。核对本轮四项 Compose 验收的容器、网络及数据卷均已清理。
- `898b3b3` 归档执行 `go vet ./...`、`go test -count=1 -race ./...`，并使用 sqlc v1.31.1 重新生成后比对，全部通过。单元测试覆盖时钟超前和过期快照、共享节点池排空去重、采样率 0、0.5、1、无效配置、满队列、TLS 接收端错误和停机刷新。未部署外部追踪系统。

## 候选覆盖、签名、接入与编辑器

- 使用 PostgreSQL 17 临时数据库执行 `TestSelectedReleaseLifecycle` 和 `TestCoverageScenarios`，双库执行 `TestPortableBundleAcrossDatabases`、`TestBundleCasesRejectTampering`，均启用 `-race`。包括篡改、未知密钥、强制验签环境中移除签名、错包及目标负例重跑。未声明参数的 API 在有合成拒绝用例时覆盖状态从未执行转为通过，仍需额外正例。
- `python3 tests/client_examples.py` 真实运行 Go、Java 21、.NET 10、Python、Node.js、cURL 的 SSE 与任务文件上传，前五种另运行 WebSocket，合计 17 组。只使用临时回环接收端和合成令牌，核对原始字节、摘要、幂等键及收发。未连接业务服务或测试长连接耐久性。
- Safari 临时页面挂载生产组件，通过两个独立数据库及 Server 处理器查看签名预览、执行两个拒绝用例、刷新矩阵并核对成功用例门槛。切换开发者已授权和未分配的应用，核对接入提示和 cURL 切换。展开请求映射路径、选择绑定、检查 CEL 并定位重复变量的第二次引用。身份上下文、平台发现信息和 Auth 凭证列表为测试夹具。未在浏览器中重新验证文件选择器、真实登录、发令牌和复杂响应投影路径。
- 全仓 `pnpm install --frozen-lockfile`、`pnpm typecheck`、`pnpm build` 通过，两个站点构建无大分块告警。

## JSON 请求和响应处理方式

分别执行 `./tests/acceptance.sh body-modes` 与 `./tests/acceptance.sh body-modes --tls`。每次使用一次性部署，先发布原有的映射接口，再通过控制台管理 API 创建九种请求和响应组合。逐候选核对服务与公开响应断言，统一发布并为测试应用授权。核对门户模式和真实 POST 返回，直接收发的 JSON 保留原始空白，映射路径使用重命名字段和公开响应结构。额外覆盖允许的 409、204 空响应、400 输入拒绝，以及写入已发出后响应不合约或未声明的 5xx 不泄露服务数据。

## 架构重构验收

- 独立源码归档 `c0e5e6b` 的 `./tests/acceptance.sh core` 通过。覆盖发布收敛、备份恢复、共享服务、ACL 和依赖故障。首轮在分页消费者夹具处中止，补齐后完整复跑通过。复跑的客户端基线 JSON、混合 JSON 和 SSE 首事件 P95 分别为 663.85、660.48、39.32 ms，零请求错误。
- 独立归档 `b31be7e` 的 `./tests/acceptance.sh tls-smoke` 通过。基线 JSON、混合 JSON 和 SSE 首事件 P95 分别为 13.71、11.31、24.12 ms，零请求错误。同批代码通过 `go vet ./...`、`go test -race -count=1 ./...`、冻结锁文件的 pnpm 安装、前端类型检查和构建，以及 sqlc 生成结果比对。精确基线重启与补齐分区新增回归在 `a7b5e74` 通过，四项数据库生命周期场景全部执行。
- 独立归档 `2b37604` 的 `./tests/external-data.sh` 通过，验证外置 PostgreSQL 与 Redis 及独立重启后的会话、凭据和发布。指标验收另外验证了调用日志写入失败时，开发者首次成功记录仍可持久化。浏览器核对范围见[前端验收](FRONTEND_UX.md)。
- 在 `a7b5e74` 上运行 `./tests/acceptance.sh runtime-comparison --tls`。三对交替轮次及直连对照均达到原容量门槛，七轮请求零错误。HTTP 和 HTTPS 的混合 JSON P95 轮次中位数分别为 9.33 和 12.74 ms。六轮优雅退出均通过，每轮核对三条在途流及退出后的服务流、租约和审计。实验使用同一隔离部署和固定负载，本轮没有重复 30 分钟长稳。

### 2026-12-20 同版验收

从 `main` 的 `45e48e8` 创建独立源码归档，使用本机临时数据库、独立 Compose 项目和合成流量。原始日志位于 `.local/round2.Fa4XDP/45*/*.log`。

- `go vet ./...`、`go test -race -count=1 ./...`、固定 sqlc v1.31.1 重生成零差异，以及冻结锁文件安装后的 `pnpm typecheck` 和 `pnpm build` 全部通过。生命周期测试四项均执行并通过，`pg_dump -Fc` 还原后的基线和活动发布投影通过校验。
- `./tests/acceptance.sh` 的 `core`、`tls-smoke`、`recovery`、`bundle-transfer`、`metrics`、`webhook-delivery --tls`、`inbound-webhook --tls`、`multi-gateway --tls`、`runtime-comparison --tls` 和 `soak --tls` 的业务验收均通过。
- `3f41bfc` 与其他测试并行运行时，TLS 长稳第 14 轮耗时 62.84 秒，超过门槛而失败，根因未定位。`45e48e8` 独立复跑通过 30 轮，最慢一轮 56.527 秒，关闭 SSE 后最长资源释放确认耗时 1.514 秒。最高单轮 JSON P95 为 50.21 ms，SSE 首事件 P95 为 42.43 ms，审计丢弃为零。该结果限于本地合成负载，生产容量仍须单独验收。
- `core` 和 `soak --tls` 完成业务断言后，Docker 在清理阶段报告网络仍有活动端点。该记录属于清理异常。

### API 目录查询基线

在基于 `2b57c4e` 的本机工作区使用独立 PostgreSQL、临时 Go overlay 和合成数据。2,000 条 API 各有 50 个字符串查询参数和 100 条测试证据，最新证据通过，其余失败。预热后每种查询运行 30 次，每次请求从连接池取一次连接。默认 25 条、最大 100 条和受限单条查询的中位耗时分别为 2.87、6.18 和 0.29 ms。本次改动后与其他测试并行复测，中位耗时分别为 3.10、6.40 和 0.32 ms。这组结果仅描述本机测量，生产容量仍须在目标环境验收。
