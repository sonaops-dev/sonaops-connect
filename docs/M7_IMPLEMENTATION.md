# M7 上游认证与公共 Schema

本阶段已完成认证、类型复用、发布和控制台，并通过下列验收。采用单一空库基线。后续 M8–M10 已将当前唯一格式推进到快照 schema_version=7、配置包 sonaops.io/v4；读写只接受当前格式。

## 交付结构

| 能力 | 实现入口 | 当时的验证入口 |
| --- | --- | --- |
| 六种 HTTP 认证与调用身份分离 | internal/contract/upstream_auth.go、internal/gateway/backend_auth.go | tests/m7_auth_acceptance.py |
| 加密秘密、配置权限与版本生命周期 | internal/platform/auth_secret.go、internal/server/upstream_auth_profiles.go、db/migrations/00001_platform.sql | db/tests/upstream_auth.sql、上游认证单元测试 |
| mTLS 与凭证版本连接池 | internal/gateway/backend_auth.go、internal/contract/auth_secret.go | internal/gateway/backend_tls_test.go、真实私有 CA 夹具 |
| Schema 精确引用、有界闭包与类型编译 | internal/contract/schema_registry.go、internal/contract/compiler.go | internal/contract/schema_registry_test.go |
| Schema 草稿、发布、历史与引用影响 | internal/server/schema_registry.go | internal/server/schema_registry_integration_test.go、tests/m7_schema_acceptance.py |
| 选择发布、预览、快照与 Bundle | internal/server/api_changes.go、internal/server/release_diff.go、internal/contract/snapshot.go、internal/contract/bundle.go | tests/m7_schema_acceptance.py、`./tests/acceptance.sh bundle-transfer` |
| 控制台认证、证书与 Schema 编辑 | web/console/src/AuthProfiles.vue、BackendAuthEditor.vue、pages/SchemasPage.vue、api/SchemaReferencePicker.vue | web/m7-browser-acceptance.mjs |

## 阶段验收映射

| 编号 | 证明场景 | 当时的自动检查 |
| --- | --- | --- |
| B01 | 必填模式、类型互斥、HTTPS、保留认证头、配置归属 | upstream_auth_test.go、upstream_binding_test.go、控制面与实际调用专项 |
| B02 | 六模式真实调用，签名身份独立，调用方令牌无法覆盖 | m7_auth_acceptance.py |
| B03 | 秘密加密，元数据读取无秘密，响应/事件/联调脱敏，导出无秘密 | auth_secret_test.go、m7_auth_acceptance.py、schema_bundle_acceptance.py |
| B04 | OAuth 并发合并、版本缓存、短有效期、端点失败/重定向/超时/网络限制 | backend_auth_test.go、m7_auth_acceptance.py |
| B05 | HTTP 与签名凭证轮换、撤销、配置禁用和流终止 | m7_auth_acceptance.py、upstream_auth.sql |
| B06 | 真实私有 CA、客户端证书、主机名错误、到期、私钥错配和轮换 | backend_tls_test.go、m7_auth_acceptance.py |
| B07 | 缺失/错误摘要/循环/远程引用/深度节点与累计限额 | schema_registry_test.go、schema_registry_integration_test.go |
| B08 | 乐观编辑、不可变发布，Schema 单独发布不推进网关 | schema_registry_integration_test.go、m7_schema_acceptance.py |
| B09 | A/B 原用 R1，仅 A 升 R2，预览提示新增公开字段 | m7_schema_acceptance.py |
| B10 | JSON 请求/响应、SSE 事件、CEL 精确类型与未知字段拒绝 | schema_registry_test.go、m7_schema_acceptance.py |
| B11 | 精确依赖与候选证据固定，预览失效重新审核 | schema_registry_integration_test.go、release-lifecycle.sh |
| B12 | REST/MCP/控制台资源范围、读取依赖和分权 | m7_schema_acceptance.py、m7-browser-acceptance.mjs、运营权限回归 |
| B13 | 两套独立空库的闭包导出、目标本地凭证、真实调用、幂等与原子拒绝 | `./tests/acceptance.sh bundle-transfer` |
| B14 | 授权目录与 OpenAPI 排除私有及无关模型 | m7_schema_acceptance.py |
| B15 | 完整浏览器、HTTP、HTTPS、多实例与首期回归 | `./tests/acceptance.sh core`、`./tests/acceptance.sh tls-smoke`、当时 CI 的全部检查 |

## 执行边界

认证配置 kind 不可变，凭证版本为 pending、active、revoked。上游业务修订选择配置，运行时复核有效秘密版本，撤销后不回退旧秘密。签名调用身份使用独立专用密钥，HTTP 认证与 mTLS 均不替代业务数据授权。

OAuth 令牌缓存最多 256 项，获取并发最多 8 个，单次获取超时 3 秒；同键刷新合并。秘密材料缓存有界，命中后仍检查当前数据库状态。TLS 客户端按上游及凭证版本隔离连接池，轮换关闭旧空闲池，服务端证书与主机名始终验证。

Schema 使用稳定 key 与 sha256 修订。控制面一次依赖读取最多 256 个修订、累计 4 MiB，并继续受编译器深度、节点、数组及输入输出限制。引用解析结果只用于执行上下文，保存的 API 保留明确修订引用。授权文档仅展开已授权公开模型，私有上游请求类型不对外出现。

未纳入本阶段的能力包括云厂商工作负载身份适配、其它 OAuth 流程、外部 JSON Schema 获取及任意脚本执行。后续能力按独立需求交付。

## 验证方式

固定格式工具与完整运行命令见 [测试与验收](VERIFICATION.md)。认证专项使用真实 HTTPS/OAuth 服务与客户端证书，Schema 专项执行真实 JSON 和 SSE；跨环境专项依次启动两套独立部署，独立创建签名密钥并验证目标业务请求。

2026-12-16 本机验证记录：

| 检查 | 日志 |
| --- | --- |
| Go race 与 vet | .local/m7-final-go.log、.local/m7-final-vet.log |
| 前端类型、12 项单元测试与构建 | .local/m7-final-types.log、m7-final-web-unit.log、m7-final-web-build.log |
| 全新 SQL 与四项强制数据库场景 | .local/m7-final-lifecycle.log |
| 六模式 HTTPS/OAuth/mTLS/探针专项 | .local/m7-auth-probe-e2e.log |
| Schema JSON/SSE 专项 | .local/m7-schema-final.log |
| 嵌套 Schema 双部署 Bundle | .local/m7-bundle-final.log |
| 完整 HTTP、SSE 与容量回归 | .local/m7-final-http.log、.local/capacity-http.json |
| 完整 HTTPS 回归 | .local/m7-final-tls.log |
| Chromium 控制台与门户 | .local/m7-final-browser.log |
| 两个 Gateway 实际加载收敛 | .local/m7-final-multi.log |
| 原有独立部署 Bundle 流程 | .local/m7-final-bundle-base.log |
| 最小部署重启、外置数据源 | .local/m7-final-minimal.log、m7-final-external.log |

本机运行日志位于忽略的 .local 目录。验收脚本默认清理独立测试栈、卷、网络和临时配置；需要定位失败时可显式设置 KEEP_FAILED_ACCEPTANCE=1。

## 设计参考

[Azure API Management Backends](https://learn.microsoft.com/en-us/azure/api-management/backends)、[RFC 6749 Client Credentials](https://www.rfc-editor.org/rfc/rfc6749.html#section-4.4)、[OpenAPI 3.2.1](https://spec.openapis.org/oas/v3.2.1.html)。
