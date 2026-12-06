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

### 方式 A：Linux `systemd` 极简安全加固安装脚本

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub.sh -o mihub.sh
sudo bash mihub.sh
```

脚本会强制校验 Release 二进制 SHA-256 摘要、创建低权限系统用户 `mihub` 与 `/var/lib/mihub`（`0700`）、自动执行 `mihub-master init` 一次性打印随机密码/隐身登录路径/Token，并安装全局管理命令 `mihub`（支持升级、配置/切换 Caddy HTTPS 反代、查看状态与登录路径、重置密码、重置路径、关闭 2FA、卸载）。

安装末尾（或事后随时执行 `mihub` 选择“配置 / 更新 HTTPS 反代” / 运行 `mihub https`）支持 3 种外部接入方式（`mihub-master` 自身始终零 TLS、仅监听 `127.0.0.1:18080`）：

1. **绑定域名自动 HTTPS**：使用 Caddy 在 `443` 端口自动签发并反代至 `127.0.0.1:18080`。
2. **无域名自动申请公网 IP 证书（Let's Encrypt `shortlived`）**：
   - 仅真实公网 IPv4 / IPv6 可申请（NAT / 内网 IP 不适用），需 **Caddy v2.10+**。
   - 端口默认随机生成 `20000-50000` 高位端口以避开同机 Xray/Reality 的 `443` 冲突，也允许手动指定 `443`。
   - 非 `443` 端口自动启用 `disable_tlsalpn_challenge`，依赖 **`80/tcp`** 完成 `http-01` 验证与续期（脚本会自动检测 80 端口占用并校对 Caddy 配置，失败自动回滚）。
   - 防火墙/安全组需放行 **`80/tcp`** 与所选 HTTPS 端口；IP 证书有效期约 **6.6 天**并由 Caddy 自动续期，**请勿删除 `/var/lib/caddy`** 以免触发 Let's Encrypt 7 天 5 张签发限频。
3. **跳过**：保持纯本地 `127.0.0.1:18080`，通过自管 Caddy/Nginx、Cloudflare Tunnel 或 SSH 隧道（`ssh -L 18080:127.0.0.1:18080 root@<VPS_IP>`）访问。

### 方式 B：手动运行二进制

从 [GitHub Releases](https://github.com/wkwbk/MiHub/releases) 下载对应平台架构的 `mihub-master`（或从源码通过 `go run ./scripts/build.go -target master` 构建）：

```bash
chmod +x mihub-master-linux-amd64
./mihub-master-linux-amd64 init --data-dir /var/lib/mihub
./mihub-master-linux-amd64 \
  --listen 127.0.0.1:18080 \
  --data-dir /var/lib/mihub
```

生产环境建议在 `127.0.0.1:18080` 前置 **Caddy**、**Nginx** 或 Cloudflare Tunnel 作为 HTTPS TLS 入口，可直接使用的配置模板与 `systemd` 单元见 [`deploy/`](https://github.com/wkwbk/MiHub/blob/main/deploy/README.md)。

### 方式 C：Docker / Docker Compose 部署

仓库在 `deploy/docker/master/`（`Dockerfile`、`docker-compose.yml`、`entrypoint.sh`）与 `deploy/docker/worker/`（`Dockerfile` 含 Xray-core + sing-box、`docker-compose.yml`）提供了标准容器化部署模板：

```bash
# 1. 启动 Master（默认监听 0.0.0.0:18080，数据持久化至 ./data）
cd deploy/docker/master
docker compose up -d --build
docker compose logs -f mihub-master   # 查看首次 init 输出的随机密码与登录路径

# 若仅单独下载 docker-compose.yml 使用 GHCR 预构建镜像部署，直接执行：
# docker compose up -d

# 2. 若需挂载宿主机自定义证书直出 HTTPS：
#    在 deploy/docker/master/docker-compose.yml 中挂载证书目录（例如 - /etc/letsencrypt/live/panel.example.com:/certs:ro），
#    并在容器环境变量设置 MIHUB_TLS_CERT=/certs/fullchain.pem、MIHUB_TLS_KEY=/certs/privkey.pem，
#    或启动后在面板「系统设置 -> 面板 HTTPS 与自定义证书」中填写容器内路径并点击「重启面板服务」。
#    证书续签后 5 秒内自动热重载；若误配置导致无法启动，可设 MIHUB_DISABLE_TLS=true 应急回退纯 HTTP。

# 3. 部署容器化 Worker（host 网络模式 + NET_ADMIN）
cd deploy/docker/worker
MIHUB_MASTER_URL=https://panel.example.com \
MIHUB_WORKER_TOKEN=<WORKER_TOKEN> \
MIHUB_PUBLIC_HOST=<VPS_IP_OR_DOMAIN> \
docker compose up -d --build
```

> **面板 HTTPS 与自定义证书（含 WebUI 重启）说明**：
> - 若证书由 `MIHUB_TLS_CERT` / `MIHUB_TLS_KEY` 环境变量托管，WebUI 卡片为只读锁定状态，可点击「热重载证书」立即刷新磁盘新证书。
> - 若未设置环境变量，可在 WebUI「系统设置 → 面板 HTTPS 与自定义证书」中启用开关并填写路径，点击「验证证书路径」校验 X.509 信息后保存；HTTP ↔ HTTPS 模式切换需点击「重启面板服务」触发进程内无缝重启（不退出容器、不重绑端口），仅更换 HTTPS 证书路径时会立即热重载无需重启。
> - 使用 `systemd`（`deploy/scripts/mihub.sh`）安装时，也可通过 `mihub https --domain <域名> --tls-cert <证书路径> --tls-key <私钥路径>` 让 Caddy 使用指定证书文件；如需原生托管，注意 `mihub-master.service` 启用了 `ProtectHome=true` 且以 `mihub` 用户运行，建议将证书放在 `/etc/mihub/certs` 或 `/var/lib/mihub/certs`。

---

## 环境变量与命令行参数清单

| 变量名 / Flag | 默认值 | 是否必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `ADMIN_PASSWORD` | 无 | 可选（替代 `init`） | 后台管理员登录密码。生产推荐通过 `mihub-master init` 持久化 Argon2id 哈希（并支持面板内改密与 `mihub reset-password` 应急重置）；Docker / CI / E2E 可直接设置此环境变量跳过 `init`。 |
| `COOKIE_SECRET` | 自动生成 | 可选 | 会话 Cookie HMAC-SHA256 签名密钥（省略时由 `mihub-master init` / 运行期自动生成并持久化至 SQLite `settings` 表）。 |
| `MIHUB_LISTEN` / `--listen` | `127.0.0.1:18080` | 可选 | HTTP 服务监听地址。 |
| `MIHUB_DATA_DIR` / `--data-dir` | `./data/master` | 可选 | SQLite 数据库（`mihub.db`）与运行数据存储目录。 |
| `MIHUB_CERTS_DIR` / `--certs-dir` | `<dataDir>/certs` | 可选 | 集中式 ACME DNS-01 TLS 证书存储目录。 |
| `MIHUB_TLS_CERT` / `--tls-cert` | 空 | 可选 | 面板原生 HTTPS 证书 PEM 文件路径（需与私钥成对配置；支持 5 秒自动热重载）。 |
| `MIHUB_TLS_KEY` / `--tls-key` | 空 | 可选 | 面板原生 HTTPS 私钥 PEM 文件路径（设置环境变量时优先于 WebUI 配置）。 |
| `MIHUB_DISABLE_TLS` / `--disable-tls` | `false` | 可选 | 设为 `true` 时强制关闭面板原生 TLS 并以纯 HTTP 启动（应急恢复用；也可运行 `mihub-master disable-tls`）。 |
| `MIHUB_PUBLIC_URL` | 空 | 可选 | 对外公开 HTTPS 访问入口（域名或 `https://<公网IP>:<端口>`，省略时自动根据请求头推导），用于生成主机接入命令与 Telegram Bot Webhook 回调地址。 |
| `MIHUB_WORKER_TOKEN` / `--worker-token` | 自动持久化 | 可选 | `mihub-worker` 注册与心跳认证 Token（未传时 Master 自动生成 32 字节随机串并持久化至 SQLite）。 |
| `CRON_SECRET` | 空 | 可选 | 外部 HTTP 调用 `/cron/*` 接口时的鉴权密钥（默认已由进程内调度器自动运行定时任务）。 |
| `GITHUB_TOKEN` | 空 | 可选 | 只读 GitHub Token，提升版本检查与客户端版本号代理的 API 速率上限。 |
| `TURNSTILE_SITE_KEY` / `TURNSTILE_SECRET_KEY` | 空 | 可选 | Cloudflare Turnstile 人机校验密钥（也可在管理后台设置，后台设置优先）。 |
| `DISABLE_LOGIN_TURNSTILE` | `false` | 可选 | 设为 `true` 时紧急跳过登录页 Turnstile 校验，防止误配置锁死后台。 |
| `DISABLE_LOGIN_2FA` | `false` | 可选 | 设为 `true` 时紧急跳过登录 TOTP 2FA 校验（或运行 `mihub disable-2fa` 持久化清除）。 |
| `CORS_ORIGINS` | 空 | 可选 | 逗号分隔的跨域白名单（同域反代部署无需填写）。 |
| `MIHUB_ALLOW_PRIVATE_FETCH` / `--allow-private-fetch` | `false` | 仅本地/E2E | 允许抓取回环或私网地址上游（生产环境务必保持 `false`）。 |

---

## 首次登录与本地开发

### 首次登录后台

1. 访问安装输出卡片展示的管理后台入口路径 `https://<你的域名><Panel Path>` 或 `https://<公网IP>:<端口><Panel Path>`（例如面板基路径 `/m-xxxxxxxx` 时直接访问 `/m-xxxxxxxx` 打开登录页，登录后跳转 `/m-xxxxxxxx/dashboard`；若使用 `ADMIN_PASSWORD` 环境变量直接启动且未修改 `panelBasePath`，则默认入口为 `/panel`，仪表盘为 `/panel/dashboard`）。
2. 输入初始化生成的管理员密码（或设置的 `ADMIN_PASSWORD`）登录。
3. 建议登录后在 **系统设置** 修改管理员密码并开启 2FA，在 **基础设置** 按需分别配置两个独立自定义路径：管理后台基路径 `panelBasePath`（默认 `/panel`，设置如 `/m-xxxxxxxx` 后整个后台与登录页都会收敛到该路径下）以及订阅分发路径前缀 `profileToken`（默认 `sub`）与 `myToken`（已由 `init` 自动生成），两者禁止使用相同一级前缀以避免路由冲突。如需忘记密码或修改路径应急处理，可在服务器执行 `mihub` 选择对应菜单项或运行 `mihub status`。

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
