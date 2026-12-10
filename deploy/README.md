# MiHub 部署资源

本目录包含 `mihub-master` 与 `mihub-worker` 的生产环境部署脚本、容器编排与反向代理配置模板。

## 目录内容

- `scripts/mihub.sh`：极简 Linux `systemd` 引导安装脚本（下载并校验 `mihub-master` 与可选 `sing-box` 探活内核后，将完整安装与运维流程委托给 `mihub-master ctl`，同时安装全局命令 `/usr/local/bin/mihub`）。支持强制 SHA-256 校验、低权限 `mihub` 系统用户、`mihub-master init` 零配置初始化、4 种 HTTPS 接入方式（绑定域名自动签发 / 无域名公网 IP Let's Encrypt `shortlived` 证书 / 自定义证书路径 `--tls-cert` + `--tls-key` / 跳过），以及 `mihub https` 与 `mihub disable-tls` 应急恢复。
- `scripts/mihub-worker.sh`：无交互 Worker `systemd` 引导安装脚本（校验 `checksums.txt` 下载 `mihub-worker-linux-<arch>` 或通过 `--local-bin` 使用本地二进制，并委托给 `mihub-worker install` / `uninstall [--purge]`）。支持 `pull`（Worker→Master）与 `listen`（Master→Worker）双连接模式、`--with-singbox`、`--github-proxy` 及 `listen` 模式自签名/自动 ACME/自定义 TLS 证书。
- `docker/master/` 与 `docker/worker/`（`Dockerfile`、`docker-compose.yml`、`master/entrypoint.sh`）：面向 Master 与 Worker 的多架构容器化部署方案（支持首次启动自动 `init`、`/api/health` 健康检查、自定义证书卷挂载、可选前置 Caddy 自动 HTTPS Profile 以及 Worker `pull`/`listen` 双模式与内存/FD 调优）。
- `systemd/mihub-master.service` 与 `systemd/master.env.example`：经过安全加固的 `mihub-master` `systemd` 服务单元及可选环境变量模板（默认监听 `127.0.0.1:18080`，SQLite 数据库存储于 `/var/lib/mihub/mihub.db`）。
- `systemd/mihub-worker.service` 与 `systemd/worker.env.example`：`mihub-worker` 的 `systemd` 服务单元与环境变量模板。
- `caddy/Caddyfile.example`：Caddy 反向代理配置模板（标准域名 HTTPS、指定证书路径 `tls <cert> <key>` HTTPS，以及 `443` 或自定义端口的无域名公网 IP `shortlived` HTTPS）。
- `nginx/mihub.conf.example`：Nginx 反向代理配置模板。

## 快速安装 Master（Linux systemd）

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub.sh -o mihub.sh
sudo bash mihub.sh
```

安装完成后可随时运行 `mihub` 打开运维管理菜单（升级 Master/Worker、配置或切换域名与公网 IP `shortlived` Caddy HTTPS 反代、查看服务状态与登录路径、查看实时日志、重置管理员密码、重置登录路径、关闭 2FA、`mihub disable-tls` 应急恢复或卸载），也可直接执行 `mihub https`。

> **无域名公网 IP HTTPS（`shortlived`）说明**：需使用 Caddy `v2.10+` 且服务器具备真实公网 IPv4/IPv6（NAT 或内网地址不适用）。`mihub.sh` 默认生成 `20000-50000` 随机高位端口（避开与 Xray/Reality 的 `443` 端口冲突），也允许手动指定 `443`；使用非 `443` 端口时需放行 `80/tcp` 用于 `http-01` 续期验证。证书有效期约 6.6 天并自动在 `/var/lib/caddy` 续期——**切勿删除 `/var/lib/caddy`**，以免触发 Let's Encrypt 签发限频（7 天最多 5 张证书）。

## 一键接入与卸载 Worker 节点

### 1. 默认 `pull` 模式（Worker 主动连接 Master）

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh | sudo bash -s -- \
  --master "https://panel.example.com" \
  --token "<WORKER_TOKEN>" \
  --with-singbox
```

### 2. `listen` 模式（Master 主动反向拨号 Worker，适合无公网回连或零配置 `wss://`）

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh | sudo bash -s -- \
  --mode listen \
  --listen "0.0.0.0:18443" \
  --token "<WORKER_TOKEN>" \
  --tls-self-signed \
  --with-singbox
```

### 3. 卸载 Worker

```bash
# 仅卸载服务与二进制（保留数据与证书）
sudo /usr/local/bin/mihub-worker uninstall

# 彻底卸载并清理配置、日志与证书目录
sudo /usr/local/bin/mihub-worker uninstall --purge
```

## 相关文档

- 仓库总览与 Docker Compose 部署说明：[README.md](../README.md)
- 完整 VPS 部署与配置细节：[docs/guide/getting-started.md](../docs/guide/getting-started.md)
- 日志、GitHub 代理与可观测性配置：[docs/guide/github-proxy-and-observability.md](../docs/guide/github-proxy-and-observability.md)
