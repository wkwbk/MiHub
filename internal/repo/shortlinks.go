package repo

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
)

// UserShortLinkRecord tracks a Sink short link associated with a user subscription outlet.
type UserShortLinkRecord struct {
	ID        int64  `json:"id,omitempty"`
	UserID    string `json:"userId"`
	Slug      string `json:"slug"`
	ShortURL  string `json:"shortUrl,omitempty"`
	TargetURL string `json:"targetUrl,omitempty"`
	APIURL    string `json:"apiUrl"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// UpsertUserShortLink records or updates a short link associated with a user.
func (r *DataRepo) UpsertUserShortLink(ctx context.Context, rec UserShortLinkRecord) error {
	rec.UserID = strings.TrimSpace(rec.UserID)
	rec.Slug = strings.TrimSpace(rec.Slug)
	rec.ShortURL = strings.TrimSpace(rec.ShortURL)
	rec.TargetURL = strings.TrimSpace(rec.TargetURL)
	rec.APIURL = strings.TrimRight(strings.TrimSpace(rec.APIURL), "/")
	if rec.UserID == "" || rec.Slug == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`INSERT INTO user_short_links (user_id, slug, short_url, target_url, api_url, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(api_url, slug) DO UPDATE SET
			   user_id = excluded.user_id,
			   short_url = excluded.short_url,
			   target_url = excluded.target_url,
			   updated_at = CURRENT_TIMESTAMP`,
			rec.UserID, rec.Slug, rec.ShortURL, rec.TargetURL, rec.APIURL,
		)
		return err
	})
}

// ListUserShortLinksByUserIDs returns all tracked short links for the given user IDs.
func (r *DataRepo) ListUserShortLinksByUserIDs(ctx context.Context, userIDs []string) ([]UserShortLinkRecord, error) {
	cleaned := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	var out []UserShortLinkRecord
	for _, chunk := range chunkStrings(cleaned, defaultSQLInChunkSize) {
		placeholders, args := sqlInClause(nil, chunk)
		query := `SELECT id, user_id, slug, short_url, target_url, api_url, COALESCE(created_at, ''), COALESCE(updated_at, '')
			FROM user_short_links
			WHERE user_id IN (` + placeholders + `)
			ORDER BY id ASC`
		rows, err := r.db.Reader.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		chunkRows, scanErr := scanUserShortLinkRows(rows)
		_ = rows.Close()
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, chunkRows...)
	}
	slices.SortFunc(out, func(a, b UserShortLinkRecord) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

// ListAllUserShortLinks returns all tracked user short links.
func (r *DataRepo) ListAllUserShortLinks(ctx context.Context) ([]UserShortLinkRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT id, user_id, slug, short_url, target_url, api_url, COALESCE(created_at, ''), COALESCE(updated_at, '')
		 FROM user_short_links
		 ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUserShortLinkRows(rows)
}

// UpdateUserShortLinkTargetURL updates the stored target URL for a tracked short link.
func (r *DataRepo) UpdateUserShortLinkTargetURL(ctx context.Context, apiURL, slug, targetURL string) error {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	slug = strings.TrimSpace(slug)
	targetURL = strings.TrimSpace(targetURL)
	if slug == "" || targetURL == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE user_short_links
			 SET target_url = ?, updated_at = CURRENT_TIMESTAMP
			 WHERE api_url = ? AND slug = ?`,
			targetURL, apiURL, slug,
		)
		return err
	})
}

// DeleteUserShortLinkBySlug deletes a tracked short link by api_url and slug.
func (r *DataRepo) DeleteUserShortLinkBySlug(ctx context.Context, apiURL, slug string) error {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`DELETE FROM user_short_links WHERE api_url = ? AND slug = ?`,
			apiURL, slug,
		)
		return err
	})
}

// ReplaceAllUserShortLinksInTx atomically replaces all rows in user_short_links within an existing transaction.
func (r *DataRepo) ReplaceAllUserShortLinksInTx(ctx context.Context, tx *sql.Tx, records []UserShortLinkRecord) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_short_links`); err != nil {
		return err
	}
	for _, rec := range records {
		rec.UserID = strings.TrimSpace(rec.UserID)
		rec.Slug = strings.TrimSpace(rec.Slug)
		rec.ShortURL = strings.TrimSpace(rec.ShortURL)
		rec.TargetURL = strings.TrimSpace(rec.TargetURL)
		rec.APIURL = strings.TrimRight(strings.TrimSpace(rec.APIURL), "/")
		if rec.UserID == "" || rec.Slug == "" {
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO user_short_links (user_id, slug, short_url, target_url, api_url, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), CURRENT_TIMESTAMP), COALESCE(NULLIF(?, ''), CURRENT_TIMESTAMP))
			 ON CONFLICT(api_url, slug) DO UPDATE SET
			   user_id = excluded.user_id,
			   short_url = excluded.short_url,
			   target_url = excluded.target_url,
			   updated_at = excluded.updated_at`,
			rec.UserID, rec.Slug, rec.ShortURL, rec.TargetURL, rec.APIURL, rec.CreatedAt, rec.UpdatedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

func scanUserShortLinkRows(rows *sql.Rows) ([]UserShortLinkRecord, error) {
	var out []UserShortLinkRecord
	for rows.Next() {
		var rec UserShortLinkRecord
		if err := rows.Scan(
			&rec.ID,
			&rec.UserID,
			&rec.Slug,
			&rec.ShortURL,
			&rec.TargetURL,
			&rec.APIURL,
			&rec.CreatedAt,
			&rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
