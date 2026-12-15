# 上游系统接入指南

适用于上游开发人员和部署人员。目标是让网关能找到上游、传入可信应用身份，并让运营人员能在后台选择该目标。完成后由运营人员[配置并发布公开 API](PUBLISHING.md)。

## 接入前交接

| 上游负责人提供 | 示例 |
| --- | --- |
| 部署目标名、服务地址、实际出站网段 | `fixture`、`https://provider.example.invalid`、`192.0.2.10/32` |
| 路径、方法、参数、成功与异常样本 | `POST /protocol/{segment}?out=protocol`，请求体为 `{"value":12}` |
| 允许公开的字段及数据授权规则 | 只公开 `result.type`、`result.value`、`result.query`，按应用身份限定数据范围 |
| 接口能力与联系人 | 超时预算、允许的每分钟调用量、写入能否安全重试、变更通知渠道 |

文中的域名和 IP 为文档占位值。路径与仓库的[协议测试服务](../tests/fixture.py)一致。测试服务由独立验收脚本启动，常规部署的初始 API 目录为空。

## 1. 让上游验证网关身份

网关按映射重建请求，并为每次转发签发专用 JWT。上游读取 `Authorization: Bearer <JWT>` 和 `X-Request-ID`。调用方的 AppSecret 只用于向平台换令牌。上游和网关另行共享该部署目标专用的 `identity_key`。

使用维护中的 JWT 库，依据[网关签发实现](../internal/gateway/target.go)和 [JWT 验证规范](https://www.rfc-editor.org/rfc/rfc8725.html#section-3)检查以下内容。

| 项目 | 上游检查 |
| --- | --- |
| 密钥和算法 | 将 `identity_key` 按无填充 Base64URL 解码为原始字节。固定允许 HS256，验证签名和 `typ=sonaops-upstream+jwt` |
| 签发者与受众 | `iss=sonaops-gateway`，`aud` 包含本服务的目标名，如 `fixture`。兼容字符串和数组形式 |
| 时间 | 校验 `iat`、`exp`，当前签发有效期 30 秒。两端保持时钟同步 |
| 请求关联 | `request_id` 与 `X-Request-ID` 一致，`jti` 标识本次签发 |
| 数据授权 | `sub` 是应用 ID，`developer_id` 是开发者 ID，`api_id` 是公开接口 ID。校验应用能否执行目标操作并访问所请求的数据 |

身份验证失败时拒绝请求。按可信声明和上游自己的授权记录限定数据范围，尤其要检查调用者传来的资源标识。对于需要防重复处理的写入，双方另行约定稳定的业务幂等键，每次签发的 `jti` 只对应一次转发。

### 上游 HTTP 契约

```http
POST /protocol/plain?out=protocol HTTP/1.1
Host: provider.example.invalid
Authorization: Bearer <网关签发的短期身份>
X-Request-ID: <本次请求标识>
Content-Type: application/json
Accept: application/json

{"value":12}
```

成功时返回 HTTP 200 和 `Content-Type: application/json`。

```json
{
  "result": {"type": "plain", "value": 12, "query": "protocol"},
  "private": "internal-only"
}
```

错误用 HTTP 状态表达。例如上游 409 可映射为公开 422。网关按 HTTP 状态判断成功，HTTP 200 内部的业务错误字段无法触发错误映射。此类接口应先在上游或适配服务归一化。只有请求、响应里的显式映射生效。自定义 Header 鉴权、XML、gRPC 或多接口编排需由上游适配为本协议。

## 2. 登记部署目标

1. 在本环境的密钥管理流程中生成独立的随机密钥。每个目标使用不同的密钥，原始长度 32 至 128 字节。需要在受控终端生成 32 字节时可用 `python3 -c 'import secrets; print(secrets.token_urlsafe(32))'`。将同一份值分别交给网关和对应上游。
2. 在实际部署使用的 `.env` 中将 `fixture` 加入 `UPSTREAM_NAMES`，多个目标用英文逗号分隔。该列表提供运营后台的可选项。
3. 在 `CONFIG_DIR` 指向的目录下编辑 `gateway/targets.json`，在原有对象中追加同名键。该文件是网关实际使用的连接配置。保留现有目标和文件权限，确保网关进程可读，凭证只存放在部署配置目录。

```json
{
  "fixture": {
    "url": "https://provider.example.invalid",
    "identity_key": "<替换为该上游专用的无填充 Base64URL 密钥>",
    "cidrs": ["192.0.2.10/32"]
  }
}
```

`url` 填协议、主机和可选端口，路径在后台单独配置。正式接入使用 HTTPS，证书链应受网关信任。核对容器 DNS 的解析结果、出站路由和允许网段。至少填一个 CIDR，网关拒绝 /0，且不会跟随重定向。单个目标名允许 1 到 80 个英文字母、数字、下划线或连字符。

## 3. 加载配置并交付运营

在仓库根目录使用实际部署的项目名和配置。以下命令假设既有部署已经健康，沿用默认的 `.env`。按[部署手册](DEPLOYMENT.md)选择其中一组。重建单实例网关会短暂中断调用，请安排变更窗口。

内置 PostgreSQL 和 Redis 时执行

```sh
docker compose -p sonaops-openapi -f compose.yaml up -d --no-deps --force-recreate --wait server gateway
```

两者均外置时执行

```sh
docker compose -p sonaops-openapi -f compose.yaml -f deploy/compose.external-data.yaml up -d --no-deps --force-recreate --wait server gateway
```

- 运营后台打开「Upstreams → Register upstream」，确认「Deployment target」能选到 `fixture`。若缺失，核对 Server 读取的 `UPSTREAM_NAMES` 和重建时使用的配置文件。
- Gateway 启动失败时检查目标名、JSON、密钥长度及重复密钥、CIDR 和文件权限。健康检查成功只说明网关已就绪，真实连通性和签名仍需通过[首次联调](PUBLISHING.md)验收。
- 交给运营人员的是目标名、方法、路径、字段及错误样本。目标配置文件和上游密钥只由部署人员与上游负责人保管。

## 4. 变更和退出

更换上游密钥时，先让上游在过渡期接受新旧两把密钥，再更新网关配置并重建 Gateway。确认所有实例完成切换、旧令牌和在途请求过期后，撤销旧密钥。仅支持单密钥的上游需协调维护窗口。

停止服务前，运营人员先停用相关 API 并发布，确认活动快照已移除对应路由。回滚旧版本需要其引用的目标仍然可用，待回滚窗口结束再清理连接配置、目标名及密钥。
