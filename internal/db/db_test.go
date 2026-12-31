package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/wkwbk/MiHub/internal/db"
)

func TestResolvePath(t *testing.T) {
	emptyDir := t.TempDir()
	if got, want := db.ResolvePath(emptyDir), filepath.Join(emptyDir, db.DefaultFilename); got != want {
		t.Fatalf("empty dir: got %q, want %q", got, want)
	}
}

func TestOpenMigrateIdempotentAndConcurrentReadWrite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "mihub.db")

	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	var journalMode string
	if err := database.Reader.QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", journalMode)
	}

	var writerCacheSize, writerJournalLimit, readerCacheSize int
	if err := database.Writer.QueryRowContext(ctx, `PRAGMA cache_size;`).Scan(&writerCacheSize); err != nil {
		t.Fatalf("query writer cache_size: %v", err)
	}
	if writerCacheSize != -4000 {
		t.Fatalf("expected writer cache_size=-4000, got %d", writerCacheSize)
	}
	if err := database.Writer.QueryRowContext(ctx, `PRAGMA journal_size_limit;`).Scan(&writerJournalLimit); err != nil {
		t.Fatalf("query writer journal_size_limit: %v", err)
	}
	if writerJournalLimit != 8*1024*1024 {
		t.Fatalf("expected writer journal_size_limit=8388608, got %d", writerJournalLimit)
	}
	if err := database.Reader.QueryRowContext(ctx, `PRAGMA cache_size;`).Scan(&readerCacheSize); err != nil {
		t.Fatalf("query reader cache_size: %v", err)
	}
	if readerCacheSize != -2000 {
		t.Fatalf("expected reader cache_size=-2000, got %d", readerCacheSize)
	}

	var migCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migCount != 1 {
		t.Fatalf("expected 1 baseline migration, got %d", migCount)
	}

	// Verify core schema tables and columns exist.
	for _, tbl := range []string{"sub_users", "sub_user_ips", "sub_user_short_links", "agent_member_traffic_history"} {
		var name string
		if err := database.Reader.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name); err != nil || name != tbl {
			t.Fatalf("expected table %q after migration, got name=%q err=%v", tbl, name, err)
		}
	}
	{
		var found int
		if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('agent_users') WHERE name = 'kind'`).Scan(&found); err != nil || found != 0 {
			t.Fatalf("expected agent_users.kind absent after migration, got found=%d err=%v", found, err)
		}
	}

	// Re-running Migrate must be idempotent.
	if err := database.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	// Verify Reader pool rejects writes (query_only / mode=ro).
	if _, err := database.Reader.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('ro_test', '{}')`); err == nil {
		t.Fatalf("expected write on Reader pool to fail")
	}

	// Concurrent reads and serialized writes across goroutines.
	var wg sync.WaitGroup
	errCh := make(chan error, 32)

	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				key := fmt.Sprintf("k-%d-%d", workerIdx, i)
				err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
					_, execErr := tx.ExecContext(
						txCtx,
						`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
						key,
						`{"ok":true}`,
					)
					return execErr
				})
				if err != nil {
					errCh <- fmt.Errorf("writer %d iter %d: %w", workerIdx, i, err)
					return
				}
			}
		}(w)
	}

	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func(readerIdx int) {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				var cnt int
				if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings`).Scan(&cnt); err != nil {
					errCh <- fmt.Errorf("reader %d iter %d: %w", readerIdx, i, err)
					return
				}
			}
		}(r)
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent db error: %v", e)
	}
}

func TestBackupToVacuumIntoAndCloseCheckpoint(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "mihub.db")
	backupPath := filepath.Join(tmpDir, "snapshots", "backup.db")

	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}

	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `INSERT INTO settings (key, value) VALUES ('main', '{"fileName":"MiHub"}')`)
		return err
	}); err != nil {
		t.Fatalf("insert settings: %v", err)
	}

	if err := database.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("BackupTo failed: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	restored, err := db.Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("open backup db failed: %v", err)
	}
	defer restored.Close()

	var val string
	if err := restored.Reader.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'main'`).Scan(&val); err != nil {
		t.Fatalf("query backup settings: %v", err)
	}
	if val != `{"fileName":"MiHub"}` {
		t.Fatalf("unexpected backup value: %q", val)
	}
}

func assertBaselineSchemaAndIndexes(t *testing.T, ctx context.Context, database *db.DB) {
	t.Helper()

	var userVer int
	if err := database.Reader.QueryRowContext(ctx, `PRAGMA user_version;`).Scan(&userVer); err != nil {
		t.Fatalf("query user_version: %v", err)
	}
	if userVer != 1 {
		t.Fatalf("expected user_version=1, got %d", userVer)
	}

	var migCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migCount != 1 {
		t.Fatalf("expected 1 baseline migration, got %d", migCount)
	}

	// Verify core decoupled tables and columns exist.
	for _, tbl := range []string{"sub_users", "sub_user_ips", "sub_user_short_links", "agent_member_traffic_history"} {
		var name string
		if err := database.Reader.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name); err != nil || name != tbl {
			t.Fatalf("expected table %q after migration, got name=%q err=%v", tbl, name, err)
		}
	}
	for _, col := range []string{"id", "name", "kind", "enabled", "plan_id", "token"} {
		var found int
		if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('sub_users') WHERE name = ?`, col).Scan(&found); err != nil || found != 1 {
			t.Fatalf("expected column sub_users.%s after migration, got found=%d err=%v", col, found, err)
		}
	}
	for _, col := range []string{"user_id", "user_name", "source_count", "success_count", "fail_count"} {
		var found int
		if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('sub_access_events') WHERE name = ?`, col).Scan(&found); err != nil || found != 1 {
			t.Fatalf("expected column sub_access_events.%s after migration, got found=%d err=%v", col, found, err)
		}
	}
	for _, deadCol := range []string{"share_id", "share_remark"} {
		var found int
		if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('sub_access_events') WHERE name = ?`, deadCol).Scan(&found); err != nil || found != 0 {
			t.Fatalf("expected column sub_access_events.%s absent, got found=%d err=%v", deadCol, found, err)
		}
	}

	migRows, err := database.Reader.QueryContext(ctx, `SELECT version, name FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query schema_migrations rows: %v", err)
	}
	type migEntry struct {
		ver  int
		name string
	}
	var migEntries []migEntry
	for migRows.Next() {
		var e migEntry
		if scanErr := migRows.Scan(&e.ver, &e.name); scanErr != nil {
			migRows.Close()
			t.Fatalf("scan schema_migrations row: %v", scanErr)
		}
		migEntries = append(migEntries, e)
	}
	if err := migRows.Err(); err != nil {
		migRows.Close()
		t.Fatalf("iterate schema_migrations rows: %v", err)
	}
	migRows.Close()
	wantMigs := []migEntry{
		{ver: 1, name: "0001_init.sql"},
	}
	if len(migEntries) != len(wantMigs) {
		t.Fatalf("expected %d migrations, got %+v", len(wantMigs), migEntries)
	}
	for i := range wantMigs {
		if migEntries[i] != wantMigs[i] {
			t.Fatalf("expected migration[%d]=%+v, got %+v", i, wantMigs[i], migEntries[i])
		}
	}

	assertTableExists := func(name string) {
		t.Helper()
		var cnt int
		err := database.Reader.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			name,
		).Scan(&cnt)
		if err != nil {
			t.Fatalf("query sqlite_master for table %s: %v", name, err)
		}
		if cnt != 1 {
			t.Fatalf("expected table %s to exist, got count=%d", name, cnt)
		}
	}

	coreTables := []string{
		"subscriptions",
		"nodes",
		"profiles",
		"guestbook",
		"settings",
		"cache",
		"error_reports",
		"agent_workers",
		"agent_inbounds",
		"agent_users",
		"agent_hosts",
		"agent_global_outbounds",
		"agent_routing_profiles",
		"agent_balancers",
		"agent_worker_state",
		"agent_managed_certs",
		"agent_dns_providers",
		"agent_kv_config",
		"agent_traffic_history",
		"agent_netdiag_history",
		"audit_logs",
		"sub_user_short_links",
		"sub_users",
		"sub_user_ips",
		"agent_member_traffic_history",
		"sub_access_events",
		"public_icons",
		"auth_sessions",
		"profile_resource_refs",
	}
	for _, tbl := range coreTables {
		assertTableExists(tbl)
	}

	getTableColumns := func(table string) map[string]bool {
		t.Helper()
		rows, err := database.Reader.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s);`, table))
		if err != nil {
			t.Fatalf("PRAGMA table_info(%s): %v", table, err)
		}
		defer rows.Close()
		cols := make(map[string]bool)
		for rows.Next() {
			var cid int
			var name, colType string
			var notNull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				t.Fatalf("scan table_info(%s): %v", table, err)
			}
			cols[name] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate table_info(%s): %v", table, err)
		}
		return cols
	}

	profileCols := getTableColumns("profiles")
	for _, wantCol := range []string{"id", "name", "enabled", "sort_index", "data", "config_version"} {
		if !profileCols[wantCol] {
			t.Fatalf("expected profiles.%s column to exist", wantCol)
		}
	}
	for _, deadCol := range []string{"link_id", "is_public", "download_count", "short_link"} {
		if profileCols[deadCol] {
			t.Fatalf("expected dead column profiles.%s to be absent", deadCol)
		}
	}
	settingsCols := getTableColumns("settings")
	if !settingsCols["config_version"] {
		t.Fatalf("expected settings.config_version column to exist")
	}
	certCols := getTableColumns("agent_managed_certs")
	for _, col := range []string{"san_domains_json", "auto_renew", "last_error", "dns_provider_id", "auto_sync_new_workers"} {
		if !certCols[col] {
			t.Fatalf("expected agent_managed_certs.%s column to exist", col)
		}
	}

	for _, deadTbl := range []string{"access_logs", "profile_shares", "profile_members", "profile_share_ips", "profile_short_links", "user_plans", "user_subscriptions", "user_sub_ips", "user_short_links"} {
		var cnt int
		if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, deadTbl).Scan(&cnt); err != nil {
			t.Fatalf("check absent table %s: %v", deadTbl, err)
		}
		if cnt != 0 {
			t.Fatalf("expected dead table %s to be absent, got count=%d", deadTbl, cnt)
		}
	}

	assertIndexExists := func(name string, want bool) {
		t.Helper()
		var cnt int
		err := database.Reader.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
			name,
		).Scan(&cnt)
		if err != nil {
			t.Fatalf("query sqlite_master for %s: %v", name, err)
		}
		if want && cnt != 1 {
			t.Fatalf("expected index %s to exist, got count=%d", name, cnt)
		}
		if !want && cnt != 0 {
			t.Fatalf("expected index %s to not exist, got count=%d", name, cnt)
		}
	}

	expectedIndexes := []string{
		"idx_subscriptions_updated_at",
		"idx_subscriptions_enabled_sort",
		"idx_nodes_updated_at",
		"idx_nodes_enabled_sort",
		"idx_profiles_updated_at",
		"idx_profiles_enabled_sort",
		"idx_guestbook_created_at",
		"idx_guestbook_updated_at",
		"idx_settings_updated_at",
		"idx_cache_expires_at",
		"idx_cache_updated_at",
		"idx_error_reports_timestamp",
		"idx_agent_inbounds_worker_id",
		"idx_agent_inbounds_worker_tag",
		"idx_agent_workers_last_seen",
		"idx_audit_logs_timestamp",
		"idx_audit_logs_category",
		"idx_audit_logs_action",
		"idx_audit_logs_status",
		"idx_agent_users_email",
		"idx_sub_user_short_links_user_id",
		"idx_sub_users_token_nocase",
		"idx_sub_users_plan_id",
		"idx_sub_users_kind",
		"idx_sub_user_ips_last_seen",
		"idx_member_traffic_hour",
		"idx_member_traffic_worker_hour",
		"idx_sub_access_events_ts",
		"idx_sub_access_events_user_ts",
		"idx_sub_access_events_profile_ts",
		"idx_sub_access_events_outcome_ts",
		"idx_sub_access_events_kind_ts",
	}
	for _, idx := range expectedIndexes {
		assertIndexExists(idx, true)
	}
}

func TestFreshBaselineSchemaIdempotentAndExplainQueryPlan(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "fresh.db")

	freshDB, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open fresh failed: %v", err)
	}
	defer freshDB.Close()
	assertBaselineSchemaAndIndexes(t, ctx, freshDB)

	// Re-running Migrate must be idempotent.
	if err := freshDB.Migrate(ctx); err != nil {
		t.Fatalf("idempotent Migrate on fresh DB failed: %v", err)
	}
	assertBaselineSchemaAndIndexes(t, ctx, freshDB)
	if err := freshDB.Close(); err != nil {
		t.Fatalf("Close fresh DB failed: %v", err)
	}

	// Reopening the database must also be idempotent.
	reopenedDB, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open reopen failed: %v", err)
	}
	defer reopenedDB.Close()
	assertBaselineSchemaAndIndexes(t, ctx, reopenedDB)

	cases := []struct {
		name        string
		query       string
		args        []any
		mustContain []string
		mustNotHave []string
	}{
		{
			name:        "GuestbookCreatedAtDesc",
			query:       `SELECT id, data FROM guestbook ORDER BY created_at DESC`,
			mustContain: []string{"idx_guestbook_created_at"},
			mustNotHave: []string{"USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "AgentTrafficHistoryPKPrefix",
			query:       `SELECT worker_id, hour, up, down FROM agent_traffic_history WHERE worker_id = ? ORDER BY hour ASC`,
			args:        []any{"wk-1"},
			mustContain: []string{"sqlite_autoindex_agent_traffic_history_1"},
			mustNotHave: []string{"SCAN agent_traffic_history"},
		},
		{
			name:        "AgentNetdiagHistoryPKPrefix",
			query:       `SELECT worker_id, data_json FROM agent_netdiag_history WHERE worker_id = ? ORDER BY tested_at ASC`,
			args:        []any{"wk-1"},
			mustContain: []string{"sqlite_autoindex_agent_netdiag_history_1"},
			mustNotHave: []string{"SCAN agent_netdiag_history"},
		},
		{
			name:        "AuditLogsCategoryTimestampDesc",
			query:       `SELECT id, action FROM audit_logs WHERE category = ? ORDER BY timestamp DESC LIMIT 50`,
			args:        []any{"auth"},
			mustContain: []string{"idx_audit_logs_category"},
			mustNotHave: []string{"SCAN audit_logs", "USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "AuditLogsStatusTimestampDesc",
			query:       `SELECT id, action FROM audit_logs WHERE status = ? ORDER BY timestamp DESC LIMIT 50`,
			args:        []any{"success"},
			mustContain: []string{"idx_audit_logs_status"},
			mustNotHave: []string{"SCAN audit_logs", "USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "SubUsersTokenNoCase",
			query:       `SELECT id, token FROM sub_users WHERE token = ? COLLATE NOCASE`,
			args:        []any{"u_test123"},
			mustContain: []string{"idx_sub_users_token_nocase"},
			mustNotHave: []string{"SCAN sub_users"},
		},
		{
			name:        "SubAccessEventsKindTsDesc",
			query:       `SELECT id FROM sub_access_events WHERE client_kind = ? ORDER BY ts_ms DESC LIMIT 50`,
			args:        []any{"clash"},
			mustContain: []string{"idx_sub_access_events_kind_ts"},
			mustNotHave: []string{"SCAN sub_access_events", "USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "ProfileResourceRefsLookup",
			query:       `SELECT profile_id FROM profile_resource_refs WHERE ref_kind = ? AND ref_id = ?`,
			args:        []any{"subscription", "sub-1"},
			mustContain: []string{"idx_profile_resource_refs_lookup"},
			mustNotHave: []string{"SCAN profile_resource_refs"},
		},
		{
			name:        "ProfilesEnabledSortIndex",
			query:       `SELECT id FROM profiles WHERE enabled = 1 ORDER BY sort_index ASC`,
			mustContain: []string{"idx_profiles_enabled_sort"},
			mustNotHave: []string{"SCAN profiles", "USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "SubscriptionsEnabledSortIndex",
			query:       `SELECT id FROM subscriptions WHERE enabled = 1 ORDER BY sort_index ASC`,
			mustContain: []string{"idx_subscriptions_enabled_sort"},
			mustNotHave: []string{"SCAN subscriptions", "USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:        "AgentUsersEmailNoCase",
			query:       `SELECT id FROM agent_users WHERE email = ? COLLATE NOCASE`,
			args:        []any{"alice@example.com"},
			mustContain: []string{"idx_agent_users_email"},
			mustNotHave: []string{"SCAN agent_users"},
		},
		{
			name:        "AgentInboundsWorkerTag",
			query:       `SELECT id FROM agent_inbounds WHERE worker_id = ? AND tag = ?`,
			args:        []any{"wk-1", "in-vless"},
			mustContain: []string{"idx_agent_inbounds_worker_tag"},
			mustNotHave: []string{"SCAN agent_inbounds"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := reopenedDB.Reader.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.query, tc.args...)
			if err != nil {
				t.Fatalf("EXPLAIN QUERY PLAN (%s): %v", tc.query, err)
			}
			defer rows.Close()

			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					t.Fatalf("scan query plan (%s): %v", tc.query, err)
				}
				details = append(details, detail)
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("iterate query plan (%s): %v", tc.query, err)
			}
			plan := strings.Join(details, "\n")
			for _, sub := range tc.mustContain {
				if !strings.Contains(plan, sub) {
					t.Fatalf("expected query plan to contain %q, got:\n%s", sub, plan)
				}
			}
			for _, bad := range tc.mustNotHave {
				if strings.Contains(plan, bad) {
					t.Fatalf("expected query plan NOT to contain %q, got:\n%s", bad, plan)
				}
			}
		})
	}
}

func TestMigrateRejectsLegacyPreSquashDatabaseWithActionableHint(t *testing.T) {
	ctx := context.Background()
	legacyPath := filepath.Join(t.TempDir(), "legacy.db")

	rawDB, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatalf("sql.Open legacy db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
		CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO schema_migrations (version, name, checksum) VALUES
			(1, '0001_init.sql', 'legacy_v1_checksum'),
			(7, '0007_legacy.sql', 'legacy_v7_checksum');
	`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy schema_migrations: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw legacy db: %v", err)
	}

	database, err := db.Open(ctx, legacyPath)
	if database != nil {
		_ = database.Close()
	}
	if err == nil {
		t.Fatalf("expected db.Open to reject legacy pre-squash database")
	}
	msg := err.Error()
	for _, want := range []string{"checksum mismatch", "JSON", "mihub.db"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected actionable legacy upgrade error containing %q, got: %s", want, msg)
		}
	}
}
