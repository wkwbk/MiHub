package repo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/wkwbk/MiHub/internal/db"
)

// PublicIconURLPrefix is the canonical public endpoint prefix for content-addressed icon assets.
const PublicIconURLPrefix = "/api/public/icons/"

// PublicIconRecord stores one deduplicated binary icon asset for public page collections.
type PublicIconRecord struct {
	Hash      string `json:"hash"`
	Mime      string `json:"mime"`
	Data      []byte `json:"data"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// PublicIconRepo manages content-addressed binary icons in SQLite.
type PublicIconRepo struct {
	db *db.DB
}

func NewPublicIconRepo(database *db.DB) *PublicIconRepo {
	return &PublicIconRepo{db: database}
}

// ComputePublicIconHash returns a deterministic 32-hex-char SHA-256 content key over MIME and bytes.
func ComputePublicIconHash(mime string, data []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(mime))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(data)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// Put stores an icon idempotently by content hash and returns its hash.
func (r *PublicIconRepo) Put(ctx context.Context, mime string, data []byte) (string, error) {
	hash := ComputePublicIconHash(mime, data)
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`INSERT OR IGNORE INTO public_icons (hash, mime, data) VALUES (?, ?, ?)`,
			hash,
			mime,
			data,
		)
		return execErr
	})
	if err != nil {
		return "", fmt.Errorf("public_icons put %q: %w", hash, err)
	}
	return hash, nil
}

// Get fetches one icon record by hash.
func (r *PublicIconRepo) Get(ctx context.Context, hash string) (*PublicIconRecord, bool, error) {
	var rec PublicIconRecord
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT hash, mime, data, created_at FROM public_icons WHERE hash = ?`,
		hash,
	).Scan(&rec.Hash, &rec.Mime, &rec.Data, &rec.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("public_icons get %q: %w", hash, err)
	}
	return &rec, true, nil
}

// ListAll returns all stored public icons ordered by hash.
func (r *PublicIconRepo) ListAll(ctx context.Context) ([]PublicIconRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT hash, mime, data, created_at FROM public_icons ORDER BY hash ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("public_icons list: %w", err)
	}
	defer rows.Close()

	var out []PublicIconRecord
	for rows.Next() {
		var rec PublicIconRecord
		if scanErr := rows.Scan(&rec.Hash, &rec.Mime, &rec.Data, &rec.CreatedAt); scanErr != nil {
			return nil, fmt.Errorf("public_icons scan: %w", scanErr)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("public_icons iterate: %w", err)
	}
	return out, nil
}

// ReplaceAllInTx atomically replaces the public_icons table during backup restore.
func (r *PublicIconRepo) ReplaceAllInTx(ctx context.Context, tx *sql.Tx, items []PublicIconRecord) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM public_icons`); err != nil {
		return fmt.Errorf("public_icons clear: %w", err)
	}
	for _, item := range items {
		if item.Hash == "" || item.Mime == "" || len(item.Data) == 0 {
			continue
		}
		if item.CreatedAt != "" {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO public_icons (hash, mime, data, created_at) VALUES (?, ?, ?, ?)`,
				item.Hash,
				item.Mime,
				item.Data,
				item.CreatedAt,
			); err != nil {
				return fmt.Errorf("public_icons restore %q: %w", item.Hash, err)
			}
		} else {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO public_icons (hash, mime, data) VALUES (?, ?, ?)`,
				item.Hash,
				item.Mime,
				item.Data,
			); err != nil {
				return fmt.Errorf("public_icons restore %q: %w", item.Hash, err)
			}
		}
	}
	return nil
}

// DeleteUnused removes all unreferenced icons and returns the deleted row count.
func (r *PublicIconRepo) DeleteUnused(ctx context.Context, referenced map[string]struct{}) (int64, error) {
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		rows, qErr := tx.QueryContext(txCtx, `SELECT hash FROM public_icons`)
		if qErr != nil {
			return qErr
		}
		var stale []string
		for rows.Next() {
			var h string
			if scanErr := rows.Scan(&h); scanErr != nil {
				rows.Close()
				return scanErr
			}
			if _, ok := referenced[h]; !ok {
				stale = append(stale, h)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, h := range stale {
			res, execErr := tx.ExecContext(txCtx, `DELETE FROM public_icons WHERE hash = ?`, h)
			if execErr != nil {
				return execErr
			}
			n, _ := res.RowsAffected()
			deleted += n
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("public_icons delete unused: %w", err)
	}
	return deleted, nil
}
