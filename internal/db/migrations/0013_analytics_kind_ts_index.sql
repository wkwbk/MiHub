CREATE INDEX IF NOT EXISTS idx_sub_access_events_kind_ts ON sub_access_events(client_kind, ts_ms DESC);
