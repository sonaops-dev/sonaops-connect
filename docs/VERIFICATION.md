# 测试与验收

## 静态检查

```sh
go test -race ./...
go vet ./...
sqlc generate
pnpm install --frozen-lockfile
pnpm test:web-unit
pnpm typecheck
pnpm build
./scripts/compose.sh -p sonaops-compose-model --env-file .env.example config --quiet
./scripts/compose.sh -p sonaops-compose-model remove-networks
```

## 可重复运行的 Compose 验收

GitHub Actions 和本地专项都使用 `./tests/acceptance.sh <场景> [选项]`。运行 `./tests/acceptance.sh --help` 查看场景及选项。

使用独立的本地配置、端口、网络和命名卷。协议验收会演练 PostgreSQL 文件备份并向第二组独立卷恢复。浏览器验收使用安装在宿主机的 Chromium，验证 Arco Design Vue 的真实页面。TLS 验收用独立代理测试四个 HTTPS 域名、OAuth、MCP、OIDC 回调、安全 Cookie 和真实客户端 IP 白名单。配置包验收依次启动两套空库部署，在源部署导出并编辑原生 JSON，在目标部署验证预览、按范围发布、网关实际调用与回滚。外置数据源验收将应用和数据分别运行在两个 Compose 项目中。

```sh
./tests/release-lifecycle.sh
./tests/minimal-deploy.sh
./tests/acceptance.sh core
pnpm exec playwright install chromium
./tests/acceptance.sh core --browser
./tests/acceptance.sh tls-smoke
./tests/acceptance.sh multi-gateway --tls
./tests/acceptance.sh bundle-transfer
./tests/external-data.sh
```

核心 Chromium 验收还使用受控会话与管理接口响应验证测试工作台的权限入口、保存后输入和结果保留，以及旧修订结果提示。服务端授权仍由真实管理接口验收覆盖。

刷新专项覆盖首次加载、后台刷新、服务错误及 401/403，验证旧快照和本地草稿的可见性、过期写入保护、目标变化以及一次性密钥保存；共享加载状态的单元测试覆盖并发响应倒序返回。

分组和发布审核的浏览器检查使用受控接口验证离开保护，包括审核请求进行中阻止离开、更改选择前保留样例与备注，以及保存后解除保护。

Schema 编辑器的受控接口浏览器检查覆盖空白定义直接切换、约束和嵌套字段丢失前确认，以及公共引用和内联定义切换后的取消与确认。

工作区历史检查覆盖拒绝前进和后退、刷新、未知条目、不可取消遍历、延迟及失败的补偿，并在不提供 Navigation API 的浏览器环境验证已标记条目与未知条目处理。

管理应用专项使用受控接口验证未保存修改和一次性密钥的关闭、导航及刷新保护，包括签发请求尚未完成的情况。

核心浏览器验收验证上游认证配置的操作确认；入站 Webhook 配置使用受控接口验证停用、激活和撤销的确认、取消及目标。

上游认证与入站 Webhook 草稿专项使用受控接口检查密钥输入的取消、导航、刷新、提交期间保护及失败后重新输入提示。

sqlc 查询生成后必须与已提交结果一致。生命周期测试创建独立空库，先检查 SQL 不变量，再强制执行四项真实数据库场景，无跳过才通过。候选断言覆盖缺失样例、错误预期、失败用例、过期审核及审核后证据变化。SSE 验收验证 61 秒增量输出、91 秒静默订阅、取消、并发额度、授权推送与依赖故障恢复。纯 JSON 和混合负载的本机容量记录见 [容量验收](CAPACITY.md)。

CI 定义见 `.github/workflows/verify.yml`。OpenID Foundation 一致性认证和目标规模的压力测试留待正式上线验收。

## 部署验收

使用独立 Compose 项目和配置目录，并确保目标端口可用。内网由 Docker 地址池分配。开始前确认 PostgreSQL 和 Redis 卷属于当前验收项目。

1. 检查 Compose 只将 Edge 入口发布到回环地址。确认容器内 Edge `28409` 和 Go `28410` 探针正常，以及 Gateway 能通过 `auth:28410` 获取 JWKS。随后检查迁移退出码、服务健康、运营后台、开发者门户、OIDC 元数据和 JWKS，以及未匹配请求的 JSON 404。
2. 从配置目录的 `secrets/admin_password` 读取管理员初始密码并直接登录运营后台。开通开发者账号并选择 API。开发者在门户验证一次临时密码，设置至少 8 个字符的新密码后进入门户。
3. 从后台登记并测试使用私网和自定义端口的 HTTP/JSON 夹具。先留空 CIDR，再测试收窄范围。保存后使用一次性签发的密钥，启用后发布上游。创建分组和带字段映射的 API，发布后检查门户目录与 OpenAPI 文档。
4. 开发者为应用勾选已分配的 API，对比两个应用的可用范围。使用 AppKey/AppSecret 换取 Bearer，检查调用成功、映射、响应字段白名单、上游收到的签名应用身份和异步调用日志。
5. 更换上游地址及签名密钥，核对容器没有重建，未发布的 API 草稿还未生效。验证网关拒绝越界连接。停止管理服务后重新创建 Edge 和网关，验证已发布 API 和应用令牌签发仍可用。恢复管理服务，撤销权限并用原 JWT 重试，确认即时拒绝。回滚发布配置并确认权限维持撤销。
6. 核对 Edge、网关审计、上游、响应头和 JSON 的请求 ID，验证入口覆盖外部提交的 ID。检查 Edge 404、413、502、504。
7. 停止并启动 Compose 服务，检查账号、权限、发布记录、上游配置和密钥是否保留。模拟漏发 Redis 通知、快照版本未知及摘要损坏，观察网关状态、持续服务和恢复。保持持久卷进行后续核验。

运营后台和门户均通过浏览器检查真实账号、表单、导航和空状态。生产交付还需要验证现场 DNS、证书、可信网络、上游签名校验及物理隔离。只有实际验证的环境和拓扑能计入验收。

账号验收覆盖空授权账号、邮箱冲突整体回滚、初始密码过期及并发改密、重置和会话撤销、跨主体访问、门户文档和在线调试、应用范围隔离、撤权的级联效果和运行中令牌的实时拒绝。重新授权需重新勾选应用 API。

运营配置验收检查越界值拒绝、名称和支持邮箱更新、浏览器会话与应用令牌新旧有效期、API 默认值继承，以及配置摘要损坏时保留可用版本。

结构化契约验收覆盖公开 `/api` 路由、旧路径和相邻前缀返回 404、未知请求字段及伪造上下文、默认值和零值、数组逐项白名单、HTTP 200 中的业务错误、上游字段漂移、门户 OpenAPI 与目录隔离，以及运营模拟和真实调用的响应一致性。

## M7 专项与代码格式

常规 HTTP 和 TLS 验收包含真实六模式认证、OAuth、mTLS 和 Schema JSON/SSE。跨部署专项验证嵌套闭包、目标本地凭证、导入后实际调用与重复导入。

```sh
./tests/acceptance.sh upstream-auth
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

[正文传输说明](RAW_BODIES.md) 记录格式、边界和三个专项命令。私网指标专项使用 `./tests/acceptance.sh metrics`。项目不部署外部监控组件。

## M10 异步任务

[异步任务模板](ASYNC_TASKS.md) 记录持久化责任和协议。专项入口：

```sh
./tests/acceptance.sh tasks
./tests/acceptance.sh tasks --tls
./tests/acceptance.sh tasks --browser
```

重启场景先断开 SSE，再重启上游测试服务，查询和重复取消同一任务。该场景使用收到取消请求才结束的测试任务，避免容器重启耗时影响断言。

任务专项覆盖 REST/MCP 权限、原子创建、完整关系、不可绕过的测试审核、持久化及文件结果。Chromium 验证模板预览和创建、门户幂等提交、带入任务 ID 的状态查询和 PDF 下载。受限资源创建的整体回滚与不扩权包含于四项强制 SQL 生命周期场景。

M8–M10 的实现和验收映射见 [阶段交付](M8_M10_IMPLEMENTATION.md)。

## 消费者契约和结构化流专项

以下专项使用独立 Compose 测试栈。Chromium 专项使用默认 HTTP 测试入口。TLS 专项使用临时证书验证协议调用。

```sh
./tests/acceptance.sh cursor
./tests/acceptance.sh ndjson --tls
./tests/acceptance.sh ndjson --browser
./tests/acceptance.sh tasks --tls --file-tasks
./tests/acceptance.sh mock
```

[消费者契约与联调](CONSUMER_CONTRACTS.md)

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

R01–R14 覆盖同组固定修订、任务 ID 与证据、双向剩余额度、必填 chunked 正文、Accept、三态熔断、真实撤权/过期、截断及未知结果恢复。Raw 专项额外执行 36 次 JSON/raw/SSE 请求、并发 6，并断言公开审计中三种格式成功终态及应用预算失败的 ignored 上游观察。临时统计位于 `.local/runtime-mixed-http.json` 与 `.local/runtime-mixed-https.json`。

R15–R25 增加公开码冲突、CEL 预算、跨格式写入确定性、首字节并发准入、多行媒体协商、流中超限归因、受控 HTTP/TLS 对照和多轮优雅退出。

Gateway 停机验收通过上游夹具观察连接关闭，同时检查 Redis 租约和审计记录。夹具直接检测连接的 EOF，避免依赖后续心跳写入发现断开，保留停机后三秒的回收检查。

```sh
./tests/acceptance.sh runtime-comparison --tls
```

性能对照和多轮退出共用一组隔离服务。完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。
