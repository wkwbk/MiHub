# MiSub Agents

Lightweight, zero-dependency Go binaries implementing the **MiSub Panel -> Master Agent (single source of truth) -> Headless Worker Agent** 3-tier architecture (no Docker required).

## Components

1. **`master-agent` (`cmd/master-agent`)**:
   - Exposes REST API (`/api/v1/*`) for the MiSub panel (worker inventory, Xray / sing-box configs, Outbounds & Routing rules, ACME cert orchestration, cross-host relay, multi-protocol probing, and state backup/restore).
   - Stores canonical state in `--data-dir` (`master-state.json`) and serves worker registration/heartbeats.
2. **`worker-agent` (`cmd/worker-agent`)**:
   - Headless agent for VPS / NAT nodes (no web UI, no database, no Docker).
   - Connects **outbound** to Master Agent, atomically updates configs, collects telemetry/traffic deltas, manages ACME/self-signed certs, and supervises **`xray`** + on-demand **`sing-box`** (started automatically when active `Hysteria2` or `TUIC v5` inbounds exist).

---

## 快速部署指南

> 安全说明：为遵守 Cloudflare 平台风控策略，面板前端内置仅生成纯配置参数，不内嵌下载与安装脚本。请在服务端 SSH 终端按以下方式部署。

### 1. 全局管理命令与交互菜单（类 3x-ui / 哪吒体验）

首次执行安装后，脚本会自动将自身注册为全局快捷命令 `/usr/local/bin/misub-agent`，并持久化您的 GitHub 代理与分支偏好到 `/etc/misub-agent/cli.env`。**后续无需再重复 `curl` 下载脚本**，直接在任意目录运行：

```bash
# 打开交互式中文管理菜单（支持安装/重配、原地升级、内核更新、日志与状态查看）
sudo misub-agent
```

常用子命令直达：

```bash
sudo misub-agent upgrade                 # 原地升级已安装的 Master / Worker（自动保留现有配置）
sudo misub-agent upgrade worker          # 仅升级 Worker（自动读取 worker.env 中的 GitHub 代理）
sudo misub-agent self-update             # 在线更新 misub-agent 管理脚本自身
misub-agent status                       # 查看 Master/Worker 状态、配置摘要与内核版本
misub-agent logs worker                  # 实时查看 Worker 日志（或 logs master）
sudo misub-agent restart all             # 启动 / 停止 / 重启 (start|stop|restart [worker|master|all])
sudo misub-agent cores all               # 安装或强制更新 Xray-core（含 geodata）与 sing-box
```

### 2. 部署 Master Agent

#### 方式 A：Linux 服务器（systemd 一键安装/升级）

默认监听 `127.0.0.1:18080`，若未传 `--token` 将自动生成 32 位随机密钥并输出在终端：

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiSub/main/agents/scripts/install.sh -o install.sh
sudo bash install.sh master --listen 127.0.0.1:18080
```

> 如需体验尚未合入 `main` 的 `feat/agent` 最新脚本，可将 URL 中的 `/main/` 替换为 `/feat/agent/`。

如需自定义监听端口、Token 与国内 GitHub 加速前缀：

```bash
sudo bash install.sh master \
  --listen 0.0.0.0:18080 \
  --token "YOUR_32_CHAR_TOKEN" \
  --data-dir /var/lib/misub-master \
  --github-proxy https://gh-proxy.com/
```

#### 方式 B：Windows 本机运行（PowerShell）

从 GitHub Releases 下载 `misub-master-windows-amd64.exe`（或本机编译 `go build -o ./dist/master-agent.exe ./cmd/master-agent`）：

```powershell
.\misub-master-windows-amd64.exe --listen 127.0.0.1:18080 --token "YOUR_MASTER_TOKEN" --data-dir .\data\master
```

#### 通过 Cloudflare Tunnel 安全暴露 Master

当 MiSub 部署在 Cloudflare Pages / Workers 时，推荐使用 `cloudflared` 将本机或内网 Master 安全映射到 HTTPS 域名（无需开放入站防火墙端口）：

```bash
cloudflared tunnel --url http://127.0.0.1:18080
# 或在正式环境使用命名隧道将 master.example.com 指向 http://127.0.0.1:18080
```

随后在 MiSub 面板「主机管理 -> 连接设置」填入 `https://master.example.com` 与 Master Token 即可。

---

### 3. 部署 Worker Agent（节点 VPS）

#### 基础单行安装（Xray 内核 + 自动探测公网 IPv4）

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiSub/main/agents/scripts/install.sh -o install.sh
sudo bash install.sh worker \
  --master https://master.example.com \
  --token "YOUR_MASTER_TOKEN" \
  --name "JP-Tokyo-01" \
  --region "JP"
```

#### 开启 `sing-box` 双内核（支持 Hysteria2 / TUIC v5）

```bash
sudo bash install.sh worker \
  --master https://master.example.com \
  --token "YOUR_MASTER_TOKEN" \
  --name "SG-Edge-01" \
  --region "SG" \
  --with-singbox
```

#### 国内 / 弱网机器使用 GitHub 加速前缀并手动指定公网域名

```bash
sudo bash install.sh worker \
  --master https://master.example.com \
  --token "YOUR_MASTER_TOKEN" \
  --name "HK-CDN-01" \
  --region "HK" \
  --public-host "hk.example.com" \
  --with-singbox \
  --github-proxy https://gh-proxy.com/
```

> 升级提示：后续直接在终端执行 `sudo misub-agent upgrade` 或进入 `sudo misub-agent` 菜单选择「一键升级」即可自动拉取新版本并重启服务，现有 `/etc/misub-*` 配置与 `/var/lib/misub-master` 状态完全保留。

#### 卸载清理

```bash
# 仅卸载 Worker（保留 /etc/misub-worker）
sudo misub-agent uninstall worker

# 仅卸载 Master（保留 /var/lib/misub-master）
sudo misub-agent uninstall master

# 彻底清理全部服务、二进制、配置与全局快捷命令
sudo misub-agent uninstall all --purge
```

---

## GitHub Actions 自动发版与源码编译

### 触发自动发版（`.github/workflows/release-agents.yml`）

```bash
git tag agent-v0.4.0
git push origin agent-v0.4.0
```

工作流将使用 `CGO_ENABLED=0`、`ldflags="-s -w"` 交叉编译 `linux-amd64`、`linux-arm64`、`windows-amd64` 二进制并生成 `checksums.txt` 上传至 GitHub Release。

### 本机开发环境源码运行

```bash
cd agents

# 启动 Master Agent
go run ./cmd/master-agent --listen 127.0.0.1:18080 --token dev-master-token

# 启动 Worker Agent（--dry-run 仅写配置不拉起核心）
go run ./cmd/worker-agent \
  --master http://127.0.0.1:18080 \
  --token dev-master-token \
  --id jp-01 \
  --name JP-Tokyo-01 \
  --region JP \
  --public-host jp.example.com \
  --dry-run
```
