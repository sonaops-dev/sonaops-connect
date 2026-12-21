# 测试与验证

[English](../../development/testing.md) · **简体中文**

在仓库根目录执行。使用临时项目与空数据库，隔离预览实例、持久卷和用户数据。脱敏证据保存在 `.local/`。推送和拉取请求触发的检查见 [CI](../../../.github/workflows/verify.yml)。

## 本地检查

```sh
python3 scripts/check-docs.py
go vet ./...
go test -race ./...
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```

查询、契约或管理 API 变化后重新生成受影响产物并检查差异。生成结果和输入一起提交。

```sh
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
go generate ./internal/contract
./scripts/generate-management-api.sh
git diff -- internal/platform/store web/shared/src
```

改动的 Go 文件用 `gofmt`。Vue 使用 `pnpm dlx prettier@3.6.2 --check path/to/file.vue`，Python 使用 `uvx --from ruff==0.17.7 ruff format --check path/to/file.py`。人工验证受影响的[界面流程](ui-guidelines.md)。

## 数据库生命周期

运行 `./tests/release-lifecycle.sh`。脚本在私有容器中创建四个数据库，执行生命周期与运营账号事务约束，并须执行全部四个 Go 集成场景。检查不可变修订、发布证据、授权、级联撤权、角色权限、运营范围和会话撤销。

单独诊断 SQL 时使用隔离数据库所有者，先初始化测试角色和[唯一基线](../../../db/migrations/00001_platform.sql)。执行 `psql "$SONAOPS_TEST_DB" -v ON_ERROR_STOP=1 -f db/tests/lifecycle.sql`。夹具会回滚。

## Compose 场景

```sh
./tests/acceptance.sh core
./tests/acceptance.sh tls-smoke
./tests/acceptance.sh metrics
```

使用 `./tests/acceptance.sh SCENARIO` 选择其他场景。除 HTTP 响应外，还要检查服务效果、审计、权限和租约释放。

| 范围 | 场景 |
| --- | --- |
| 契约 | `schema`, `body-modes`, `raw`, `tasks`, `mock`, `bundle-transfer` |
| 流 | `sse`, `cursor`, `ndjson`, `websocket` |
| 身份 | `service-auth`, `authz`, `tenant`, `idempotency` |
| 事件 | `inbound-webhook`, `webhook-delivery` |
| 恢复 | `recovery`, `dependency`, `node-pool`, `multi-gateway`, `drain` |

使用 `./tests/minimal-deploy.sh` 验证安装、`./tests/external-data.sh` 验证外部数据服务、`./tests/webhook-delivery-integration.sh` 验证投递集成。生产 TLS 和 DNS 另行验收。

## 容量与停机

固定资源交替运行 HTTP 与 TLS。默认 `capacity` 预热 5 次，在并发 10 下对比 100 次基线与含 20 条流的 100 次混合调用。JSON 和首事件 P95 均须低于 1,000 毫秒，15 秒内释放。见[门槛](../../../tests/capacity_acceptance.py)。`drain` 验证停机，`staircase` 逐级加压，`publication-load` 验证发布重叠，`runtime-comparison` 进行对比，`soak` 持续负载。报告成功及失败轮次、错误、P99 和审计丢失。
