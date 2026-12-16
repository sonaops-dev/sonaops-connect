# 混合负载验收记录

本记录对应 2026-12-16 M8–M10 全链路回归中的真实 HTTP 与 HTTPS 测量。测试目标保持不变，定义于 [容量验收](../tests/capacity_acceptance.py)，通过完整 JSON/SSE 流程执行。

## 环境和目标

macOS 27.0.1 arm64，10 个逻辑 CPU；Docker Linux aarch64，10 CPU、24,898,441,216 字节内存。主验收流程串行，保留既有用户预览；同机检查不等于生产 CPU 独占。HTTPS 经过外层 Nginx、Edge、Gateway 和真实上游，授权、认证、数据库、限流和并发租约均启用。

| 预设指标 | 门槛 |
| --- | --- |
| 同时 SSE 连接 | 20 |
| JSON 基线及混合阶段 | 各 100 次，并发 10，基线前 5 次预热 |
| JSON 与 SSE 首事件 p95 | 均小于 1000 ms |
| 请求错误 | 0 |
| 取消后上游与租约释放 | 不超过 15 秒 |

## 首轮 M8–M10 结果（历史）

| 指标 | HTTP | HTTPS |
| --- | --- | --- |
| SSE 首事件 p95 / p99（ms） | 28.17 / 31.51 | 24.04 / 24.44 |
| JSON 基线 p95 / p99（ms） | 581.88 / 635.51 | 27.31 / 30.02 |
| 混合 JSON p95 / p99（ms） | 669.70 / 713.50 | 29.37 / 33.70 |
| 错误 | 0 | 0 |
| 资源释放（秒） | 0.79 | 0.96 |
| Gateway RSS（KiB），前/中/后 | 30764 / 34068 / 38384 | 34076 / 36648 / 40984 |
| Gateway 文件描述符，前/中/后 | 15 / 64 / 30 | 14 / 64 / 27 |

所有预设门槛均通过。资源释放逐条核对上游请求关闭和应用租约为零，RSS 和文件描述符允许保留有界连接池。HTTP 与 HTTPS 的前置负载、网络及运行时状态不同，不能用这两次结果推断协议开销。

前一次 M9 完整回归的混合 JSON p95 为 2783.60 ms，未通过。未放宽测试门槛，本轮复验通过；原失败日志仍保留在 .local。这里报告固定短时负载，不据此声称生产最大容量或认定先前失败的唯一原因。

## 复现

```sh
SONAOPS_CAPACITY_ONLY=1 BROWSER=0 ./tests/acceptance.sh
SONAOPS_CAPACITY_ONLY=1 BROWSER=0 PROXY_TLS=1 ./tests/acceptance.sh
```

报告保存于 Git 排除的 .local/capacity-http.json 和 .local/capacity-https.json。完整 SSE 流程另验证 61 秒有限流、91 秒静默订阅、断流、撤权、排空、租约丢失和依赖恢复。

## 运行一致性修订复验（2026-12-16）

本次保持原容量门槛和负载，不放宽 p95 或释放时限。最新结果：

| 指标 | HTTP | HTTPS |
| --- | --- | --- |
| SSE 首事件 p95 / p99（ms） | 34.39 / 34.97 | 36.45 / 36.75 |
| JSON 基线 p95 / p99（ms） | 715.73 / 771.21 | 16.00 / 20.09 |
| 混合 JSON p95 / p99（ms） | 526.14 / 590.74 | 15.32 / 17.94 |
| 错误 | 0 | 0 |
| 资源释放（秒） | 0.90 | 0.78 |

Raw 专项另在 HTTP、HTTPS 分别运行 JSON/raw/SSE 三种响应的 36 次请求、并发 6，错误均为零，并核验审计终态。记录为 .local/capacity-http.json、capacity-https.json、runtime-mixed-http.json、runtime-mixed-https.json。本地固定负载不证明生产峰值或长期容量。
