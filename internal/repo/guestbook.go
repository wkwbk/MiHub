package repo

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wkwbk/MiHub/internal/db"
)

// GuestbookRepo manages guestbook messages stored in the `guestbook` table.
type GuestbookRepo struct {
	db *db.DB
}

func NewGuestbookRepo(database *db.DB) *GuestbookRepo {
	return &GuestbookRepo{db: database}
}

// List returns all guestbook messages sorted by createdAt descending.
func (r *GuestbookRepo) List(ctx context.Context) ([]map[string]any, error) {
	return r.listWithQuery(ctx, `SELECT id, data FROM guestbook ORDER BY created_at DESC, rowid DESC`)
}

// ListRecent returns up to limit most recent guestbook messages sorted by createdAt descending.
func (r *GuestbookRepo) ListRecent(ctx context.Context, limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 500
	}
	return r.listWithQuery(ctx, `SELECT id, data FROM guestbook ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
}

func (r *GuestbookRepo) listWithQuery(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := r.db.Reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list guestbook: %w", err)
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, fmt.Errorf("scan guestbook: %w", err)
		}
		item := make(map[string]any)
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			continue
		}
		if existingID, _ := item["id"].(string); strings.TrimSpace(existingID) == "" {
			item["id"] = id
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, func(a, b map[string]any) int {
		ci, _ := a["createdAt"].(string)
		cj, _ := b["createdAt"].(string)
		return cmp.Compare(cj, ci)
	})
	return items, nil
}

// GetByID reads one guestbook entry by id.
func (r *GuestbookRepo) GetByID(ctx context.Context, id string) (map[string]any, bool, error) {
	var raw string
	err := r.db.Reader.QueryRowContext(ctx, `SELECT data FROM guestbook WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get guestbook %q: %w", id, err)
	}
	item := make(map[string]any)
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return nil, false, err
	}
	if existingID, _ := item["id"].(string); strings.TrimSpace(existingID) == "" {
		item["id"] = id
	}
	return item, true, nil
}

// Upsert creates or updates a guestbook message.
func (r *GuestbookRepo) Upsert(ctx context.Context, msg map[string]any) error {
	id, _ := msg["id"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("guestbook message missing id")
	}
	encoded, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`INSERT INTO guestbook (id, data, created_at, updated_at)
			 VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET data = excluded.data, updated_at = CURRENT_TIMESTAMP`,
			id,
			string(encoded),
		)
		return err
	})
}

// Delete deletes a guestbook message by id.
func (r *GuestbookRepo) Delete(ctx context.Context, id string) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM guestbook WHERE id = ?`, id)
		return err
	})
}

// ReplaceAllInTx replaces all guestbook entries inside an existing transaction (used by backup restore).
func (r *GuestbookRepo) ReplaceAllInTx(txCtx context.Context, tx *sql.Tx, msgs []map[string]any) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM guestbook`); err != nil {
		return err
	}
	for _, msg := range msgs {
		id, _ := msg["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		encoded, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO guestbook (id, data, created_at, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			id,
			string(encoded),
		); err != nil {
			return err
		}
	}
	return nil
}
