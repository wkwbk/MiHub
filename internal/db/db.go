package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/logging"
	_ "modernc.org/sqlite"
)

// DefaultFilename is the SQLite database filename inside a data directory.
const (
	DefaultFilename = "mihub.db"

	defaultWriterCacheKB         = -4000
	defaultReaderCacheKB         = -2000
	defaultJournalSizeLimit      = 8 * 1024 * 1024
	defaultReaderMaxIdleConns    = 2
	defaultReaderConnMaxIdleTime = 2 * time.Minute
)

// ResolvePath resolves the SQLite database file path under dataDir.
func ResolvePath(dataDir string) string {
	return filepath.Join(dataDir, DefaultFilename)
}

// DB manages a single SQLite database file using a serialized writer pool and a concurrent WAL reader pool.
type DB struct {
	Path   string
	Writer *sql.DB
	Reader *sql.DB

	closeOnce sync.Once
	closeErr  error
}

func buildFileURI(absPath string, readOnly bool) string {
	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := url.URL{
		Scheme: "file",
		Path:   slashPath,
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "temp_store(MEMORY)")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", fmt.Sprintf("cache_size(%d)", defaultReaderCacheKB))
		q.Add("_pragma", "query_only(ON)")
	} else {
		q.Add("_pragma", fmt.Sprintf("cache_size(%d)", defaultWriterCacheKB))
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(NORMAL)")
		q.Add("_pragma", "foreign_keys(ON)")
		q.Add("_pragma", fmt.Sprintf("journal_size_limit(%d)", defaultJournalSizeLimit))
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open initializes the SQLite database at dbPath, runs embedded migrations, and opens Writer + Reader pools.
func Open(ctx context.Context, dbPath string) (*DB, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, fmt.Errorf("sqlite db path is required")
	}
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolve db path %q: %w", dbPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	writer, err := sql.Open("sqlite", buildFileURI(absPath, false))
	if err != nil {
		return nil, fmt.Errorf("open writer pool: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxLifetime(0)

	if err := writer.PingContext(ctx); err != nil {
		writer.Close()
		return nil, fmt.Errorf("ping writer pool: %w", err)
	}

	// Ensure core PRAGMAs are active on the physical writer connection.
	writerPragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA temp_store = MEMORY;",
		"PRAGMA cache_size = " + strconv.Itoa(defaultWriterCacheKB) + ";",
		"PRAGMA journal_size_limit = " + strconv.Itoa(defaultJournalSizeLimit) + ";",
	}
	for _, stmt := range writerPragmas {
		if _, err := writer.ExecContext(ctx, stmt); err != nil {
			writer.Close()
			return nil, fmt.Errorf("apply writer pragma (%s): %w", stmt, err)
		}
	}

	database := &DB{
		Path:   absPath,
		Writer: writer,
	}

	if err := database.Migrate(ctx); err != nil {
		writer.Close()
		return nil, err
	}

	reader, err := sql.Open("sqlite", buildFileURI(absPath, true))
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("open reader pool: %w", err)
	}
	maxReaders := runtime.NumCPU()
	if maxReaders < 2 {
		maxReaders = 2
	}
	if maxReaders > 4 {
		maxReaders = 4
	}
	reader.SetMaxOpenConns(maxReaders)
	reader.SetMaxIdleConns(defaultReaderMaxIdleConns)
	reader.SetConnMaxIdleTime(defaultReaderConnMaxIdleTime)
	reader.SetConnMaxLifetime(0)

	if err := reader.PingContext(ctx); err != nil {
		reader.Close()
		writer.Close()
		return nil, fmt.Errorf("ping reader pool: %w", err)
	}
	database.Reader = reader

	return database, nil
}

// WithTx executes fn inside a serialized BEGIN IMMEDIATE transaction on Writer.
func (d *DB) WithTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
	if d == nil || d.Writer == nil {
		return fmt.Errorf("database writer not initialized")
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin immediate tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	committed = true
	return nil
}

// BackupTo creates a consistent standalone SQLite snapshot using VACUUM INTO without blocking WAL readers.
func (d *DB) BackupTo(ctx context.Context, destPath string) error {
	if d == nil || d.Writer == nil {
		return fmt.Errorf("database writer not initialized")
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return fmt.Errorf("resolve backup path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absDest), 0o755); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d", absDest, time.Now().UnixNano())
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := d.Writer.ExecContext(ctx, `VACUUM INTO ?`, tmpPath); err != nil {
		return fmt.Errorf("vacuum into %q: %w", absDest, err)
	}
	// Windows FlushFileBuffers requires a writable handle on the file being synced.
	f, err := os.OpenFile(tmpPath, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open vacuum backup %q: %w", tmpPath, err)
	}
	if syncErr := f.Sync(); syncErr != nil {
		_ = f.Close()
		return fmt.Errorf("sync vacuum backup %q: %w", tmpPath, syncErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		return fmt.Errorf("close vacuum backup %q: %w", tmpPath, closeErr)
	}
	if err := os.Rename(tmpPath, absDest); err != nil {
		return fmt.Errorf("replace backup %q: %w", absDest, err)
	}
	cleanup = false
	return nil
}

// Optimize runs SQLite query planner maintenance on the writer handle.
func (d *DB) Optimize(ctx context.Context) error {
	if d == nil || d.Writer == nil {
		return fmt.Errorf("database writer not initialized")
	}
	_, err := d.Writer.ExecContext(ctx, `PRAGMA optimize`)
	return err
}

// Close closes Reader, runs WAL checkpoint(TRUNCATE) on Writer, and closes Writer.
func (d *DB) Close() error {
	if d == nil {
		return nil
	}
	d.closeOnce.Do(func() {
		var errs []string
		if d.Reader != nil {
			if err := d.Reader.Close(); err != nil {
				errs = append(errs, fmt.Sprintf("close reader: %v", err))
			}
		}
		if d.Writer != nil {
			chkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			var busy, logFrames, checkpointed int
			chkErr := d.Writer.QueryRowContext(chkCtx, `PRAGMA wal_checkpoint(TRUNCATE);`).Scan(&busy, &logFrames, &checkpointed)
			cancel()
			if chkErr != nil {
				logging.Module("system").Warn("wal checkpoint on close failed", "op", "db.wal_checkpoint", "err", chkErr.Error())
				errs = append(errs, fmt.Sprintf("wal_checkpoint: %v", chkErr))
			} else if busy != 0 {
				logging.Module("system").Warn("wal checkpoint on close incomplete", "op", "db.wal_checkpoint", "busy", busy, "log_frames", logFrames, "checkpointed", checkpointed)
			}
			if err := d.Writer.Close(); err != nil {
				errs = append(errs, fmt.Sprintf("close writer: %v", err))
			}
		}
		if len(errs) > 0 {
			d.closeErr = fmt.Errorf("%s", strings.Join(errs, "; "))
		}
	})
	return d.closeErr
}
