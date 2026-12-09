ALTER TABLE agent_managed_certs ADD COLUMN san_domains_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_managed_certs ADD COLUMN auto_renew INTEGER NOT NULL DEFAULT 1;
ALTER TABLE agent_managed_certs ADD COLUMN last_error TEXT NOT NULL DEFAULT '';
