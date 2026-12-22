# 发布并调用第一个 API

[English](../../guides/getting-started.md) · **简体中文**

按[首页](../../../README.zh-CN.md)启动本地预览，以初始管理员身份登录。本例发布一个只读库存接口，隐藏服务内部成本。

## 准备测试服务

在受信网络中准备一台 Gateway 能访问的独立测试主机。进入空的临时目录，用 Python 3 运行以下命令，将 `TEST_IP` 改为该主机的内网接口地址。只允许测试网络访问 8080 端口。预览环境不自带这个服务。

```sh
TEST_IP=192.0.2.10
printf '%s\n' '{"quantity":7,"cost":12}' > stock.json
python3 -m http.server 8080 --bind "$TEST_IP"
```

保持进程运行。在另一终端确认 `GET /stock.json` 返回样例。网关会拒绝回环地址、平台内部网桥和数据服务地址。全程仅使用模拟数据。

## 配置运营后台

1. 创建产品 **Inventory** 和 API 分组 **Stock**。在该产品下登记服务，添加一个 HTTP 主节点，使用测试地址和 8080 端口。仅在本隔离示例中将认证和调用身份均设为 `none`。测试连接并应用服务修订。
2. 在 Stock 下添加 API。公开方法选择 GET，业务路径填写 `stock`，控制台预览 `GET /api/v1/stock`。服务请求设为 `GET /stock.json`。请求无正文，响应使用 JSON。
3. 在服务成功响应中声明数值字段 `quantity` 和 `cost`。公开结果只映射 `quantity`。用上述 JSON 执行样例测试，确认投影值为 7，且不含 `cost`。
4. 将测试通过的变更集送审。由有权限的审核人通过后发布，等待状态变为 `effective`。创建开发者并授予已发布的 API。

## 验证访问

用开发者账号登录门户。创建应用，选中 Stock 的 API 并签发凭证。使用预览地址执行[令牌和调用示例](developer-guide.md)。确认业务结果只公开库存数量，并在日志中核对请求 ID。撤销授权后用仍有效的令牌重试，确认访问被拒绝。

按 Ctrl+C 停止测试服务。撤销测试凭证并执行 `./scripts/preview.sh stop`。预览数据会保留。
