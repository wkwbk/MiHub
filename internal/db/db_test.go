package db_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"database/sql"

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

	var migCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migCount != 3 {
		t.Fatalf("expected 3 migrations, got %d", migCount)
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

func assertIndexStateAfter0003(t *testing.T, ctx context.Context, database *db.DB) {
	t.Helper()

	var userVer int
	if err := database.Reader.QueryRowContext(ctx, `PRAGMA user_version;`).Scan(&userVer); err != nil {
		t.Fatalf("query user_version: %v", err)
	}
	if userVer != 3 {
		t.Fatalf("expected user_version=3, got %d", userVer)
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
			t.Fatalf("expected index %s to be dropped, got count=%d", name, cnt)
		}
	}

	assertIndexExists("idx_agent_traffic_history_worker_id", false)
	assertIndexExists("idx_agent_netdiag_history_worker_id", false)
	assertIndexExists("idx_guestbook_created_at", true)
	assertIndexExists("idx_profiles_custom_id_nocase", true)
	assertIndexExists("idx_profiles_link_id_nocase", true)
}

func TestMigration0003UpgradeAndIndexesIdempotent(t *testing.T) {
	ctx := context.Background()

	// 1. Fresh DB gets all 3 migrations and expected index set.
	freshPath := filepath.Join(t.TempDir(), "fresh.db")
	freshDB, err := db.Open(ctx, freshPath)
	if err != nil {
		t.Fatalf("db.Open fresh failed: %v", err)
	}
	assertIndexStateAfter0003(t, ctx, freshDB)
	if err := freshDB.Migrate(ctx); err != nil {
		t.Fatalf("idempotent Migrate on fresh DB failed: %v", err)
	}
	assertIndexStateAfter0003(t, ctx, freshDB)
	_ = freshDB.Close()

	// 2. Simulate upgrading an existing v2 DB (0001 + 0002 applied) to v3.
	v2Path := filepath.Join(t.TempDir(), "v2.db")
	rawDB, err := sql.Open("sqlite", v2Path)
	if err != nil {
		t.Fatalf("open raw sqlite v2 DB: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	v2Files := []struct {
		ver  int
		name string
	}{
		{1, "0001_business_tables.sql"},
		{2, "0002_agent_tables.sql"},
	}
	for _, mf := range v2Files {
		rawSQL, readErr := os.ReadFile(filepath.Join("migrations", mf.name))
		if readErr != nil {
			t.Fatalf("read migration %s: %v", mf.name, readErr)
		}
		if _, err := rawDB.ExecContext(ctx, string(rawSQL)); err != nil {
			t.Fatalf("exec v2 migration %s: %v", mf.name, err)
		}
		sum := sha256.Sum256(rawSQL)
		if _, err := rawDB.ExecContext(
			ctx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			mf.ver,
			mf.name,
			hex.EncodeToString(sum[:]),
		); err != nil {
			t.Fatalf("record v2 migration %s: %v", mf.name, err)
		}
	}
	if _, err := rawDB.ExecContext(ctx, `PRAGMA user_version = 2;`); err != nil {
		t.Fatalf("set user_version=2: %v", err)
	}
	// Verify redundant indexes exist in v2 before upgrade.
	var preCnt int
	if err := rawDB.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name IN ('idx_agent_traffic_history_worker_id', 'idx_agent_netdiag_history_worker_id')`,
	).Scan(&preCnt); err != nil || preCnt != 2 {
		t.Fatalf("expected 2 redundant indexes in v2 DB before upgrade, got %d (err=%v)", preCnt, err)
	}
	_ = rawDB.Close()

	upgradedDB, err := db.Open(ctx, v2Path)
	if err != nil {
		t.Fatalf("db.Open upgrade from v2 failed: %v", err)
	}
	defer upgradedDB.Close()

	assertIndexStateAfter0003(t, ctx, upgradedDB)
	if err := upgradedDB.Migrate(ctx); err != nil {
		t.Fatalf("repeat Migrate after v2->v3 upgrade failed: %v", err)
	}
	assertIndexStateAfter0003(t, ctx, upgradedDB)
}
