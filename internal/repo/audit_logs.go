package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/logging"
)

const (
	DefaultMaxAuditLogs   = 2000
	DefaultAuditLogMaxAge = 90 * 24 * time.Hour
	defaultAuditListLimit = 100
	maxAuditListLimit     = 500
)

var auditLogSeq atomic.Uint64

// AuditLogEntry describes a persistent security/operation audit record stored in SQLite.
type AuditLogEntry struct {
	ID        string         `json:"id"`
	Timestamp int64          `json:"timestamp"`
	Action    string         `json:"action"`
	Category  string         `json:"category"`
	Actor     string         `json:"actor"`
	IP        string         `json:"ip"`
	ReqID     string         `json:"reqId,omitempty"`
	Target    string         `json:"target,omitempty"`
	Status    string         `json:"status"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// AuditLogQueryOptions filters and paginates stored audit logs.
type AuditLogQueryOptions struct {
	Category string
	Action   string
	Status   string
	Search   string
	Limit    int
	Offset   int
}

// AuditLogRepo manages persistent security & operation audit logs in `audit_logs`.
type AuditLogRepo struct {
	db *db.DB
}

// NewAuditLogRepo constructs an AuditLogRepo backed by database.
func NewAuditLogRepo(database *db.DB) *AuditLogRepo {
	return &AuditLogRepo{db: database}
}

// Append persists a redacted audit log entry and prunes records beyond retention caps.
func (r *AuditLogRepo) Append(ctx context.Context, entry AuditLogEntry) error {
	if r == nil || r.db == nil {
		return nil
	}
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		id = fmt.Sprintf("audit_%d_%d", time.Now().UnixNano(), auditLogSeq.Add(1))
	}
	tsMs := entry.Timestamp
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	category := strings.ToLower(strings.TrimSpace(entry.Category))
	if category == "" {
		category = "system"
	}
	action := strings.ToLower(strings.TrimSpace(entry.Action))
	if action == "" {
		action = "unknown"
	}
	actor := strings.TrimSpace(entry.Actor)
	if actor == "" {
		actor = "admin"
	}
	status := strings.ToLower(strings.TrimSpace(entry.Status))
	if status == "" {
		status = "success"
	}
	ip := logging.ScrubText(strings.TrimSpace(entry.IP), false, 100)
	reqID := logging.ScrubText(strings.TrimSpace(entry.ReqID), false, 64)
	target := logging.ScrubText(strings.TrimSpace(entry.Target), false, 200)

	detailJSON := "{}"
	if len(entry.Detail) > 0 {
		if sanitized, ok := logging.SanitizeValue("detail", entry.Detail).(map[string]any); ok && len(sanitized) > 0 {
			if raw, err := json.Marshal(sanitized); err == nil {
				detailJSON = string(raw)
			}
		}
	}

	cutoffMs := time.Now().Add(-DefaultAuditLogMaxAge).UnixMilli()
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT OR REPLACE INTO audit_logs (id, timestamp, action, category, actor, ip, req_id, target, status, detail, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
			id,
			tsMs,
			action,
			category,
			actor,
			ip,
			reqID,
			target,
			status,
			detailJSON,
		); err != nil {
			return fmt.Errorf("insert audit log: %w", err)
		}
		return pruneAuditLogsTx(txCtx, tx, DefaultMaxAuditLogs, cutoffMs)
	})
}

// List queries audit logs ordered newest-first and returns the matching page plus total count.
func (r *AuditLogRepo) List(ctx context.Context, opts AuditLogQueryOptions) ([]AuditLogEntry, int, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultAuditListLimit
	}
	if limit > maxAuditListLimit {
		limit = maxAuditListLimit
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	var clauses []string
	var args []any
	if cat := strings.TrimSpace(opts.Category); cat != "" && !strings.EqualFold(cat, "all") {
		clauses = append(clauses, `category = ?`)
		args = append(args, strings.ToLower(cat))
	}
	if act := strings.TrimSpace(opts.Action); act != "" && !strings.EqualFold(act, "all") {
		clauses = append(clauses, `action = ?`)
		args = append(args, strings.ToLower(act))
	}
	if st := strings.TrimSpace(opts.Status); st != "" && !strings.EqualFold(st, "all") {
		clauses = append(clauses, `status = ?`)
		args = append(args, strings.ToLower(st))
	}
	if q := strings.TrimSpace(opts.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		clauses = append(clauses, `(LOWER(action) LIKE ? OR LOWER(category) LIKE ? OR LOWER(actor) LIKE ? OR LOWER(ip) LIKE ? OR LOWER(req_id) LIKE ? OR LOWER(target) LIKE ? OR LOWER(detail) LIKE ?)`)
		args = append(args, like, like, like, like, like, like, like)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := r.db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", err)
	}

	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT id, timestamp, action, category, actor, ip, req_id, target, status, detail
		 FROM audit_logs`+whereSQL+` ORDER BY timestamp DESC, id DESC LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	out := make([]AuditLogEntry, 0)
	for rows.Next() {
		var item AuditLogEntry
		var detailRaw string
		if err := rows.Scan(
			&item.ID,
			&item.Timestamp,
			&item.Action,
			&item.Category,
			&item.Actor,
			&item.IP,
			&item.ReqID,
			&item.Target,
			&item.Status,
			&detailRaw,
		); err != nil {
			return nil, 0, err
		}
		if strings.TrimSpace(detailRaw) != "" && detailRaw != "{}" {
			var parsed map[string]any
			if json.Unmarshal([]byte(detailRaw), &parsed) == nil && len(parsed) > 0 {
				item.Detail = parsed
			}
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// Clear removes all audit log rows.
func (r *AuditLogRepo) Clear(ctx context.Context) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM audit_logs`)
		return err
	})
}

// Prune removes audit logs older than maxAge or exceeding maxRows.
func (r *AuditLogRepo) Prune(ctx context.Context, maxRows int, maxAge time.Duration) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	if maxRows <= 0 {
		maxRows = DefaultMaxAuditLogs
	}
	if maxAge <= 0 {
		maxAge = DefaultAuditLogMaxAge
	}
	cutoffMs := time.Now().Add(-maxAge).UnixMilli()
	var totalDeleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res1, err := tx.ExecContext(txCtx, `DELETE FROM audit_logs WHERE timestamp < ?`, cutoffMs)
		if err != nil {
			return err
		}
		n1, _ := res1.RowsAffected()
		res2, err := tx.ExecContext(
			txCtx,
			`DELETE FROM audit_logs WHERE id NOT IN (SELECT id FROM audit_logs ORDER BY timestamp DESC, id DESC LIMIT ?)`,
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

func pruneAuditLogsTx(txCtx context.Context, tx *sql.Tx, maxRows int, cutoffMs int64) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM audit_logs WHERE timestamp < ?`, cutoffMs); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM audit_logs`).Scan(&count); err != nil {
		return err
	}
	if count <= maxRows {
		return nil
	}
	_, err := tx.ExecContext(
		txCtx,
		`DELETE FROM audit_logs WHERE id NOT IN (SELECT id FROM audit_logs ORDER BY timestamp DESC, id DESC LIMIT ?)`,
		maxRows,
	)
	return err
}
