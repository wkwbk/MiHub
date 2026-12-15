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
	DefaultMaxAccessLogs          = 200
	MinMaxAccessLogs              = 50
	MaxMaxAccessLogs              = 10000
	DefaultAccessLogRetentionDays = 30
	MinAccessLogRetentionDays     = 1
	MaxAccessLogRetentionDays     = 365
	DefaultAccessLogMaxAge        = DefaultAccessLogRetentionDays * 24 * time.Hour
	DefaultMaxErrorReports        = 100
)

// ResolveAccessLogRetention resolves access log max rows and max age from settings, clamping to safe bounds.
func ResolveAccessLogRetention(settings map[string]any) (maxRows int, maxAge time.Duration) {
	maxRows = DefaultMaxAccessLogs
	days := DefaultAccessLogRetentionDays
	if settings != nil {
		if n, ok := ToInt64(settings["accessLogMaxEntries"]); ok {
			switch {
			case n < MinMaxAccessLogs:
				maxRows = MinMaxAccessLogs
			case n > MaxMaxAccessLogs:
				maxRows = MaxMaxAccessLogs
			default:
				maxRows = int(n)
			}
		}
		if d, ok := ToInt64(settings["accessLogRetentionDays"]); ok {
			switch {
			case d < MinAccessLogRetentionDays:
				days = MinAccessLogRetentionDays
			case d > MaxAccessLogRetentionDays:
				days = MaxAccessLogRetentionDays
			default:
				days = int(d)
			}
		}
	}
	return maxRows, time.Duration(days) * 24 * time.Hour
}

// AccessLogRepo manages subscription access logs in the `access_logs` table.
type AccessLogRepo struct {
	db *db.DB
}

func NewAccessLogRepo(database *db.DB) *AccessLogRepo {
	return &AccessLogRepo{db: database}
}

// Append records a subscription access log entry and prunes old entries above default retention limits.
func (r *AccessLogRepo) Append(ctx context.Context, entry map[string]any) error {
	return r.AppendWithRetention(ctx, entry, DefaultMaxAccessLogs, DefaultAccessLogMaxAge)
}

// AppendWithRetention records a subscription access log entry and prunes old entries above the given retention limits.
func (r *AccessLogRepo) AppendWithRetention(ctx context.Context, entry map[string]any, maxRows int, maxAge time.Duration) error {
	if maxRows <= 0 {
		maxRows = DefaultMaxAccessLogs
	}
	if maxAge <= 0 {
		maxAge = DefaultAccessLogMaxAge
	}
	id, _ := entry["id"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		id = fmt.Sprintf("log_%d", time.Now().UnixNano())
		entry["id"] = id
	}
	tsMs, ok := ToInt64(entry["timestamp"])
	if !ok || tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
		entry["timestamp"] = tsMs
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	cutoffMs := time.Now().Add(-maxAge).UnixMilli()

	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT OR REPLACE INTO access_logs (id, timestamp, data, created_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
			id,
			tsMs,
			string(raw),
		); err != nil {
			return err
		}
		return pruneAccessLogsTx(txCtx, tx, maxRows, cutoffMs)
	})
}

// ListAll exports all access_logs rows ordered oldest-to-newest for backup export.
func (r *AccessLogRepo) ListAll(ctx context.Context) ([]map[string]any, error) {
	rows, err := r.db.Reader.QueryContext(ctx, `SELECT data FROM access_logs ORDER BY timestamp ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list all access logs: %w", err)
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

// ReplaceAllInTx clears and replaces all access_logs rows inside an existing transaction.
func (r *AccessLogRepo) ReplaceAllInTx(txCtx context.Context, tx *sql.Tx, entries []map[string]any) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM access_logs`); err != nil {
		return err
	}
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		id, _ := entry["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		tsMs, ok := ToInt64(entry["timestamp"])
		if !ok || tsMs <= 0 {
			tsMs = time.Now().UnixMilli()
			entry["timestamp"] = tsMs
		}
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT OR REPLACE INTO access_logs (id, timestamp, data, created_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
			id, tsMs, string(raw),
		); err != nil {
			return err
		}
	}
	return nil
}

// ListRecent returns access logs within maxAge ordered newest-first up to limit.
func (r *AccessLogRepo) ListRecent(ctx context.Context, limit int, maxAge time.Duration) ([]map[string]any, error) {
	if limit <= 0 {
		limit = DefaultMaxAccessLogs
	}
	if maxAge <= 0 {
		maxAge = DefaultAccessLogMaxAge
	}
	minTS := time.Now().Add(-maxAge).UnixMilli()
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT data FROM access_logs WHERE timestamp >= ? ORDER BY timestamp DESC LIMIT ?`,
		minTS,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list access logs: %w", err)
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

// Clear removes logs matching profileId / profileName, or clears all logs if both are empty.
func (r *AccessLogRepo) Clear(ctx context.Context, profileID, profileName string) error {
	pid := strings.TrimSpace(profileID)
	pname := strings.TrimSpace(profileName)
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		switch {
		case pid != "":
			_, err := tx.ExecContext(
				txCtx,
				`DELETE FROM access_logs
				 WHERE json_extract(data, '$.profileId') = ?
				    OR (json_extract(data, '$.profileId') IS NULL AND ? != '' AND json_extract(data, '$.profileName') = ?)`,
				pid, pname, pname,
			)
			return err
		case pname != "":
			_, err := tx.ExecContext(
				txCtx,
				`DELETE FROM access_logs WHERE json_extract(data, '$.profileName') = ?`,
				pname,
			)
			return err
		default:
			_, err := tx.ExecContext(txCtx, `DELETE FROM access_logs`)
			return err
		}
	})
}

// Prune trims access_logs by age and maximum row cap.
func (r *AccessLogRepo) Prune(ctx context.Context, maxRows int, maxAge time.Duration) (int64, error) {
	if maxRows <= 0 {
		maxRows = DefaultMaxAccessLogs
	}
	if maxAge <= 0 {
		maxAge = DefaultAccessLogMaxAge
	}
	cutoffMs := time.Now().Add(-maxAge).UnixMilli()
	var totalDeleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res1, err := tx.ExecContext(txCtx, `DELETE FROM access_logs WHERE timestamp < ?`, cutoffMs)
		if err != nil {
			return err
		}
		n1, _ := res1.RowsAffected()
		res2, err := tx.ExecContext(
			txCtx,
			`DELETE FROM access_logs WHERE id NOT IN (SELECT id FROM access_logs ORDER BY timestamp DESC LIMIT ?)`,
			maxRows,
		)
		if err != nil {
			return err
		}
		n2, _ := res2.RowsAffected()
		totalDeleted = n1 + n2
		return nil
	})
	return totalDeleted, err
}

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

func pruneAccessLogsTx(txCtx context.Context, tx *sql.Tx, maxRows int, cutoffMs int64) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM access_logs WHERE timestamp < ?`, cutoffMs); err != nil {
		return err
	}
	_, err := pruneByTimestampCutoffTx(txCtx, tx, "access_logs", maxRows)
	return err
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
