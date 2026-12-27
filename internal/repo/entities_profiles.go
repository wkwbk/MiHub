package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetProfileByID looks up a profile by internal id or link_id.
func (r *DataRepo) GetProfileByID(ctx context.Context, id string) (map[string]any, bool, error) {
	item, found, err := getProfileByIDWithQuerier(ctx, r.db.Reader, id)
	if err == nil && found {
		r.overlayProfileDownloadCount(item)
	}
	return item, found, err
}

func getProfileByIDWithQuerier(ctx context.Context, q rowQuerier, id string) (map[string]any, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false, nil
	}
	var pk, raw string
	var cfgVer sql.NullInt64
	err := q.QueryRowContext(
		ctx,
		`SELECT id, data, config_version FROM profiles WHERE id = ? OR link_id = ? COLLATE NOCASE LIMIT 1`,
		id, id,
	).Scan(&pk, &raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get profile %q: %w", id, err)
	}
	item, err := HydrateEntity(pk, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	return item, true, nil
}

// GetProfileByLinkID resolves a public profile strictly by link_id (never internal id).
func (r *DataRepo) GetProfileByLinkID(ctx context.Context, linkID string) (map[string]any, bool, error) {
	target := strings.TrimSpace(linkID)
	if target == "" {
		return nil, false, nil
	}
	var pk, raw string
	var cfgVer sql.NullInt64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT id, data, config_version FROM profiles WHERE link_id = ? COLLATE NOCASE LIMIT 1`,
		target,
	).Scan(&pk, &raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get public profile %q: %w", target, err)
	}
	item, err := HydrateEntity(pk, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	r.overlayProfileDownloadCount(item)
	return item, true, nil
}

func nullableTrimmed(v any) sql.NullString {
	s, _ := v.(string)
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: trimmed, Valid: true}
}

// PutProfile saves a single profile.
func (r *DataRepo) PutProfile(ctx context.Context, item map[string]any) error {
	return r.PutManyProfiles(ctx, []map[string]any{item})
}

// PutManyProfiles saves profiles atomically in one transaction.
func (r *DataRepo) PutManyProfiles(ctx context.Context, items []map[string]any) error {
	if len(items) == 0 {
		return nil
	}
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutManyProfilesInTx(txCtx, tx, items)
	})
	if err == nil {
		r.InvalidateCatalog()
	}
	return err
}

// PutManyProfilesInTx saves profiles inside an already-open transaction.
func (r *DataRepo) PutManyProfilesInTx(txCtx context.Context, tx *sql.Tx, items []map[string]any) error {
	for _, item := range items {
		id, _ := item["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("profile missing id")
		}
		raw, cfgVer, err := PrepareEntityForWrite(item)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO profiles (id, link_id, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   link_id = excluded.link_id,
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			id,
			nullableTrimmed(item["linkId"]),
			raw,
			cfgVer,
		); err != nil {
			return err
		}
	}
	return nil
}

// CompareAndSwapProfile performs OCC update on a profile row.
func (r *DataRepo) CompareAndSwapProfile(ctx context.Context, id string, expectedVersion int64, item map[string]any) (bool, map[string]any, error) {
	id = strings.TrimSpace(id)
	raw, _, err := PrepareEntityForWrite(item)
	if err != nil {
		return false, nil, err
	}
	var updated bool
	var latest map[string]any
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles
			 SET link_id = ?, data = ?, config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
			nullableTrimmed(item["linkId"]),
			raw,
			id,
			expectedVersion,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		var readErr error
		latest, _, readErr = getProfileByIDWithQuerier(txCtx, tx, id)
		return readErr
	})
	if err != nil {
		return updated, nil, err
	}
	if updated {
		r.InvalidateCatalog()
		r.overlayProfileDownloadCount(latest)
	}
	return updated, latest, nil
}

// DeleteProfilesByIDs removes profiles and their dependent short links, shares, and members.
func (r *DataRepo) DeleteProfilesByIDs(ctx context.Context, profiles []map[string]any) error {
	if len(profiles) == 0 {
		return nil
	}
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteProfilesByIDsInTx(txCtx, tx, profiles)
	})
	if err == nil {
		for _, p := range profiles {
			if p != nil {
				if id, _ := p["id"].(string); id != "" {
					r.clearPendingDownloads(id)
				}
			}
		}
		r.InvalidateCatalog()
	}
	return err
}

// DeleteProfilesByIDsInTx removes profiles and their dependent rows within an existing transaction.
func (r *DataRepo) DeleteProfilesByIDsInTx(txCtx context.Context, tx *sql.Tx, profiles []map[string]any) error {
	uniqueIDs := make([]string, 0, len(profiles))
	seenIDs := make(map[string]struct{}, len(profiles))
	for _, p := range profiles {
		if p == nil {
			continue
		}
		if rawID, _ := p["id"].(string); strings.TrimSpace(rawID) != "" {
			id := strings.TrimSpace(rawID)
			if _, ok := seenIDs[id]; !ok {
				seenIDs[id] = struct{}{}
				uniqueIDs = append(uniqueIDs, id)
			}
		}
	}
	for _, chunk := range chunkStrings(uniqueIDs, defaultSQLInChunkSize) {
		ph, args := sqlInClause(nil, chunk)
		if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM profiles WHERE id IN (%s)`, ph), args...); err != nil {
			return err
		}
	}
	return nil
}

// IncrementProfileDownloadCount increments downloadCount without modifying config_version.
func (r *DataRepo) IncrementProfileDownloadCount(ctx context.Context, idOrLinkID string) (int64, error) {
	var nextCount sql.NullInt64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`UPDATE profiles
			 SET data = json_set(data, '$.downloadCount', COALESCE(CAST(json_extract(data, '$.downloadCount') AS INTEGER), 0) + 1),
			     updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? OR link_id = ? COLLATE NOCASE
			 RETURNING json_extract(data, '$.downloadCount')`,
			idOrLinkID, idOrLinkID,
		)
		err := row.Scan(&nextCount)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return nextCount.Int64, err
}

// ResetProfileDownloadCounts resets downloadCount to 0 without modifying config_version.
func (r *DataRepo) ResetProfileDownloadCounts(ctx context.Context, profileID string) error {
	trimmed := strings.TrimSpace(profileID)
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if trimmed != "" {
			_, err := tx.ExecContext(
				txCtx,
				`UPDATE profiles
				 SET data = json_set(data, '$.downloadCount', 0), updated_at = CURRENT_TIMESTAMP
				 WHERE id = ?`,
				trimmed,
			)
			return err
		}
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles SET data = json_set(data, '$.downloadCount', 0), updated_at = CURRENT_TIMESTAMP`,
		)
		return err
	})
	if err == nil {
		if trimmed != "" {
			r.clearPendingDownloads(trimmed)
		} else {
			r.clearPendingDownloads()
		}
	}
	return err
}

// UpdateProfileShortLink updates shortLink without modifying config_version and reports whether a row was matched.
func (r *DataRepo) UpdateProfileShortLink(ctx context.Context, idOrLinkID, shortLink string) (bool, error) {
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles
			 SET data = json_set(data, '$.shortLink', ?), updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? OR link_id = ? COLLATE NOCASE`,
			shortLink,
			idOrLinkID, idOrLinkID,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated = true
		}
		return nil
	})
	if err == nil && updated {
		r.InvalidateCatalog()
	}
	return updated, err
}

// PruneSubscriptionRefsFromProfiles removes deleted subscription IDs from all profiles, bumping affected profiles' configVersion.
func (r *DataRepo) PruneSubscriptionRefsFromProfiles(ctx context.Context, deletedIDs []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedIDs, "subscriptions", true)
}

// PruneManualNodeRefsFromProfiles removes deleted manual node IDs from all profiles, bumping affected profiles' configVersion.
func (r *DataRepo) PruneManualNodeRefsFromProfiles(ctx context.Context, deletedIDs []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedIDs, "manualNodes", false)
}

// PruneSubProfileRefsFromProfiles removes deleted profile IDs from other profiles' subProfiles.
func (r *DataRepo) PruneSubProfileRefsFromProfiles(ctx context.Context, deletedTokens []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedTokens, "subProfiles", false)
}

// DeleteResourcesAndPruneProfiles atomically deletes resources and prunes references from profiles in a single transaction.
func (r *DataRepo) DeleteResourcesAndPruneProfiles(ctx context.Context, ids []string, isSubscription bool) ([]map[string]any, error) {
	if len(ids) == 0 {
		return []map[string]any{}, nil
	}
	field := "manualNodes"
	supportsObjRef := false
	if isSubscription {
		field = "subscriptions"
		supportsObjRef = true
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := r.DeleteResourcesByIDsInTx(txCtx, tx, ids, true); err != nil {
			return err
		}
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, ids, field, supportsObjRef)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	r.InvalidateCatalog()
	if updated == nil {
		return []map[string]any{}, nil
	}
	return updated, nil
}

// DeleteProfilesAndPruneSubRefs atomically deletes profiles and prunes subProfiles references from remaining profiles in one transaction.
func (r *DataRepo) DeleteProfilesAndPruneSubRefs(ctx context.Context, profiles []map[string]any, deletedTokens []string) ([]map[string]any, error) {
	if len(profiles) == 0 {
		return []map[string]any{}, nil
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := r.DeleteProfilesByIDsInTx(txCtx, tx, profiles); err != nil {
			return err
		}
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, deletedTokens, "subProfiles", false)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	for _, p := range profiles {
		if p != nil {
			if id, _ := p["id"].(string); id != "" {
				r.clearPendingDownloads(id)
			}
		}
	}
	r.InvalidateCatalog()
	if updated == nil {
		return []map[string]any{}, nil
	}
	return updated, nil
}

func (r *DataRepo) pruneProfileRefs(ctx context.Context, deletedIDs []string, field string, supportsObjRef bool) ([]map[string]any, error) {
	if len(deletedIDs) == 0 {
		return []map[string]any{}, nil
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, deletedIDs, field, supportsObjRef)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	if len(updated) > 0 {
		r.InvalidateCatalog()
	}
	if updated == nil {
		return []map[string]any{}, nil
	}
	return updated, nil
}

func (r *DataRepo) pruneProfileRefsInTx(txCtx context.Context, tx *sql.Tx, deletedIDs []string, field string, supportsObjRef bool) ([]map[string]any, error) {
	delSet := make(map[string]struct{}, len(deletedIDs))
	for _, id := range deletedIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			delSet[trimmed] = struct{}{}
		}
	}
	if len(delSet) == 0 {
		return []map[string]any{}, nil
	}
	rows, err := tx.QueryContext(txCtx, `SELECT id, data, config_version FROM profiles ORDER BY rowid ASC`)
	if err != nil {
		return nil, fmt.Errorf("query profiles: %w", err)
	}
	profiles := make([]map[string]any, 0)
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if scanErr := rows.Scan(&id, &raw, &cfgVer); scanErr != nil {
			rows.Close()
			return nil, fmt.Errorf("scan profiles: %w", scanErr)
		}
		item, hydErr := HydrateEntity(id, raw, cfgVer)
		if hydErr != nil {
			continue
		}
		profiles = append(profiles, item)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate profiles: %w", rowsErr)
	}
	rows.Close()

	updated := make([]map[string]any, 0)
	for _, p := range profiles {
		rawArr, ok := p[field].([]any)
		if !ok || len(rawArr) == 0 {
			continue
		}
		kept := make([]any, 0, len(rawArr))
		changed := false
		for _, el := range rawArr {
			var refID string
			switch v := el.(type) {
			case string:
				refID = strings.TrimSpace(v)
			case map[string]any:
				if supportsObjRef {
					refID, _ = v["id"].(string)
					refID = strings.TrimSpace(refID)
				}
			}
			if refID != "" {
				if _, match := delSet[refID]; match {
					changed = true
					continue
				}
			}
			kept = append(kept, el)
		}
		if changed {
			p[field] = kept
			p["configVersion"] = NormalizeConfigVersion(p["configVersion"]) + 1
			p["updatedAt"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			updated = append(updated, p)
		}
	}
	if len(updated) > 0 {
		if err := r.PutManyProfilesInTx(txCtx, tx, updated); err != nil {
			return nil, err
		}
	}
	return updated, nil
}
