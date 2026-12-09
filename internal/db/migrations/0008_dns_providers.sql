CREATE TABLE IF NOT EXISTS agent_dns_providers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL DEFAULT 'cloudflare',
    config_json TEXT NOT NULL DEFAULT '{}',
    is_default INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT ''
);

ALTER TABLE agent_managed_certs ADD COLUMN dns_provider_id TEXT NOT NULL DEFAULT '';
