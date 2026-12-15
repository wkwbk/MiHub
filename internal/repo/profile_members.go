package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ProfileMemberRecord represents an N:M binding between a Profile and a proxy member (agent_users.id).
type ProfileMemberRecord struct {
	ProfileID      string `json:"profileId"`
	MemberID       string `json:"memberId"`
	PrimaryShareID string `json:"primaryShareId,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// MemberTrafficRecord represents an hourly traffic bucket attributed to member x worker x inbound.
type MemberTrafficRecord struct {
	MemberID  string `json:"memberId"`
	WorkerID  string `json:"workerId"`
	InboundID string `json:"inboundId,omitempty"`
	Hour      string `json:"hour"`
	Up        int64  `json:"up"`
	Down      int64  `json:"down"`
}

// UpsertProfileMemberInTx inserts or updates a profile_members binding within an existing transaction.
func (r *DataRepo) UpsertProfileMemberInTx(txCtx context.Context, tx *sql.Tx, rec ProfileMemberRecord) error {
	rec.ProfileID = strings.TrimSpace(rec.ProfileID)
	rec.MemberID = strings.TrimSpace(rec.MemberID)
	rec.PrimaryShareID = strings.TrimSpace(rec.PrimaryShareID)
	if rec.ProfileID == "" || rec.MemberID == "" {
		return fmt.Errorf("profileId and memberId are required")
	}
	nowMs := time.Now().UnixMilli()
	if rec.CreatedAt <= 0 {
		rec.CreatedAt = nowMs
	}
	if rec.UpdatedAt <= 0 {
		rec.UpdatedAt = nowMs
	}
	_, err := tx.ExecContext(
		txCtx,
		`INSERT INTO profile_members (profile_id, member_id, primary_share_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(profile_id, member_id) DO UPDATE SET
		     primary_share_id = CASE WHEN excluded.primary_share_id != '' THEN excluded.primary_share_id ELSE profile_members.primary_share_id END,
		     updated_at = excluded.updated_at`,
		rec.ProfileID,
		rec.MemberID,
		rec.PrimaryShareID,
		rec.CreatedAt,
		rec.UpdatedAt,
	)
	return err
}

// UpsertProfileMember inserts or updates a profile_members binding.
func (r *DataRepo) UpsertProfileMember(ctx context.Context, rec ProfileMemberRecord) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.UpsertProfileMemberInTx(txCtx, tx, rec)
	})
}

// GetProfileMember returns a single profile_members binding if present.
func (r *DataRepo) GetProfileMember(ctx context.Context, profileID, memberID string) (*ProfileMemberRecord, bool, error) {
	profileID = strings.TrimSpace(profileID)
	memberID = strings.TrimSpace(memberID)
	if profileID == "" || memberID == "" {
		return nil, false, nil
	}
	var rec ProfileMemberRecord
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT profile_id, member_id, primary_share_id, created_at, updated_at
		 FROM profile_members WHERE profile_id = ? AND member_id = ? LIMIT 1`,
		profileID, memberID,
	).Scan(&rec.ProfileID, &rec.MemberID, &rec.PrimaryShareID, &rec.CreatedAt, &rec.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &rec, true, nil
}

// ListProfileMembersByProfileID lists all member bindings attached to profileID.
func (r *DataRepo) ListProfileMembersByProfileID(ctx context.Context, profileID string) ([]ProfileMemberRecord, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return []ProfileMemberRecord{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id, member_id, primary_share_id, created_at, updated_at
		 FROM profile_members WHERE profile_id = ? ORDER BY created_at ASC, member_id ASC`,
		profileID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProfileMemberRecord, 0)
	for rows.Next() {
		var rec ProfileMemberRecord
		if err := rows.Scan(&rec.ProfileID, &rec.MemberID, &rec.PrimaryShareID, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListProfileMembersByMemberID lists all profile bindings for memberID.
func (r *DataRepo) ListProfileMembersByMemberID(ctx context.Context, memberID string) ([]ProfileMemberRecord, error) {
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return []ProfileMemberRecord{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id, member_id, primary_share_id, created_at, updated_at
		 FROM profile_members WHERE member_id = ? ORDER BY created_at ASC, profile_id ASC`,
		memberID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProfileMemberRecord, 0)
	for rows.Next() {
		var rec ProfileMemberRecord
		if err := rows.Scan(&rec.ProfileID, &rec.MemberID, &rec.PrimaryShareID, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListAllProfileMembers exports all profile_members bindings deterministically.
func (r *DataRepo) ListAllProfileMembers(ctx context.Context) ([]ProfileMemberRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id, member_id, primary_share_id, created_at, updated_at
		 FROM profile_members ORDER BY created_at ASC, profile_id ASC, member_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProfileMemberRecord, 0)
	for rows.Next() {
		var rec ProfileMemberRecord
		if err := rows.Scan(&rec.ProfileID, &rec.MemberID, &rec.PrimaryShareID, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// CountProfileMembersByProfile returns user binding counts keyed by profile_id.
func (r *DataRepo) CountProfileMembersByProfile(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id, COUNT(*) FROM profile_members GROUP BY profile_id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var pid string
		var cnt int
		if err := rows.Scan(&pid, &cnt); err != nil {
			return nil, err
		}
		counts[pid] = cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// DeleteProfileMemberInTx removes a single (profileID, memberID) binding inside an existing transaction.
func (r *DataRepo) DeleteProfileMemberInTx(txCtx context.Context, tx *sql.Tx, profileID, memberID string) (bool, error) {
	res, err := tx.ExecContext(
		txCtx,
		`DELETE FROM profile_members WHERE profile_id = ? AND member_id = ?`,
		strings.TrimSpace(profileID), strings.TrimSpace(memberID),
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteProfileMember removes a single (profileID, memberID) binding.
func (r *DataRepo) DeleteProfileMember(ctx context.Context, profileID, memberID string) (bool, error) {
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error
		deleted, txErr = r.DeleteProfileMemberInTx(txCtx, tx, profileID, memberID)
		return txErr
	})
	return deleted, err
}

// DeleteProfileMembersByMemberIDInTx removes all profile bindings for memberID inside a transaction.
func (r *DataRepo) DeleteProfileMembersByMemberIDInTx(txCtx context.Context, tx *sql.Tx, memberID string) (int64, error) {
	res, err := tx.ExecContext(txCtx, `DELETE FROM profile_members WHERE member_id = ?`, strings.TrimSpace(memberID))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteProfileMembersByMemberID removes all profile bindings for memberID.
func (r *DataRepo) DeleteProfileMembersByMemberID(ctx context.Context, memberID string) (int64, error) {
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error
		deleted, txErr = r.DeleteProfileMembersByMemberIDInTx(txCtx, tx, memberID)
		return txErr
	})
	return deleted, err
}

// ReplaceAllProfileMembersInTx clears and replaces all profile_members bindings inside a transaction (for backup restore).
func (r *DataRepo) ReplaceAllProfileMembersInTx(txCtx context.Context, tx *sql.Tx, records []ProfileMemberRecord) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_members`); err != nil {
		return err
	}
	for _, rec := range records {
		if strings.TrimSpace(rec.ProfileID) == "" || strings.TrimSpace(rec.MemberID) == "" {
			continue
		}
		if err := r.UpsertProfileMemberInTx(txCtx, tx, rec); err != nil {
			return err
		}
	}
	return nil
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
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
