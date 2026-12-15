-- =============================================================================
-- Dual-Mode Progressive Architecture Schema (Phase 1)
-- =============================================================================

-- 1. Extend profile_shares to unify temporary shares and member-bound subscriptions.
ALTER TABLE profile_shares ADD COLUMN share_kind TEXT NOT NULL DEFAULT 'temporary';
ALTER TABLE profile_shares ADD COLUMN member_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_profile_shares_member_id ON profile_shares(member_id);
CREATE INDEX IF NOT EXISTS idx_profile_shares_profile_kind ON profile_shares(profile_id, share_kind);

-- 2. N:M binding table between profiles and proxy members (agent_users).
CREATE TABLE IF NOT EXISTS profile_members (
    profile_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    primary_share_id TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, member_id)
);

CREATE INDEX IF NOT EXISTS idx_profile_members_member_id ON profile_members(member_id);

-- 3. Hourly traffic attribution table by member x worker x inbound.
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
