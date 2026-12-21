# Sonaops Connect

[English](README.md) · **简体中文**

[![Verify](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml/badge.svg)](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml)

**可自托管的 API 网关与管理平台。**

将现有 HTTP 服务发布为契约稳定的公开 API。服务提供方指定网关允许传递的字段，测试并审核修订后发布。开发者在门户中查看已授权的 API，使用应用凭证接入。

[第一个 API](docs/zh-CN/guides/getting-started.md) · [文档](docs/zh-CN/README.md) · [部署](docs/zh-CN/operations/deployment.md) · [参与贡献](CONTRIBUTING.zh-CN.md)

## 快速开始

准备 Docker Engine 或 Docker Desktop、Docker Compose v2.33.1 或更新版本、Git 和 OpenSSL。在终端启动本地预览。

```sh
git clone https://github.com/sonaops-dev/sonaops-connect.git
cd sonaops-connect
./scripts/preview.sh up -d --build --wait
./scripts/preview.sh ps
curl -fsS http://127.0.0.1:28414/.well-known/openid-configuration
```

最后一条命令应返回 JSON 格式的发现文档。首次初始化数据库后，在安全终端读取 `.local/sonaops-contract-preview/config/secrets/admin_password` 中的初始密码，用 `admin@sonaops.local` 登录运营后台。

| 预览入口 | 地址 |
| --- | --- |
| 运营后台 | <http://127.0.0.1:28412> |
| 开发者门户 | <http://127.0.0.1:28413> |
| 公开 API 与 OAuth | <http://127.0.0.1:28414> |
| 管理 REST 与 MCP | <http://127.0.0.1:28415> |

初始目录为空。请按[入门教程](docs/zh-CN/guides/getting-started.md)发布并调用第一个 API。使用 `./scripts/preview.sh stop` 暂停，使用 `./scripts/preview.sh start` 保留数据恢复运行。

## 核心能力

- **组织服务**。按产品管理服务，显式共享服务，并对相关 API 分组。
- **定义契约**。从 OpenAPI 或样例开始，用 CEL 映射请求，按白名单公开响应字段。
- **审核变更**。复用测试用例，发布不可变修订，跟踪各网关实例的生效情况。
- **控制访问**。结合 OAuth 客户端凭证、API 授权、来源限制与并发上限保护服务。
- **处理流和文件**。支持 SSE、NDJSON、WebSocket、受限文件传输、异步任务和 Webhook。
- **自动化运维**。通过管理 REST、MCP 和跨环境 Bundle 执行管理操作。

项目专注于 API 交付，范围不包含商业套餐、订阅、计费和计量。

## 系统架构

```mermaid
flowchart LR
    Providers[Console] --> Server
    Developers[Portal] --> Server
    Providers --> Auth
    Developers --> Auth
    Apps[Applications] --> Auth
    Apps --> Gateway --> Upstream[HTTP services]
    Server --> PG[(PostgreSQL)]
    Auth --> PG
    Gateway --> PG
    Server --> Redis[(Redis)]
    Auth --> Redis
    Gateway --> Redis
```

Auth 签发身份凭证，Server 管理配置与发布，Gateway 执行公开请求。上图展示逻辑依赖，入口流量由 Edge 路由。信任边界见[系统架构](docs/zh-CN/development/architecture.md)。

## 文档导航

| 目标 | 指南 |
| --- | --- |
| 接入上游服务 | [服务接入](docs/zh-CN/guides/service-integration.md) |
| 公开接口 | [API 发布](docs/zh-CN/guides/api-publishing.md) |
| 调用接口 | [开发者指南](docs/zh-CN/guides/developer-guide.md) |
| 运行平台 | [部署](docs/zh-CN/operations/deployment.md) · [私网指标](docs/zh-CN/reference/metrics-api.md) |
| 管理自动化 | [管理 API](docs/zh-CN/reference/management-api.md) |

## 开发与社区

请先阅读[贡献指南](CONTRIBUTING.zh-CN.md)和[测试指南](docs/zh-CN/development/testing.md)，遵守[行为准则](CODE_OF_CONDUCT.zh-CN.md)。发现潜在漏洞请参考[安全策略](SECURITY.zh-CN.md)。

## 许可证

本仓库尚未声明许可证。
