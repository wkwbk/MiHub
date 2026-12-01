---
title: 快速开始与部署
description: MiHub 项目简介、核心特性、纯 Go 单二进制（mihub-master）+ SQLite WAL 部署步骤（含 systemd 脚本、环境变量与反向代理）及本地开发指南。
---

# 快速开始与部署

## 项目简介与核心特性

MiHub 是一个面向个人与小团队的轻量级自托管代理订阅管理、多客户端转换与 Agent Hub 控制面平台，采用 **纯 Go（`CGO_ENABLED=0`）单二进制 (`mihub-master`) + 内嵌 Vue 3 + 本地 SQLite WAL (`mihub.db`)** 架构。

### 核心能力

- **单二进制全栈交付**：`mihub-master` 通过 `web.DistFS` 内嵌编译后的 Vue 3 前端静态资源，统一承载 HTTP API、动态订阅分发、WebUI 与进程内定时调度器。
- **订阅与节点分离管理**：上游机场订阅与手动节点独立存储，支持备注、自定义 User-Agent、按标签筛选、拖拽排序及流量/到期信息统计。
- **订阅组（Profiles）与嵌套组合**：将多个上游订阅、手动节点乃至其他订阅组（`subProfiles`）自由组合，生成按场景隔离的专属订阅地址。
- **流式算子链（Operator Chain）**：提供 `filter`、`rename`、`script`（声明式安全 DSL）、`sort`、`dedup` 五类可编排算子，支持订阅级与订阅组级覆盖。
- **多协议解析与 7 客户端输出**：原生支持 Shadowsocks / SS2022、SSR、VMess、VLESS（含 REALITY / XHTTP）、Trojan、Hysteria1/2、TUIC、AnyTLS、Snell、SOCKS5、HTTP/HTTPS、WireGuard、NaiveProxy、Mieru 等协议，输出 Clash / Mihomo、Sing-Box、Surge、Loon、Quantumult X、Egern、Shadowrocket 及 `base64` / `nodes` 明文。
- **Agent Hub 与受控 Worker**：内置控制面可管理分布在多台 VPS 上的轻量 `mihub-worker` 代理节点（Xray-core + sing-box），并在单事务内原子同步节点至订阅库。
- **SQLite WAL 持久化**：基于 `modernc.org/sqlite` 构建单写池 + 并发只读池与乐观并发控制（`config_version`），支持 `VACUUM INTO` 在线热备。

---

## 一键部署到 VPS（推荐）

### 方式 A：Linux `systemd` 一键安装脚本

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

脚本支持交互式安装或升级 `mihub-master` 与 `mihub-worker`，自动创建系统服务并生成 `/etc/mihub/` 环境配置文件。

### 方式 B：手动运行二进制

从 [GitHub Releases](../../releases) 下载对应平台架构的 `mihub-master`（或从源码通过 `go run ./scripts/build.go -target master` 构建）：

```bash
chmod +x mihub-master-linux-amd64
export ADMIN_PASSWORD="your-strong-admin-password"
export MIHUB_PUBLIC_URL="https://sub.example.com"
./mihub-master-linux-amd64 \
  --listen 127.0.0.1:18080 \
  --data-dir /var/lib/mihub
```

生产环境建议在 `127.0.0.1:18080` 前置 **Caddy** 或 **Nginx** 作为 HTTPS TLS 反向代理，可直接使用的配置模板与 `systemd` 单元见 [`deploy/`](../../deploy/README.md)。

---

## 环境变量与命令行参数清单

| 变量名 / Flag | 默认值 | 是否必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `ADMIN_PASSWORD` | 无 | **Cookie 登录必填** | 后台管理员登录密码。系统采用 fail-closed 策略，未配置时拒绝登录；也可在面板中升级为本地 Argon2id 哈希持久化。 |
| `COOKIE_SECRET` | 自动生成 | 推荐 | 会话 Cookie HMAC-SHA256 签名密钥（省略时自动生成并持久化至 SQLite `settings` 表）。 |
| `MIHUB_MASTER_LISTEN` / `--listen` | `127.0.0.1:18080` | 可选 | HTTP 服务监听地址。 |
| `MIHUB_MASTER_DATA` / `--data-dir` | `./data/master` | 可选 | SQLite 数据库（`mihub.db`）与运行数据存储目录。 |
| `MIHUB_MASTER_CERTS_DIR` / `--certs-dir` | `./certs` | 可选 | 集中式 ACME DNS-01 TLS 证书存储目录。 |
| `MIHUB_PUBLIC_URL` | 空 | 推荐 | 对外公开 HTTPS 域名，用于生成订阅链接与 Telegram Bot Webhook 回调地址。 |
| `MIHUB_MASTER_TOKEN` / `--token` | `dev-master-token` | 生产推荐修改 | Agent Hub 管理认证 Bearer Token。 |
| `MIHUB_WORKER_TOKEN` / `--worker-token` | 同 `--token` | 生产推荐修改 | `mihub-worker` 注册与心跳认证 Token。 |
| `CRON_SECRET` | 空 | 可选 | 外部 HTTP 调用 `/cron/*` 接口时的鉴权密钥（默认已由进程内调度器自动运行定时任务）。 |
| `GITHUB_TOKEN` | 空 | 可选 | 只读 GitHub Token，提升版本检查与客户端版本号代理的 API 速率上限。 |
| `TURNSTILE_SITE_KEY` / `TURNSTILE_SECRET_KEY` | 空 | 可选 | Cloudflare Turnstile 人机校验密钥（也可在管理后台设置，后台设置优先）。 |
| `DISABLE_LOGIN_TURNSTILE` | `false` | 可选 | 设为 `true` 时紧急跳过登录页 Turnstile 校验，防止误配置锁死后台。 |
| `CORS_ORIGINS` | 空 | 可选 | 逗号分隔的跨域白名单（同域反代部署无需填写）。 |
| `MIHUB_ALLOW_PRIVATE_FETCH` / `--allow-private-fetch` | `false` | 仅本地/E2E | 允许抓取回环或私网地址上游（生产环境务必保持 `false`）。 |

---

## 首次登录与本地开发

### 首次登录后台

1. 访问 `https://<你的域名>/login` 进入管理后台登录页（若修改了自定义登录路径 `customLoginPath`，请访问对应路径）。
2. 输入配置的 `ADMIN_PASSWORD` 登录。
3. 在 **基础设置** 中配置 `myToken`（全量订阅 Token）与 `profileToken`（订阅路径前缀，默认 `sub`），即可开始添加机场订阅、手动节点和订阅组。

### 本地联调开发

```bash
# 终端 1：启动 Go Master 后端 + SQLite（默认监听 127.0.0.1:18080）
ADMIN_PASSWORD=dev-password go run ./cmd/master

# 终端 2：启动 Vite 前端开发服务器（自动将 /api、/cron 与订阅路由代理到 127.0.0.1:18080）
cd web
pnpm install
pnpm dev
```

构建嵌入前端的完整单二进制：

```bash
go run ./scripts/build.go -target all
```
