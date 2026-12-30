package repo

import (
	"context"
	"database/sql"
	"strings"
)

// MemberTrafficRecord represents an hourly traffic bucket attributed to member x worker x inbound.
type MemberTrafficRecord struct {
	MemberID  string `json:"memberId"`
	WorkerID  string `json:"workerId"`
	InboundID string `json:"inboundId,omitempty"`
	Hour      string `json:"hour"`
	Up        int64  `json:"up"`
	Down      int64  `json:"down"`
}

// UpsertMemberTrafficDeltaInTx adds incremental traffic bytes into an hourly bucket in agent_member_traffic_history.
func (r *DataRepo) UpsertMemberTrafficDeltaInTx(txCtx context.Context, tx *sql.Tx, rec MemberTrafficRecord) error {
	rec.MemberID = strings.TrimSpace(rec.MemberID)
	rec.WorkerID = strings.TrimSpace(rec.WorkerID)
	rec.InboundID = strings.TrimSpace(rec.InboundID)
	rec.Hour = strings.TrimSpace(rec.Hour)
	if rec.MemberID == "" || rec.WorkerID == "" || rec.Hour == "" {
		return nil
	}
	if rec.Up <= 0 && rec.Down <= 0 {
		return nil
	}
	_, err := tx.ExecContext(
		txCtx,
		`INSERT INTO agent_member_traffic_history (member_id, worker_id, inbound_id, hour, up, down, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(member_id, worker_id, inbound_id, hour) DO UPDATE SET
		     up = agent_member_traffic_history.up + excluded.up,
		     down = agent_member_traffic_history.down + excluded.down,
		     updated_at = CURRENT_TIMESTAMP`,
		rec.MemberID, rec.WorkerID, rec.InboundID, rec.Hour, rec.Up, rec.Down,
	)
	return err
}

// QueryMemberTrafficHistory returns hourly traffic buckets for memberID (optionally filtered by sinceHour).
func (r *DataRepo) QueryMemberTrafficHistory(ctx context.Context, memberID, sinceHour string) ([]MemberTrafficRecord, error) {
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return []MemberTrafficRecord{}, nil
	}
	var (
		rows *sql.Rows
		err  error
	)
	if sinceHour = strings.TrimSpace(sinceHour); sinceHour != "" {
		rows, err = r.db.Reader.QueryContext(
			ctx,
			`SELECT member_id, worker_id, inbound_id, hour, up, down
			 FROM agent_member_traffic_history
			 WHERE member_id = ? AND hour >= ?
			 ORDER BY hour ASC, worker_id ASC, inbound_id ASC`,
			memberID, sinceHour,
		)
	} else {
		rows, err = r.db.Reader.QueryContext(
			ctx,
			`SELECT member_id, worker_id, inbound_id, hour, up, down
			 FROM agent_member_traffic_history
			 WHERE member_id = ?
			 ORDER BY hour ASC, worker_id ASC, inbound_id ASC`,
			memberID,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MemberTrafficRecord, 0)
	for rows.Next() {
		var rec MemberTrafficRecord
		if err := rows.Scan(&rec.MemberID, &rec.WorkerID, &rec.InboundID, &rec.Hour, &rec.Up, &rec.Down); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ListAllMemberTrafficHistory exports all hourly member traffic buckets ordered deterministically.
func (r *DataRepo) ListAllMemberTrafficHistory(ctx context.Context) ([]MemberTrafficRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT member_id, worker_id, inbound_id, hour, up, down
		 FROM agent_member_traffic_history
		 ORDER BY member_id ASC, hour ASC, worker_id ASC, inbound_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MemberTrafficRecord, 0)
	for rows.Next() {
		var rec MemberTrafficRecord
		if err := rows.Scan(&rec.MemberID, &rec.WorkerID, &rec.InboundID, &rec.Hour, &rec.Up, &rec.Down); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReplaceAllMemberTrafficHistoryInTx clears and replaces all agent_member_traffic_history rows in a transaction.
func (r *DataRepo) ReplaceAllMemberTrafficHistoryInTx(txCtx context.Context, tx *sql.Tx, records []MemberTrafficRecord) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM agent_member_traffic_history`); err != nil {
		return err
	}
	for _, rec := range records {
		mid := strings.TrimSpace(rec.MemberID)
		wid := strings.TrimSpace(rec.WorkerID)
		ibID := strings.TrimSpace(rec.InboundID)
		hr := strings.TrimSpace(rec.Hour)
		if mid == "" || wid == "" || hr == "" {
			continue
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO agent_member_traffic_history (member_id, worker_id, inbound_id, hour, up, down, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
			mid, wid, ibID, hr, rec.Up, rec.Down,
		); err != nil {
			return err
		}
	}
	return nil
}
