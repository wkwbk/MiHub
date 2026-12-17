package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
)

const (
	DefaultAccessLogRetentionDays = 30
	MinAccessLogRetentionDays     = 1
	MaxAccessLogRetentionDays     = 365
	DefaultMaxErrorReports        = 100
)

func pruneByTimestampCutoffTx(txCtx context.Context, tx *sql.Tx, table string, maxRows int) (int64, error) {
	if maxRows <= 0 {
		return 0, nil
	}
	var cutoffTs int64
	var cutoffID string
	qErr := tx.QueryRowContext(
		txCtx,
		fmt.Sprintf(`SELECT timestamp, id FROM %s ORDER BY timestamp DESC, id DESC LIMIT 1 OFFSET ?`, table),
		maxRows-1,
	).Scan(&cutoffTs, &cutoffID)
	if errors.Is(qErr, sql.ErrNoRows) {
		return 0, nil
	}
	if qErr != nil {
		return 0, qErr
	}
	res, err := tx.ExecContext(
		txCtx,
		fmt.Sprintf(`DELETE FROM %s WHERE timestamp < ? OR (timestamp = ? AND id < ?)`, table),
		cutoffTs, cutoffTs, cutoffID,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ErrorReportRepo manages frontend error reports in the `error_reports` table.
type ErrorReportRepo struct {
	db *db.DB
}

func NewErrorReportRepo(database *db.DB) *ErrorReportRepo {
	return &ErrorReportRepo{db: database}
}

// Append saves an error report and prunes older rows keeping at most DefaultMaxErrorReports.
func (r *ErrorReportRepo) Append(ctx context.Context, report map[string]any) error {
	id, _ := report["id"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		id = fmt.Sprintf("err_%d", time.Now().UnixNano())
		report["id"] = id
	}
	tsMs, ok := ToInt64(report["timestamp"])
	if !ok || tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT OR REPLACE INTO error_reports (id, timestamp, data, created_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
			id,
			tsMs,
			string(raw),
		); err != nil {
			return err
		}
		_, err = pruneByTimestampCutoffTx(txCtx, tx, "error_reports", DefaultMaxErrorReports)
		return err
	})
}

// ListRecent returns stored error reports newest-first.
func (r *ErrorReportRepo) ListRecent(ctx context.Context, limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = DefaultMaxErrorReports
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT data FROM error_reports ORDER BY timestamp DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list error reports: %w", err)
	}
	defer rows.Close()

	out := make([]map[string]any, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := make(map[string]any)
		if err := json.Unmarshal([]byte(raw), &item); err == nil {
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

// Clear removes all stored frontend error reports.
func (r *ErrorReportRepo) Clear(ctx context.Context) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM error_reports`)
		return err
	})
}

// Prune removes excess error reports beyond maxRows.
func (r *ErrorReportRepo) Prune(ctx context.Context, maxRows int) (int64, error) {
	if maxRows <= 0 {
		maxRows = DefaultMaxErrorReports
	}
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		n, err := pruneByTimestampCutoffTx(txCtx, tx, "error_reports", maxRows)
		if err != nil {
			return err
		}
		deleted = n
		return nil
	})
	return deleted, err
}
