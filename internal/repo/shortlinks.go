package repo

import (
	"context"
	"database/sql"
	"strings"
)

// ProfileShortLinkRecord tracks a Sink short link associated with a profile.
type ProfileShortLinkRecord struct {
	ID        int64  `json:"id,omitempty"`
	ProfileID string `json:"profileId"`
	Slug      string `json:"slug"`
	ShortURL  string `json:"shortUrl,omitempty"`
	TargetURL string `json:"targetUrl,omitempty"`
	APIURL    string `json:"apiUrl"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// UpsertProfileShortLink records or updates a short link associated with a profile.
func (r *DataRepo) UpsertProfileShortLink(ctx context.Context, rec ProfileShortLinkRecord) error {
	rec.ProfileID = strings.TrimSpace(rec.ProfileID)
	rec.Slug = strings.TrimSpace(rec.Slug)
	rec.ShortURL = strings.TrimSpace(rec.ShortURL)
	rec.TargetURL = strings.TrimSpace(rec.TargetURL)
	rec.APIURL = strings.TrimRight(strings.TrimSpace(rec.APIURL), "/")
	if rec.ProfileID == "" || rec.Slug == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`INSERT INTO profile_short_links (profile_id, slug, short_url, target_url, api_url, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(api_url, slug) DO UPDATE SET
			   profile_id = excluded.profile_id,
			   short_url = excluded.short_url,
			   target_url = excluded.target_url,
			   updated_at = CURRENT_TIMESTAMP`,
			rec.ProfileID, rec.Slug, rec.ShortURL, rec.TargetURL, rec.APIURL,
		)
		return err
	})
}

// ListProfileShortLinksByProfileIDs returns all tracked short links for the given profile IDs.
func (r *DataRepo) ListProfileShortLinksByProfileIDs(ctx context.Context, profileIDs []string) ([]ProfileShortLinkRecord, error) {
	cleaned := make([]string, 0, len(profileIDs))
	seen := make(map[string]struct{}, len(profileIDs))
	for _, id := range profileIDs {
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
	placeholders := make([]string, len(cleaned))
	args := make([]any, len(cleaned))
	for i, id := range cleaned {
		placeholders[i] = "?"
		args[i] = id
	}
	query := `SELECT id, profile_id, slug, short_url, target_url, api_url, COALESCE(created_at, ''), COALESCE(updated_at, '')
		FROM profile_short_links
		WHERE profile_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY id ASC`
	rows, err := r.db.Reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProfileShortLinkRows(rows)
}

// ListAllProfileShortLinks returns all tracked profile short links.
func (r *DataRepo) ListAllProfileShortLinks(ctx context.Context) ([]ProfileShortLinkRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT id, profile_id, slug, short_url, target_url, api_url, COALESCE(created_at, ''), COALESCE(updated_at, '')
		 FROM profile_short_links
		 ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProfileShortLinkRows(rows)
}

// UpdateProfileShortLinkTargetURL updates the stored target URL for a tracked short link.
func (r *DataRepo) UpdateProfileShortLinkTargetURL(ctx context.Context, apiURL, slug, targetURL string) error {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	slug = strings.TrimSpace(slug)
	targetURL = strings.TrimSpace(targetURL)
	if slug == "" || targetURL == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE profile_short_links
			 SET target_url = ?, updated_at = CURRENT_TIMESTAMP
			 WHERE api_url = ? AND slug = ?`,
			targetURL, apiURL, slug,
		)
		return err
	})
}

// DeleteProfileShortLinkBySlug deletes a tracked short link by api_url and slug.
func (r *DataRepo) DeleteProfileShortLinkBySlug(ctx context.Context, apiURL, slug string) error {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`DELETE FROM profile_short_links WHERE api_url = ? AND slug = ?`,
			apiURL, slug,
		)
		return err
	})
}

// DeleteProfileShortLinksByProfileIDs deletes all tracked short links for the given profile IDs.
func (r *DataRepo) DeleteProfileShortLinksByProfileIDs(ctx context.Context, profileIDs []string) error {
	cleaned := make([]string, 0, len(profileIDs))
	for _, id := range profileIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			cleaned = append(cleaned, id)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	placeholders := make([]string, len(cleaned))
	args := make([]any, len(cleaned))
	for i, id := range cleaned {
		placeholders[i] = "?"
		args[i] = id
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`DELETE FROM profile_short_links WHERE profile_id IN (`+strings.Join(placeholders, ",")+`)`,
			args...,
		)
		return err
	})
}

// ReplaceAllProfileShortLinksInTx atomically replaces all rows in profile_short_links within an existing transaction.
func (r *DataRepo) ReplaceAllProfileShortLinksInTx(ctx context.Context, tx *sql.Tx, records []ProfileShortLinkRecord) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM profile_short_links`); err != nil {
		return err
	}
	for _, rec := range records {
		rec.ProfileID = strings.TrimSpace(rec.ProfileID)
		rec.Slug = strings.TrimSpace(rec.Slug)
		rec.ShortURL = strings.TrimSpace(rec.ShortURL)
		rec.TargetURL = strings.TrimSpace(rec.TargetURL)
		rec.APIURL = strings.TrimRight(strings.TrimSpace(rec.APIURL), "/")
		if rec.ProfileID == "" || rec.Slug == "" {
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO profile_short_links (profile_id, slug, short_url, target_url, api_url, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), CURRENT_TIMESTAMP), COALESCE(NULLIF(?, ''), CURRENT_TIMESTAMP))
			 ON CONFLICT(api_url, slug) DO UPDATE SET
			   profile_id = excluded.profile_id,
			   short_url = excluded.short_url,
			   target_url = excluded.target_url,
			   updated_at = excluded.updated_at`,
			rec.ProfileID, rec.Slug, rec.ShortURL, rec.TargetURL, rec.APIURL, rec.CreatedAt, rec.UpdatedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

func scanProfileShortLinkRows(rows *sql.Rows) ([]ProfileShortLinkRecord, error) {
	var out []ProfileShortLinkRecord
	for rows.Next() {
		var rec ProfileShortLinkRecord
		if err := rows.Scan(
			&rec.ID,
			&rec.ProfileID,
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
