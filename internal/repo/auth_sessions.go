package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
)

const revokedSessionAuditRetention = 7 * 24 * time.Hour

// AuthSessionRecord tracks an active or revoked server-side admin login session.
type AuthSessionRecord struct {
	ID         string `json:"id"`
	TokenHash  string `json:"tokenHash"`
	CreatedAt  int64  `json:"createdAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	ExpiresAt  int64  `json:"expiresAt"`
	RevokedAt  *int64 `json:"revokedAt,omitempty"`
	IP         string `json:"ip"`
	UserAgent  string `json:"userAgent"`
}

// AuthSessionRepo persists revocable server-tracked admin sessions in SQLite.
type AuthSessionRepo struct {
	db *db.DB
}

// NewAuthSessionRepo constructs an AuthSessionRepo backed by database.
func NewAuthSessionRepo(database *db.DB) *AuthSessionRepo {
	return &AuthSessionRepo{db: database}
}

// Create inserts a new tracked auth session row.
func (r *AuthSessionRepo) Create(ctx context.Context, rec AuthSessionRecord) error {
	if r == nil || r.db == nil {
		return errors.New("auth session repo not initialized")
	}
	id := strings.TrimSpace(rec.ID)
	hash := strings.TrimSpace(rec.TokenHash)
	if id == "" || hash == "" {
		return errors.New("auth session id and tokenHash are required")
	}
	var rev sql.NullInt64
	if rec.RevokedAt != nil {
		rev = sql.NullInt64{Int64: *rec.RevokedAt, Valid: true}
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`INSERT INTO auth_sessions (id, token_hash, created_at, last_seen_at, expires_at, revoked_at, ip, user_agent)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, hash, rec.CreatedAt, rec.LastSeenAt, rec.ExpiresAt, rev, strings.TrimSpace(rec.IP), rec.UserAgent,
		)
		return err
	})
}

// GetByID fetches a tracked session by ID from SQLite.
func (r *AuthSessionRepo) GetByID(ctx context.Context, id string) (*AuthSessionRecord, bool, error) {
	if r == nil || r.db == nil {
		return nil, false, nil
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return nil, false, nil
	}
	var rec AuthSessionRecord
	var rev sql.NullInt64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT id, token_hash, created_at, last_seen_at, expires_at, revoked_at, ip, user_agent
		 FROM auth_sessions
		 WHERE id = ?`,
		trimmed,
	).Scan(&rec.ID, &rec.TokenHash, &rec.CreatedAt, &rec.LastSeenAt, &rec.ExpiresAt, &rev, &rec.IP, &rec.UserAgent)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if rev.Valid {
		v := rev.Int64
		rec.RevokedAt = &v
	}
	return &rec, true, nil
}

// RotateToken atomically swaps oldTokenHash for newTokenHash when the session is still unrevoked and unexpired.
func (r *AuthSessionRepo) RotateToken(ctx context.Context, id, oldTokenHash, newTokenHash string, lastSeenAt, expiresAt int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	trimmedID := strings.TrimSpace(id)
	oldHash := strings.TrimSpace(oldTokenHash)
	newHash := strings.TrimSpace(newTokenHash)
	if trimmedID == "" || oldHash == "" || newHash == "" {
		return false, nil
	}
	var updated int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE auth_sessions
			 SET token_hash = ?, last_seen_at = ?, expires_at = ?
			 WHERE id = ? AND token_hash = ? AND revoked_at IS NULL AND expires_at > ?`,
			newHash, lastSeenAt, expiresAt, trimmedID, oldHash, lastSeenAt,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		updated = n
		return nil
	})
	return updated > 0, err
}

// RevokeByID marks a single session revoked if it is not already revoked.
func (r *AuthSessionRepo) RevokeByID(ctx context.Context, id string, revokedAt int64) error {
	if r == nil || r.db == nil {
		return nil
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`,
			revokedAt, trimmedID,
		)
		return err
	})
}

// RevokeAll marks all currently unrevoked sessions as revoked.
func (r *AuthSessionRepo) RevokeAll(ctx context.Context, revokedAt int64) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?) WHERE revoked_at IS NULL`,
			revokedAt,
		)
		return err
	})
}

// PruneExpired deletes expired sessions and stale revoked session rows past audit retention.
func (r *AuthSessionRepo) PruneExpired(ctx context.Context, nowUnixMs int64) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	revokedCutoff := nowUnixMs - revokedSessionAuditRetention.Milliseconds()
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM auth_sessions
			 WHERE expires_at <= ?
			    OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			nowUnixMs, revokedCutoff,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		deleted = n
		return nil
	})
	return deleted, err
}
