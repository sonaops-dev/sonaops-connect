# Sonaops Connect

[English](README.md) · **简体中文**

[![Verify](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml/badge.svg)](https://github.com/sonaops-dev/sonaops-connect/actions/workflows/verify.yml)

**Sonaops Connect 是可自托管的 API 网关与管理平台。** 将已有 HTTP 服务开放给合作伙伴时，你可以决定哪些应用能调用接口、请求如何转发、响应中哪些字段可以公开。

[快速开始](#快速开始) · [发布第一个 API](docs/zh-CN/guides/getting-started.md) · [部署运维](docs/zh-CN/operations/deployment.md) · [全部文档](docs/zh-CN/README.md)

## 从发布到调用

![运营后台接入服务、发布并授权 API，开发者在门户创建应用并获取凭证，网关校验访问权限、转发请求并过滤响应。](docs/assets/diagrams/product-overview.zh-CN.svg)

### 示例：让合作伙伴查库存，隐藏采购成本

假设库存服务的 `GET /stock.json` 返回 `{"quantity":7,"cost":12}`。合作伙伴只需要知道还有多少件商品。

1. **服务提供方**在[运营后台](docs/zh-CN/guides/api-publishing.md)配置 `GET /api/v1/stock`，只映射 `quantity`。测试并审核通过后发布，将接口授权给合作伙伴。
2. **合作伙伴**在[开发者门户](docs/zh-CN/guides/developer-guide.md)查看接口文档，创建应用并选择该接口。应用后端使用凭证向 `POST /oauth/token` 换取访问令牌。
3. **应用**携带令牌查询库存。[网关](docs/zh-CN/reference/gateway-runtime.md)检查访问权限和限流策略，向库存服务发起请求。合作伙伴看到的业务数据是 `{"quantity":7}`，其中没有 `cost`。

[按教程发布并验证这个接口 →](docs/zh-CN/guides/getting-started.md)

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

首次登录后，在**概览**页选择**新建产品**，按引导接入服务并发布 API。

![运营后台概览依次引导用户新建产品、注册服务、新建分组、新建 API、测试并发布。](docs/assets/screenshots/console-setup.zh-CN.png)

使用 `./scripts/preview.sh stop` 暂停，使用 `./scripts/preview.sh start` 保留数据恢复运行。

## 更多功能

- [服务接入](docs/zh-CN/guides/service-integration.md) · 按产品组织服务，配置认证、主备节点和健康检查。
- [API 设计与发布](docs/zh-CN/guides/api-publishing.md) · 导入 OpenAPI，使用 Schema 和 CEL 映射字段，复用测试用例并回滚版本。
- [协议与传输](docs/zh-CN/reference/api-contracts.md) · 支持 SSE、NDJSON、WebSocket、Webhook、文件传输和异步任务。
- [运营与自动化](docs/zh-CN/reference/management-api.md) · 查询请求日志，通过 REST 和 MCP 管理 API，使用 Bundle 跨环境发布。
- [系统架构](docs/zh-CN/development/architecture.md) · 了解服务边界、发布机制和[私网指标](docs/zh-CN/reference/metrics-api.md)。

项目范围不包含商业套餐、订阅、计费和计量。

## 开发与社区

请先阅读[贡献指南](CONTRIBUTING.zh-CN.md)和[测试指南](docs/zh-CN/development/testing.md)，遵守[行为准则](CODE_OF_CONDUCT.zh-CN.md)。发现潜在漏洞请参考[安全策略](SECURITY.zh-CN.md)。

## 许可证

本仓库尚未声明许可证。
