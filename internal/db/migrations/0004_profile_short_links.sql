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
