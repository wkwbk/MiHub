---
title: 工程与 AI 开发规范
description: 面向人类开发者与 AI 编码助手的强制工程规范：Go CGO_ENABLED=0 静态编译与 Worker 依赖隔离、SSRF/ReDoS 防护、前端 Zod 契约与 TanStack Query 规范及验证门禁。
---

# 工程与 AI 开发规范

本文档为人类开发者与 AI 编程助手在 `MiHub` 仓库中编写与重构代码时的**强制工程约束**。所有新增或修改代码在提交前必须满足以下规范与验证门禁。

---

## 1. Go 后端与零 CGO 编译规范

### 1.1 `CGO_ENABLED=0` 与 Worker 依赖隔离

- **零 CGO 静态编译**：所有 Go 构建与测试必须保持 `CGO_ENABLED=0` 可用，不得引入依赖系统 `gcc` / `libc` 的 CGO 库。SQLite 驱动统一使用 `modernc.org/sqlite`。
- **`cmd/worker` 依赖红线**：`cmd/worker` 必须保持极致轻量化，禁止引用 `modernc.org/sqlite`、`internal/db`、`internal/api`、`internal/subscription`、`internal/backup`、`internal/cron`、`internal/repo`、`internal/webui` 或 `web`。每次修改共享包后须运行 `go list -deps ./cmd/worker` 核查。

### 1.2 安全与并发边界

- **SSRF 防护**：任何抓取用户提供外部 URL 的路径（订阅拉取、节点计数、WebDAV 同步、外部后端测试、TCPing 探测）必须通过 `internal/netutil` 进行公网地址与协议校验（测试环境仅允许通过显式标志开启私网放行）。
- **ReDoS 防护**：用户自定义的正则过滤/重命名规则在后端通过 `github.com/dlclark/regexp2` 执行时，**必须设置匹配超时（`MatchTimeout`）**，严禁无超时运行任意复杂正则。
- **无 `eval` 声明式 DSL**：节点脚本算子仅允许执行安全声明式 DSL 步骤（`params.dsl`），禁止引入任何动态脚本求值器。
- **乐观并发控制（OCC）**：修改 `subscriptions`、`nodes`、`profiles` 时应通过 `CompareAndSwap*` 检查 `config_version`，发生版本冲突时返回 `409`（`VERSION_CONFLICT`）与最新服务端实体。
- **单一 Write 事务**：涉及多表联动或节点原子同步（如 Agent 入站同步 `nodes` 表）的写操作必须在 `db.WithTx`（`BEGIN IMMEDIATE`）内完成。

---

## 2. 前端 TypeScript、Zod 契约与单向数据流规范

### 2.1 Zod 契约单一数据源

- 前端领域实体、节点中间表示与 API 数据契约统一定义于 `web/src/core/schemas/`（`node-ir.ts`、`entities.ts`、`api.ts`），并在 `web/src/core/types.ts` 中通过 `z.infer<typeof XxxSchema>` 导出类型。
- 前后端接口字段变更须同步校验 `internal/api/` 与 `web/src/core/schemas/`。

### 2.2 TanStack Vue Query 与 Store 边界

- **统一查询封装**：后端数据拉取与写回统一通过 `web/src/queries/`（如 `useAppDataQueries.ts`、`usePublicProfilesQuery.ts`、`useAccessLogsQuery.ts`、`useWebdavBackupQueries.ts`）管理，底层 HTTP 请求走 `web/src/lib/http.ts`。
- **集中维护 `QUERY_KEYS`**：禁止在组件或 Store 中硬编码魔法字符串 Key，所有 Query Key 必须定义在 `web/src/lib/query-client.ts` 的 `QUERY_KEYS` 对象中。
- **并发冲突与回滚**：保存配置/订阅时必须先 `cancelQueries`，更新前保存快照，出错时回滚；遇到服务端返回 `409` 时自动触发 `invalidateQueries` 拉取最新版本。
- **前端本地缓存脱敏**：写入 `sessionStorage` 缓存前必须经过 `sanitizeConfigForCache` 剔除 `botToken`、`cronSecret`、`webdavBackup.password`、`shortLink.apiToken`、`turnstile.secretKey`、`telegramPushConfig` 密钥及 `externalApi.tokens` 等敏感凭据。
- **导入入口收敛**：所有手动节点、机场订阅与批量文件导入 UI 统一复用 `web/src/components/modals/ImportModal.vue`。

---

## 3. 代码质量与提交门禁

- **严格类型与静态检查**：前端严格控制 `tsc --noEmit && vue-tsc --noEmit` 与 `oxlint` 零警告零错误；文档工作区 `docs/` 独立维护于 `docs/package.json`，不污染 `web/package.json` 构建产物。
- **1:1 黄金夹具回归**：修改 `internal/core` 或 `internal/subscription` 时，必须保证 `testdata/golden/` 下全套黄金回归测试全部通过。

### 必过校验门禁命令

```bash
# 1. Go 静态检查与全量单测 / 黄金测试（零 CGO）
CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test -count=1 ./...

# 2. Worker 依赖隔离检查
go list -deps ./cmd/worker

# 3. 前端类型检查、Lint、单测与生产构建
cd web && pnpm typecheck && pnpm lint && pnpm test && pnpm build

# 4. 全量二进制构建与 Playwright 端到端测试
go run ./scripts/build.go -target all
cd web && pnpm exec playwright test
```
