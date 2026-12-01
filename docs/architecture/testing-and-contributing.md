---
title: 测试架构与 AI 协作指南
description: Go 单元测试与黄金夹具回归体系（testdata/golden）、Vitest 前端测试、Playwright 真实二进制 E2E 架构，以及新增客户端输出器与算子扩展清单。
---

# 测试架构与 AI 协作指南

MiHub 维护了 **Go 单元测试 + 黄金回归夹具（`testdata/golden/`）**、**Vue 3 前端 Vitest 单元测试** 以及 **Playwright 真实二进制端到端（E2E）测试** 三层校验体系。

---

## 1. 测试架构与运行命令

### 1.1 Go 核心与集成测试

- **核心引擎与黄金夹具**：`internal/core/golden_uri_test.go`、`internal/core/golden_operators_test.go` 与 `internal/subscription/golden_clients_test.go` 加载 `testdata/golden/*.json` 验证 18+ 协议解析、算子链、DSL 求值及 7 客户端渲染行为零漂移。
- **API 与持久层集成测试**：`internal/api/batch{1..4}_test.go`、`internal/app/app_test.go`、`internal/backup/backup_test.go`、`internal/db/db_test.go`、`internal/repo/repo_test.go` 使用独立临时目录 `t.TempDir()` 与真实 SQLite WAL 数据库验证完整 HTTP 链路、并发 CAS、WebDAV 备份恢复与定时任务。

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
go list -deps ./cmd/worker
```

### 1.2 前端 Vitest 单元与组件测试（`web/`）

- 配置文件位于 `web/vitest.config.js`（`happy-dom` 环境，`@` → `web/src`）。

```bash
cd web
pnpm typecheck          # tsc --noEmit && vue-tsc --noEmit
pnpm lint               # oxlint 静态检查
pnpm test               # 运行全部 Vitest 单元测试
pnpm run test:coverage  # 生成覆盖率报告
```

### 1.3 Playwright 端到端测试（`web/tests/e2e/`）

- 测试启动时由 `web/tests/e2e/e2e-server.mjs` 自动寻找或编译真实 `mihub-master` 二进制，并在隔离临时数据目录下拉起服务与本地 mock 上游订阅服务器，验证登录、订阅导入、节点预览、算子转换与公开页完整闭环。

```bash
# 从仓库根目录执行（自动构建 mihub-master 并运行 Playwright）
make e2e

# 或分步执行
go run ./scripts/build.go -target all
cd web && pnpm exec playwright test
```

---

## 2. 标准扩展步骤（人类与 AI Agent 协作清单）

### 2.1 如何新增或扩展客户端输出适配器

1. **格式识别与 UA 映射**：在 `internal/subscription/ua.go` 的 `DetermineTargetFormat` 与协议正则中添加客户端识别规则与目标格式名。
2. **实现 Generator 与 Renderer**：
   - 在 `internal/subscription/generators.go` 新增 `GenerateBuiltin<Client>Config`；
   - 在 `internal/subscription/renderers.go` 新增 `Render<Client>FromTemplateModel`（或对应 INI/YAML 渲染函数），并在 `internal/subscription/processor.go` 中接入 `RenderOutput`。
3. **前端兼容性徽章**：如需在节点卡片展示兼容性徽章，同步更新 `web/src/core/node/client-compatibility.ts` 与 `web/src/constants/transform-assets.ts`。
4. **回归测试**：在 `internal/subscription/` 与 `web/tests/unit/` 补充测试。

### 2.2 如何新增算子或安全 DSL 函数

1. **后端引擎实现**：在 `internal/core/` 中扩展算子调度与无 `eval` 的声明式 DSL 求值分支。
2. **前端 Schema 与 UI 对接**：在 `web/src/core/schemas/entities.ts` 中扩展对应算子参数 Zod Schema，在 `web/src/core/types.ts` 导出推导类型，并在对应表单组件中接入配置项。
3. **门禁验证**：运行完整 Go + 前端验证命令，确保零报错、零警告：

```bash
CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test -count=1 ./...
cd web && pnpm typecheck && pnpm lint && pnpm test && pnpm build
pnpm --dir docs build   # 若同步更新了 docs/ 文档
```

---

## 3. 分支、合并与 CI 规范

- 统一通过 Pull Request 合入 `main`，合并前须等待 `.github/workflows/ci.yml` 中的 Go 测试/隔离检查、前端静态检查与单测、多平台二进制构建及 Playwright E2E 全部通过。
- **短期分支（`feat/*`、`fix/*`、`refactor/*`）→ `main`**：使用 **Squash and merge**，合并后删除分支。
- **长期分支（`dev`）→ `main`**：使用 **Create a merge commit**（禁止 Squash，保持共同祖先同步）。
- 仅修改 `docs/**`、`images/**`、`*.md`、`LICENSE` 时，可通过常规文档检查验证，CI 会按配置跳过无关构建步骤。
