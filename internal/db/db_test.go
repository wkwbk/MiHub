package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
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

	otherFileDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherFileDir, "legacy.db"), []byte{}, 0o600); err != nil {
		t.Fatalf("write other db: %v", err)
	}
	if got, want := db.ResolvePath(otherFileDir), filepath.Join(otherFileDir, db.DefaultFilename); got != want {
		t.Fatalf("dir with unrelated db: got %q, want %q", got, want)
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
	if migCount != 13 {
		t.Fatalf("expected 13 migrations, got %d", migCount)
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
	if userVer != 13 {
		t.Fatalf("expected user_version=13, got %d", userVer)
	}

	var migCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migCount != 13 {
		t.Fatalf("expected 13 migrations, got %d", migCount)
	}

	assertIndexExists := func(name string, want bool) {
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

	assertIndexExists("idx_agent_traffic_history_worker_id", false)
	assertIndexExists("idx_agent_netdiag_history_worker_id", false)
	assertIndexExists("idx_guestbook_created_at", true)
	assertIndexExists("idx_profiles_custom_id", false)
	assertIndexExists("idx_profiles_custom_id_nocase", false)
	assertIndexExists("idx_profiles_link_id", false)
	assertIndexExists("idx_profiles_link_id_nocase", true)
	assertIndexExists("idx_audit_logs_timestamp", true)
	assertIndexExists("idx_audit_logs_category", true)
	assertIndexExists("idx_profile_short_links_profile_id", true)
	assertIndexExists("idx_profile_shares_token_nocase", true)
	assertIndexExists("idx_profile_shares_profile_id", true)
	assertIndexExists("idx_profile_share_ips_last_seen", true)
	assertIndexExists("idx_sub_access_events_ts", true)
	assertIndexExists("idx_sub_access_events_profile_ts", true)
	assertIndexExists("idx_sub_access_events_share_ts", true)
	assertIndexExists("idx_sub_access_events_outcome_ts", true)
	assertIndexExists("idx_sub_access_events_kind_ts", true)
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
			name:        "ProfilesLinkIDNoCase",
			query:       `SELECT id, data, config_version FROM profiles WHERE link_id = ? COLLATE NOCASE`,
			args:        []any{"p_123456"},
			mustContain: []string{"idx_profiles_link_id_nocase"},
			mustNotHave: []string{"SCAN profiles"},
		},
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
			name:        "ProfileSharesTokenNoCase",
			query:       `SELECT id, profile_id FROM profile_shares WHERE token = ? COLLATE NOCASE`,
			args:        []any{"sh_test123"},
			mustContain: []string{"idx_profile_shares_token_nocase"},
			mustNotHave: []string{"SCAN profile_shares"},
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
