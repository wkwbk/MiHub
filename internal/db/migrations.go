package db

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type migrationFile struct {
	version  int
	name     string
	sql      string
	checksum string
}

const createSchemaMigrationsSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    checksum TEXT NOT NULL,
    applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
);`

func loadEmbeddedMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}

	var list []migrationFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(entry.Name(), "_", 2)
		ver, err := strconv.Atoi(parts[0])
		if err != nil || ver <= 0 {
			return nil, fmt.Errorf("invalid migration version prefix in %q", entry.Name())
		}
		raw, err := fs.ReadFile(migrationFS, "migrations/"+entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		sum := sha256.Sum256(raw)
		list = append(list, migrationFile{
			version:  ver,
			name:     entry.Name(),
			sql:      string(raw),
			checksum: hex.EncodeToString(sum[:]),
		})
	}

	slices.SortFunc(list, func(a, b migrationFile) int {
		return cmp.Compare(a.version, b.version)
	})
	return list, nil
}

// Migrate applies all pending embedded SQL migrations idempotently inside immediate transactions.
func (d *DB) Migrate(ctx context.Context) error {
	migrations, err := loadEmbeddedMigrations()
	if err != nil {
		return err
	}

	if _, err := d.Writer.ExecContext(ctx, createSchemaMigrationsSQL); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	applied := make(map[int]string)
	rows, err := d.Writer.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("query schema_migrations: %w", err)
	}
	for rows.Next() {
		var ver int
		var sum string
		if scanErr := rows.Scan(&ver, &sum); scanErr != nil {
			rows.Close()
			return fmt.Errorf("scan schema_migrations: %w", scanErr)
		}
		applied[ver] = sum
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate schema_migrations: %w", err)
	}
	rows.Close()

	maxEmbeddedVersion := 0
	if len(migrations) > 0 {
		maxEmbeddedVersion = migrations[len(migrations)-1].version
	}
	maxAppliedVersion := 0
	for ver := range applied {
		if ver > maxAppliedVersion {
			maxAppliedVersion = ver
		}
	}

	for _, m := range migrations {
		if existingSum, ok := applied[m.version]; ok {
			if existingSum != m.checksum {
				if m.version == 1 {
					return fmt.Errorf(
						"incompatible legacy database schema (migration 1 %s checksum mismatch: db=%s embedded=%s): "+
							"in-place SQLite upgrade from pre-single-outlet MiHub is not supported; "+
							"export a JSON backup in the previous version, move/remove the old mihub.db to start fresh, and import the JSON backup "+
							"(检测到旧版数据库结构，当前版本已重置单出口架构基线，不支持直接复用旧 mihub.db 原地升级；请先在旧版导出 JSON 备份，移走旧 mihub.db 启动新库后再通过备份恢复自动迁移)",
						m.name,
						existingSum,
						m.checksum,
					)
				}
				return fmt.Errorf("migration %d (%s) checksum mismatch: db=%s embedded=%s", m.version, m.name, existingSum, m.checksum)
			}
			continue
		}
		disableForeignKeys := strings.HasPrefix(strings.TrimSpace(m.sql), "-- pragma: foreign_keys=off")
		if err := d.applyMigration(ctx, m, disableForeignKeys); err != nil {
			return err
		}
	}

	if maxAppliedVersion > maxEmbeddedVersion {
		return fmt.Errorf(
			"incompatible database schema version %d (binary supports up to %d): "+
				"please use a matching MiHub binary or migrate via JSON backup restore",
			maxAppliedVersion,
			maxEmbeddedVersion,
		)
	}

	return nil
}

func (d *DB) applyMigration(ctx context.Context, m migrationFile, disableForeignKeys bool) error {
	runInTx := func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, m.sql); err != nil {
			return fmt.Errorf("exec migration %s: %w", m.name, err)
		}
		if disableForeignKeys {
			if err := verifyForeignKeyCheckInTx(txCtx, tx, m.name); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			m.version,
			m.name,
			m.checksum,
		); err != nil {
			return fmt.Errorf("record migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(txCtx, fmt.Sprintf("PRAGMA user_version = %d;", m.version)); err != nil {
			return fmt.Errorf("update user_version for %s: %w", m.name, err)
		}
		return nil
	}

	if !disableForeignKeys {
		return d.WithTx(ctx, runInTx)
	}

	// SQLite ignores PRAGMA foreign_keys changes inside an active transaction,
	// so pin a dedicated *sql.Conn across toggle -> immediate tx -> restore.
	conn, err := d.Writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire writer conn for %s: %w", m.name, err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
		return fmt.Errorf("disable foreign_keys for %s: %w", m.name, err)
	}
	reEnabled := false
	defer func() {
		if !reEnabled {
			_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration tx for %s: %w", m.name, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if err := runInTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration tx for %s: %w", m.name, err)
	}
	committed = true

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON;`); err != nil {
		return fmt.Errorf("re-enable foreign_keys after %s: %w", m.name, err)
	}
	reEnabled = true
	return nil
}

func verifyForeignKeyCheckInTx(ctx context.Context, tx *sql.Tx, migrationName string) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check;`)
	if err != nil {
		return fmt.Errorf("foreign_key_check after %s: %w", migrationName, err)
	}
	defer rows.Close()
	if rows.Next() {
		var tbl, parent string
		var rowid, fkid int64
		if scanErr := rows.Scan(&tbl, &rowid, &parent, &fkid); scanErr != nil {
			return fmt.Errorf("foreign_key_check scan after %s: %w", migrationName, scanErr)
		}
		return fmt.Errorf("foreign_key_check failed after %s: table=%s rowid=%d parent=%s fkid=%d", migrationName, tbl, rowid, parent, fkid)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("foreign_key_check rows after %s: %w", migrationName, err)
	}
	return nil
}
