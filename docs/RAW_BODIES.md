# 表单、文件与受控正文传输

请求和响应独立选择格式：请求 none / json / raw，响应 JSON / raw / SSE。默认使用 JSON 契约映射；仅明确公开整个正文时启用 raw。表单、Multipart、图片、PDF、XML 和二进制共用字节流路径，网关不解析或存储业务文件。

## 配置边界

raw 必须声明具体媒体类型和最大字节数（最高 1 GiB），并声明总时限、空闲时限和下游写时限。禁止通配媒体类型、与该侧 JSON 映射或 CEL 混用、raw 自动重试以及 raw 请求的 JSON 幂等摘要。请求两侧均需显式声明 raw。路径、查询、业务头、认证注入、授权、出站限制及限流仍由网关校验。

Multipart 的 Content-Type boundary 和原始字节完整保留。公开请求限额不得超过上游限额。有效治理上限可进一步收窄传输总量、时限和并发。已知长度超限在调用上游前拒绝，未知长度逐块计数。上传完成后才开始计算响应头等待时间；上传仍受空闲和总时限约束。

下载只转发获准成功状态和媒体类型。网关生成安全的 attachment 文件名，允许 Content-Type、Content-Length 和受控 Content-Disposition；不转发 Cookie、上游凭证或任意响应头。失败使用平台错误信封；发送成功正文后出现上游错误、超限或取消则中止连接，不追加 JSON。上游必须处理未完成的上传。

## 创建、审核与调试

上传可配 raw 请求和 JSON 响应；下载可配无正文请求和 raw 响应；也支持 raw→raw、JSON→raw 和 raw→SSE。发布预览明确提示 raw 绕过字段白名单，审核者需确认上游公开边界。样例测试使用最多 64 KiB 的 canonical base64 样本，断言媒体、字节数和 SHA-256；不将正文写入运行日志。

控制台支持文件、文本和表单样本。门户使用 File/FormData 直接上传，避免先将大文件整体读入 JavaScript；在线下载调试限制 16 MiB 并检测截断，生产 API 以配置限额为准。取消释放连接和并发额度。现有实时撤权、令牌到期和共享流治理同样约束 raw 传输。

## 部署与验证

所有代理必须关闭请求和响应缓冲，并配置与平台上限一致的请求体上限。项目 Edge 已配置 1 GiB。外层代理示例见 [部署](DEPLOYMENT.md)。

```sh
SONAOPS_RAW_ONLY=1 BROWSER=0 ./tests/acceptance.sh
SONAOPS_RAW_ONLY=1 BROWSER=0 PROXY_TLS=1 ./tests/acceptance.sh
SONAOPS_RAW_ONLY=1 SONAOPS_RAW_BROWSER=1 ./tests/acceptance.sh
```

验收覆盖表单、Multipart、较大上传的字节完整性、PDF 下载、两侧混合格式、已知和未知长度超限、取消、错误及敏感头隔离。Chromium 验证创建/编辑格式、文件模拟和真实调用、门户上传及实际 PDF 下载。JSON/SSE 由常规验收继续覆盖。

当前唯一格式为快照 schema 7、ApiBundle sonaops.io/v4；不支持旧格式解码。

## 提交成功前的完整预算检查

未知长度的必填请求先有界探测一个字节，非空字节按原顺序回放并只计数一次。总寿命涵盖探测，上传空闲和取消同样生效。提前返回的上游成功必须等待上传计量完成；未完整接收上传不得报告成功。已知下载长度按响应声明上限与有效双向剩余额度的较小值校验，相等允许，超出在 2xx 前拒绝。未知长度边读边限，提交后出错中止传输。调用前确定客户端 Accept 与声明媒体的交集，出站只发送该交集，并复核实际返回媒体。

完整规则与回归映射见 [运行一致性定稿](RUNTIME_CONSISTENCY.md)。
