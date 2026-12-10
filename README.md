# MiHub

<div align="center">

**基于纯 Go（`CGO_ENABLED=0`）+ 内嵌 Vue 3 + SQLite WAL 的自托管单二进制订阅管理面板与 Agent Hub 编排控制面。**

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3.x-green.svg)](https://vuejs.org/)
[![SQLite WAL](https://img.shields.io/badge/Storage-SQLite%20WAL-003B57.svg)](https://sqlite.org/)

[功能特性](#功能特性) • [快速开始](#快速开始vps-单二进制) • [部署配置](#部署配置) • [项目结构](#项目结构) • [本地开发](#本地开发) • [文档导航](#文档导航)

</div>

---

## 项目简介

MiHub（`github.com/wkwbk/MiHub`）帮助你统一管理上游机场订阅与手动节点，自由组合成订阅组（Profiles），通过可视化算子管道清洗与重命名节点，集中管控分布在不同 VPS 上的 `mihub-worker` 节点代理，并面向多客户端输出即用型订阅配置——全部能力收敛于**单个零 CGO 的 Go 二进制文件（`mihub-master`）**，内置编译后的 Vue 3 静态前端（`web/embed.go`）与本地 SQLite WAL 持久化存储（`mihub.db`）。

## 界面预览

<div align="center">

| 现代布局 | 经典布局 |
|------|------|
| ![现代布局](images/1.png) | ![经典布局](images/2.png) |

</div>

## 功能特性

- **单二进制全栈交付**：`mihub-master` 通过 `web.DistFS` 直接内嵌 `web/dist` 编译产物，统一托管 `/api/*`、`/api/ext/v1/*`、`/cron/*`、动态订阅路由与 WebUI，并在进程内自动运行定时任务调度器。
- **SQLite WAL 持久化（`modernc.org/sqlite`）**：单写池 + 并发只读池架构，配合 `WAL`、`BEGIN IMMEDIATE` 事务、全链路乐观并发控制（资源 / 订阅组 / 系统设置 `config_version` + `409 VERSION_CONFLICT` 冲突自动同步）以及在线 `VACUUM INTO` gzip 热备份。
- **多协议订阅与节点引擎**：纯 Go 实现，支持 Shadowsocks / SS2022、VMess、VLESS（含 REALITY / XHTTP）、Trojan、Hysteria1/2、TUIC、Snell、WireGuard、AnyTLS、Mieru、NaiveProxy、HTTPS 与 SOCKS5，内置定时节点探活与核心能力目录 SSOT 自动对齐。
- **多客户端自适应输出与分享管控**：原生生成 Clash / Mihomo YAML（支持自定义模板与可视规则集）、Sing-Box JSON、Surge、Loon、Quantumult X、Egern、Shadowrocket、V2rayN/V2rayNG 与 Base64 输出；支持算子链（过滤、正则重命名、安全表达式 DSL、多级排序、智能去重）、UA 预检模拟、Sink 短链与独立订阅分享（按分享限流、单 IP 踢出、批量清理与访问日志过滤）。
- **Agent Hub 与受控 Worker**：跨多台 VPS 管控轻量无状态 `mihub-worker`（Xray-core + sing-box 双引擎，支持 `pull` / `listen` 双向接入），内置主机分组、服务端 sing-box `geosite`/`geoip` `.srs` 路由自动对齐、Worker 侧 Reality 扫描、在线 IP 实时查看与踢下线、多 DNS 服务商（Cloudflare / 阿里云 DNS / DNSPod）、Worker 公网 IP 周期探测与 DDNS 自动同步、ACME DNS-01 集中签发/分发与面板 TLS 复用，并在单事务内原子同步节点至订阅库。
- **安全与运维闭环**：Argon2id 密码哈希、HMAC-SHA256 HttpOnly 会话、TOTP 2FA 双因素认证、Turnstile 人机校验、集中式 SSRF 外发网络策略、审计日志与结构化轮转日志、Telegram Bot（Webhook / Long Polling 双模式及 `/workers`/`/certs`/`/restart` 运维指令）、WebDAV 与 Cloudflare R2 自动云端备份及 JSON/SQLite 备份恢复。

## 快速开始（VPS 单二进制）

推荐使用 [`deploy/scripts/mihub.sh`](deploy/scripts/mihub.sh) 提供的极简安全加固 Linux `systemd` 一键安装脚本（底层委托 `mihub-master ctl`，自动安装全局管理命令 `mihub`，强制 SHA-256 校验二进制，创建低权限 `mihub` 用户，通过 `mihub-master init` 一次性生成随机密码与隐身登录路径，并提供 4 种 HTTPS 引导：**绑定域名自动 HTTPS**、**无域名公网 IP 证书（Let's Encrypt `shortlived`）**、**自定义证书路径**或跳过保持纯本地回环）：

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub.sh -o mihub.sh
sudo bash mihub.sh
```

安装完成后随时运行 `mihub` 打开运维菜单（升级 Master/Worker、通过 `mihub https` 配置或切换域名与公网 IP HTTPS 反代、查看服务状态与登录路径、查看实时日志、重置管理员密码、重置登录路径、紧急关闭 2FA、`mihub disable-tls` 应急恢复或卸载）。采用无域名公网 IP 证书时（需 Caddy `v2.10+`，默认随机高位端口 `20000-50000` 避开 443 冲突，或可选 `443`），请放行 `80/tcp` 与所选 HTTPS 端口，并**切勿删除 `/var/lib/caddy`**（证书有效期约 6.6 天自动续期）。

如需手动运行，也可从 [GitHub Releases](https://github.com/wkwbk/MiHub/releases) 下载对应架构的 `mihub-master`（或源码构建 `go run ./scripts/build.go -target master`）：

```bash
chmod +x mihub-master-linux-amd64
./mihub-master-linux-amd64 init --data-dir /var/lib/mihub
./mihub-master-linux-amd64 --listen 127.0.0.1:18080 --data-dir /var/lib/mihub
```

Master 默认仅监听 `127.0.0.1:18080`，建议前置 Caddy / Nginx、Cloudflare Tunnel 或 SSH 隧道（`ssh -L 18080:127.0.0.1:18080 root@<VPS_IP>`）暴露面板，相关模板位于 [`deploy/`](deploy/)。

## 部署配置

### Docker Compose 部署

仓库在 `deploy/docker/master/`（`Dockerfile`、`docker-compose.yml`、`entrypoint.sh`）与 `deploy/docker/worker/`（`Dockerfile` 含 Xray-core + sing-box、`docker-compose.yml`）提供了多阶段构建与标准 Compose 模板：

```bash
# 源码构建并启动 Master（首次启动未设置 ADMIN_PASSWORD 时自动执行 init 并将初始凭据打印至容器日志）
cd deploy/docker/master
docker compose up -d --build
docker compose logs -f mihub-master

# 若仅单独下载 docker-compose.yml 使用 GHCR 预构建镜像部署（默认持久化至 ./data）：
# docker compose up -d

# 如需挂载宿主机自定义 TLS 证书直出 HTTPS（或在后台「系统设置 -> 面板 HTTPS 与自定义证书」配置并重启生效）：
# 1) 在 deploy/docker/master/docker-compose.yml 中挂载证书目录，例如：/etc/letsencrypt/live/panel.example.com:/certs:ro
# 2) 设置 MIHUB_TLS_CERT=/certs/fullchain.pem、MIHUB_TLS_KEY=/certs/privkey.pem，或在 WebUI 中填写路径
#    证书续签后 5 秒内自动热重载；若证书异常导致容器无法启动，可设 MIHUB_DISABLE_TLS=true 应急回退纯 HTTP。

# 可选：启动配套 Caddy 自动 HTTPS 反代（在 deploy/docker/master 目录下执行）
docker compose --profile caddy up -d
```

部署容器化 Worker（`host` 网络模式 + `NET_ADMIN` 权限，支持 `pull` 与 `listen` 模式）：

```bash
cd deploy/docker/worker
MIHUB_MASTER_URL=https://panel.example.com \
MIHUB_WORKER_TOKEN=<WORKER_TOKEN> \
MIHUB_PUBLIC_HOST=<VPS_IP_OR_DOMAIN> \
docker compose up -d --build
```

### 常用环境变量与命令行参数

- `mihub-master init` / `ADMIN_PASSWORD`：生产环境推荐使用 `mihub-master init` 一次性初始化 Argon2id 随机密码、隐身后台基路径 `panelBasePath`（默认 `/panel`，访问该路径直出登录页，已登录自动跳转 `<panelBasePath>/dashboard`）、全局订阅 Token 与 Worker Token；Docker / CI / E2E 或开发测试也可直接设置 `ADMIN_PASSWORD`。
- `COOKIE_SECRET`：可选的 HMAC 会话签名密钥（省略时自动生成并持久化至 SQLite `settings` 表）。
- `MIHUB_LISTEN` / `--listen`：HTTP 监听地址（默认 `127.0.0.1:18080`）。
- `MIHUB_DATA_DIR` / `--data-dir`：存放 `mihub.db`、运行日志与 Master 数据的目录（默认 `./data/master`，systemd 安装使用 `/var/lib/mihub`）。
- `MIHUB_CERTS_DIR` / `--certs-dir`：集中式 ACME TLS 证书存储目录（默认 `<dataDir>/certs`）。
- `MIHUB_TLS_CERT` / `--tls-cert` 与 `MIHUB_TLS_KEY` / `--tls-key`：可选的面板原生 HTTPS 证书与私钥 PEM 文件路径（支持文件变更 5 秒自动热重载；也可留空并在 WebUI「系统设置」中配置并通过进程内平滑重启切换 HTTP / HTTPS）。
- `MIHUB_DISABLE_TLS` / `--disable-tls`：设为 `true` 时强制禁用面板原生 TLS（也可执行 `mihub-master disable-tls` 或 `mihub disable-tls` 应急恢复纯 HTTP）。
- `MIHUB_PUBLIC_URL`：可选的对外公开 HTTPS 访问入口（域名或 `https://<公网IP>:<端口>`，省略时自动根据请求头推导），用于生成主机接入命令与 Telegram Webhook 回调地址。
- `MIHUB_WORKER_TOKEN` / `--worker-token`：可选的 Worker 接入认证 Token 覆盖（未传时自动从 SQLite 读取或生成并持久化）。
- `MIHUB_PROBE_CORE_BIN` / `--core-bin` 与 `MIHUB_PROBE_XRAY_BIN` / `--xray-bin`：可选的 `sing-box` / `xray` 探活内核路径覆盖（亦可在面板「探测内核管理」中在线安装与切换）。
- `MIHUB_REPO` / `--repo` 与 `GITHUB_TOKEN`：可选的 Master 发布中继仓库（默认 `wkwbk/MiHub`）与只读 GitHub Token（亦可在面板设置中配置 GitHub Token 与代理前缀，用于提升版本检查与内核/Worker 下载速率上限）。
- `CRON_SECRET`：可选的外部触发 `/cron/*` 的 Bearer / `?secret=` 鉴权密钥（默认已由进程内调度器自动执行）。
- `CORS_ORIGINS`：可选的以逗号分隔的允许跨域浏览器 Origin 白名单（同源反代部署无需填写）。
- `TURNSTILE_SITE_KEY`、`TURNSTILE_SECRET_KEY`：可选的登录页与留言板 Cloudflare Turnstile 人机校验密钥。
- `DISABLE_LOGIN_TURNSTILE` / `DISABLE_LOGIN_2FA`：设为 `true` 时分别可紧急跳过后台登录 Turnstile 验证或 TOTP 2FA 验证。
- `MIHUB_LOG_LEVEL` / `--log-level`、`MIHUB_LOG_FORMAT` / `--log-format`、`MIHUB_LOG_DIR` / `--log-dir`、`MIHUB_LOG_HTTP_ALL` / `--log-http-all`（及轮转参数 `MIHUB_LOG_MAX_SIZE_MB`、`MIHUB_LOG_MAX_BACKUPS`、`MIHUB_LOG_MAX_AGE_DAYS`）：结构化日志级别（`debug`/`info`/`warn`/`error`）、格式（`text`/`json`）与轮转目录配置。
- `MIHUB_PPROF_LISTEN` / `--pprof-listen`：可选的 Go `pprof` 调试监听地址（例如 `127.0.0.1:6060`，默认关闭）。
- `--allow-private-fetch`（`MIHUB_ALLOW_PRIVATE_FETCH=true`）：仅用于本地开发与 E2E 测试，允许抓取回环/私网地址上游；生产环境务必保持 `false`。

## 项目结构

```text
├── cmd/
│   ├── desktop/         # 基于 MyGo 的跨平台桌面客户端入口 (mihub-desktop)
│   ├── master/          # 单二进制全栈服务入口与子命令 (mihub-master)
│   └── worker/          # 极致轻量的无状态 VPS 节点代理 (mihub-worker，严格依赖隔离)
├── internal/
│   ├── agent/           # Agent Hub 控制面、Xray/sing-box 配置生成、多 DNS、ACME、探活与遥测
│   ├── api/             # HTTP 中间件、/api/*、/api/ext/v1/*、/cron/* 与订阅/分享路由
│   ├── app/             # 应用生命周期组装（Start / Shutdown / 面板 TLS 热重载）
│   ├── auth/            # Argon2id 密码哈希、Cookie/Bearer 鉴权、TOTP 2FA 与限流
│   ├── backup/          # JSON v1/v2 备份导入导出、SQLite 热备与 WebDAV / R2 同步
│   ├── config/          # 环境变量与命令行参数解析
│   ├── core/            # NodeIR、18+ 协议解析与序列化、算子链与安全 DSL
│   ├── cron/            # 进程内定时任务调度器（订阅刷新、探活、备份、证书续期等）
│   ├── ctl/             # `mihub-master ctl` Linux systemd 安装与运维菜单实现
│   ├── db/              # modernc.org/sqlite WAL 双连接池与内嵌 SQL 迁移 (0001-0010)
│   ├── geoip/           # 节点与公网 IP 地理位置/ASN 查询
│   ├── httpx/           # 统一 HTTP 响应信封、错误码与敏感信息脱敏工具
│   ├── logging/         # 分级结构化轮转日志与可选 pprof 诊断服务
│   ├── netutil/         # 集中式 SSRF 出站策略、连接池 HTTP Client 与 TCPing 探测
│   ├── releaseutil/     # GitHub Release 拉取、受限流式下载与 SHA-256 校验原语
│   ├── repo/            # SQLite 数据仓储（含 OCC 乐观锁）、分享/短链与内存缓存
│   ├── subscription/    # 多客户端生成器、INI/YAML 模板引擎、Safe-DNS 与并发拉取
│   ├── telegram/        # Telegram Bot Webhook / Long Polling 服务与交互命令
│   ├── webui/           # 导入 web.DistFS 的静态资源服务与 SPA 兜底
│   └── workerinstall/   # Worker 安装脚本与 systemd 单元渲染原语
├── web/                 # 独立的 Vue 3 + Vite 8 + Tailwind CSS 4 前端工作区
│   ├── embed.go         # //go:embed all:dist 导出 web.DistFS
│   ├── dist/            # 生产构建输出目录（Git 跟踪占位 index.html）
│   ├── src/             # Vue 组件、Pinia Store、TanStack Query 服务与 i18n
│   └── tests/           # Vitest 单元测试与 Playwright E2E 测试套件
├── deploy/              # Docker、systemd 服务单元、Caddy/Nginx 模板与 Linux 引导脚本
├── docs/                # VitePress 用户指南、架构设计与外部 API 文档站
├── scripts/
│   ├── build.go         # 纯 Go 跨平台构建工具（产物输出至 bin/）
│   └── gen-core-catalog.go # 从 Go 核心注册表生成前端 core-catalog.generated.json（SSOT）
├── testdata/golden/     # Go 核心引擎与订阅转换的黄金回归测试夹具
├── Makefile             # 常用开发、构建、测试、静态检查与 E2E 目标
└── go.mod               # Go 模块：github.com/wkwbk/MiHub
```

## 本地开发

同时启动 Go Master 后端与 Vite 热更新开发服务器（`web/vite.config.js` 会自动将 `/api`、`/cron` 与订阅路径代理至 `http://127.0.0.1:18080`）：

```bash
# 终端 1：Go Master API + SQLite
ADMIN_PASSWORD=dev-password go run ./cmd/master

# 终端 2：Vite 前端 HMR
cd web
pnpm install
pnpm dev
```

常用仓库根目录命令：

```bash
go run ./scripts/build.go -target master   # 构建内嵌前端的 mihub-master 到 ./bin/
go run ./scripts/build.go -target all      # 构建 mihub-master + mihub-worker 到 ./bin/
go run ./scripts/build.go -target desktop  # 构建内嵌前端的 mihub-desktop 到 ./bin/
go run ./scripts/gen-core-catalog.go       # 同步 Go 内核能力目录至前端 generated JSON
CGO_ENABLED=0 go vet ./...                 # Go 代码库零 CGO 静态检查
CGO_ENABLED=0 go test -count=1 ./...       # 运行全部 Go 单元测试与黄金夹具回归测试
CGO_ENABLED=1 go test -race -count=1 ./... # 运行 Go 并发竞争检测
make e2e                                   # 构建 Go Master 并执行 Playwright E2E 套件
```

### 桌面客户端（MyGo）

`cmd/desktop` 基于纯 Go 模式的 MyGo 封装 `internal/app` 与内嵌 Vue 3 前端（`web/embed.go`），通过系统原生 WebView（Windows WebView2 / macOS WKWebView / Linux WebKitGTK）与系统托盘运行，无需引入 Bun。

```bash
# 本地启动（使用内嵌 web/dist；配合 Vite 热更新可设置 MIHUB_DEV_PROXY_URL=http://127.0.0.1:5173）
make dev-desktop

# 构建独立桌面端二进制到 ./bin/mihub-desktop(.exe)
make build-desktop

# 使用 MyGo CLI 进行跨平台桌面打包（需先构建 web/dist！）
pnpm --dir web build
go tool mygo build -platform windows/amd64 ./cmd/desktop
# 支持的目标平台示例：darwin/universal, linux/amd64, linux/arm64
```

前端目录（`web/`）常用命令：

```bash
cd web
pnpm typecheck                             # 运行 tsc 与 vue-tsc 类型检查
pnpm lint                                  # 运行 oxlint 静态检查（零告警）
pnpm test                                  # 运行前端 Vitest 单元测试
pnpm build                                 # 构建生产包至 web/dist/
pnpm test:e2e                              # 运行 Playwright E2E 测试
```

## 文档导航

- **使用与部署指南**
  - [快速开始与部署指南](docs/guide/getting-started.md)
  - [部署脚本与反向代理模板](deploy/README.md)
  - [节点与订阅组管理](docs/guide/nodes-and-profiles.md)
  - [订阅转换、算子管道与规则模板](docs/guide/subscription-and-operators.md) • [DSL 表达式手册](docs/guide/dsl-cookbook.md) • [模板与规则](docs/guide/templates-and-rules.md)
  - [协议与客户端兼容性](docs/guide/protocols-and-compatibility.md)
  - [公开页面与安全配置](docs/guide/public-page-and-security.md)
  - [云端备份（WebDAV / R2）与 Telegram Bot](docs/guide/webdav-and-telegram.md)
  - [GitHub 代理、日志与可观测性](docs/guide/github-proxy-and-observability.md)
  - [常见问题与排障](docs/guide/faq-and-troubleshooting.md)
- **架构与开发参考**
  - [整体架构与核心机制](docs/architecture/overview.md)
  - [SQLite 数据库表结构与迁移说明](docs/architecture/database-schema.md)
  - [代码规范与架构约定](docs/architecture/coding-standards.md)
  - [测试与贡献指南](docs/architecture/testing-and-contributing.md)
  - [外部 Open API 参考](docs/api/external-api.md)
  - [黄金回归测试夹具说明](testdata/golden/README.md)

## 开源协议

基于 MIT License 开源，详见 [LICENSE](LICENSE)。
