-- =============================================================================
-- Business Core Tables
-- =============================================================================

CREATE TABLE IF NOT EXISTS subscriptions (
    id TEXT PRIMARY KEY,
    data TEXT NOT NULL,
    config_version INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS nodes (
    id TEXT PRIMARY KEY,
    data TEXT NOT NULL,
    config_version INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS profiles (
    id TEXT PRIMARY KEY,
    link_id TEXT,
    data TEXT NOT NULL,
    config_version INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS guestbook (
    id TEXT PRIMARY KEY,
    data TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    config_version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS cache (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    expires_at INTEGER,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS access_logs (
    id TEXT PRIMARY KEY,
    timestamp INTEGER NOT NULL,
    data TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS error_reports (
    id TEXT PRIMARY KEY,
    timestamp INTEGER NOT NULL,
    data TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_subscriptions_updated_at ON subscriptions(updated_at);
CREATE INDEX IF NOT EXISTS idx_nodes_updated_at ON nodes(updated_at);
CREATE INDEX IF NOT EXISTS idx_profiles_link_id_nocase ON profiles(link_id COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_profiles_updated_at ON profiles(updated_at);
CREATE INDEX IF NOT EXISTS idx_guestbook_created_at ON guestbook(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_guestbook_updated_at ON guestbook(updated_at);
CREATE INDEX IF NOT EXISTS idx_settings_updated_at ON settings(updated_at);
CREATE INDEX IF NOT EXISTS idx_cache_expires_at ON cache(expires_at);
CREATE INDEX IF NOT EXISTS idx_cache_updated_at ON cache(updated_at);
CREATE INDEX IF NOT EXISTS idx_access_logs_timestamp ON access_logs(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_error_reports_timestamp ON error_reports(timestamp DESC);

-- =============================================================================
-- Agent Hub Control-Plane Tables
-- =============================================================================

CREATE TABLE IF NOT EXISTS agent_workers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    public_host TEXT NOT NULL DEFAULT '',
    online INTEGER NOT NULL DEFAULT 0,
    last_seen DATETIME,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_inbounds (
    id TEXT PRIMARY KEY,
    worker_id TEXT NOT NULL DEFAULT '',
    protocol TEXT NOT NULL DEFAULT '',
    port INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_users (
    id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_hosts (
    id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_global_outbounds (
    id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_routing_profiles (
    id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_balancers (
    id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_worker_state (
    worker_id TEXT PRIMARY KEY,
    config_version INTEGER NOT NULL DEFAULT 0,
    default_outbound TEXT NOT NULL DEFAULT '',
    outbounds_json TEXT NOT NULL DEFAULT '[]',
    rules_json TEXT NOT NULL DEFAULT '[]',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_managed_certs (
    domain TEXT PRIMARY KEY,
    email TEXT NOT NULL DEFAULT '',
    method TEXT NOT NULL DEFAULT '',
    target_worker_ids_json TEXT NOT NULL DEFAULT '[]',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    san_domains_json TEXT NOT NULL DEFAULT '[]',
    auto_renew INTEGER NOT NULL DEFAULT 1,
    last_error TEXT NOT NULL DEFAULT '',
    dns_provider_id TEXT NOT NULL DEFAULT '',
    auto_sync_new_workers INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS agent_dns_providers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL DEFAULT 'cloudflare',
    config_json TEXT NOT NULL DEFAULT '{}',
    is_default INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS agent_kv_config (
    key TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_traffic_history (
    worker_id TEXT NOT NULL,
    hour TEXT NOT NULL,
    up INTEGER NOT NULL DEFAULT 0,
    down INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (worker_id, hour)
);

CREATE TABLE IF NOT EXISTS agent_netdiag_history (
    worker_id TEXT NOT NULL,
    tested_at TEXT NOT NULL,
    data_json TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (worker_id, tested_at)
);

CREATE INDEX IF NOT EXISTS idx_agent_inbounds_worker_id ON agent_inbounds(worker_id);
CREATE INDEX IF NOT EXISTS idx_agent_workers_last_seen ON agent_workers(last_seen);

-- =============================================================================
-- Audit, Short Links, Profile Shares & Subscription Access Analytics Tables
-- =============================================================================

CREATE TABLE IF NOT EXISTS audit_logs (
    id TEXT PRIMARY KEY,
    timestamp INTEGER NOT NULL,
    action TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'system',
    actor TEXT NOT NULL DEFAULT 'admin',
    ip TEXT NOT NULL DEFAULT '',
    req_id TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'success',
    detail TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_timestamp ON audit_logs(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_category ON audit_logs(category, timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs(action, timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_status ON audit_logs(status, timestamp DESC);

CREATE TABLE IF NOT EXISTS profile_short_links (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id TEXT NOT NULL,
    slug TEXT NOT NULL,
    short_url TEXT NOT NULL,
    target_url TEXT NOT NULL,
    api_url TEXT NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(api_url, slug)
);

CREATE INDEX IF NOT EXISTS idx_profile_short_links_profile_id ON profile_short_links(profile_id);

CREATE TABLE IF NOT EXISTS profile_shares (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL,
    token TEXT NOT NULL,
    share_kind TEXT NOT NULL DEFAULT 'temporary',
    member_id TEXT NOT NULL DEFAULT '',
    remark TEXT NOT NULL DEFAULT '',
    display_name TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    burn_after_read INTEGER NOT NULL DEFAULT 0,
    max_uses INTEGER NOT NULL DEFAULT 0,
    used_count INTEGER NOT NULL DEFAULT 0,
    grace_seconds INTEGER NOT NULL DEFAULT 60,
    expire_mode TEXT NOT NULL DEFAULT 'never',
    expire_duration_sec INTEGER NOT NULL DEFAULT 0,
    expires_at INTEGER,
    first_used_at INTEGER,
    passcode TEXT NOT NULL DEFAULT '',
    locked_target TEXT NOT NULL DEFAULT '',
    hide_traffic_info INTEGER NOT NULL DEFAULT 0,
    client_policy TEXT NOT NULL DEFAULT 'inherit',
    allowed_clients TEXT NOT NULL DEFAULT '',
    max_unique_ips INTEGER NOT NULL DEFAULT 0,
    ip_window_hours INTEGER NOT NULL DEFAULT 24,
    fail_action TEXT NOT NULL DEFAULT 'disguise',
    last_used_at INTEGER,
    last_used_ip TEXT NOT NULL DEFAULT '',
    last_used_ua TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_profile_shares_token_nocase ON profile_shares(token COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_profile_shares_profile_id ON profile_shares(profile_id);
CREATE INDEX IF NOT EXISTS idx_profile_shares_member_id ON profile_shares(member_id);
CREATE INDEX IF NOT EXISTS idx_profile_shares_profile_kind ON profile_shares(profile_id, share_kind);

CREATE TABLE IF NOT EXISTS profile_members (
    profile_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    primary_share_id TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, member_id)
);

CREATE INDEX IF NOT EXISTS idx_profile_members_member_id ON profile_members(member_id);

CREATE TABLE IF NOT EXISTS agent_member_traffic_history (
    member_id TEXT NOT NULL,
    worker_id TEXT NOT NULL,
    inbound_id TEXT NOT NULL DEFAULT '',
    hour TEXT NOT NULL,
    up INTEGER NOT NULL DEFAULT 0,
    down INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (member_id, worker_id, inbound_id, hour)
);

CREATE INDEX IF NOT EXISTS idx_member_traffic_hour ON agent_member_traffic_history(hour);
CREATE INDEX IF NOT EXISTS idx_member_traffic_worker_hour ON agent_member_traffic_history(worker_id, hour);

CREATE TABLE IF NOT EXISTS profile_share_ips (
    share_id TEXT NOT NULL,
    ip_key TEXT NOT NULL,
    first_seen_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    hit_count INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (share_id, ip_key)
);

CREATE INDEX IF NOT EXISTS idx_profile_share_ips_last_seen ON profile_share_ips(share_id, last_seen_at);

CREATE TABLE IF NOT EXISTS sub_access_events (
    id TEXT PRIMARY KEY,
    ts_ms INTEGER NOT NULL,
    profile_id TEXT NOT NULL DEFAULT '',
    profile_name TEXT NOT NULL DEFAULT '',
    share_id TEXT NOT NULL DEFAULT '',
    share_remark TEXT NOT NULL DEFAULT '',
    access_type TEXT NOT NULL DEFAULT 'profile',
    outcome TEXT NOT NULL DEFAULT 'allowed',
    reject_reason TEXT NOT NULL DEFAULT '',
    http_status INTEGER NOT NULL DEFAULT 200,
    visitor_hash TEXT NOT NULL DEFAULT '',
    client_ip TEXT NOT NULL DEFAULT '',
    country_code TEXT NOT NULL DEFAULT '',
    country TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    city TEXT NOT NULL DEFAULT '',
    lat REAL NOT NULL DEFAULT 0,
    lon REAL NOT NULL DEFAULT 0,
    timezone TEXT NOT NULL DEFAULT '',
    isp TEXT NOT NULL DEFAULT '',
    asn TEXT NOT NULL DEFAULT '',
    client_kind TEXT NOT NULL DEFAULT 'unknown',
    client_name TEXT NOT NULL DEFAULT '',
    browser TEXT NOT NULL DEFAULT '',
    browser_type TEXT NOT NULL DEFAULT '',
    os TEXT NOT NULL DEFAULT '',
    device TEXT NOT NULL DEFAULT '',
    device_type TEXT NOT NULL DEFAULT '',
    referer_host TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT '',
    target_format TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    domain TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    node_count INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_sub_access_events_ts ON sub_access_events(ts_ms DESC);
CREATE INDEX IF NOT EXISTS idx_sub_access_events_profile_ts ON sub_access_events(profile_id, ts_ms DESC);
CREATE INDEX IF NOT EXISTS idx_sub_access_events_share_ts ON sub_access_events(share_id, ts_ms DESC);
CREATE INDEX IF NOT EXISTS idx_sub_access_events_outcome_ts ON sub_access_events(outcome, ts_ms DESC);
CREATE INDEX IF NOT EXISTS idx_sub_access_events_kind_ts ON sub_access_events(client_kind, ts_ms DESC);
