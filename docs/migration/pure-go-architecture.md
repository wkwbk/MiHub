# MiSub 纯 Go 单二进制终局架构蓝图（Phase 1~4 落地指南）

> **目标架构**：将 `CF Workers (Hono) + D1 -> Go Master -> Go Worker` 三层架构合并为纯 VPS 两层架构：`单一 Go Master 二进制（内嵌 Vue SPA + HTTP API + 订阅转换引擎 + Agent 控制面 + 本地 SQLite） <-> Go Worker`。  
> **前端原则**：保持现有 Vue 3 前端 **0 改动**，原生兼容已构建的 `dist/` 静态产物。

---

## 一、终局拓扑与阶段演进

```mermaid
flowchart LR
    U["浏览器管理端 / 订阅客户端"] -->|"HTTPS / Cookie 或订阅 Token"| M["Go Master 单二进制"]
    subgraph Master["Go Master 进程 (CGO_ENABLED=0)"]
        direction TB
        WUI["go:embed Vue dist/ (SPA + 静态资源)"]
        API["net/http ServeMux (API / 订阅 / Cron)"]
        ENG["Core 引擎 (NodeIR / 算子 / 7 客户端渲染)"]
        CTL["Agent 控制面 (原 master-agent 内聚)"]
        DB["SQLite WAL (misub.db: 原 D1 + agent_* 表)"]
        WUI --> API
        API --> ENG
        API --> CTL
        ENG --> DB
        CTL --> DB
    end
    M <-->|"HTTP(S) JSON 轮询 / 配置下发 / 流量上报"| W1["Go Worker (Xray + sing-box)"]
    M <-->|"HTTP(S) JSON 轮询"| W2["Go Worker (多节点)"]
```

### Phase 1 ~ Phase 4 实施路线
1. **Phase 1（工程骨架与存储底座）**：建立统一 Go 模块与 `internal/app` 生命周期骨架；落地 `modernc.org/sqlite` 双连接池 + 内嵌 SQL Migration；实现静态资源 `go:embed` 托管、认证/Cookie+Bearer/2FA/OCC 基础设施；将原 `agents/cmd/master-agent` 状态迁入 `agent_*` 表；补齐 `agents` CI。
2. **Phase 2（核心订阅引擎 1:1 移植）**：用 Go 实现 `NodeIR`、18+ 协议解析/序列化、算子与 DSL、7 客户端生成器与 INI/YAML 模板引擎；**以 `testdata/golden/*.json` 驱动 Go `testing` 全量校验零漂移**。
3. **Phase 3（完整业务 API、后台任务与迁移工具）**：完成全部 `/api/*`、`/api/ext/v1/*`、`/cron/*`（内置调度器）、`VACUUM INTO` 热备 + WebDAV、D1 `v1`/`v2` 备份一键原子导入与原 `net.DialTimeout` TCPing。
4. **Phase 4（端到端验收与下线 CF 胶水）**：运行 Playwright E2E + 多架构交叉编译验证；提供 `cmd/desktop`（MyGo/WebView）接入验证；归档/清理 CF Workers 与 `agent-handler.ts` 代理胶水。

---

## 二、零 CGO 静态编译与 SQLite 工程规范

### 2.1 编译约束与纯净依赖选型

- **强制静态编译**：所有构建统一采用 `CGO_ENABLED=0`：
  - `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`
  - `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`
  - `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`
  - 预留桌面端：`GOOS=darwin GOARCH=arm64 CGO_ENABLED=0`（纯 Go WebView 或 MyGo 壳）。
- **SQLite 驱动**：强制选用 **`modernc.org/sqlite`**（纯 Go 翻译版 SQLite，支持 SQLite JSON1、`RETURNING`、`VACUUM INTO`，完全消除 `gcc`/musl/glibc 交叉编译障碍）。
- **精简第三方纯 Go 依赖清单**：
  - `modernc.org/sqlite`：纯 Go SQLite 驱动。
  - `gopkg.in/yaml.v3`：Clash/Egern YAML 解析与序列化（配合 `yaml.Node` 保序与 `SetIndent(2)`）。
  - `github.com/dlclark/regexp2`：仅用于**用户自定义算子/模板正则**（支持 JS 前瞻 `(?!...)` 与反向引用，必须强制设置 `MatchTimeout` 防止 ReDoS）；内置固定正则全部改写为标准库 `regexp`（RE2）。
  - `golang.org/x/crypto/argon2`：本地密码哈希（兼容旧 `ADMIN_PASSWORD` 环境变量同时支持 UI 改密持久化）。
  - `golang.org/x/text`：自然数值排序与中文地区 `zh-Hans` 排序支持。
  - **HTTP 路由**：沿用 Go 1.25 标准库增强型 `net/http.ServeMux`（原生支持 `METHOD /api/subscriptions/{id}` 路径参数），零额外路由框架开销。

### 2.2 SQLite WAL 与双连接池策略

针对同一数据库文件 `<data-dir>/misub.db`，严格拆分为 **单写池 + 并发只读池**，彻底杜绝 `SQLITE_BUSY` 写锁竞争同时最大化订阅高并发读性能：

- **统一连接 PRAGMA（通过 DSN `_pragma=` 在每个物理连接建立时注入）**：
  - `PRAGMA journal_mode = WAL;`
  - `PRAGMA busy_timeout = 5000;`
  - `PRAGMA synchronous = NORMAL;`
  - `PRAGMA foreign_keys = ON;`
  - `PRAGMA temp_store = MEMORY;`
  - `PRAGMA cache_size = -16000;`（约 16 MiB 页缓存）
- **写连接池 (`WriterDB`)**：
  - `SetMaxOpenConns(1)`、`SetMaxIdleConns(1)`、`SetConnMaxLifetime(0)`。
  - 所有写入/CAS/迁移事务在 Go 进程内通过单连接自然串行化，多语句原子操作显式使用 `BEGIN IMMEDIATE`。
- **只读连接池 (`ReaderDB`)**：
  - DSN 附加 `mode=ro&_pragma=query_only(ON)`。
  - `SetMaxOpenConns(max(4, runtime.NumCPU()))`、`SetMaxIdleConns(4)`。
  - 订阅拉取、节点列表查询、日志读取等高频读流量走 `ReaderDB`，与写事务无阻塞并发执行。
- **优雅关闭校验点**：退出时先停写协程，再在 `WriterDB` 上执行 `PRAGMA wal_checkpoint(TRUNCATE);` 后关闭连接。

---

## 三、目录分层与未来桌面端（MyGo / WebView）解耦预留

### 3.1 目标目录结构

保持当前 `agents/cmd/worker-agent` 可平滑收敛或与根模块整合，建议统一布局如下（Phase 1 起在单一 `go.mod` 下演进，保留 `cmd/worker` 与现有 Worker 安装脚本兼容）：

```text
├── cmd/
│   ├── master/          # VPS 守护进程入口：解析 flag/env -> 构造 app.Options -> Start + 信号优雅退出
│   ├── worker/          # 节点端守护进程入口（由 agents/cmd/worker-agent 迁入）
│   └── desktop/         # [预留] MyGo / WebView 桌面端外壳：127.0.0.1:0 启动 + 临时 Token + 打开窗口
├── internal/
│   ├── app/             # 核心应用生命周期组装层（App 接口、Start/Shutdown、Addr()）
│   ├── config/          # 环境变量、CLI Flags 与运行配置合并
│   ├── db/              # modernc.org/sqlite 双池、go:embed SQL migrations、VACUUM INTO 快照
│   ├── repo/            # subscriptions/nodes/profiles/settings/cache/logs/agent_* 仓储与内存缓存
│   ├── auth/            # Argon2id/Env 密码校验、Cookie HMAC + Bearer 双模式、TOTP 2FA、限流
│   ├── core/            # 移植自 @misub/core（NodeIR、18+ 协议解析/序列化、算子、DSL、Geo）
│   ├── subscription/    # 移植自 functions/modules/subscription（7 客户端生成、模板引擎、Safe-DNS、缓存）
│   ├── api/             # HTTP 中间件、全部 /api/*、/api/ext/v1/*、/cron/* 与订阅入口路由
│   ├── agent/           # 移植自 agents/cmd/master-agent 与 internal/{xraycfg,singboxcfg,certmgr,snimux,probe,cloudflare,notify}
│   ├── backup/          # JSON v1/v2 导入导出、WebDAV 客户端、热备调度
│   ├── cron/            # 进程内定时调度器（替代 CF Cron Triggers：订阅同步、备份、清理、Token 轮换）
│   └── webui/           # //go:embed all:dist + SPA History Fallback + 缓存头控制
└── testdata/golden/     # Phase 0 固化的黄金测试夹具
```

### 3.2 `internal/app` 生命周期接口设计（桌面端零返工）

所有服务端能力（HTTP 监听、数据库、后台调度器）全部收口于 `internal/app`，严禁在 `cmd/master/main.go` 编写业务逻辑或直接 `os.Exit`：

```go
package app

type AuthMode string

const (
    AuthModeCookie AuthMode = "cookie" // 默认 VPS 浏览器模式
    AuthModeBearer AuthMode = "bearer" // 桌面端 / Headless API 模式
    AuthModeDual   AuthMode = "dual"   // 同时允许 Cookie 与 Bearer Token
)

type Options struct {
    DataDir        string        // 数据目录（存放 misub.db、gh-cache）
    CertsDir       string        // ACME 证书目录
    ListenAddr     string        // 支持 "127.0.0.1:0" 随机端口（桌面端）或 "0.0.0.0:18080"
    AuthMode       AuthMode      // 鉴权模式
    DesktopToken   string        // [桌面端可选] 每次启动生成的随机一次性 Bearer Token，跳过登录页或自动鉴权
    StaticFS       fs.FS         // 默认传入 webui.DistFS，测试可替换
    DevProxyURL    string        // 开发模式可选代理到 Vite (:5173)
    ProbeCoreBin   string        // 可选 sing-box / mihomo 路径
    Repo           string        // GitHub Release 代理允许仓库
}

type App interface {
    Start(ctx context.Context) error    // 初始化 SQLite & 迁移，绑定 net.Listen，启动 HTTP 与后台调度器
    Addr() net.Addr                     // 返回实际绑定地址（如 127.0.0.1:54321）
    BaseURL() string                    // 返回 "http://" + Addr().String()
    Shutdown(ctx context.Context) error // 优雅排空 HTTP -> 停止 Cron/Watcher -> WAL Checkpoint -> 关闭双连接池
}
```

- **未来 `cmd/desktop` 接入方式**：桌面外壳仅需生成 32 字节随机 `DesktopToken` -> 传入 `Options{ListenAddr: "127.0.0.1:0", AuthMode: AuthModeDual, DesktopToken: tok}` 调用 `app.Start(ctx)` -> 用原生 WebView 打开 `app.BaseURL()`（或通过 WebView 请求拦截器注入 `Authorization: Bearer <tok>` / 自动交换 Cookie）-> 窗口关闭时调用 `app.Shutdown(shutdownCtx)`。**零业务代码重复**。

### 3.3 `go:embed` 静态资源托管与路由优先级

1. **打包链路**：`pnpm build` 产出 `./dist/` -> Go 构建前同步（或由 `internal/webui` 直接嵌入）`//go:embed all:dist`。
2. **严格请求分发优先级**（100% 对齐 [functions/app.ts](file:///c:/myProjects/MiSub/functions/app.ts)）：
   - **L0 全局安全与会话中间件**：安全响应头 + CORS（**补全 `PATCH`** 到 `Allow-Methods`）+ CSRF Origin 校验 + `auth_session` 7 天滑动续期。
   - **L1 静态热路径直通**：`GET`/`HEAD` 匹配 `/assets/*`、`/icons/*` 或静态后缀（非 `/api/*`）直接读取 `embed.FS` 并写入 `immutable` / `604800s` 缓存头，**零 SQLite 查询**。
   - **L2 Worker 控制面**：`/api/v1/worker/*`（Worker Bearer Token）。
   - **L3 对外开放 API**：`/api/ext/v1/*`（`settings.externalApi.tokens` Bearer Token）。
   - **L4 管理与公开 API**：`/api/*`（公开接口 -> `AuthMiddleware` -> 细粒度 CRUD、工具与进程内 Agent 接口）。
   - **L5 HTTP Cron 兼容接口**：`/cron`、`/cron/*`（保留外部触发兼容性，同时内部协程按固定周期自动执行）。
   - **L6 动态订阅路径**：匹配 `/{subPath}/{identifier}` 及 `/{subPath}/{identifier}/{name}.conf`（`subPath` 读取自内存缓存的 `settings.profileToken || "sub"`，避开 `profiles` 保留段）。
   - **L7 页面访问控制与 SPA History Fallback**：执行 `evaluatePageAccess`（校验 `/login` / `customLoginPath`、`enablePublicPage`、`/dashboard*` 与伪装策略）-> 若 `embed.FS` 中存在对应文件则直接返回 -> 否则回退返回 `dist/index.html` 并附带 `Cache-Control: no-store, no-cache, must-revalidate`。

### 3.4 Cookie / Bearer Token 双模式鉴权兼容方案

- **浏览器模式（Cookie）**：完全沿用现有 `auth_session`（`${timestampMs}.${hmacHex}`，30 天 TTL，7 天续期）与 `POST /api/login`（支持 Turnstile 与 2FA TOTP），配合 CSRF 同源校验。
- **桌面端 / CLI 模式（Bearer Token）**：当 `AuthMode == AuthModeDual || AuthModeBearer` 时，管理端中间件同时识别 `Authorization: Bearer <token>`（校验 `DesktopToken` 或已配置的 `AdminToken`）；携带合法 `Authorization` 头时自动豁免 CSRF Origin 检查（与现有 `csrfOriginMiddleware` 逻辑一致）。
- **本地密码持久化升级**：优先校验 SQLite `settings['auth']` 中的 Argon2id 哈希（供 VPS 面板改密 / 首次初始化向导使用）；若未设置则回退比对环境变量 `ADMIN_PASSWORD`（完全兼容旧部署习惯）。

---

## 四、统一 SQLite Schema 合并与在线热备方案

### 4.1 单库双域表设计（`<data-dir>/misub.db`）

将原 D1 的 8 张业务表与原 Go Master `master-state.json` 的 17 个状态域合并入同一个 `misub.db`：

1. **业务域 A（原 D1 表，100% 保持表名、列与 JSON 结构兼容）**：
   - `subscriptions`, `nodes`, `profiles`（保留 `custom_id`、`link_id`、`config_version` 与全部索引）
   - `guestbook`, `settings`, `cache`, `access_logs`, `error_reports`
2. **业务域 B（原 Go Master 结构化表，统一 `agent_*` 前缀）**：
   - `agent_workers` (`id PK`, `name`, `region`, `public_host`, `status`, `last_seen`, `data JSON`, `updated_at`)
   - `agent_inbounds` (`id PK`, `worker_id`, `protocol`, `port`, `enabled`, `data JSON`, `updated_at`)
   - `agent_users` (`id PK`, `enabled`, `data JSON`, `updated_at`)
   - `agent_hosts` (`id PK`, `enabled`, `data JSON`, `updated_at`)
   - `agent_global_outbounds` (`id PK`, `enabled`, `data JSON`, `updated_at`)
   - `agent_routing_profiles` (`id PK`, `enabled`, `data JSON`, `updated_at`)
   - `agent_balancers` (`id PK`, `enabled`, `data JSON`, `updated_at`)
   - `agent_worker_state` (`worker_id PK`, `config_version INTEGER`, `default_outbound TEXT`, `outbounds_json TEXT`, `rules_json TEXT`)
   - `agent_managed_certs` (`domain PK`, `email`, `method`, `target_worker_ids_json`, `updated_at`)
   - `agent_kv_config` (`key PK`, `value_json TEXT`, `updated_at` — 存放 `observatory`, `cloudflare`, `notify`)
   - `agent_traffic_history` (`worker_id`, `bucket_ts`, `up`, `down`, `PRIMARY KEY(worker_id, bucket_ts)`)
   - `agent_netdiag_history` (`worker_id`, `ts`, `data_json`, `PRIMARY KEY(worker_id, ts)`)
3. **原子化节点同步（消除胶水）**：在 Go Master 内部执行入站/客户端/用户/端点覆写/Worker 删除操作时，**在同一个 `BEGIN IMMEDIATE` 事务中**同时更新 `agent_*` 表并同步 upsert/delete `nodes` 表中对应 `agent:{inboundId}:{clientId}*` 记录，彻底根除双库状态漂移。

### 4.2 内嵌 Migration 与历史数据平滑导入

- **内嵌 SQL 迁移**：使用 `//go:embed migrations/*.sql`，由 `schema_migrations(version INTEGER PRIMARY KEY, name TEXT, checksum TEXT, applied_at DATETIME)` 管理；启动时在 `WriterDB` 事务内顺序执行未应用的 SQL 文件。
- **旧 `master-state.json` 自动迁移**：启动时若 `agent_workers`/`agent_inbounds` 为空且 `<data-dir>/master-state.json` 存在，自动导入全部 17 个状态域至 `agent_*` 表，并将原文件重命名为 `master-state.json.migrated`。
- **旧 D1 一键迁移导入**：`POST /api/backup/restore`（以及新增迁移向导）同时兼容现有 `misub-backup` v1 JSON 与扩展 `v2`（`scope: 'fullMigration'`，含 `guestbook`、可选密钥与 `configVersion`），先返回 Dry-run 统计与冲突校验，确认后在单次 SQLite 事务中原子落地。

### 4.3 在线热备（`VACUUM INTO` + WebDAV 定时推送）

1. **一致性热快照**：利用 SQLite 原生 `VACUUM INTO '<temp-dir>/misub-<timestamp>.db'`，在不阻塞并发 WAL 读请求的前提下生成去碎片化、单文件自洽的 SQLite 二进制快照。
2. **双形态 WebDAV 推送**：
   - **逻辑 JSON 备份**（保持现有 WebDAV 备份格式与前端恢复列表 100% 兼容，定时任务 `0 2 * * *` 触发）。
   - **全库热备包**（可选推送 `.db.gz` 快照，包含认证、留言、日志与全部 `agent_*` 状态），复用现有 WebDAV `MKCOL` / `PUT` / `PROPFIND` / `DELETE`（按 `retentionCount` 轮转清理旧备份）。

---

## 五、前端零改动契约保障

经逐项核对 `src/lib/http.ts`、`src/constants/api-endpoints.ts`、`src/views/AgentHubView.vue`、`src/components/agents/modals/OnboardHostModal.vue` 等核心前端文件，纯 Go 后端只要严格满足以下契约，即可实现 **前端代码 0 修改直接嵌入运行**：

| 前端契约项 | 前端现状与依赖 | 纯 Go 后端保障措施 |
|---|---|---|
| **API 基准路径与 Cookie** | 所有请求使用相对路径 `/api/...` 与 `credentials: 'include'` | 同源单一二进制直接提供全部 `/api/*` 与静态资源 |
| **登录状态探测 `/api/data`** | 未登录期望返回 `200 { authenticated: false }` 而非 `401` | 严格保持未登录返回 `200 { authenticated: false }` |
| **401 自动拦截** | 任意非登录请求返回 `401` 触发 `misub:unauthorized` 事件 | 未鉴权或 Cookie 失效统一返回 `401`，不透传上游状态码 |
| **409 OCC 冲突弹窗** | `PATCH /api/{subscriptions,nodes,profiles}/:id` 返回 `409 { success: false, code: 'VERSION_CONFLICT', current }` | 在 SQLite `compareAndSwap*` 严格返回完全一致的 JSON 结构 |
| **自定义请求头** | 发送 `X-MiSub-Path`（`public_config`）与 `X-MiSub-Save-Scope: preferences`（`PATCH /api/settings`） | CORS 放行两请求头，后端按原语义处理偏好保存与登录路径判定 |
| **CORS `PATCH` 支持** | 前端更新资源与设置频繁使用 `PATCH` | 修复原 `cors.ts` 漏掉 `PATCH` 的问题，允许 `GET, POST, PUT, PATCH, DELETE, OPTIONS` |
| **AgentHub 零改动兼容** | `AgentHubView.vue` 挂载时先调 `GET /api/agent/config`，若无 `endpoint` 则强制弹窗要求配置；`OnboardHostModal.vue` 用 `endpoint` 拼接 Worker `--master` 启动命令 | Go Master 本地直接实现 `GET /api/agent/config`，始终返回 `{ success: true, config: { enabled: true, endpoint: settings.publicUrl || requestOrigin, hasToken: true } }`，确保页面零弹窗直接可用，且一键接入命令自动填入正确 Master 地址 |
| **TCPing 测速** | `POST /api/nodes/tcping` 原依赖 `cloudflare:sockets`，不可用时返回 501 | Go 侧以标准库 `net.DialTimeout` 原生实现（保留 SSRF 私网拦截），反而解锁全功能可用性 |
| **Turnstile 与 CF 标签** | `public_config` 返回 `enableForLogin: false` 时隐藏组件；`vite.config.js` 注入 `data-cfasync="false"` | 后端按配置下发开关，非 CF 环境忽略 `data-cfasync` 属性无任何副作用 |

**结论**：现有 Vue 前端无需做任何破坏性或适配性修改即可直接打包嵌入 Go Master 二进制运行。
