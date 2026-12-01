package db_test

import (
	"context"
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
	if migCount != 2 {
		t.Fatalf("expected 2 migrations, got %d", migCount)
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
