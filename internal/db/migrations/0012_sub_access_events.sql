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
