# Contributing to MiHub

感谢对 MiHub 的贡献。为保持主分支稳定并合理使用 GitHub Actions 资源，请遵循以下分支、合并与 CI 规范。

## 1. 分支定位

| 分支 | 定位 | 是否允许直接 `git push` |
| --- | --- | --- |
| `main` | 稳定可发布分支，只接收验证通过的代码 | 否（统一走 Pull Request） |
| `dev` | 长期日常集成分支 | 是（建议阶段性攒批推送） |
| `feat/*`、`fix/*`、`refactor/*` | 短期功能 / 修复 / 重构分支 | 是（不触发 CI，推荐日常开发使用） |

## 2. 合并到 `main` 的方式

所有合入 `main` 的变更一律通过 **GitHub Pull Request** 完成，并在 `verify` 检查全部通过后再合并：

- **短期分支（`feat/*`、`fix/*`、`refactor/*`）→ `main`：使用 `Squash and merge`**
  - 将中间调试提交压缩为 1 条清晰的 Conventional Commit（如 `feat(nodes): ...`、`fix(ui): ...`）。
  - 合并后立即删除源分支。
- **长期分支（`dev`）→ `main`：使用 `Create a merge commit`（禁止 Squash）**
  - 保持 `dev` 与 `main` 共同祖先同步，避免后续合并反复出现冲突。

## 3. 发布流程

1. 先通过 PR 将变更合入 `main` 并确认 CI 全绿。
2. 在 `main` 上推送语义化 tag 触发自动 Release（统一构建 `mihub-master` 与 `mihub-worker`）：
   - Tag 格式：`vX.Y.Z`（由 `.github/workflows/release.yml` 处理）

## 4. CI 与提交习惯

- 日常开发优先在 `feat/*` / `fix/*` 分支进行，完成后提 PR 触发完整 Playwright E2E 门禁。
- 在 `dev` 分支上避免高频单条 push，本地多提交后阶段性一次性推送；无需跑 CI 的提交可在 commit message 中加 `[skip ci]`。
- 提 PR 前建议在本地执行基础校验：

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
pnpm --dir web typecheck
pnpm --dir web lint
pnpm --dir web test
```

更多后端/前端测试架构与模块扩展指南，请参考 [docs/architecture/testing-and-contributing.md](docs/architecture/testing-and-contributing.md)。
