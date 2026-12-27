-- =============================================================================
-- Core Entities Schema Normalization & Profile Resource Reference Join Table
-- =============================================================================

-- 1. Subscriptions structured metadata columns
ALTER TABLE subscriptions ADD COLUMN name TEXT NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN url TEXT NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;
ALTER TABLE subscriptions ADD COLUMN source_type TEXT NOT NULL DEFAULT 'remote';
ALTER TABLE subscriptions ADD COLUMN sort_index REAL NOT NULL DEFAULT 0;
ALTER TABLE subscriptions ADD COLUMN node_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE subscriptions ADD COLUMN last_error TEXT NOT NULL DEFAULT '';

UPDATE subscriptions
SET name = COALESCE(CAST(json_extract(data, '$.name') AS TEXT), ''),
    url = COALESCE(CAST(json_extract(data, '$.url') AS TEXT), ''),
    enabled = CASE WHEN json_extract(data, '$.enabled') IN (0, 'false') THEN 0 ELSE 1 END,
    source_type = COALESCE(NULLIF(LOWER(TRIM(CAST(json_extract(data, '$.sourceType') AS TEXT))), ''), 'remote'),
    sort_index = COALESCE(CAST(json_extract(data, '$.sortIndex') AS REAL), 0),
    node_count = COALESCE(CAST(json_extract(data, '$.nodeCount') AS INTEGER), 0),
    last_error = COALESCE(CAST(json_extract(data, '$.lastError') AS TEXT), '')
WHERE json_valid(data);

CREATE INDEX IF NOT EXISTS idx_subscriptions_enabled_sort ON subscriptions(enabled, sort_index);

-- 2. Manual Nodes structured metadata columns
ALTER TABLE nodes ADD COLUMN name TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN protocol TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN sort_index REAL NOT NULL DEFAULT 0;

UPDATE nodes
SET name = COALESCE(CAST(json_extract(data, '$.name') AS TEXT), ''),
    protocol = COALESCE(
        NULLIF(LOWER(TRIM(CAST(json_extract(data, '$.protocol') AS TEXT))), ''),
        NULLIF(LOWER(TRIM(CAST(json_extract(data, '$.rawConfig.type') AS TEXT))), ''),
        CASE
            WHEN INSTR(TRIM(COALESCE(CAST(json_extract(data, '$.url') AS TEXT), '')), '://') > 1
            THEN LOWER(SUBSTR(
                TRIM(COALESCE(CAST(json_extract(data, '$.url') AS TEXT), '')),
                1,
                INSTR(TRIM(COALESCE(CAST(json_extract(data, '$.url') AS TEXT), '')), '://') - 1
            ))
            ELSE ''
        END
    ),
    enabled = CASE WHEN json_extract(data, '$.enabled') IN (0, 'false') THEN 0 ELSE 1 END,
    sort_index = COALESCE(CAST(json_extract(data, '$.sortIndex') AS REAL), 0)
WHERE json_valid(data);

CREATE INDEX IF NOT EXISTS idx_nodes_enabled_sort ON nodes(enabled, sort_index);

-- 3. Profiles structured metadata & hot-counter columns
ALTER TABLE profiles ADD COLUMN name TEXT NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;
ALTER TABLE profiles ADD COLUMN is_public INTEGER NOT NULL DEFAULT 0;
ALTER TABLE profiles ADD COLUMN sort_index REAL NOT NULL DEFAULT 0;
ALTER TABLE profiles ADD COLUMN download_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE profiles ADD COLUMN short_link TEXT NOT NULL DEFAULT '';

UPDATE profiles
SET name = COALESCE(CAST(json_extract(data, '$.name') AS TEXT), ''),
    enabled = CASE WHEN json_extract(data, '$.enabled') IN (0, 'false') THEN 0 ELSE 1 END,
    is_public = CASE WHEN json_extract(data, '$.isPublic') IN (1, 'true') THEN 1 ELSE 0 END,
    sort_index = COALESCE(CAST(json_extract(data, '$.sortIndex') AS REAL), 0),
    download_count = COALESCE(CAST(json_extract(data, '$.downloadCount') AS INTEGER), 0),
    short_link = COALESCE(CAST(json_extract(data, '$.shortLink') AS TEXT), '')
WHERE json_valid(data);

CREATE INDEX IF NOT EXISTS idx_profiles_enabled_sort ON profiles(enabled, sort_index);
CREATE INDEX IF NOT EXISTS idx_profiles_public ON profiles(is_public, enabled);

-- 4. Normalized Profile -> Resource/SubProfile references with cascade delete & reverse lookup index
CREATE TABLE IF NOT EXISTS profile_resource_refs (
    profile_id TEXT NOT NULL,
    ref_kind TEXT NOT NULL,
    ref_id TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (profile_id, ref_kind, ref_id),
    FOREIGN KEY (profile_id) REFERENCES profiles(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_profile_resource_refs_lookup ON profile_resource_refs(ref_kind, ref_id);

INSERT OR IGNORE INTO profile_resource_refs (profile_id, ref_kind, ref_id, sort_order)
SELECT profile_id, 'subscription', ref_id, sort_order
FROM (
    SELECT p.id AS profile_id,
           CASE
               WHEN je.type = 'object' THEN TRIM(COALESCE(CAST(json_extract(je.value, '$.id') AS TEXT), ''))
               ELSE TRIM(COALESCE(CAST(je.value AS TEXT), ''))
           END AS ref_id,
           CAST(je.key AS INTEGER) AS sort_order
    FROM profiles p, json_each(p.data, '$.subscriptions') je
    WHERE json_valid(p.data)
      AND json_type(p.data, '$.subscriptions') = 'array'
)
WHERE ref_id <> '';

INSERT OR IGNORE INTO profile_resource_refs (profile_id, ref_kind, ref_id, sort_order)
SELECT profile_id, 'manual_node', ref_id, sort_order
FROM (
    SELECT p.id AS profile_id,
           TRIM(COALESCE(CAST(je.value AS TEXT), '')) AS ref_id,
           CAST(je.key AS INTEGER) AS sort_order
    FROM profiles p, json_each(p.data, '$.manualNodes') je
    WHERE json_valid(p.data)
      AND json_type(p.data, '$.manualNodes') = 'array'
)
WHERE ref_id <> '';

INSERT OR IGNORE INTO profile_resource_refs (profile_id, ref_kind, ref_id, sort_order)
SELECT profile_id, 'sub_profile', ref_id, sort_order
FROM (
    SELECT p.id AS profile_id,
           TRIM(COALESCE(CAST(je.value AS TEXT), '')) AS ref_id,
           CAST(je.key AS INTEGER) AS sort_order
    FROM profiles p, json_each(p.data, '$.subProfiles') je
    WHERE json_valid(p.data)
      AND json_type(p.data, '$.subProfiles') = 'array'
)
WHERE ref_id <> '';

-- 5. Agent Inbound & User structured columns
ALTER TABLE agent_inbounds ADD COLUMN tag TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_inbounds ADD COLUMN up INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_inbounds ADD COLUMN down INTEGER NOT NULL DEFAULT 0;

UPDATE agent_inbounds
SET tag = COALESCE(CAST(json_extract(data, '$.tag') AS TEXT), ''),
    up = COALESCE(CAST(json_extract(data, '$.up') AS INTEGER), 0),
    down = COALESCE(CAST(json_extract(data, '$.down') AS INTEGER), 0)
WHERE json_valid(data);

CREATE INDEX IF NOT EXISTS idx_agent_inbounds_worker_tag ON agent_inbounds(worker_id, tag);

ALTER TABLE agent_users ADD COLUMN email TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_users ADD COLUMN expiry_time INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_users ADD COLUMN total_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_users ADD COLUMN up INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agent_users ADD COLUMN down INTEGER NOT NULL DEFAULT 0;

UPDATE agent_users
SET email = COALESCE(CAST(json_extract(data, '$.email') AS TEXT), ''),
    expiry_time = COALESCE(CAST(json_extract(data, '$.expiryTime') AS INTEGER), 0),
    total_bytes = COALESCE(CAST(json_extract(data, '$.totalGB') AS INTEGER), 0),
    up = COALESCE(CAST(json_extract(data, '$.up') AS INTEGER), 0),
    down = COALESCE(CAST(json_extract(data, '$.down') AS INTEGER), 0)
WHERE json_valid(data);

CREATE INDEX IF NOT EXISTS idx_agent_users_email ON agent_users(email COLLATE NOCASE);
