---
title: GitHub 加速代理、访问日志与错误监控
description: MiHub 内置 GitHub/App Store 发布版本代理与格式白名单限制、SQLite access_logs 访问日志采集维度与裁剪策略，以及前端错误监控 VITE_ERROR_REPORT_URL 配置指南。
---

# GitHub 加速代理、访问日志与错误监控

MiHub 内置了版本代理接口、订阅拉取访问日志系统以及可选的前端异常收集链路，用于辅助客户端更新展示与运行时排错。

---

## 1. GitHub 与 App Store 发布代理

由 `internal/api/handlers_tools.go`（与 Agent 侧 `internal/agent/gh_proxy.go`）提供，主要用于后台检查 MiHub 最新版本、公开分享页获取客户端最新版本，以及 `mihub-worker` 内核下载加速，**并非通用开放 HTTP 代理**。

### 1.1 `GET /api/github/release`

- **严格参数白名单**：`repo` 参数必须严格匹配 `owner/repo` 格式，且仅请求固定上游 `https://api.github.com/repos/${repo}/releases/latest`。
- **缓存周期**：命中 SQLite `cache` 表中 `github_release_${repo}` 且未超过 **24 小时** 时直接返回（响应头 `X-Cache-Status: HIT`）。
- **鉴权与限流降级**：
  1. 若环境变量配置了 `GITHUB_TOKEN`，请求会携带 `Authorization: Bearer ...` 提升 API 速率上限。
  2. 当遇到 GitHub API `403` / `429` 限流时，若 `cache` 表中仍有旧缓存则返回旧数据（`X-Cache-Status: STALE`），否则返回 `{ tag_name: null, rate_limited: true }`（`X-Cache-Status: RATE_LIMITED`）。

### 1.2 `GET /api/appstore/release`

- **严格参数校验**：`id` 必须为纯数字，`country` 必须为两位字母国家码（默认 `us`），仅查询 `https://itunes.apple.com/lookup?id=${id}&country=${country}` 并缓存 **24 小时**（键为 `appstore_release_${country}_${id}`）。

### 1.3 国内规则源自动镜像加速

在订阅规则渲染时（`internal/subscription/templates.go`），系统根据客户端请求 IP/国家信息判断请求是否来自中国大陆：国内请求会自动为 ACL4SSR、SagerNet sing-geosite/sing-geoip 等 GitHub 规则源加上 `https://gh-proxy.org/` 前缀，海外请求则直连原地址。

---

## 2. 订阅拉取访问日志（`access_logs`）

访问日志由 `internal/api/handlers_subscription.go` 与 `internal/repo/logs.go` 处理，持久化至 SQLite `access_logs` 表。

### 2.1 开启条件与内部豁免

- 需在后台开启 `enableAccessLog`；
- 系统会自动跳过包含 `MiHub-Backend` 或 `TelegramBot` 的内部请求 User-Agent；带 `callback_token` 的外部回调请求也不会重复计入订阅组下载次数。

### 2.2 记录维度与敏感信息脱敏

每次记录包含以下字段（同时严格对 `token` 进行脱敏）：

| 字段 | 说明 |
| :--- | :--- |
| `id` / `timestamp` | 唯一主键与毫秒级时间戳 |
| `profileId` / `profileName` | 订阅组 ID 与名称 |
| `clientIp` | 客户端请求 IP |
| `userAgent` / `format` | 客户端 User-Agent 与最终解析输出的目标格式（如 `clash`、`singbox`） |
| `type` / `token` | 类型（`profile` / `token`）及单向哈希脱敏指纹，**绝不落盘明文订阅 Token** |
| `domain` / `status` | 请求域名与结果状态（`success` / `error`） |
| `details` / `summary` | 节点生成统计（`totalNodes`、`sourceCount`、`successCount`、`failCount`、`duration`） |

### 2.3 持久化模式与裁剪策略

`settings.accessLogPersistenceMode` 支持 **`light`（默认，推荐）** 与 **`full`**：
- **`light`**：对高频重复访问日志按指纹冷却节流，降低磁盘写入频率；
- **`full`**：全量记录每次访问。

**自动裁剪**：
- 写入及进程内每日维护任务（`30 3 * * *` / `/cron/maintenance`）自动裁剪超出 **`200 条`** 或超过 **`30 天`** 的历史记录；
- 管理端可通过 `GET /api/logs` 查看日志，或通过 `DELETE /api/logs?profileId=...` 清空日志并同步重置对应订阅组的 `downloadCount`。

---

## 3. 前端错误监控（`VITE_ERROR_REPORT_URL`）

### 3.1 前端接入配置

在 `web/src/main.ts` 与 `web/src/utils/error-handler.ts` 中，前端支持通过以下两种方式启用异常自动上报：

1. **构建环境变量**：
   ```ini
   VITE_ERROR_REPORT_URL=/api/system/error_report
   ```
2. **运行时全局变量**：在页面挂载 `window.__MIHUB_ERROR_REPORT_URL__`。

> 如不需要收集前端报错，保持 `VITE_ERROR_REPORT_URL` 为空即可，前端不会发出任何上报请求。

### 3.2 服务端限流与存储边界（`internal/api/handlers_guestbook_logs.go`）

`POST /api/system/error_report` 接收前端上报时具备严格的防洪与截断机制：

- **请求体积与字段截断**：限制请求体体积，并截断过长的 `message`、`stack` 与 `additionalData`；
- **指纹去重与频控**：按错误指纹进行冷却去重与分钟级写入限流；
- **滚动上限**：SQLite `error_reports` 表最多保留最新 **`100`** 条记录。
