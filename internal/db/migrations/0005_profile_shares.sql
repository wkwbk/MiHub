CREATE TABLE IF NOT EXISTS profile_shares (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL,
    token TEXT NOT NULL,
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

CREATE TABLE IF NOT EXISTS profile_share_ips (
    share_id TEXT NOT NULL,
    ip_key TEXT NOT NULL,
    first_seen_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    hit_count INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (share_id, ip_key)
);

CREATE INDEX IF NOT EXISTS idx_profile_share_ips_last_seen ON profile_share_ips(share_id, last_seen_at);
