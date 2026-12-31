package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetProfileByID looks up a plan by its id.
func (r *DataRepo) GetProfileByID(ctx context.Context, id string) (map[string]any, bool, error) {
	return getProfileByIDWithQuerier(ctx, r.db.Reader, id)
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
		`SELECT id, data, config_version FROM profiles WHERE id = ? LIMIT 1`,
		id,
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

func syncProfileResourceRefsInTx(txCtx context.Context, tx *sql.Tx, profileID string, item map[string]any) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_resource_refs WHERE profile_id = ?`, profileID); err != nil {
		return err
	}
	refs := extractProfileResourceRefs(profileID, item)
	for _, ref := range refs {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT OR IGNORE INTO profile_resource_refs (profile_id, ref_kind, ref_id, sort_order) VALUES (?, ?, ?, ?)`,
			ref.ProfileID, ref.RefKind, ref.RefID, ref.SortOrder,
		); err != nil {
			return err
		}
	}
	return nil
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
		name, enabled, sortIdx := extractProfileColumns(item)
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO profiles (id, name, enabled, sort_index, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   name = excluded.name,
			   enabled = excluded.enabled,
			   sort_index = excluded.sort_index,
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			id,
			name, enabled, sortIdx,
			raw,
			cfgVer,
		); err != nil {
			return err
		}
		if err := syncProfileResourceRefsInTx(txCtx, tx, id, item); err != nil {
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
	name, enabled, sortIdx := extractProfileColumns(item)
	var updated bool
	var latest map[string]any
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles
			 SET name = ?,
			     enabled = ?,
			     sort_index = ?,
			     data = ?,
			     config_version = COALESCE(config_version, 1) + 1,
			     updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
			name, enabled, sortIdx,
			raw,
			id,
			expectedVersion,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		if updated {
			if err := syncProfileResourceRefsInTx(txCtx, tx, id, item); err != nil {
				return err
			}
		}
		var readErr error
		latest, _, readErr = getProfileByIDWithQuerier(txCtx, tx, id)
		return readErr
	})
	if err != nil {
		return updated, nil, err
	}
	if updated {
		r.InvalidateCatalog()
	}
	return updated, latest, nil
}

// DeleteProfilesByIDs removes profiles and their dependent resource/plan bindings.
func (r *DataRepo) DeleteProfilesByIDs(ctx context.Context, profiles []map[string]any) error {
	if len(profiles) == 0 {
		return nil
	}
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteProfilesByIDsInTx(txCtx, tx, profiles)
	})
	if err == nil {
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

// PruneSelfHostedUserRefsFromProfiles removes deleted Agent User IDs from all profiles' selfHostedUsers, bumping affected profiles' configVersion.
func (r *DataRepo) PruneSelfHostedUserRefsFromProfiles(ctx context.Context, deletedIDs []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedIDs, "selfHostedUsers", false)
}

// DeleteSubscriptionsAndPruneProfiles atomically deletes subscriptions (and their node caches)
// and prunes subscription references from profiles in a single transaction.
func (r *DataRepo) DeleteSubscriptionsAndPruneProfiles(ctx context.Context, ids []string) ([]map[string]any, error) {
	if len(ids) == 0 {
		return []map[string]any{}, nil
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := r.DeleteSubscriptionsByIDsInTx(txCtx, tx, ids, true); err != nil {
			return err
		}
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, ids, "subscriptions", true)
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

// DeleteManualNodesAndPruneProfiles atomically deletes manual nodes and prunes manualNode references from profiles in a single transaction.
func (r *DataRepo) DeleteManualNodesAndPruneProfiles(ctx context.Context, ids []string) ([]map[string]any, error) {
	if len(ids) == 0 {
		return []map[string]any{}, nil
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := r.DeleteManualNodesByIDsInTx(txCtx, tx, ids); err != nil {
			return err
		}
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, ids, "manualNodes", false)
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
	uniqueDeleted := make([]string, 0, len(deletedIDs))
	for _, id := range deletedIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			if _, exists := delSet[trimmed]; !exists {
				delSet[trimmed] = struct{}{}
				uniqueDeleted = append(uniqueDeleted, trimmed)
			}
		}
	}
	if len(delSet) == 0 {
		return []map[string]any{}, nil
	}

	var refKind string
	switch field {
	case "subscriptions":
		refKind = ProfileRefKindSubscription
	case "manualNodes":
		refKind = ProfileRefKindManualNode
	case "subProfiles":
		refKind = ProfileRefKindSubProfile
	case "selfHostedUsers":
		refKind = ProfileRefKindSelfHostedUser
	}

	var profiles []map[string]any
	if refKind != "" {
		affectedSet := make(map[string]struct{})
		var affectedIDs []string
		for _, chunk := range chunkStrings(uniqueDeleted, defaultSQLInChunkSize-1) {
			ph, args := sqlInClause([]any{refKind}, chunk)
			q := fmt.Sprintf(`SELECT DISTINCT profile_id FROM profile_resource_refs WHERE ref_kind = ? AND ref_id IN (%s)`, ph)
			rows, err := tx.QueryContext(txCtx, q, args...)
			if err != nil {
				return nil, fmt.Errorf("query profile_resource_refs: %w", err)
			}
			for rows.Next() {
				var pid string
				if scanErr := rows.Scan(&pid); scanErr != nil {
					rows.Close()
					return nil, fmt.Errorf("scan profile_resource_refs: %w", scanErr)
				}
				if _, ok := affectedSet[pid]; !ok {
					affectedSet[pid] = struct{}{}
					affectedIDs = append(affectedIDs, pid)
				}
			}
			if rowsErr := rows.Err(); rowsErr != nil {
				rows.Close()
				return nil, fmt.Errorf("iterate profile_resource_refs: %w", rowsErr)
			}
			rows.Close()
		}
		if len(affectedIDs) == 0 {
			return []map[string]any{}, nil
		}
		profiles = make([]map[string]any, 0, len(affectedIDs))
		for _, chunk := range chunkStrings(affectedIDs, defaultSQLInChunkSize) {
			ph, args := sqlInClause(nil, chunk)
			q := fmt.Sprintf(`SELECT id, data, config_version FROM profiles WHERE id IN (%s) ORDER BY rowid ASC`, ph)
			rows, err := tx.QueryContext(txCtx, q, args...)
			if err != nil {
				return nil, fmt.Errorf("query affected profiles: %w", err)
			}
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
		}
	} else {
		rows, err := tx.QueryContext(txCtx, `SELECT id, data, config_version FROM profiles ORDER BY rowid ASC`)
		if err != nil {
			return nil, fmt.Errorf("query profiles: %w", err)
		}
		profiles = make([]map[string]any, 0)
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
	}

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

// ListProfileIDsByResourceRef returns profile IDs referencing (refKind, refID) via the indexed join table.
func (r *DataRepo) ListProfileIDsByResourceRef(ctx context.Context, refKind, refID string) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	trimmedID := strings.TrimSpace(refID)
	if refKind == "" || trimmedID == "" {
		return []string{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id FROM profile_resource_refs WHERE ref_kind = ? AND ref_id = ? ORDER BY sort_order ASC, profile_id ASC`,
		refKind, trimmedID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if ids == nil {
		return []string{}, nil
	}
	return ids, nil
}

// CountProfilesByResourceRef counts profiles referencing (refKind, refID) via the indexed join table.
func (r *DataRepo) CountProfilesByResourceRef(ctx context.Context, refKind, refID string) (int, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	trimmedID := strings.TrimSpace(refID)
	if refKind == "" || trimmedID == "" {
		return 0, nil
	}
	var cnt int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM profile_resource_refs WHERE ref_kind = ? AND ref_id = ?`,
		refKind, trimmedID,
	).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}
