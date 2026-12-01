# MiHub

> English documentation: [README.md](README.md)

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

| 登录界面 | 管理控制台 |
|------|-----------|
| ![登录界面](images/1.png) | ![管理控制台](images/2.png) |

</div>

## 功能特性

- **单二进制全栈交付**：`mihub-master` 通过 `web.DistFS` 直接内嵌 `web/dist` 编译产物，统一托管所有 `/api/*`、`/cron/*`、动态订阅路由与 WebUI，并在进程内自动运行定时任务调度器。
- **SQLite WAL 持久化（`modernc.org/sqlite`）**：采用单写池 + 并发只读池架构，配合 `WAL`、`BEGIN IMMEDIATE` 事务、乐观并发控制（`config_version`）以及在线 `VACUUM INTO` gzip 热备份。
- **多协议订阅与节点引擎**：纯 Go 实现，支持 Shadowsocks / SS2022、VMess、VLESS（含 REALITY / XHTTP）、Trojan、Hysteria1/2、TUIC、Snell、WireGuard、AnyTLS、Mieru、NaiveProxy、HTTPS 与 SOCKS5。
- **多客户端自适应输出**：原生生成 Clash / Mihomo YAML、Sing-Box JSON、Surge、Loon、Quantumult X、Egern、Shadowrocket、V2rayN/V2rayNG 与 Base64 输出，搭配可视化算子链（过滤、正则重命名、安全表达式 DSL、多级排序、智能去重）。
- **Agent Hub 与受控 Worker**：内置控制面可跨多台 VPS 管理轻量无状态 `mihub-worker` 节点代理（Xray-core + sing-box 双引擎），并在单事务内原子同步节点至订阅库。
- **安全与运维闭环**：Argon2 / 环境变量密码校验、HMAC-SHA256 HttpOnly 会话、TOTP 2FA 双因素认证、Turnstile 人机校验、SSRF 防护抓取、Telegram Bot Webhook 与推送、WebDAV 自动备份以及 v1/v2 备份导入兼容。

## 快速开始（VPS 单二进制）

从 [GitHub Releases](../../releases) 下载对应平台架构的 `mihub-master`，或从源码构建 `go run ./scripts/build.go -target master`（或 `make build-master`）：

```bash
chmod +x mihub-master-linux-amd64
export ADMIN_PASSWORD="your-strong-admin-password"
export MIHUB_PUBLIC_URL="https://sub.example.com"
./mihub-master-linux-amd64 \
  --listen 127.0.0.1:18080 \
  --data-dir /var/lib/mihub
```

或者使用 [`deploy/scripts/install.sh`](deploy/scripts/install.sh) 提供的交互式 Linux `systemd` 一键安装脚本：

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

建议在 `127.0.0.1:18080` 前置 Caddy 或 Nginx 负责 HTTPS TLS 终端，可直接使用的反向代理与 `systemd` 配置模板位于 [`deploy/`](deploy/)。

## 部署配置

### 常用环境变量与命令行参数

- `ADMIN_PASSWORD`（Cookie 登录**必填**）：管理员后台密码；未配置时登录接口默认 fail-closed 拒绝登录。
- `COOKIE_SECRET`：可选的 HMAC 会话签名密钥（省略时自动生成并持久化至 SQLite `settings` 表）。
- `MIHUB_MASTER_LISTEN` / `--listen`：HTTP 监听地址（默认 `127.0.0.1:18080`）。
- `MIHUB_MASTER_DATA` / `--data-dir`：存放 `mihub.db` 与 Master 运行数据的目录（默认 `./data/master`）。
- `MIHUB_PUBLIC_URL`：对外公开访问的 HTTPS 域名，用于生成订阅链接与 Telegram Webhook 回调地址。
- `MIHUB_MASTER_TOKEN` / `--token` 与 `MIHUB_WORKER_TOKEN` / `--worker-token`：Agent Hub 控制面与 Worker 认证 Token。
- `CRON_SECRET`：可选的外部触发 `/cron/*` 的 Bearer / `?secret=` 鉴权密钥（默认已由进程内调度器自动执行）。
- `CORS_ORIGINS`：以逗号分隔的允许跨域浏览器 Origin 白名单。
- `TURNSTILE_SITE_KEY`、`TURNSTILE_SECRET_KEY`：可选的 `/login` 登录页 Cloudflare Turnstile 人机校验密钥。
- `--allow-private-fetch`（`MIHUB_ALLOW_PRIVATE_FETCH=true`）：仅用于本地开发与 E2E 测试，允许抓取回环/私网地址上游；生产环境务必保持 `false`。

## 项目结构

```text
├── cmd/
│   ├── desktop/         # 基于 MyGo 的跨平台桌面客户端入口 (mihub-desktop)
│   ├── master/          # 单二进制全栈服务入口 (mihub-master)
│   └── worker/          # 极致轻量的无状态 VPS 节点代理 (mihub-worker)
├── internal/
│   ├── agent/           # Agent Hub 控制面、Xray/sing-box 配置生成与 Worker 协同
│   ├── api/             # HTTP 中间件、/api/*、/api/ext/v1/*、/cron/* 与订阅路由
│   ├── app/             # 应用生命周期组装（Start / Shutdown）
│   ├── auth/            # 密码哈希、Cookie/Bearer 鉴权、TOTP 2FA 与限流
│   ├── backup/          # JSON v1/v2 备份导入导出、SQLite 热备与 WebDAV 同步
│   ├── config/          # 环境变量与命令行参数解析
│   ├── core/            # NodeIR、18+ 协议解析与序列化、算子链与安全 DSL
│   ├── cron/            # 进程内定时任务调度器
│   ├── db/              # modernc.org/sqlite WAL 双连接池与内嵌 SQL 迁移
│   ├── netutil/         # SSRF 安全抓取与 TCPing 探测工具
│   ├── repo/            # SQLite 数据仓储与内存缓存
│   ├── subscription/    # 7 客户端生成器、INI/YAML 模板引擎与 Safe-DNS
│   └── webui/           # 导入 web.DistFS 的静态资源服务与 SPA 兜底
├── web/                 # 独立的 Vue 3 + Vite 8 + Tailwind CSS 4 前端工作区
│   ├── embed.go         # //go:embed all:dist 导出 web.DistFS
│   ├── dist/            # 生产构建输出目录（Git 跟踪占位 index.html）
│   ├── src/             # Vue 组件、Pinia Store、Query 服务与 i18n
│   └── tests/           # Vitest 单元测试与 Playwright E2E 测试套件
├── deploy/              # systemd 服务单元、Caddy/Nginx 模板与 Linux 安装脚本
├── scripts/
│   └── build.go         # 纯 Go 跨平台构建工具（产物输出至 bin/）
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
go vet ./...                               # Go 代码库静态检查
go test -count=1 ./...                     # 运行全部 Go 单元测试与黄金夹具回归测试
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
pnpm lint                                  # 运行 oxlint 静态检查
pnpm test                                  # 运行前端 Vitest 单元测试
pnpm build                                 # 构建生产包至 web/dist/
pnpm test:e2e                              # 运行 Playwright E2E 测试
```

## 文档导航

- [纯 Go 单二进制架构蓝图](docs/architecture/pure-go-architecture.md)
- [部署脚本与反向代理模板](deploy/README.md)
- [English README](README.md)

## 开源协议

基于 MIT License 开源，详见 [LICENSE](LICENSE)。
