# 参与 Sonaops Connect

[English](CONTRIBUTING.md) · **简体中文**

请阅读[行为准则](CODE_OF_CONDUCT.zh-CN.md)。使用 Issue 表单提交可复现的问题或建议，附版本、预期行为和脱敏证据。漏洞请按照[安全策略](SECURITY.zh-CN.md)报告。

## 准备开发环境

使用 Git、Go 1.27.5、Node.js 24 LTS、pnpm 10.33.0 和 Python 3.12+。Docker 环境见[预览要求](README.zh-CN.md)。克隆个人分叉，运行 `pnpm install --frozen-lockfile`，按[测试指南](docs/zh-CN/development/testing.md)选择检查。

## 控制变更范围

- 保持[服务边界](docs/zh-CN/development/architecture.md)。入口位于 `cmd/`，Go 包位于 `internal/`，Vue 应用位于 `web/`。保持服务端权限校验，区分服务契约与公开契约。
- 每类资源保持一种严格格式和唯一空库基线。同步更新生产方、消费方、SQL、生成客户端、夹具和文档。避免兼容分支，仓库不添加 `.mjs` 文件。
- 不提交无关格式改动、密钥、本地测试数据或外部监控部署。使用一次性的 Compose 项目和数据库。

## 编写文档

英文为默认语言。根页面配对 `.zh-CN.md`，`docs/` 在 `docs/zh-CN/` 下镜像。主题文件名使用小写英文和连字符，保留唯一一级标题、双向语言切换、当前语言的相对链接和相同的可执行示例。AI 指令仅用英文。每个主题集中说明当前行为。历史计划和执行记录留在 Git 与 PR 中。

统一使用 Product（产品）、Service（服务）、API Group（API 分组）、API、Developer（开发者）、Application（应用）。保留标识符与错误码。运行 `python3 scripts/check-docs.py` 并人工核对技术语义。

## 提交拉取请求

按完整变更组织提交，目标分支为 `main`。关联问题，说明用户影响、已运行检查、失败与未验证项。界面改动附脱敏截图和人工验证记录。确认差异仅包含预期文件。
