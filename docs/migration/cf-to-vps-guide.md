# Cloudflare Workers/Pages + D1 迁移至纯 Go 单二进制 VPS 部署指南

本文档面向从旧版 **Cloudflare Workers / Pages + D1** 架构迁移到新版 **纯 Go 单二进制 (`misub-master`) + 本地 SQLite WAL (`misub.db`)** 部署的运维与自托管用户，包含生产 `systemd` 托管模板、Caddy/Nginx 反向代理配置以及一键平滑数据迁移步骤。

---

## 1. 部署前准备

1. 从 [GitHub Releases](../../releases) 下载对应架构的 `misub-master`（以及可选的受控节点二进制 `misub-worker`），校验 `checksums.txt`：
   ```bash
   sha256sum -c checksums.txt --ignore-missing
   install -m 0755 misub-master-linux-amd64 /usr/local/bin/misub-master
   ```
2. 创建专用系统用户与持久化数据目录：
   ```bash
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin misub || true
   sudo mkdir -p /var/lib/misub /etc/misub /etc/misub/certs
   sudo chown -R misub:misub /var/lib/misub /etc/misub/certs
   ```

---

## 2. 环境变量配置 (`/etc/misub/master.env`)

创建 `/etc/misub/master.env`（权限建议 `0600`）：

```env
# === 必填与安全凭证 ===
ADMIN_PASSWORD=请替换为高强度管理员密码
COOKIE_SECRET=请替换为至少32位随机十六进制字符串

# === 网络监听与公网地址 ===
MISUB_MASTER_LISTEN=127.0.0.1:18080
MISUB_MASTER_DATA=/var/lib/misub
MISUB_MASTER_CERTS_DIR=/etc/misub/certs
MISUB_PUBLIC_URL=https://sub.example.com
CORS_ORIGINS=https://sub.example.com

# === Agent Hub（如启用独立 Worker 节点）===
MISUB_MASTER_TOKEN=请替换为管理通信Token
MISUB_WORKER_TOKEN=请替换为Worker注册Token

# === 外部 Cron 与可选人机校验 ===
CRON_SECRET=可选的外部Cron调用密钥
# TURNSTILE_SITE_KEY=
# TURNSTILE_SECRET_KEY=
```

> **提示**：新版纯 Go架构已内置进程内 Cron 调度器（自动执行 `0 */6 * * *` 订阅更新、`0 2 * * *` WebDAV 备份、`30 3 * * *` 缓存/日志清理与 `PRAGMA optimize`），无需外部 Cloudflare Cron Trigger；若仍需通过外部定时器手动触发 `/cron/*`，配置 `CRON_SECRET` 即可。

---

## 3. `systemd` 服务模板

创建 `/etc/systemd/system/misub-master.service`：

```ini
[Unit]
Description=MiSub Pure-Go Master Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=misub
Group=misub
EnvironmentFile=/etc/misub/master.env
ExecStart=/usr/local/bin/misub-master \
  --listen=${MISUB_MASTER_LISTEN} \
  --data-dir=${MISUB_MASTER_DATA} \
  --certs-dir=${MISUB_MASTER_CERTS_DIR} \
  --auth-mode=cookie
Restart=on-failure
RestartSec=3s
TimeoutStopSec=15s
LimitNOFILE=65536

# 基础进程加固
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/misub /etc/misub/certs

[Install]
WantedBy=multi-user.target
```

启动并设置开机自启：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now misub-master
sudo systemctl status misub-master
```

---

## 4. 反向代理配置（TLS 终端）

### 方案 A：Caddy (`/etc/caddy/Caddyfile`)

```caddyfile
sub.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:18080 {
        header_up X-Forwarded-Proto {scheme}
        header_up X-Forwarded-Host {host}
    }
}
```

### 方案 B：Nginx (`/etc/nginx/conf.d/misub.conf`)

```nginx
server {
    listen 443 ssl http2;
    server_name sub.example.com;

    ssl_certificate     /etc/ssl/certs/sub.example.com.pem;
    ssl_certificate_key /etc/ssl/private/sub.example.com.key;

    # 允许上传较大的 v1/v2 JSON 备份与迁移文件
    client_max_body_size 32m;

    location / {
        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 120s;
    }
}
```

---

## 5. 旧 Cloudflare D1 数据一键迁移步骤

旧版 Cloudflare Workers/Pages 导出的 `v1`（及兼容旧版 JSON 格式）和新版 `v2` 备份可直接导入至新 SQLite 实例，恢复过程在单个 `BEGIN IMMEDIATE` 事务中原子完成：

1. **在旧版 Cloudflare MiSub 面板导出备份**：
   - 登录旧面板 -> 进入 **设置 -> 备份与恢复** -> 选择 **包含配置与数据 (`dataAndSettings`)** 并点击 **导出备份 JSON**（得到 `misub-backup-*.json`）。
2. **在新版纯 Go VPS 实例上执行差量预检（推荐）**：
   - 访问新站点 `https://sub.example.com/login` 使用 `ADMIN_PASSWORD` 登录；
   - 进入 **设置 -> 备份与恢复 -> 导入/恢复备份**，选择刚导出的 JSON 文件，先点击 **预检 / Dry-Run** 确认新增/更新条目与远端订阅/手动节点拆分数量无误（此操作不写入任何数据）。
3. **确认一键原子导入**：
   - 执行恢复后，后端会自动完成：
     - 依据 URL 类型自动拆分旧版混合列表：HTTP/HTTPS 远程订阅写入 `subscriptions` 表，代理 URI 手动节点写入 `nodes` 表；
     - 完整迁移 `profiles`、`ruleTemplates`、`settings`（包含 `myToken`、`profileToken` 等业务设置）、`clients`/`publicCores`/`publicLinks`（v2 备份还包含 `guestbook` 与 `agentMasterState`）；
     - **敏感凭证隔离保护**：自动剥离备份里的旧密码哈希与 `cookieSecret`，并保留新 VPS 上已配置的 `twoFactor` 密钥、`webdavBackup` 凭证与 `agentHub.token`；
     - 自动将恢复前快照保存在本地缓存 `misub_restore_snapshot_latest`。
4. **迁移后核对清单**：
   - 在面板确认订阅组列表与客户端订阅链接可正常拉取节点；
   - 如使用了 Telegram Webhook，在设置页点击 **同步 Telegram Bot 设置** 重新注册 HTTPS Webhook；
   - 如启用了 WebDAV 备份或定期下载本地 SQLite 热备份，可通过管理界面或 `GET /api/backup/sqlite` 下载在线 `VACUUM INTO` gzip 压缩库副本进行异地归档。
