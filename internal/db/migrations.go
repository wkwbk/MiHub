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

	for _, m := range migrations {
		if existingSum, ok := applied[m.version]; ok {
			if existingSum != m.checksum {
				return fmt.Errorf("migration %d (%s) checksum mismatch: db=%s embedded=%s", m.version, m.name, existingSum, m.checksum)
			}
			continue
		}
		if err := d.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(txCtx, m.sql); err != nil {
				return fmt.Errorf("exec migration %s: %w", m.name, err)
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
		}); err != nil {
			return err
		}
	}

	return nil
}
