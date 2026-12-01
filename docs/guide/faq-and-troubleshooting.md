---
title: 常见问题与排错指南
description: 基于 MiHub 纯 Go + SQLite WAL 运行时源码整理的常见故障排查方法，涵盖数据库目录权限、节点缓存回退与 429 限流、客户端格式识别差异及登录解锁。
---

# 常见问题与排错指南

以下排错项均直接对应 MiHub 运行时源码逻辑，可按症状快速定位并修复。

---

## 1. 数据目录不可写或配置未持久化

### 典型现象
- 启动 `mihub-master` 报错无法打开数据库，或提示 `database not available` / 只读错误。

### 排查与解决
1. **检查 `--data-dir` / `MIHUB_MASTER_DATA`**：确认进程运行用户（如 `systemd` 中的 `mihub` 用户）对数据目录拥有读写权限，且存在空间创建 `mihub.db`、`mihub.db-wal`、`mihub.db-shm` 文件。
2. **检查 `systemd` 沙箱目录白名单**：若使用 `ProtectSystem=strict`，确保 `ReadWritePaths` 已包含你的 `--data-dir` 路径（如 `/var/lib/mihub`）。
3. **验证 SQLite 自动迁移**：服务启动时会自动执行内嵌 SQL 迁移建表，无需手动执行任何初始化脚本。

---

## 2. 上游机场临时故障、节点不更新或返回 `429` 频率限制

### 2.1 为什么机场临时抽风时客户端还能拉到旧节点（或未立即更新）？

MiHub 在 `internal/subscription/fetcher.go` 中实现了节点缓存与保护机制：

- **节点缓存生命周期**：在缓存有效期内命中直接复用；过期或首次请求同步回源刷新。
- **保护性缓存回退**：当开启 `enableNodeCache` 且历史健康缓存节点数充足、本次刷新节点数异常骤降或返回疑似截断的空/提示节点列表时，系统会**拒绝覆盖现有缓存**并继续提供历史可用节点（响应头 `X-Cache-Status: HIT`）。

### 2.2 为什么客户端拉取订阅收到 `429 Too Many Requests`？

检查后台「订阅拉取保护」设置（`internal/api/handlers_subscription.go`）：

| 模式（`subFetchLimitMode`） | 行为说明 | 建议 |
| :--- | :--- | :--- |
| `cache`（默认） | 在 `subFetchMinInterval`（默认 15 分钟）内复用已生成缓存，不回源也不报错 | 推荐日常保持此模式 |
| `strict` | 同一订阅 + 同一客户端 IP 在最小间隔内再次拉取直接返回 **`429`**（带 `Retry-After` 与 `X-MiHub-Rate-Limit: strict`） | 如客户端频繁自动更新导致 429，可调小 `subFetchMinInterval` 或切回 `cache` 模式 |

> [!NOTE]
> 如果是公开页匿名预览接口 `POST /api/public/preview` 返回 `429`（响应头 `X-MiHub-Rate-Limit: public-preview`），则表示触发了单 IP 每 **60 秒最多 20 次** 的防刷限流，等待 `Retry-After` 秒数后重试即可（60s 内同一订阅组的多次请求已由缓存吸收）。

### 2.3 强制刷新与绕过缓存技巧

当你在后台刚调整了订阅或想要立即排查上游抓取状态时，可在订阅链接末尾附加以下查询参数：

```text
https://your-domain.example/sub/your-token?refresh=1
```

- `?refresh=1`（或 `?nocache=1`、`?debug=1`）会绕过 `sub_fetch_guard` 与 `node_cache_` 缓存，强制重新请求所有上游订阅源并刷新缓存。
- 若仍抓取失败，请检查该机场订阅的 `customUserAgent`（部分机场屏蔽默认 UA）或为其配置 `fetchProxy` 抓取代理。

---

## 3. 客户端格式识别差异与 `?target=` 显式指定技巧

`internal/subscription/ua.go` 中的 `DetermineTargetFormat` 会根据客户端的 `User-Agent` 自动判断输出格式，但部分客户端的默认 UA 存在特殊性：

| 客户端 | 默认自动识别结果 | 常见疑惑与处理方法 |
| :--- | :--- | :--- |
| **Hiddify** | `singbox` | Hiddify 的 UA 中同时包含 ClashMeta 与 sing-box，MiHub 优先适配其原生 sing-box JSON。如果你希望 Hiddify 导入 Clash YAML，请在订阅链接末尾显式加上 **`?target=clash`**。 |
| **Shadowrocket（小火箭）** | `base64` | 小火箭默认请求识别为自适应 `base64` 节点列表。如果需要 MiHub 下发完整带规则分流的 Shadowrocket 配置文件，请显式加上 **`?target=shadowrocket`** 或 **`?client=shadowrocket`**。 |
| **Clash Verge / Mihomo / FlClash / Stash / Nekobox** | `clash`（且启用 `IsMetaCore`） | 自动识别为 Meta 核心并启用 `dialer-proxy` 等特性；若使用第三方或魔改客户端导致未触发 Meta 语法，可显式加上 **`?target=clash&meta=true`**。 |
| **Surge** | `surge&ver=4`（iOS 默认 4） | 需要输出 Surge 5 语法时，显式加上 **`?target=surge&ver=5`**。 |
| **Loon / Quantumult X / Egern** | `loon` / `quanx` / `egern` | 可通过 `?target=loon`、`?target=quanx`、`?target=egern` 强制指定，或导出纯节点列表 `?target=nodes`。 |

---

## 4. 登录失败、会话失效与 Turnstile 锁死排查

1. **提示未配置管理员密码或无法登录**：
   - 检查运行环境中是否已设置 `ADMIN_PASSWORD`（或在面板「基础设置」中持久化设置密码）。未配置时登录接口默认 fail-closed 拒绝登录。
2. **连续输错密码被锁定**：
   - `/api/login` 同一 IP 在 15 分钟内连续失败 **5 次** 会返回 `LOGIN_RATE_LIMITED` 并锁定 **15 分钟**，请等待冷却时间结束。
3. **修改密码或密钥后所有设备掉登录**：
   - 会话签名密钥由 `COOKIE_SECRET` 与当前管理员密码材料通过 HMAC 派生，修改其中任意一个都会立即吊销所有历史登录会话，属于预期安全行为。
4. **后台 Turnstile 密钥填错导致无法登录**：
   - 在服务环境变量（如 `/etc/mihub/master.env`）中添加 `DISABLE_LOGIN_TURNSTILE=true` 并重启 `mihub-master` 即可暂时跳过登录页 Turnstile 校验进入后台修改密钥（修复后记得移除该变量并重启）。
5. **浏览器直接访问订阅链接显示 404 或跳转其它网站**：
   - 检查后台是否关闭了「允许浏览器打开订阅链接（`allowBrowserSubAccess: false`）」。关闭后系统仅允许代理客户端 UA 拉取订阅，浏览器直连会返回伪装页响应，属于正常防探测行为。
