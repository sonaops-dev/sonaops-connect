# 开发者接入指南

[English](../../guides/developer-guide.md) · **简体中文**

## 获取访问权限

1. 在 24 小时内用临时密码登录门户，设置至少 8 个字符的新密码。临时密码过期后联系管理员重置。
2. 在 API 文档中确认获授权的产品和分组。导出账号可见的 OpenAPI，或按 `product_id` 和 `group_id` 筛选。缺少路由时联系提供方。
3. 创建应用，选择 API，可按 CIDR 限制来源地址。目录中暂不可用的选项应先保留，核实后再移除。
4. 生成凭证。将凭证 ID、AppKey（应用 ID）和仅显示一次的 AppSecret 保存到后端密钥系统。浏览器和移动客户端通过自己的后端调用。

## 换取令牌并调用 API

使用 Bash、curl 和 Python 3。示例调用[本地库存 API](getting-started.md)。其他环境请改用提供方的 HTTPS API 地址和实际发布路径。在 curl 密码提示处输入 AppSecret。

```bash
API_BASE=http://127.0.0.1:28414
read -r -p 'AppKey: ' APP_KEY
TOKEN=$(
  curl -fsS --user "$APP_KEY" --data 'grant_type=client_credentials' "$API_BASE/oauth/token" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])'
)
if test -n "$TOKEN"; then
  curl -i -H "Authorization: Bearer $TOKEN" "$API_BASE/api/v1/stock"
fi
unset TOKEN APP_KEY
```

令牌端点使用 HTTP Basic。表单省略 `scope`、`client_id` 和 `client_secret`。按凭证缓存令牌，合并并发刷新请求，在 `expires_in` 到期前更新。门户会话和 ID Token 用于登录。

## 排查失败

- **401** — 核对令牌有效期、环境和凭证状态。**403** — 核对开发者授权、应用范围和来源 IP。取得令牌不会自动获得 API 权限。
- **429** — 按限制退避。写入或流中断后先查看[交付结果](../reference/gateway-runtime.md)，再决定是否重试。向支持人员提供请求 ID 和时间，移除凭证及正文。
- 门户调试器发送真实请求。发送前确认应用和环境。切换应用会清空令牌。关闭浏览器后上游任务可能继续执行。

## 轮换与撤销

签发新凭证并更新调用方，验证新令牌和流量后撤销旧凭证。签发中断时重新加载列表，先撤销无法确认的凭证再签发。丢失的密钥无法重新显示。撤销结果不明时先核实状态。门户退出登录与应用访问分别管理。
