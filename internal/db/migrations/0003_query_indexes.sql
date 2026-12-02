DROP INDEX IF EXISTS idx_agent_traffic_history_worker_id;
DROP INDEX IF EXISTS idx_agent_netdiag_history_worker_id;

CREATE INDEX IF NOT EXISTS idx_guestbook_created_at ON guestbook(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_profiles_custom_id_nocase ON profiles(custom_id COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_profiles_link_id_nocase ON profiles(link_id COLLATE NOCASE);
