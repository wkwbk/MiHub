-- pragma: foreign_keys=off
-- Rebuild child tables under profiles and agent_workers with ON DELETE CASCADE
-- foreign keys while preserving all existing valid rows and indexes and
-- purging any legacy orphan records.

-- =============================================================================
-- 1. Profiles Hierarchy (4 tables)
-- =============================================================================

CREATE TABLE profile_shares_new (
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
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (profile_id) REFERENCES profiles(id) ON DELETE CASCADE
);

INSERT INTO profile_shares_new (
    id, profile_id, token, share_kind, member_id, remark, display_name,
    enabled, burn_after_read, max_uses, used_count, grace_seconds,
    expire_mode, expire_duration_sec, expires_at, first_used_at,
    passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
    max_unique_ips, ip_window_hours, fail_action, last_used_at, last_used_ip,
    last_used_ua, created_at, updated_at
)
SELECT
    id, profile_id, token, share_kind, member_id, remark, display_name,
    enabled, burn_after_read, max_uses, used_count, grace_seconds,
    expire_mode, expire_duration_sec, expires_at, first_used_at,
    passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
    max_unique_ips, ip_window_hours, fail_action, last_used_at, last_used_ip,
    last_used_ua, created_at, updated_at
FROM profile_shares
WHERE profile_id IN (SELECT id FROM profiles);

DROP TABLE profile_shares;
ALTER TABLE profile_shares_new RENAME TO profile_shares;

CREATE UNIQUE INDEX IF NOT EXISTS idx_profile_shares_token_nocase ON profile_shares(token COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_profile_shares_profile_id ON profile_shares(profile_id);
CREATE INDEX IF NOT EXISTS idx_profile_shares_member_id ON profile_shares(member_id);
CREATE INDEX IF NOT EXISTS idx_profile_shares_profile_kind ON profile_shares(profile_id, share_kind);

CREATE TABLE profile_share_ips_new (
    share_id TEXT NOT NULL,
    ip_key TEXT NOT NULL,
    first_seen_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    hit_count INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (share_id, ip_key),
    FOREIGN KEY (share_id) REFERENCES profile_shares(id) ON DELETE CASCADE
);

INSERT INTO profile_share_ips_new (
    share_id, ip_key, first_seen_at, last_seen_at, hit_count
)
SELECT
    share_id, ip_key, first_seen_at, last_seen_at, hit_count
FROM profile_share_ips
WHERE share_id IN (SELECT id FROM profile_shares);

DROP TABLE profile_share_ips;
ALTER TABLE profile_share_ips_new RENAME TO profile_share_ips;

CREATE INDEX IF NOT EXISTS idx_profile_share_ips_last_seen ON profile_share_ips(share_id, last_seen_at);

CREATE TABLE profile_members_new (
    profile_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    primary_share_id TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, member_id),
    FOREIGN KEY (profile_id) REFERENCES profiles(id) ON DELETE CASCADE
);

INSERT INTO profile_members_new (
    profile_id, member_id, primary_share_id, created_at, updated_at
)
SELECT
    profile_id, member_id, primary_share_id, created_at, updated_at
FROM profile_members
WHERE profile_id IN (SELECT id FROM profiles);

DROP TABLE profile_members;
ALTER TABLE profile_members_new RENAME TO profile_members;

CREATE INDEX IF NOT EXISTS idx_profile_members_member_id ON profile_members(member_id);

CREATE TABLE profile_short_links_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id TEXT NOT NULL,
    slug TEXT NOT NULL,
    short_url TEXT NOT NULL,
    target_url TEXT NOT NULL,
    api_url TEXT NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(api_url, slug),
    FOREIGN KEY (profile_id) REFERENCES profiles(id) ON DELETE CASCADE
);

INSERT INTO profile_short_links_new (
    id, profile_id, slug, short_url, target_url, api_url, created_at, updated_at
)
SELECT
    id, profile_id, slug, short_url, target_url, api_url, created_at, updated_at
FROM profile_short_links
WHERE profile_id IN (SELECT id FROM profiles);

DROP TABLE profile_short_links;
ALTER TABLE profile_short_links_new RENAME TO profile_short_links;

CREATE INDEX IF NOT EXISTS idx_profile_short_links_profile_id ON profile_short_links(profile_id);

-- =============================================================================
-- 2. Agent Workers Hierarchy (4 tables)
-- =============================================================================

CREATE TABLE agent_inbounds_new (
    id TEXT PRIMARY KEY,
    worker_id TEXT NOT NULL DEFAULT '',
    protocol TEXT NOT NULL DEFAULT '',
    port INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (worker_id) REFERENCES agent_workers(id) ON DELETE CASCADE
);

INSERT INTO agent_inbounds_new (
    id, worker_id, protocol, port, enabled, data, updated_at
)
SELECT
    id, worker_id, protocol, port, enabled, data, updated_at
FROM agent_inbounds
WHERE worker_id IN (SELECT id FROM agent_workers);

DROP TABLE agent_inbounds;
ALTER TABLE agent_inbounds_new RENAME TO agent_inbounds;

CREATE INDEX IF NOT EXISTS idx_agent_inbounds_worker_id ON agent_inbounds(worker_id);

CREATE TABLE agent_worker_state_new (
    worker_id TEXT PRIMARY KEY,
    config_version INTEGER NOT NULL DEFAULT 0,
    default_outbound TEXT NOT NULL DEFAULT '',
    outbounds_json TEXT NOT NULL DEFAULT '[]',
    rules_json TEXT NOT NULL DEFAULT '[]',
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (worker_id) REFERENCES agent_workers(id) ON DELETE CASCADE
);

INSERT INTO agent_worker_state_new (
    worker_id, config_version, default_outbound, outbounds_json, rules_json, updated_at
)
SELECT
    worker_id, config_version, default_outbound, outbounds_json, rules_json, updated_at
FROM agent_worker_state
WHERE worker_id IN (SELECT id FROM agent_workers);

DROP TABLE agent_worker_state;
ALTER TABLE agent_worker_state_new RENAME TO agent_worker_state;

CREATE TABLE agent_traffic_history_new (
    worker_id TEXT NOT NULL,
    hour TEXT NOT NULL,
    up INTEGER NOT NULL DEFAULT 0,
    down INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (worker_id, hour),
    FOREIGN KEY (worker_id) REFERENCES agent_workers(id) ON DELETE CASCADE
);

INSERT INTO agent_traffic_history_new (
    worker_id, hour, up, down, updated_at
)
SELECT
    worker_id, hour, up, down, updated_at
FROM agent_traffic_history
WHERE worker_id IN (SELECT id FROM agent_workers);

DROP TABLE agent_traffic_history;
ALTER TABLE agent_traffic_history_new RENAME TO agent_traffic_history;

CREATE TABLE agent_netdiag_history_new (
    worker_id TEXT NOT NULL,
    tested_at TEXT NOT NULL,
    data_json TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (worker_id, tested_at),
    FOREIGN KEY (worker_id) REFERENCES agent_workers(id) ON DELETE CASCADE
);

INSERT INTO agent_netdiag_history_new (
    worker_id, tested_at, data_json, updated_at
)
SELECT
    worker_id, tested_at, data_json, updated_at
FROM agent_netdiag_history
WHERE worker_id IN (SELECT id FROM agent_workers);

DROP TABLE agent_netdiag_history;
ALTER TABLE agent_netdiag_history_new RENAME TO agent_netdiag_history;
