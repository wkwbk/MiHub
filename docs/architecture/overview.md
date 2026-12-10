---
title: 整体架构与核心机制
description: MiHub 纯 Go 单二进制分层架构（cmd/master、cmd/worker、internal/*、web/embed.go）、net/http 路由管道、7 客户端适配器、NodeIR 与多级缓存策略。
---

# 整体架构与核心机制

## 纯 Go 单二进制与两层拓扑架构

MiHub 采用 **纯 Go（`CGO_ENABLED=0`）单二进制主控 + 轻量无状态节点 Worker + MyGo 跨平台桌面端 + 内嵌 Vue 3 SPA** 的一体自托管架构：

```text
MiHub/
├── cmd/
│   ├── master/                 # 主控单二进制入口（mihub-master，内嵌 WebUI + SQLite + Agent 控制面，含 init/reset-password/reset-path/disable-2fa/info 运维子命令）
│   ├── worker/                 # 受控节点守护进程入口（mihub-worker，Xray-core + sing-box 双引擎）
│   └── desktop/                # 基于 MyGo 的跨平台桌面客户端（内嵌 Master 运行时 + WebView + /_desktop/bootstrap 免密直达）
├── internal/
│   ├── app/                    # 应用生命周期组装（Start / Addr / BaseURL / Shutdown），同时服务 Server 与 Desktop 模式（AuthModeDual）
│   ├── config/                 # 环境变量（MIHUB_* / ADMIN_PASSWORD 等）与 CLI Flag 解析
│   ├── db/                     # modernc.org/sqlite WAL 双连接池、内嵌 SQL 迁移与 VACUUM INTO 热备
│   ├── repo/                   # subscriptions / nodes / profiles / profile_shares / profile_short_links / settings / cache / logs 仓储与内存缓存
│   ├── auth/                   # Argon2/环境变量密码校验、Cookie HMAC + Bearer、TOTP 2FA 与限流
│   ├── core/                   # 统一 NodeIR、18+ 协议解析/序列化、算子链、安全表达式 DSL 与 Geo 元数据
│   ├── subscription/           # 7 客户端生成器、INI/YAML 模板引擎、Safe-DNS、UA 识别与缓存调度
│   ├── api/                    # HTTP 中间件、/api/*、/api/ext/v1/*、/cron/*、订阅入口、多用户分享与 Agent API
│   ├── agent/                  # Agent Hub 控制面、Xray/sing-box 配置生成、多 DNS（Cloudflare/阿里云/DNSPod）/DDNS、ACME 证书、探测与告警
│   ├── backup/                 # JSON v1/v2 导入导出（含分享与短链映射）、WebDAV/R2 同步与快照保护
│   ├── cron/                   # 进程内定时调度器（订阅自动更新、WebDAV 备份、缓存/日志清理）
│   ├── netutil/                # SSRF 防护 HTTP 抓取与原生 TCPing 探测
│   └── webui/                  # 静态资源服务、immutable 缓存头与 SPA History Fallback
├── web/                        # 独立的 Vue 3 + Vite 8 + Tailwind CSS 4 + TypeScript 前端工作区
│   ├── embed.go                # //go:embed all:dist 导出 web.DistFS
│   ├── src/
│   │   ├── core/               # 前端侧 NodeIR/协议工具、纯 TS 类型契约与兼容性分析
│   │   ├── lib/                # http.ts、api.ts、query-client.ts（QUERY_KEYS 集中管理）
│   │   ├── queries/            # @tanstack/vue-query 服务端状态查询与变更钩子
│   │   ├── stores/             # Pinia Store（useDataStore.ts, useSettingsStore.ts 等）
│   │   ├── composables/        # 业务组合式函数
│   │   └── components/modals/  # 统一导入入口 ImportModal.vue 及各领域弹窗
│   └── tests/                  # Vitest 单元测试与 Playwright E2E 测试套件
├── deploy/                     # systemd 单元、Caddy/Nginx 反向代理模板与 Linux 一键安装脚本
├── scripts/build.go            # 纯 Go 跨平台构建工具（构建产物输出至 bin/）
├── testdata/golden/            # 核心引擎与 7 客户端输出的黄金回归测试夹具
└── docs/                       # @mihub/docs — 独立 VitePress + LLMs 文档子包
```

### 依赖隔离约束

- **`cmd/master` 依赖隔离**：`cmd/master` 与服务端核心包严禁引入 `github.com/egoist/mygo`（桌面 WebView 运行时仅限 `cmd/desktop` 引入），保障服务端保持纯无头静态二进制。
- **`cmd/worker` 严格轻量隔离**：`cmd/worker` 仅依赖 `internal/agent/{certmgr,netdiag,netutil,protocol,snimux,stats,sysmon}` 等轻量运行时包，严禁引入 `modernc.org/sqlite`、`golang.org/x/term`、`internal/(core|subscription|backup|cron|repo|api|webui)`、`github.com/wkwbk/MiHub/web` 或 `github.com/egoist/mygo` 等 Master/Desktop 端依赖（由 `go list -deps ./cmd/worker` 验证）。
- **`internal/core` 纯净内核**：`internal/core` 仅处理 `NodeIR` 解析/序列化、算子执行与 DSL 求值，不耦合数据库与 HTTP 上下文。

### 初始化与运维 CLI（`cmd/master`）

`mihub-master` 内置离线运维子命令（均支持 `--data-dir` / `MIHUB_DATA_DIR`，执行完成后即退出，不启动 HTTP 服务）：
- `init [--force]`：首次初始化随机 16 位管理员密码（仅存 Argon2id 哈希）、`cookieSecret`、隐身后台基路径 `panelBasePath`（访问该路径直出登录页，已登录自动跳转 `<panelBasePath>/dashboard`）、默认 `myToken` 与 32 字节随机 `workerToken`，明文凭据仅打印一次到标准输出；
- `reset-password [--password <newpass>]`：重置管理员密码并轮换 `cookieSecret`，强制吊销所有旧会话；
- `reset-path [--path </custom-path>]`：重设或随机重新生成隐身管理后台基路径；
- `disable-2fa`：应急清空已启用的 TOTP 2FA 密钥；
- `info`：查看当前数据目录初始化状态、面板/登录路径与令牌状态（脱敏展示）。

---

## 请求分发管道与多客户端生成器

### 1. 标准库 `net/http.ServeMux` 分层管道（`internal/api/router.go`）

所有 HTTP 请求进入 `Router` 后依次经过以下层级：

```text
Request
  │
  ▼
[0] SecurityHeaders + CORS + CSRF + 会话滑动续期中间件
  │
  ▼
[1] 公共静态资产快速通道               ──▶ /assets/*, /icons/* 等直接读取 web.DistFS（immutable 缓存，零 DB 查询）
  │
  ▼
[2] Worker RPC 与内部控制面            ──▶ /api/v1/worker/*（Worker Bearer Token 鉴权）
  │
  ▼
[3] 对外开放 API 与后台管理 API        ──▶ /api/ext/v1/* | /api/* | /cron/*
  │
  ▼
[4] 动态订阅分发                       ──▶ 匹配 /{subPath}/{identifier}[/{filename}.conf]
  │
  ▼
[5] 公开页访问控制与 SPA 兜底          ──▶ 评估公开页/自定义登录路径/伪装页策略后返回 index.html (no-store)
```

### 2. 7 套内置客户端渲染器（`internal/subscription/`）

根据请求的 `User-Agent` 或 `?target=` 查询参数，订阅管线统一将 `NodeIR` 与 `UnifiedTemplateModel` 渲染为目标格式：

- `clash`（Mihomo / Clash Meta / Clash YAML）
- `singbox`（Sing-Box JSON）
- `surge`（Surge INI，`ver=4` / `ver=5`）
- `loon`（Loon INI）
- `quanx`（Quantumult X）
- `egern`（Egern YAML）
- `shadowrocket`（原生 `.conf` 与自适应 `base64` / `nodes` 明文输出）

---

## 统一节点中间表示（`NodeIR`）

为避免每种入站格式与每种出站客户端之间产生 $N \times M$ 的耦合转换代码，MiHub 在 `internal/core` 与 `web/src/core/types.ts` 中定义了规范化的 **`NodeIR`**：

```text
  入站格式 (URI / Clash YAML / Surge / Quantumult X / V2RayN / Sing-Box)
                                │
                                ▼
                           [ NodeIR ]
           ├── 基础字段: id, name, protocol (18 种), server, port, udp, tfo, dialerProxy
           ├── auth:     uuid, password, username, cipher, alterId, psk, token, flow, ...
           ├── transport: type (tcp/ws/grpc/http/h2/quic/httpupgrade/xhttp/udp), path, host, headers, xhttpOpts
           ├── tls:      enabled, security (none|tls|reality), sni, alpn, fingerprint, reality, ech
           ├── protocolParams & sourceUrl
           └── metadata: region, regionZh, regionCode, flag, cleanName, tags
                                │
                                ▼
  出站格式 (Clash / Sing-Box / Surge / Loon / QuanX / Egern / Shadowrocket / Base64)
```

- 涵盖 `ss`、`ssr`、`vmess`、`vless`、`trojan`、`hysteria`、`hysteria2`、`tuic`、`anytls`、`snell`、`socks5`、`http`、`https`、`wireguard`、`naive+https`、`naive+quic`、`naive+http`、`mierus` 共 18 种标准化协议。

---

## 多级缓存机制与保护策略

MiHub 在「内存与 SQLite 仓储层」以及「订阅响应层」分别构建了缓存与防护机制：

### 1. SQLite WAL 双连接池与内存缓存（`internal/db` & `internal/repo`）

- **单写池 + 并发只读池**：同一 `<data-dir>/mihub.db` 拆分为 `Writer`（`MaxOpenConns=1`，多语句写入走 `BEGIN IMMEDIATE`）与 `Reader`（`mode=ro&_pragma=query_only(ON)`，并发读不阻塞写事务）。
- **乐观并发控制（OCC）**：`subscriptions`、`nodes`、`profiles` 均维护 `config_version`，局部编辑通过 `CompareAndSwap*` 检测并发冲突，冲突时返回 `409 Conflict`。
- **高频读缓存**：`CacheRepo` 与进程内 TTL 缓存配合 Single-Flight 合并，降低高频订阅拉取时的重复上游请求与数据库写入。

### 2. 订阅防刷、冷启动防击穿、公开预览与超时保护

- **请求防刷层（`subFetchMinInterval` / `subFetchLimitMode`）**：
  - `cache` 模式：在最小拉取间隔内优先复用缓存结果，不回源也不报错。
  - `strict` 模式：按订阅作用域 + 客户端 IP 冷却计数，间隔内直接返回 `429 Too Many Requests`（附 `Retry-After` 与 `X-MiHub-Rate-Limit: strict`）。
- **冷启动与刷新保护**：单源抓取默认 `15000ms` 超时；当开启 `enableNodeCache` 且上游异常返回节点数骤降时，拒绝覆盖保护性节点缓存并自动回退历史可用节点。
- **公开预览 `/api/public/preview`**：
  - **`60s` 响应缓存**：按订阅组 ID 与 `updatedAt` 缓存预览结果，减少高频预览时的重复计算。
  - **单 IP 限流保护**：限制单 IP 每 `60s` 最多请求 **`20` 次**，超限返回 `429` 并附带 `Retry-After` 与 `X-MiHub-Rate-Limit: public-preview` 响应头。
