---
title: WebDAV 备份与 Telegram Bot
description: WebDAV 自动备份与安全恢复机制（含定时任务与敏感字段脱敏说明），以及 Telegram 告警通知与 Bot Webhook 双向管理命令指南。
---

# WebDAV 备份与 Telegram Bot

## WebDAV 备份与恢复

MiHub 在 `internal/backup/` 与 `internal/api/handlers_backup.go` 中实现了本地 JSON 导出导入与远程 WebDAV 自动备份/轮转清理/恢复功能（导出使用 `type: "mihub-backup"`）。

### 1. 安全限制与配置项

所有 WebDAV 请求均使用 HTTP Basic Auth，并在服务端执行严格限制：

- **强制 HTTPS**：`endpoint` 必须以 `https://` 开头（`assertSafeWebdavConfig`）。
- **自动建目录**：上传前会按 `remotePath` 路径段逐级发送 `MKCOL` 创建远端目录。

`webdavBackup` 配置项（定义于 `web/src/core/schemas/entities.ts`）：

| 字段 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `enabled` | `false` | 是否启用 WebDAV 备份 |
| `endpoint` | `""` | WebDAV 服务地址（必须为 `https://` 开头） |
| `username` / `password` | `""` | WebDAV 认证凭据 |
| `remotePath` | `"/MiHub"` | 远端存储目录 |
| `filenameTemplate` | `"mihub-backup-{datetime}.json"` | 文件名模板，支持 `{datetime}` 与 `{date}`（按 UTC+8 生成） |
| `backupScope` | `"dataOnly"` | 备份范围：`dataOnly`（订阅、节点、订阅组、规则模板）或 `dataAndSettings`（含非敏感全局设置与公开页配置） |
| `autoBackup` | `false` | 是否开启自动定时备份 |
| `interval` | `"daily"` | 自动备份周期：`hourly`、`daily`、`weekly`、`monthly` |
| `retentionCount` | `7` | 远端历史备份保留数量（范围 `1–100`），超出后通过 `PROPFIND` + `DELETE` 清理最旧的 `mihub-backup-*.json` 备份 |

### 2. 敏感字段自动脱敏

即使选择 `dataAndSettings` 范围，备份导出（`sanitizeSettingsForBackup`）与恢复写入（`sanitizeSettingsForRestore`）也会自动剥离以下运行态与高敏字段，防止凭据外泄或覆盖当前实例配置：

- `webdavBackup`（恢复时显式保留当前实例的 `webdavBackup` 设置）
- `adminPassword` / `ADMIN_PASSWORD` / `password`
- `cookieSecret` / `COOKIE_SECRET` / `sessionSecret`
- `githubToken` / `GITHUB_TOKEN`
- `lastBackupAt` / `lastBackupStatus` / `lastBackupMessage` / `lastBackupFile`

### 3. 触发方式与并发锁

- **后台 API 手动操作**（需管理员会话）：
  - `POST /api/backup/webdav/test`：测试连接并确保远端目录存在；
  - `POST /api/backup/webdav/run`：立即执行一次 WebDAV 备份；
  - `GET /api/backup/webdav/list`：列出远端备份文件；
  - `POST /api/backup/webdav/restore`：从指定远端路径或上传的 Payload 恢复；
  - `POST /api/backup/export` & `POST /api/backup/restore`：本地 JSON 导出与恢复。
- **定时任务自动触发**：
  - **进程内定时调度器（`internal/cron/scheduler.go`）**：每日按计划（`0 2 * * *`）自动执行 WebDAV 备份。
  - **外部 HTTP Cron**：请求 `GET/POST /cron/backup`（推荐携带请求头 `Authorization: Bearer <CRON_SECRET>`，兼容 `?secret=<CRON_SECRET>`）。
- **防重入锁**：自动备份执行前会在 SQLite `cache` 表中写入 `mihub_webdav_backup_lock`（TTL 10 分钟），防止并发重复上传。

### 4. 恢复前自动快照保护

执行恢复操作时（默认 `createSnapshot !== false`），系统会先将当前线上数据备份到 SQLite `cache` 键 `mihub_restore_snapshot_latest` 中作为回滚快照，再同步 `subscriptions`、`profiles` 与 `ruleTemplates`。

---

## 统一通知渠道与 Telegram 交互式 Bot

MiHub 在设置页「集成与服务」中将出站推送与交互管理拆分为两张职责清晰的卡片：**通知渠道与事件** 与 **Telegram 交互式 Bot**，随页面底部「保存更改」统一持久化并自动同步至 Master Agent。

### 1. 通知渠道与事件（单向推送与告警分流）

在 `settings.notifications` 中统一配置出站渠道与事件订阅：

- **出站渠道**：
  - **Telegram 推送**（`notifications.telegram`）：配置 `enabled`、`botToken` 与默认 `chatId`。
  - **自定义 Webhook 推送**（`notifications.webhook`）：配置 `enabled`、`url` 与可选 `secret`（写入 `X-MiHub-Secret` 请求头）。
- **面板通知事件**（`notifications.panelEvents`）：可独立开关 `subscriptionSync`（定时订阅同步汇总）、`tokenRotate`（订阅 Token 轮换）、`guestbook`（公开留言板新留言）与 `settingsUpdate`（系统设置更新，默认关闭），同时支持 Telegram 与 Webhook 渠道推送。
- **Agent 运维告警**（`notifications.agentAlerts`）：保存时自动同步到 Master Agent 内存与 `agent_kv_config`（同类告警 30 分钟冷却防抖），支持主机离线、内核运行异常、TLS 证书临期、用户流量配额与并发在线 IP 超限五类告警，并支持可选 `telegramChatIdOverride` 将告警单独分流到指定群组。
- **渠道测试**：通过 `POST /api/test-notification`（`channel` 支持 `"telegram"`、`"webhook"`、`"all"`）直接测试当前表单配置或服务端已保存凭据。

### 2. Telegram 交互式 Bot（Webhook 双向管理）

在 `telegramPushConfig` 中配置以下字段即可启用交互式 Bot（默认关闭）：

| 配置项 | 说明 |
| :--- | :--- |
| `enabled` | 启用/禁用交互式 Bot Webhook |
| `useSharedBot` | 是否复用「通知渠道与事件」中配置的 Telegram Bot Token（默认 `true`）；关闭后使用下方独立 `botToken` |
| `botToken` | 独立 Telegram Bot Token（仅在 `useSharedBot=false` 时生效） |
| `webhookSecret` | Webhook 验签密钥（仅允许 `A-Za-z0-9_-`，长度 1–256） |
| `allowedUserIds` | 允许操作 Bot 的 Telegram User ID 白名单 |
| `allowAllUsers` | 是否允许所有用户访问（默认 `false`，强烈建议仅使用白名单） |

配置完成后点击「同步 Bot 菜单与 Webhook」（`POST /api/telegram/setup`）会自动向 Telegram API 注册：
- Webhook 接收端点：`https://<你的域名>/api/telegram/webhook`
- Bot 指令菜单（`setMyCommands`）

#### 安全鉴权与频率限制

1. **Webhook Secret 强制校验（Fail-Closed）**：`handleTelegramWebhook` 要求 `config.webhookSecret` 必须已配置（缺失返回 `503`），并校验请求头 `X-Telegram-Bot-Api-Secret-Token` 是否完全匹配（不匹配返回 `401`）。
2. **严格用户白名单校验**：`checkTelegramUserAllowed` 默认拒绝未在 `allowedUserIds` 中的任何用户（不会再隐式放行默认 `chatId`），除非显式开启 `allowAllUsers`。
3. **凭据模式严格隔离**：当 `useSharedBot=false` 时，Setup 与 Webhook 仅读取 `telegramPushConfig.botToken`，不再静默回退到通知渠道 Bot Token。
4. **SQLite 分钟/日级限流**：在 SQLite `cache` 表中维护 `tg_push_rate:<userId>:min` 与 `tg_push_rate:<userId>:day` 计数器，防止刷屏与滥用。

### 3. Bot 命令速查表

直接向 Bot 发送代理节点 URI（支持多行）或 `http(s)://` 订阅链接即可自动导入；已注册并实现的斜杠命令如下：

| 命令与别名 | 说明 |
| :--- | :--- |
| `/start`、`/help`、`/menu` | 查看欢迎语与可用命令说明 |
| `/status`、`/stats`、`/info` | 查看远程订阅、手动节点与订阅组统计 |
| `/subs` | 查看远程订阅列表与节点数 |
| `/nodes [sub]`、`/list [sub]` | 查看手动节点列表（加 `sub` 参数查看远程订阅） |
| `/profiles` | 查看订阅组名称与 ID |
| `/sub [id]` | 获取主订阅或指定订阅组链接 |
| `/search <关键词>` | 按名称或地址检索资源条目 |
| `/refresh` | 立即刷新全部启用订阅的节点缓存 |
| `/backup` | 触发一次云端 WebDAV 备份 |
| `/rotate` | 轮换主订阅 `myToken` |
| `/id` | 查看当前用户的 Telegram User ID 与 Chat ID |
| `/test`、`/cancel` | 检查 Webhook 连通性 / 取消当前提示 |
