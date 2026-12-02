---
title: SQLite WAL 数据字典与存储设计
description: MiHub 本地 SQLite WAL（mihub.db）双连接池架构、8 张业务核心表与 12 张 agent_* 控制面表字段字典、cache 键路由及在线热备机制。
---

# SQLite WAL 数据字典与存储设计

MiHub 采用纯 Go 驱动 **`modernc.org/sqlite`** 操作本地单库 **`<data-dir>/mihub.db`**（WAL 日志模式），将原面板业务数据与 Agent Hub 控制面状态合并于同一数据库，消除多文件状态漂移。

内嵌 SQL 迁移脚本位于 `internal/db/migrations/`，连接池与热备实现位于 `internal/db/db.go` 与 `internal/db/migrations.go`，仓储层位于 `internal/repo/`。

---

## 1. SQLite WAL 双连接池策略

针对 `<data-dir>/mihub.db`，`db.Open` 严格拆分为 **单写连接池 + 并发只读连接池**：

- **连接 PRAGMA**：`journal_mode=WAL`、`busy_timeout(5000)`、`synchronous=NORMAL`、`foreign_keys=ON`、`temp_store(MEMORY)`、`cache_size(-16000)`。
- **`Writer`（写连接池）**：`MaxOpenConns(1)`、`MaxIdleConns(1)`，写事务显式使用 `BEGIN IMMEDIATE` 串行化执行。
- **`Reader`（读连接池）**：`mode=ro&_pragma=query_only(ON)`，并发处理订阅拉取、节点列表与日志查询。
- **优雅关闭与热备**：退出时执行 `PRAGMA wal_checkpoint(TRUNCATE);`；管理员可通过 `GET /api/backup/sqlite` 触发在线 **`VACUUM INTO`** 生成一致性 gzip 压缩库快照，不阻塞读请求。

---

## 2. 业务核心表（`0001_business_tables.sql`，共 8 张）

| 分类 | 包含表 | 存储模型说明 |
| :--- | :--- | :--- |
| **实体行级表** | `subscriptions`、`nodes`、`profiles`、`guestbook` | 每条业务实体占一行，以 `id` 为主键，完整对象以 JSON 保存在 `data` 列；前 3 张表带 `config_version` 支持乐观并发控制。 |
| **键值配置与缓存表** | `settings`、`cache` | `settings` 存储全局与公开资源配置；`cache` 存储带毫秒级 `expires_at` 的节点缓存、任务锁与限流计数器。 |
| **时序追加日志表** | `access_logs`、`error_reports` | 按 `id` 行级追加，搭配毫秒时间戳 `timestamp` 降序索引与自动滚动裁剪。 |

### 2.1 `subscriptions`（机场远程订阅）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY` |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（对应 `SubscriptionSchema`） |
| `config_version` | `INTEGER` | `NOT NULL DEFAULT 1`，乐观并发控制版本号 |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_subscriptions_updated_at` |

### 2.2 `nodes`（手动代理节点与 Agent 同步节点）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY`（Agent 同步节点使用 `agent:{inboundId}:{clientId}*` 前缀） |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（对应 `ManualNodeSchema`） |
| `config_version` | `INTEGER` | `NOT NULL DEFAULT 1`，乐观并发控制版本号 |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_nodes_updated_at` |

### 2.3 `profiles`（订阅组）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY` |
| `custom_id` | `TEXT` | 冗余提取自 `data.customId`，索引 `idx_profiles_custom_id`，加速短路径查找 |
| `link_id` | `TEXT` | 冗余提取自 `data.linkId`，索引 `idx_profiles_link_id`，加速随机短链查找 |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（下载计数通过 SQLite `json_set(data, '$.downloadCount', ...)` 原子自增） |
| `config_version` | `INTEGER` | `NOT NULL DEFAULT 1`，乐观并发控制版本号 |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_profiles_updated_at` |

### 2.4 `guestbook`（访客留言板）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY` |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（含 `nickname`、`content`、`isVisible`、`reply` 等） |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_guestbook_updated_at` |

### 2.5 `settings`（系统与公开资源配置）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `key` | `TEXT` | `PRIMARY KEY`，固定路由键如下 |
| `value` | `TEXT` | `NOT NULL`，JSON 字符串 |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_settings_updated_at` |

**固定键列表**：
- `main`：主系统设置
- `rule_templates`：用户自定义 INI 规则模板数组
- `clients`：公开页推荐客户端列表
- `public_cores`：公开页内核下载列表
- `public_links`：公开页常用导航链接列表
- `auth`：本地持久化鉴权与密钥配置（`passwordHash`、`cookieSecret`、`workerToken`）

### 2.6 `cache`（节点缓存、防刷限流与分布式锁）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `key` | `TEXT` | `PRIMARY KEY` |
| `value` | `TEXT` | `NOT NULL`，JSON 字符串 |
| `expires_at` | `INTEGER` | 毫秒级过期时间戳（可为 `NULL`），索引 `idx_cache_expires_at` |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |
| `updated_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP`，索引 `idx_cache_updated_at` |

**常用缓存与锁键**：

| 键 / 前缀 | 用途 | 过期策略 |
| :--- | :--- | :--- |
| `node_cache_subscription_*` | 单机场保护性节点回退缓存 | `NULL`（不过期，随订阅删除或孤儿清理移除） |
| `node_cache_*` / `public_preview_*` | 聚合节点缓存与公开页预览缓存 | `24h` / `60s` |
| `github_release_*` / `appstore_release_*` | GitHub / App Store 版本代理缓存 | `24h`（7 天定期清理） |
| `tg_push_rate:*` / `auth_login_rate:*` | Telegram Bot 与登录失败限流计数 | `1h` / `15m` |
| `mihub_webdav_backup_lock` / `mihub_maintenance_lock` | 定时备份与维护防重入锁 | `10m` |
| `mihub_webdav_backup_last_checked` | 自动备份检查节流记录 | `7d` |
| `mihub_restore_snapshot_latest` | 备份恢复前自动回滚快照 | `NULL` |

### 2.7 `access_logs`（订阅访问日志）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY` |
| `timestamp` | `INTEGER` | `NOT NULL`（毫秒时间戳），降序索引 `idx_access_logs_timestamp` |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（含脱敏后的 `token`、`clientIp`、`format`、`details`） |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |

### 2.8 `error_reports`（前端异常上报）

| 列名 | 类型 | 约束 / 说明 |
| :--- | :--- | :--- |
| `id` | `TEXT` | `PRIMARY KEY` |
| `timestamp` | `INTEGER` | `NOT NULL`（毫秒时间戳），降序索引 `idx_error_reports_timestamp` |
| `data` | `TEXT` | `NOT NULL`，JSON 字符串（`message`、`stack`、`context`、`url`、`userAgent`） |
| `created_at` | `DATETIME` | `DEFAULT CURRENT_TIMESTAMP` |

---

## 3. Agent Hub 控制面表（`0002_agent_tables.sql`，共 12 张）

为支持 Master 与多台 VPS Worker 的状态同步与单事务原子入库，第二组迁移脚本在同库中建立 12 张 `agent_*` 表：

| 表名 | 用途 |
| :--- | :--- |
| `agent_workers` | 已注册 Worker 节点基本信息、在线状态与最后心跳时间 |
| `agent_inbounds` | 节点入站配置（按 `worker_id` 索引） |
| `agent_users` | 全局用户凭证、配额与到期信息 |
| `agent_hosts` | 外部域名/中转 Host 覆写配置 |
| `agent_global_outbounds` | 全局出站策略配置 |
| `agent_routing_profiles` | Worker 路由分流规则方案 |
| `agent_balancers` | 负载均衡组配置 |
| `agent_worker_state` | 下发给各个 Worker 的最新编译配置快照与 `config_version` |
| `agent_managed_certs` | ACME DNS-01 集中托管 TLS 证书元数据 |
| `agent_kv_config` | Agent 子系统配置键值（`observatory`、`cloudflare`、`notify`） |
| `agent_traffic_history` | 按小时聚合的 Worker 上下行流量历史 |
| `agent_netdiag_history` | Worker 网络质量与回程探测历史记录 |

> [!TIP]
> 在同一数据库内，当管理员新增、修改或删除 `agent_inbounds` / `agent_users` / `agent_hosts` / `agent_workers` 时，Master 会在同一个 `BEGIN IMMEDIATE` 事务中原子更新 `agent_*` 表与 `nodes` 表中的 `agent:{inboundId}:{clientId}*` 节点，彻底避免双库不一致。
