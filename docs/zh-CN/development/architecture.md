# 系统架构

[English](../../development/architecture.md) · **简体中文**

## 服务依赖

Edge 将入口流量路由至三个 Go 服务。下图展示逻辑依赖，箭头从调用方指向所依赖的组件。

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

## 资源归属

产品拥有由 API 分组组成的目录。API 归属一个分组，由分组决定产品。服务归属一个产品，可显式共享给其他产品。保存和发布时均校验归属或共享。开发者获得明确的 API ID 集合。应用只能使用所属开发者授权的子集。

## 信任边界

| 组件 | 职责 |
| --- | --- |
| Edge | 按域名与端口路由，替换不可信转发信息，分配请求 ID 并跟踪就绪网关 |
| [Auth](../../../cmd/auth/) | OIDC、浏览器会话、应用凭证、令牌签发与撤销 |
| [Server](../../../cmd/server/) | 校验资源变更权限、编译契约、保存证据，通过 REST 和 MCP 共享的逻辑发布快照 |
| [Gateway](../../../cmd/gateway/) | 验证凭证和实时权限，执行预算、转换请求、投影响应并记录交付 |
| PostgreSQL | 身份状态、授权、修订、活动版本指针、审计和事件投递的权威存储 |
| Redis | 限流、可续租并发额度、发布或权限变更通知 |

## 从草稿到请求

1. 工作草稿通过编辑代次检测并发写入。[契约模块](../../../internal/contract/) 在预览、测试和执行间共享编译、受限 CEL 求值与投影。公开 OpenAPI 和门户只展示公开契约。
2. Server 校验完整候选，将测试和审核绑定到不可变修订及依赖，再以事务发布。导入和回滚使用相同校验路径。路由在同一快照内解析服务稳定 ID。
3. 网关通过通知和轮询发现变更。各实例先校验快照再切换。在途请求保留原快照，实时授权继续生效。参见[就绪与恢复](../operations/deployment.md)。
4. Gateway 重建服务请求并独立注入凭证。服务方校验对象归属并持久化任务与文件。诊断仅记录受控元数据。见[运行规则](../reference/gateway-runtime.md)。
