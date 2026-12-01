# MiSub Phase 0 全仓现状盘点（迁移基线）

> **盘点范围**：基于 `worker.ts`、`functions/`、`packages/core/`、`migrations/`、`schema.sql`、`agents/`、`.github/workflows/` 与 `src/` 真实源码核验，禁止猜测。  
> **迁移目标**：将三层架构（CF Workers/Hono + D1 -> Go Master -> Go Worker）合并为纯 VPS 两层架构（单一 Go Master 二进制内嵌 Vue 静态资源 + 本地 SQLite -> Go Worker）。

---

## 核心家底指标总览

| 盘点维度 | 统计结果 | 说明 |
|---|---|---|
| **Hono `/api/*` 路由总数** | **188** 个（Method + Path 操作） | 含公开/混合 18 个、对外开放 API 25 个、管理员核心 63 个、Agent 控制面 82 个 |
| **Root 非 API 路由** | **6** 个逻辑入口 | 1 个动态订阅路由 `/{subPath}/{identifier}[/{name}.conf]`、4 个 `/cron/*` 任务、1 个 SPA/静态兜底 `*` |
| **其中 Agent 代理/胶水路由** | **80 / 82** 个 | `/api/agent/*` 共 82 个路由：2 个本地配置路由 + **58 个纯透传代理** + **22 个代理+D1节点同步胶水** |
| **D1 数据库表数量** | **8** 张业务表 + **1** 张运行时元数据表 | `subscriptions`, `nodes`, `profiles`, `guestbook`, `settings`, `cache`, `access_logs`, `error_reports` + `schema_versions`；11 个索引，0 外键/触发器，**无 KV 绑定** |
| **现有 Go Master SQLite 表** | **0** 张（尚未引入 SQLite） | 当前使用 `<data-dir>/master-state.json` 单文件持久化 17 个状态域；`go.mod` 零第三方依赖，`CGO_ENABLED=0` |
| **`@misub/core` 源码边界** | **48** 个 TS 文件（仅 `js-yaml`、`zod` 依赖） | 负责 18 种规范协议 IR、算子链与校验；**7 个客户端生成器与模板引擎位于 `functions/modules/subscription/`（37 个文件）** |

---

## 一、Hono API 与中间件契约清单

### 1.1 入口适配器与根中间件栈

- **Cloudflare Worker 入口**：[worker.ts](file:///c:/myProjects/MiSub/worker.ts)
  - `fetch(request, env, ctx)`：构建 `BoundRequestContext`（`next: undefined`，静态资源走 `env.ASSETS.fetch`）并委托 `app.fetch`。
  - `scheduled(event, env, ctx)`：分发 3 个 Cron Trigger（`0 */6 * * *` 订阅同步通知、`0 2 * * *` WebDAV 备份、`30 3 * * *` 存储维护清理）。
- **Cloudflare Pages 入口**：`functions/[[path]].ts`（`onRequest` 调用 `ensureStandardRequest` 后委托 `app.fetch`）。
- **根 Hono 应用洋葱栈**（[functions/app.ts](file:///c:/myProjects/MiSub/functions/app.ts#L213-L356) `createApp()`）：
  1. **全局异常拦截** `rootApp.onError`：返回 `500 { error: 'Internal Server Error', message }`。
  2. **`sessionRenewalMiddleware`**（`functions/middleware/hono-middlewares.ts`）：后置中间件，跳过静态资产、`/api/login`、`/api/logout`、`OPTIONS`；当 `auth_session` 有效且距签发已达 **7 天**（`SESSION_RENEW_THRESHOLD`）时自动下发续期 `Set-Cookie`。
  3. **`corsCsrfSecurityMiddleware`**（整合 `functions/middleware/cors.ts`）：
     - **CORS**：允许 `env.CORS_ORIGINS` 或同源（`localhost`/`127.0.0.1` 额外放行 `:5173`）；`Access-Control-Allow-Credentials: true`；`Access-Control-Allow-Methods: GET, POST, PUT, DELETE, OPTIONS`（⚠️ **已知细节：`cors.ts` 默认列表缺少 `PATCH`**，同源浏览器请求依赖不触发预检或需在纯 Go 版补齐 `PATCH`）；允许与暴露自定义头 `Content-Type, Authorization, X-Requested-With, X-MiSub-Path, X-MiSub-Save-Scope`。
     - **CSRF Origin 校验**：拦截 `POST`/`PUT`/`PATCH`/`DELETE`。无 `Origin`/`Referer` 时，有 `Authorization` 或无 `Cookie` 放行，有 `Cookie` 拒绝 `403 Origin Required`；有 `Origin`/`Referer` 时校验必须同源或在 CORS 白名单内，否则 `403 Origin Not Allowed`。
     - **安全响应头**：所有响应注入 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`X-XSS-Protection: 1; mode=block`、`Referrer-Policy: strict-origin-when-cross-origin`、`Permissions-Policy: camera=(), microphone=(), geolocation=()` 及完整 CSP（含 `challenges.cloudflare.com` 与 `static.cloudflareinsights.com`）。
  4. **热路径静态资源直通**：`GET`/`HEAD` 命中 `/assets/*`、`/icons/*` 或常见静态后缀（非 `/api/*`）直接返回静态资产，**零 D1 查询**；`/assets/*` 设 `public, max-age=31536000, immutable`，`/icons/*` 与媒体/字体设 `public, max-age=604800, stale-while-revalidate=86400`。
  5. **上下文注入与动态订阅分发**：绑定 D1 `StorageAdapter`、预加载 `settings['main']`、执行 `migrateConfigSettings`、创建 `Repositories`；若非 `/api/*` 与 `/cron*` 且匹配 `/{subPath}/{identifier}` 或 `/{subPath}/{identifier}/{name}.conf`（`subPath = normalizeSubPath(config.profileToken, 'sub')`，且第 2 段不为 `profiles`），直接分发至 `handleMisubRequest`。
  6. **路由挂载与 SPA 兜底**：`/api` -> `apiApp`；`/cron` & `/cron/*` -> `handleCronDispatch`；`*` -> `evaluatePageAccess` 访问控制 + 静态资产 / `index.html` SPA 回退（HTML 响应强制 `Cache-Control: no-store, no-cache, must-revalidate, proxy-revalidate` 等防缓存头）。

---

### 1.2 全量 HTTP 路由表

#### A. 根级与非 API 路由（6 个逻辑入口）

| Method | Path | 处理函数 | 鉴权方式 | 请求/响应契约与特殊 Header |
|---|---|---|---|---|
| `ALL` | `/{subPath}/{identifier}`<br>`/{subPath}/{identifier}/{name}.conf` | `functions/modules/subscription/core/main-handler.ts::handleMisubRequest` | **订阅 Token / Profile 标识**（`myToken` 全局订阅，或按 `customId > linkId > id` 查找订阅组；失效/爬虫/禁用浏览器返回 404 HTML 或 302 伪装跳转） | **Query**: `target`/`clash`/`singbox`/`surge`/`loon`/`quanx`/`shadowrocket`/`base64`/`v2ray`/`trojan`/`nodes`, `client`, `refresh`/`nocache`/`debug`, `callback_token`, `include`, `exclude`, `rename`, `emoji`, `list`, `dns-mode`/`dnsMode`, `node-order=manual-region`, `compact`, multi-socks 参数。<br>**特殊 Header**: `Subscription-Userinfo: upload=...; download=...; total=...; expire=...`、`Profile-Update-Interval`、`Content-Disposition: attachment; filename="..."; filename*=utf-8''...`、`X-MiSub-Mode`（`subscription-portal` / `subscription-portal-redirect` / `node-export-plain` / `external-redirect-v2` / `builtin-{format}`）、`X-MiSub-Edge-Cache`、`X-Cache-Status`、`X-MiSub-Rate-Limit: strict` + `Retry-After`（429）、`Cache-Control: no-store, no-cache`；Portal 模式注入 `<script id="__MISUB_PORTAL_DATA__">` 与 `Referrer-Policy: no-referrer`。 |
| `ALL` | `/cron/subscriptions` | `functions/app.ts::handleCronDispatch` -> `notifications.ts::handleCronTrigger` | **Cron Secret**（`Authorization: Bearer` 或 `?secret=` 比对 `settings.cronSecret \|\| env.CRON_SECRET`） | 返回 JSON 同步汇总（未配置 Secret 返回 500，鉴权失败返回 401）。 |
| `ALL` | `/cron/backup` | `scheduled-task-runner.ts::handleCronBackupTrigger` | **Cron Secret** | 触发 WebDAV 定时备份并返回 JSON 结果。 |
| `ALL` | `/cron/maintenance` | `scheduled-task-runner.ts::handleCronMaintenanceTrigger` | **Cron Secret** | 支持 `?force=1`，清理过期 `cache` 与超期 `access_logs`。 |
| `ALL` | `/cron/rotate-token` | `handlers/rotate-token.ts::rotateSubscriptionToken` | **Cron Secret** | 支持 `?force=1`，轮换 `myToken` 并推送 TG 通知。 |
| `ALL` | `*`（SPA & 静态兜底） | `functions/app.ts` + `access-control.ts::evaluatePageAccess` | **混合**（`/login` 或 `customLoginPath` 公开；`/` 与 `/explore` 受 `enablePublicPage` 控制；`/dashboard*` 需管理员 Cookie；其余非静态路径按伪装策略 404/302） | 静态资产带长期缓存；HTML 回退带全套 `no-store` 头。 |

#### B. 公开与混合 `/api/*` 路由（18 个，挂载于 `adminAuthMiddleware` 之前，见 [api-router.ts](file:///c:/myProjects/MiSub/functions/modules/api-router.ts#L277-L345)）

| Method | Path | 处理函数 | 鉴权方式 | 核心输入输出与特殊 Header |
|---|---|---|---|---|
| `ALL` (`POST` 有效) | `/api/login` | `auth-middleware.ts::handleLogin` | **公开**（+ IP 限流 + 可选 Turnstile + 可选 2FA） | **Body**(16KB): `{ password?, turnstileToken?, totpCode?, preAuthToken? }`。成功 `200 { success: true }` + `Set-Cookie: auth_session`；需 2FA 返回 `401 { requires2FA: true, code: 'TOTP_REQUIRED', preAuthToken }`；限流返回 `429 + Retry-After`；未设密码返回 `503 ADMIN_PASSWORD_MISSING`。 |
| `ALL` | `/api/logout` | `auth-middleware.ts::handleLogout` | **公开** | 清空 `auth_session` Cookie（`Max-Age=0`），返回 `{ success: true }`。 |
| `ALL` | `/api/public_config` | `api-handler.ts::handlePublicConfig` | **公开** | 读取请求头 `X-MiSub-Path` 判断 `isLoginPath`，返回 `{ enablePublicPage, isLoginPath, hasCustomLoginPath, turnstile, customPage }`。 |
| `GET` | `/api/subconverter-config` | `api-router.ts::handleSubconverterConfigRequest` | **公开** | Query: `selectedRules`, `customRules`, `group_by_country`, `include_auto_select`。返回 `text/plain; charset=utf-8` INI 内容，`Cache-Control: no-cache`。 |
| `ALL` | `/api/public/profiles` | `api-handler.ts::handlePublicProfilesRequest` | **公开**（若关闭公开页需 Cookie，否则 404） | 返回公开订阅组列表、公告、Hero、留言板及 Turnstile 配置。 |
| `ALL` (`POST` 有效) | `/api/public/preview` | `preview-handler.ts::handlePublicPreviewRequest` | **公开**（+ 20/min IP 限流） | Body(1MB): `{ profileId, userAgent? }`。返回预览节点 JSON + `X-MiSub-Edge-Cache` / `X-Cache-Status`，限流 429 + `Retry-After` + `X-MiSub-Rate-Limit: public-preview`。 |
| `GET` | `/api/public/guestbook` | `guestbook-handler.ts::handleGuestbookGet` | **公开** | 返回可见留言列表与留言板启用状态。 |
| `POST` | `/api/public/guestbook` | `guestbook-handler.ts::handleGuestbookPost` | **公开**（+ 可选 Turnstile） | Body(128KB): `{ nickname?, content, type?, turnstileToken? }`。 |
| `ALL` | `/api/telegram/webhook` | `telegram-webhook-handler.ts::handleTelegramWebhook` | **Webhook Secret**（Header `X-Telegram-Bot-Api-Secret-Token`）+ TG 用户白名单 | Body(128KB): TG Update JSON。返回 `200 { ok: true }`。 |
| `ALL` (`POST` 有效) | `/api/system/error_report` | `error-report-handler.ts::handleErrorReportRequest` | **公开**（10 分钟指纹去重 + 6 次/分限制） | Body(128KB): `{ message, context, stack, url, userAgent, additionalData }`。 |
| `GET` | `/api/clients`, `/api/clients/*` | `public-collection-handler.ts::handleClientRequest` | **公开** | 返回 `{ success: true, data: PublicClientsConfig }`。 |
| `GET` | `/api/public_cores`, `/api/public_cores/*` | `public-collection-handler.ts::handlePublicCoresRequest` | **公开** | 返回 `{ success: true, data: PublicCoresConfig }`。 |
| `GET` | `/api/public_links`, `/api/public_links/*` | `public-collection-handler.ts::handlePublicLinksRequest` | **公开** | 返回 `{ success: true, data: PublicLinksConfig }`。 |
| `ALL` | `/api/data` | `api-router.ts` -> `api-handler.ts::handleDataRequest` | **混合（软 Cookie 检查）** | **未登录返回 `200 { authenticated: false, message: 'Not logged in' }`（非 401！）**；已登录返回 `{ misubs, profiles, config }`（经 `data` 域脱敏）。 |
| `ALL` | `/api/github/release` | `github-proxy-handler.ts::handleGithubReleaseRequest` | **公开**（服务端可选附加 `GITHUB_TOKEN`） | Query: `?repo=owner/repo`。返回 Release 元数据 + `X-Cache-Status` + `Cache-Control: public, max-age=86400`。 |
| `ALL` | `/api/appstore/release` | `github-proxy-handler.ts::handleAppStoreReleaseRequest` | **公开** | Query: `?id=<num>&country=<cc>`。返回版本信息 + `X-Cache-Status` + `Cache-Control: public, max-age=86400`。 |
| `ALL` | `/api/auth_debug` | `api-router.ts` inline | **环境变量门控公开**（`ENABLE_AUTH_DIAGNOSTICS === 'true'`，否则 404） | 返回会话与运行时认证诊断（不含明文密码）。 |
| `POST` | `/api/auth_check` | `api-router.ts` inline | **环境变量门控公开**（同上） | Body(16KB): `{ password }`，返回口令匹配诊断。 |

#### C. 对外开放 API `/api/ext/v1/*`（25 个端点，见 [external-api-router.ts](file:///c:/myProjects/MiSub/functions/modules/external-api/external-api-router.ts)）

- **统一鉴权**：`externalApiAuthMiddleware`，校验 `settings.externalApi.enabled === true` 且 `Authorization: Bearer <token>` 命中 `settings.externalApi.tokens[].token`（常量时间比对）。
- **统一响应信封**：`{ success: true, data, meta? }` / `{ success: false, error: { code, message, details? } }`。
- **路由明细**：
  - Subscriptions（8 个）：`GET /subscriptions`、`POST /subscriptions`、`POST /subscriptions/validate`、`POST /subscriptions/batch-refresh`、`POST /subscriptions/:id/refresh`、`GET|PATCH|DELETE /subscriptions/:id`
  - Manual Nodes（6 个）：`GET /manual-nodes`、`POST /manual-nodes`、`POST /manual-nodes/validate`、`GET|PATCH|DELETE /manual-nodes/:id`
  - Profiles（11 个）：`GET /profiles`、`POST /profiles`、`POST /profiles/:id/preview`、`POST /profiles/:id/refresh`、`POST|DELETE /profiles/:id/subscriptions`、`POST|DELETE /profiles/:id/manual-nodes`、`GET|PATCH|DELETE /profiles/:id`

#### D. 管理员核心 `/api/*` 路由（63 个非 Agent 端点，均受 `adminAuthMiddleware` Cookie 保护）

1. **2FA 管理（4 个）**：`GET /api/auth/2fa/status`、`POST /api/auth/2fa/setup`、`POST /api/auth/2fa/enable`、`POST /api/auth/2fa/disable`。
2. **公开集合写/删（6 个）**：`POST|DELETE` 复用 `/api/clients`, `/api/clients/*`, `/api/public_cores`, `/api/public_cores/*`, `/api/public_links`, `/api/public_links/*`（支持 `*/init` 重置，内联图标限 200KB）。
3. **通知与 TG Bot（2 个）**：`POST /api/test_notification`、`POST /api/telegram/setup`。
4. **Subscriptions CRUD（8 个）**：`POST /api/subscriptions`（201）、`POST /api/subscriptions/batch`、`POST /api/subscriptions/batch-delete`、`POST /api/subscriptions/batch-tags`、`POST /api/subscriptions/batch-rename`、`POST /api/subscriptions/reorder`、`PATCH /api/subscriptions/:id`（**OCC**）、`DELETE /api/subscriptions/:id`（级联清理 Profile 引用）。
5. **Manual Nodes CRUD 与探测（10 个）**：`POST /api/nodes`（201）、`POST /api/nodes/batch`、`POST /api/nodes/batch-delete`、`POST /api/nodes/batch-tags`、`POST /api/nodes/batch-rename`、`POST /api/nodes/reorder`、`PATCH /api/nodes/:id`（**OCC**）、`DELETE /api/nodes/:id`、`POST /api/nodes/inspect`（最多 200 节点 DoH/Geo/CDN 识别）、`POST /api/nodes/tcping`（最多 30 节点，**依赖 CF `cloudflare:sockets`**）。
6. **Profiles CRUD（8 个）**：`POST /api/profiles`（201）、`POST /api/profiles/batch`、`POST /api/profiles/batch-delete`、`POST /api/profiles/batch-tags`、`POST /api/profiles/batch-rename`、`POST /api/profiles/reorder`、`PATCH /api/profiles/:id`（**OCC**，支持 `rotateLinkId`）、`DELETE /api/profiles/:id`。
7. **模板与备份（8 个）**：`GET|POST /api/rule_templates`、`POST /api/backup/export`、`POST /api/backup/restore`、`POST /api/backup/webdav/test`、`POST /api/backup/webdav/run`、`GET /api/backup/webdav/list`、`POST /api/backup/webdav/restore`。
8. **订阅解析与辅助工具（9 个）**：`POST /api/node_count`、`POST /api/detect_airport_name`、`POST /api/fetch_external_url`（仅 GitHub 域名 SSRF 白名单，10MB 上限）、`POST /api/batch_update_nodes`（并发 4）、`POST /api/subscription_nodes`、`POST /api/parse_subscription`（5MB）、`POST /api/subconverter/test`、`POST /api/shortlink/test`、`POST /api/shortlink/create`。
9. **日志、设置与留言管理（8 个）**：`GET /api/logs`（`no-store`）、`DELETE /api/logs`（同步清零 Profile `downloadCount`）、`GET /api/settings`（脱敏且返回 `has*` 标志）、`PATCH|POST /api/settings`（支持 `X-MiSub-Save-Scope: preferences` 跳过缓存失效与通知）、`POST /api/settings/reset`、`POST /api/settings/rotate_token`、`GET /api/guestbook/manage`、`POST /api/guestbook/manage`。

#### E. `/api/agent/*` 控制面桥接路由（82 个，见 `functions/modules/handlers/agent-handler.ts`）

> ⚠️ **关键发现**：上游 Go Master 地址并非来自环境变量 `AGENT_MASTER_URL`，而是持久化在 D1 `settings['main'].agentHub = { enabled, endpoint, token }` 中。所有代理均通过 `fetchMasterAgent` 附加 `Authorization: Bearer <token>`，并将上游 `401/403` 映射为 `502` 以防误触发 SPA 登出。

| 分类 | 数量 | 路由明细（Method + Path -> 上游 Go Master 路径） | 合并后去向 |
|---|---:|---|---|
| **本地 D1 配置** | **2** | `GET /api/agent/config`, `POST /api/agent/config` | 保留接口兼容前端（返回本机地址/更新公网展示地址与 Worker Token） |
| **纯透传代理胶水** | **58** | `ALL /api/agent/health` (`GET /api/v1/health`)；`GET /api/agent/workers`；`POST /api/agent/workers/:id/command`；`GET /api/agent/workers/:id/{logs,config-preview,netdiag}`；`POST /api/agent/workers/:id/certs/issue`；`GET\|POST\|PUT\|DELETE /api/agent/workers/:id/outbounds[/:oid\|/test]`（5）；`GET\|POST\|PUT\|DELETE /api/agent/workers/:id/routing[/:rid]`（4）；`GET /api/agent/inbounds`；`GET /api/agent/users`；`GET /api/agent/hosts`；`GET\|POST\|PUT\|DELETE /api/agent/outbounds[/:id\|/test\|/:id/toggle]`（6）；`GET\|POST\|PUT\|DELETE /api/agent/routing-profiles[/:id\|/:id/toggle]`（5）；`GET\|POST\|PUT\|DELETE /api/agent/balancers[/:id\|/:id/toggle]`（5）；`GET\|POST /api/agent/observatory`（2）；`POST /api/agent/routing/test`；`POST /api/agent/xray/{reality-keypair,reality-scan,wireguard-keypair}`（3）；`GET /api/agent/xray/uuid`；`POST /api/agent/probe`；`GET\|POST /api/agent/state/{export,import}`（2）；`GET\|POST /api/agent/cloudflare/config`（2）；`GET /api/agent/cloudflare/zones`；`GET\|POST\|PUT\|DELETE /api/agent/cloudflare/zones/:zid/dns[/:rid]`（4）；`GET\|POST /api/agent/certs`（2）；`POST /api/agent/certs/:domain/push`；`GET\|POST /api/agent/notify/config`（2）；`POST /api/agent/notify/test` | **直接拆除 HTTP 转发胶水**，改为 Go Master 进程内直调 Handler / Service |
| **代理 + D1 节点同步胶水** | **22** | `DELETE /api/agent/workers/:workerId`；`POST /api/agent/inbounds`；`POST /api/agent/inbounds/batch`；`POST /api/agent/inbounds/deploy-template`；`PUT /api/agent/inbounds/:id`；`POST /api/agent/inbounds/:id/toggle`；`DELETE /api/agent/inbounds/:id`；`POST /api/agent/inbounds/:id/reset-traffic`；`POST /api/agent/inbounds/:id/clients`；`PUT\|DELETE /api/agent/inbounds/:id/clients/:clientId`（2）；`POST /api/agent/inbounds/:id/clients/:clientId/reset-traffic`；`POST /api/agent/users`；`POST /api/agent/users/batch`；`PUT\|DELETE /api/agent/users/:id`（2）；`POST /api/agent/users/:id/toggle`；`POST /api/agent/users/:id/reset-traffic`；`POST /api/agent/hosts`；`PUT\|DELETE /api/agent/hosts/:id`（2）；`POST /api/agent/hosts/:id/toggle` | **拆除 HTTP 代理**，改为进程内**单次 SQLite `BEGIN IMMEDIATE` 事务**同时更新 `agent_*` 与 `nodes` 表（`agent:{inboundId}:{clientId}[:h:{hostId}:{idx}]`） |

---

### 1.3 认证与安全链路细节

1. **密码校验与存储**：无 DB 密码哈希；口令仅来自环境变量 `ADMIN_PASSWORD`（缺失时 fail-closed 返回 `503 ADMIN_PASSWORD_MISSING`）。`timingSafeStringEqual` 先对输入与期望值执行 `normalizeSecret`（去除 `\uFEFF`、零宽字符、首尾空白及包裹引号），分别计算 **SHA-256** 32 字节摘要后执行常量时间比对。
2. **Session 机制（非 JWT）**：Cookie 名 `auth_session`，格式 `${timestampMs}.${hmacHex}`，签名密钥由 `HMAC-SHA256(COOKIE_SECRET || ADMIN_PASSWORD, "misub-session-v2:...")` 派生（零 DB 查询）。Cookie 属性：`Path=/; HttpOnly; [Secure]; SameSite=Lax; Max-Age=2592000`（30 天 TTL，7 天滑动续期）。管理接口仅认 Cookie，不支持 Bearer Token；`/api/ext/v1/*` 与 `/cron/*` 分别使用独立静态 Bearer Token。
3. **2FA（TOTP）**：[functions/modules/totp.ts](file:///c:/myProjects/MiSub/functions/modules/totp.ts) 实现纯 WebCrypto RFC 6238（`HMAC-SHA1`、6 位、30 秒步长、±1 时间窗口）。20 字节 Base32 密钥明文存于 `settings['main'].twoFactor`；8 个恢复码（`XXXX-XXXX`）以 `SHA-256("misub-2fa-rc:" + normalizedCode)` 十六进制哈希保存并一次性消费。登录第 1 步密码通过后颁发 5 分钟有效期 `preAuthToken`（`401 TOTP_REQUIRED`）。支持 `DISABLE_LOGIN_2FA=true` 紧急旁路。
4. **Cloudflare Turnstile**：[functions/modules/turnstile.ts](file:///c:/myProjects/MiSub/functions/modules/turnstile.ts) 仅保护 `POST /api/login`（第 1 步）与 `POST /api/public/guestbook`。配置优先级 `settings.turnstile > env.TURNSTILE_*`；向 `https://challenges.cloudflare.com/turnstile/v0/siteverify` POST 校验（10s 超时）。未配置或 `DISABLE_LOGIN_TURNSTILE=true` 时跳过校验，留言板前端回退算术验证码。
5. **防并发冲突（OCC）**：`subscriptions`、`nodes`、`profiles` 三表拥有整型列 `config_version NOT NULL DEFAULT 1`（读时回填为 JSON `configVersion`）。单个 `PATCH` 携带 `configVersion`（别名 `expectedConfigVersion`/`expectedVersion`）且 `force !== true` 时执行原子条件更新 `WHERE id = ? AND COALESCE(config_version, 1) = ?`；影响行数为 0 则返回 `409 { success: false, code: 'VERSION_CONFLICT', current }`。后台运行态字段（节点数、流量、延迟、下载次数）通过 `json_set` 更新且**不递增 `config_version`**。注：`/api/ext/v1/*` 的 `PATCH` 当前未强制 OCC 校验。
6. **限流、SSRF 与 Body 限制**：
   - 登录防爆破：D1 `cache` `auth_login_rate:<sha256>`，15 分钟内 5 次失败锁定 15 分钟（`429 + Retry-After`）。
   - 公开预览限流（20/min/IP）、订阅防刷（默认 15 分钟 `cache`/`strict` 模式）、TG 限流、错误上报指纹去重。
   - SSRF 防护（`security-utils.ts`）：`validatePublicFetchUrl` 仅允许 GitHub 系列域名且禁止内网 IP；`validatePublicNetworkUrl` 允许公网域名并拦截所有内网/保留/CGNAT/环回 IP（含手动跟踪最多 3 次重定向）。
   - JSON Body 上限：`auth: 16KB`, `small: 128KB`, `normal: 1MB`, `large: 5MB`（超限返回 `413`）。

---

## 二、D1 数据库与数据迁移清单

### 2.1 Schema 与 Migration 汇总

- **Migration 文件**：
  1. [migrations/0000_initial_schema.sql](file:///c:/myProjects/MiSub/migrations/0000_initial_schema.sql)（v1）：创建 8 张业务表（初版无 `config_version`）与全部 11 个索引。
  2. [migrations/0001_add_config_version.sql](file:///c:/myProjects/MiSub/migrations/0001_add_config_version.sql)（v2）：为 `subscriptions`、`nodes`、`profiles` 添加 `config_version INTEGER NOT NULL DEFAULT 1` 并从 JSON `$.configVersion`/`$.version` 回填。
- **[schema.sql](file:///c:/myProjects/MiSub/schema.sql)**：与 v2 终态完全一致（8 张表 + 11 个索引）。
- **运行时自迁移表**：[functions/storage/d1-schema.ts](file:///c:/myProjects/MiSub/functions/storage/d1-schema.ts) 额外动态维护第 9 张表 `schema_versions(version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at DATETIME DEFAULT CURRENT_TIMESTAMP)`（因 D1 禁止 `PRAGMA user_version`）。

### 2.2 全量 D1 表结构清单

| 表名 | 列定义与约束 | 索引 | 数据用途与内部 JSON 结构 |
|---|---|---|---|
| **`subscriptions`** | `id TEXT PRIMARY KEY`<br>`data TEXT NOT NULL`<br>`config_version INTEGER NOT NULL DEFAULT 1`<br>`created_at`, `updated_at` (`DATETIME DEFAULT CURRENT_TIMESTAMP`) | `idx_subscriptions_updated_at(updated_at)` | 远程机场订阅源（`!isManualNodeRecord`）。`data` 含订阅 URL、UA/Headers、代理、算子 `operators[]`、禁用节点，及运行态字段 `nodeCount`、`userInfo`、`lastUpdate`、`lastError`、`lastNotified*`。 |
| **`nodes`** | 同 `subscriptions` | `idx_nodes_updated_at(updated_at)` | 手动节点、`agent:{inboundId}:{clientId}*` 同步节点、TG 导入节点。`data` 含 `name`/`url`/`enabled`/`tags`/`source`，及运行态测速健康字段 `latency`、`status`、`latencyMode`、`lastTestedAt`（**无独立 `node_health` 表**）。 |
| **`profiles`** | `id TEXT PRIMARY KEY`<br>`custom_id TEXT`<br>`link_id TEXT`<br>`data TEXT NOT NULL`<br>`config_version INTEGER NOT NULL DEFAULT 1`<br>`created_at`, `updated_at` | `idx_profiles_custom_id(custom_id)`<br>`idx_profiles_link_id(link_id)`<br>`idx_profiles_updated_at(updated_at)` | 订阅组（关联 `subscriptions[]`、`manualNodes[]`、`subProfiles[]`），含转换模式、可视化规则、模板、Multi-Socks、Portal 模式与原子递增的 `downloadCount`。 |
| **`guestbook`** | `id TEXT PRIMARY KEY`<br>`data TEXT NOT NULL`<br>`created_at`, `updated_at` | `idx_guestbook_updated_at(updated_at)` | 公开留言板消息：`{ id, nickname, content, type, createdAt, status, isVisible, reply, replyAt }`。 |
| **`settings`** | `key TEXT PRIMARY KEY`<br>`value TEXT NOT NULL`<br>`created_at`, `updated_at` | `idx_settings_updated_at(updated_at)` | 5 个已知 Key：`main`（核心设置 + `twoFactor` + `agentHub` + `webdavBackup` + `turnstile` + `externalApi` + `telegramPushConfig`）、`rule_templates`（最多 50 个 INI 模板）、`clients`、`public_cores`、`public_links`。 |
| **`cache`** | `key TEXT PRIMARY KEY`<br>`value TEXT NOT NULL`<br>`expires_at INTEGER` (NULL 表示不过期)<br>`created_at`, `updated_at` | `idx_cache_expires_at(expires_at)`<br>`idx_cache_updated_at(updated_at)` | 保护性订阅节点缓存（`node_cache_subscription_*`，永不过期）、订阅组缓存（24h）、DNS/IP 探测缓存（6h/24h）、模板缓存（24h）、GitHub/AppStore Release（7d）、登录/TG 限流桶、Cron 互斥锁、`misub_restore_snapshot_latest`、`sub_edge_cache_version`。 |
| **`access_logs`** | `id TEXT PRIMARY KEY`<br>`timestamp INTEGER NOT NULL`<br>`data TEXT NOT NULL`<br>`created_at` | `idx_access_logs_timestamp(timestamp DESC)` | 订阅访问日志（最多保留 200 条 / 30 天），含匿名化 Token 指纹、Geo 信息、格式与耗时统计。 |
| **`error_reports`** | `id TEXT PRIMARY KEY`<br>`timestamp INTEGER NOT NULL`<br>`data TEXT NOT NULL`<br>`created_at` | `idx_error_reports_timestamp(timestamp DESC)` | 前端运行时错误上报（最多保留 100 条）。 |
| **`schema_versions`** | `version INTEGER PRIMARY KEY`<br>`name TEXT NOT NULL`<br>`applied_at` | — | 运行时迁移版本号记录（v1, v2）。 |

- **Cloudflare 运行时耦合 API**：`env.MISUB_DB`（`batch` 分块 80 条、`meta.changes` 用于 CAS、`WHERE id IN (...)` 分块 90 参数、SQLite `json_extract`/`json_set`/`RETURNING`）、`caches.open('misub:repository')`（L2 仓库缓存）、`caches.default`（订阅响应与限流缓存）、`cloudflare:sockets`（TCPing）、`request.cf`（访客 Geo 信息）、`ctx.waitUntil`。**`MISUB_KV` 已彻底移除。**

---

### 2.3 WebDAV 备份/恢复 JSON 格式与一键迁移评估

- **实现位置**：[functions/modules/handlers/webdav-backup-handler.ts](file:///c:/myProjects/MiSub/functions/modules/handlers/webdav-backup-handler.ts)
- **现存 `BackupPayload` (v1) 格式**：
  ```json
  {
    "version": 1,
    "app": "MiSub",
    "type": "misub-backup",
    "scope": "dataOnly | dataAndSettings",
    "exportedAt": "ISO-8601",
    "source": { "storageType": "d1", "trigger": "..." },
    "agentBackupStatus": "included | failed: ... (可选)",
    "data": {
      "subscriptions": [ "...合并了 subscriptions 与 nodes 两张表，已剥离 configVersion..." ],
      "profiles": [ "...已剥离 configVersion..." ],
      "ruleTemplates": [ "...settings['rule_templates']..." ],
      "settings": "dataOnly 时为 null；dataAndSettings 时为脱敏后的 settings['main']",
      "clients": "...仅 dataAndSettings...",
      "publicCores": "...仅 dataAndSettings...",
      "publicLinks": "...仅 dataAndSettings...",
      "agentMasterState": "...可选，从 Go Master /api/v1/state/export 拉取..."
    }
  }
  ```
- **包含/排除与旧 D1 一键迁移评估**：
  - **可直接复用基础**：`v1` 已涵盖约 85% 的核心业务数据（订阅、节点含测速健康字段、订阅组、规则模板、基础设置、公开集合及可选 Master 状态），**且老 CF 实例无需升级即可直接导出该 JSON**。
  - **缺口（必须在迁移导入器中扩展/兼容）**：
    1. **管理员密码**：D1 中不存在 `ADMIN_PASSWORD`，导入新 SQLite 实例时必须由目标实例首次引导或环境变量预设密码，不可从备份迁移。
    2. **被脱敏剥离的密钥**：`v1` 主动删除了 `settings.twoFactor`（TOTP 密钥与恢复码哈希）、`settings.webdavBackup`（地址/账号/密码）并将 `settings.agentHub.token` 置空；且现行恢复逻辑在导入 `dataAndSettings` 时**会覆盖清空目标端已有的 `twoFactor` 与 `agentHub.token`**（迁移期需修复，或增加 `version: 2` / `scope: 'fullMigration'` 可选保留密钥）。
    3. **缺失表**：`guestbook`（留言记录）与 `access_logs`（访问统计）未在 `v1` 导出；`subscriptions` 与 `nodes` 混在一个数组里需靠 `isManualNodeItem` 拆分；`config_version` 与保护性节点缓存被丢弃。
  - **结论**：新 Go Master 的迁移导入器应 **同时支持直接导入老 `v1` 备份包（零改动兼容旧 CF 部署）与扩展 `v2` 全量迁移包**，并在单次 SQLite 事务中原子写入且提供 Dry-run 校验预览。

---

## 三、现有 Go Master 代码库审计（`agents/`）

### 3.1 目录结构与技术栈

- **Go 版本与依赖**：[agents/go.mod](file:///c:/myProjects/MiSub/agents/go.mod) 指定 `go 1.25`，**零外部依赖**（无 `go.sum`，无 `mattn/go-sqlite3`，无 `modernc.org/sqlite`，无 `import "C"`）。
- **Web 框架**：纯 Go 标准库 `net/http`（`http.NewServeMux()`）。
- **目录分布**：
  - `agents/cmd/master-agent/`：`main.go`（启动参数与中间件）、`state.go`（状态持久化与生命周期）、`handlers_{workers,inbounds,users,hosts,global,routing_advanced,cloudflare,notify}.go`、`relay.go`、`snimux.go`、`gh_proxy.go`、`main_test.go`。
  - `agents/cmd/worker-agent/`：`main.go`、`supervisor.go`（Xray `-test` 校验 + `.last-good` 回滚）、`hot_diff.go`（`xray api rmu/adu` 零重启热更新用户）、`singbox_supervisor.go`、`self_upgrade.go`、`version.go`。
  - `agents/internal/`（12 个纯 Go 包）：`protocol`、`xraycfg`、`singboxcfg`、`stats`（Xray CLI statsquery + sing-box `:10086/connections` 轮询）、`sysmon`（Linux `/proc` + `syscall.Statfs`）、`probe`（调用临时 `sing-box`/`mihomo` 探针 + REALITY 扫描）、`netdiag`（TCP RTT + traceroute 骨干网识别）、`netutil`（Linux `nft` 端口跳跃）、`certmgr`（纯 Go RFC 8555 ACME v2 ES256）、`snimux`（TCP ClientHello SNI 复路）、`cloudflare`、`notify`（TG + Webhook，30 分钟事件冷却）。

### 3.2 Master HTTP 契约、持久化与 Worker 通信协议

- **监听与鉴权**：默认监听 `127.0.0.1:18080`（`--listen`/`MISUB_MASTER_LISTEN`）；使用独立 `adminToken`（`--token`）与 `workerToken`（`--worker-token`）进行 `subtle.ConstantTimeCompare` Bearer 鉴权。
- **面板与 Worker 端点（`/api/v1/*`）**：包含 45 个面板管理端点（health, workers, inbounds, users, hosts, outbounds, routing-profiles, balancers, observatory, routing/test, xray keygen/scan/uuid, probe, state/export|import, cloudflare, certs, notify）以及 3 个 Worker 端点（`POST /api/v1/worker/register`、`POST /api/v1/worker/heartbeat`、`GET|HEAD /api/v1/worker/gh-proxy/{targetUrl}` 512MB 磁盘缓存）。
- **当前存储（无 SQLite）**：`<data-dir>/master-state.json`，内存 `sync.RWMutex` + `os.WriteFile(.tmp)` + `os.Rename` 原子落盘，包含 17 个持久化字段（`workers`, `inbounds`, `users`, `hosts`, `globalOutbounds`, `routingProfiles`, `balancers`, `observatory`, `workerDefaultOutbound`, `versions`, `outbounds`, `rules`, `cloudflare`, `managedCerts`, `notify`, `trafficHistory`, `netDiagHistory`）及 8 个纯内存运行态 Map（在线用户、日志环形缓冲、待下发命令队列等）。
- **Master ↔ Worker 协议**：纯 HTTP JSON 轮询（Worker 主动注册后每 5s 心跳，10s 采集流量，顺序消费命令队列）。Master 在 `AppliedVersion < Versions[workerID]` 时按需渲染 Xray 与 sing-box JSON，并运行 `planWorkerSniMux` 将同端口 TLS 入站重写至 `127.0.0.1:41000+`。
- **构建与 CI（`.github/workflows/`）**：
  - `release-agents.yml`：Tag `agent-v*` 触发，使用 `CGO_ENABLED=0` 交叉编译 `linux/amd64`、`linux/arm64`、`windows/amd64` 共 6 个二进制并生成 `checksums.txt`。
  - `ci.yml`：仅验证前端、TS、Vitest、Wrangler dry-run 与 Playwright，**当前显式排除了 `agents/**`**（Phase 1 需补全 Go CI）。

---

## 四、`@misub/core` 与订阅转换引擎模块拆解

### 4.1 模块边界（重要架构发现）

| 位置 | 职责范围 | 外部依赖 |
|---|---|---|
| **`packages/core/src/`**（48 文件） | 18 种协议 URI ↔ `NodeIR` ↔ `ClashProxy`、Surge/QX/Sing-box/v2rayN/SSD 节点提取、SS2022 校验、XHTTP `extra` 解析、地区识别与清理、5 种现代算子 + 6 阶段旧版转换 + 受限表达式 DSL、Zod Schema、Multi-Socks 端口绑定计算 | `js-yaml` (`^5.5.0`)、`zod` (`^4.6.7`) |
| **`functions/modules/subscription/`**（37 文件）+<br>`functions/services/{processor,subscription}-service.ts` | **全部 7 个客户端完整配置生成器**（`clash`, `singbox`, `surge`, `loon`, `quanx`, `egern`, `shadowrocket`）、6 个 NodeIR Exporter、INI/YAML 模板解析与渲染引擎、智能策略组与环路消除、Mihomo `dialer-proxy` 链式代理、Shadowrocket 规则包聚合、Safe-DNS 分流、上游抓取与 SWR 缓存 | `js-yaml`、CF `caches.default` / D1 |

### 4.2 协议支持清单（`packages/core/src/ir/` & `protocols/`）

- **18 个规范协议**：`ss`, `ssr`, `vmess`, `vless`, `trojan`, `hysteria`, `hysteria2`, `tuic`, `anytls`, `snell`, `socks5`, `http`, `https`, `wireguard`, `naive+https`, `naive+quic`, `naive+http`, `mierus`。
- **6 个 URI 别名/封装**：`hy2://`, `hy://`, `wg://`, `socks://`, `socks5-tls://`, `mieru://`, `ssd://`, `v2rayn://`。
- **文本多格式提取**：Base64/Base64URL、Clash/Mihomo YAML（含 inline `proxy-providers`）、Sing-box JSON `outbounds`、Surge INI、Quantumult X INI/位置格式、JSON 节点数组。
- **高风险边界逻辑**：
  - VLESS `xhttp` `extra` 与 `downloadSettings` 双向转换及 `applyDownloadInheritanceGuard`（必须显式输出空字符串 `servername: ''`、`public-key: ''`、`tls: false`、`alpn: []` 以阻断 Mihomo 上游继承）。
  - 虚拟信息节点（`trojan://00000000-0000-0000-0000-000000000000@127.0.0.1:443#...`）豁免本地地址过滤。
  - `ss` 解析器直接调用 `atob()`（Latin-1），而 `vmess`/`ssr` 走 UTF-8 Base64 解码。
  - URL 序列化混用两套空格编码：`vless`/`trojan`/`hy2`/`tuic`/`snell`/`anytls` 手动拼接 `encodeURIComponent`（`%20` 且保留键序），而 `mierus`/`http`/`socks5`/`wireguard` 使用 `URLSearchParams`（`+`）。

### 4.3 算子流水线（`packages/core/src/operators/`）

- **现代算子链**（`runOperatorChain`）：`filter`（include/exclude/protocols/regions）、`rename`（正则 `{g1}`/`{g_name}` 跨算子传递 + 模板 `:UPPER`/`:lower`/`:Title`/`:zh`/`:02`）、`script`（受限纯函数 DSL，**已禁用动态 JS `code`/`url`**）、`sort`（`regex` 置顶免受 `desc` 反转、`name` 自然数字+去国旗排序、`region`、`protocol`、`tag`、`port`、`server` IPv4 数值序）、`dedup`（`serverPort`/`url`，`includeProtocol` 默认 `true`，同优先级保留名称更长者）。
- **旧版 6 阶段管道**（`applyNodeTransformPipeline`）：注意其 `dedup.includeProtocol` 默认为 `false`、`template.indexScope` 默认为 `'regionProtocol'`（现代版为 `'region'`），移植时必须严格对齐两者差异。

### 4.4 移植复杂度分级与高风险点

| 子模块 | 复杂度 | 关键迁移风险 |
|---|---|---|
| `utils/*` & `schemas/node-ir` | **Low** | `formatNumber` 含前瞻正则；`.passthrough()` 未知字段需 `Extra` 保留 |
| `node/{geo-utils,node-cleaner}` | **Medium** | ~240 个地区词典；JS UTF-16 代理对正则（`[\uD83C][\uDDE6-\uDDFF]`）需改写为 UTF-8 码点范围 |
| `ir/*` & `protocols/*` | **High** | 18+ 协议容错解析、IPv6 裸地址与方括号处理、Base64 变体、`xhttp-extra`、SS2022、v2rayN 同步 SHA256 |
| `operators/*` | **High** | **Go `regexp` (RE2) 不支持前瞻/后顾/反向引用**，而源码硬编码了 4 处前瞻且用户算子常含 `(?!...)`；自然数字排序与 `zh-CN` 拼音排序需显式实现 |
| 7 客户端生成器 & 模板引擎 | **High** | `gopkg.in/yaml.v3` 键按字母序排列、默认 4 空格缩进与 80 列折行、Go `omitempty` 会误删 XHTTP 所需的 `""`/`false`/`[]`；`shadowrocket-order` 依赖 `Intl.DisplayNames(['zh-Hans'])` |
