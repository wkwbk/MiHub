package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// NodeRuntimePatch represents runtime probe/network updates for a manual node.
type NodeRuntimePatch struct {
	ID      string
	Probe   map[string]any
	Network map[string]any
}

// ListRemoteSubscriptions reads the subscriptions table directly, filters by IsRemoteSubscriptionRecord, and sorts by sortIndex.
func (r *DataRepo) ListRemoteSubscriptions(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "subscriptions")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if IsRemoteSubscriptionRecord(item) {
			out = append(out, item)
		}
	}
	SortItemsBySortIndex(out)
	return out, nil
}

// ListRemoteManualNodes reads the nodes table directly, filters by IsManualNodeRecord, and sorts by sortIndex.
func (r *DataRepo) ListRemoteManualNodes(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "nodes")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if IsManualNodeRecord(item) {
			out = append(out, item)
		}
	}
	SortItemsBySortIndex(out)
	return out, nil
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// GetResourceByID finds an item by id across `nodes` and `subscriptions` (checking `nodes` first to match merge precedence).
func (r *DataRepo) GetResourceByID(ctx context.Context, id string) (map[string]any, string, error) {
	return getResourceByIDWithQuerier(ctx, r.db.Reader, id)
}

func getResourceByIDWithQuerier(ctx context.Context, q rowQuerier, id string) (map[string]any, string, error) {
	for _, tbl := range []string{"nodes", "subscriptions"} {
		item, found, err := getByIDInTableWithQuerier(ctx, q, tbl, id)
		if err != nil {
			return nil, "", err
		}
		if found {
			return item, tbl, nil
		}
	}
	return nil, "", nil
}

func getByIDInTableWithQuerier(ctx context.Context, querier rowQuerier, table, id string) (map[string]any, bool, error) {
	var raw string
	var cfgVer sql.NullInt64
	q := fmt.Sprintf(`SELECT data, config_version FROM %s WHERE id = ?`, table)
	err := querier.QueryRowContext(ctx, q, id).Scan(&raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get %s %q: %w", table, id, err)
	}
	item, err := HydrateEntity(id, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	return item, true, nil
}

// PutResource saves an item into either `nodes` or `subscriptions` based on IsManualNodeRecord and removes any duplicate from the opposite table.
func (r *DataRepo) PutResource(ctx context.Context, item map[string]any) error {
	return r.PutManyResources(ctx, []map[string]any{item})
}

// PutManyResources saves multiple subscription/node items atomically in one transaction.
func (r *DataRepo) PutManyResources(ctx context.Context, items []map[string]any) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutManyResourcesInTx(txCtx, tx, items)
	})
}

// PutManyResourcesInTx saves items inside an already-open transaction.
func (r *DataRepo) PutManyResourcesInTx(txCtx context.Context, tx *sql.Tx, items []map[string]any) error {
	for _, item := range items {
		id, _ := item["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("subscription/node item missing id")
		}
		raw, cfgVer, err := PrepareEntityForWrite(item)
		if err != nil {
			return err
		}
		target := "subscriptions"
		other := "nodes"
		if IsManualNodeRecord(item) {
			target = "nodes"
			other = "subscriptions"
		}
		qInsert := fmt.Sprintf(
			`INSERT INTO %s (id, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			target,
		)
		if _, err := tx.ExecContext(txCtx, qInsert, id, raw, cfgVer); err != nil {
			return err
		}
		qDel := fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other)
		if _, err := tx.ExecContext(txCtx, qDel, id); err != nil {
			return err
		}
	}
	return nil
}

// CompareAndSwapResource atomically updates an item in its target table only if COALESCE(config_version,1) == expectedVersion.
// Returns (true, updatedItem, nil) on success, (false, latestItemOrNil, nil) on conflict or concurrent deletion.
func (r *DataRepo) CompareAndSwapResource(ctx context.Context, id string, expectedVersion int64, item map[string]any) (bool, map[string]any, error) {
	id = strings.TrimSpace(id)
	target := "subscriptions"
	other := "nodes"
	if IsManualNodeRecord(item) {
		target = "nodes"
		other = "subscriptions"
	}
	raw, _, err := PrepareEntityForWrite(item)
	if err != nil {
		return false, nil, err
	}

	var updated bool
	var latest map[string]any
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		q := fmt.Sprintf(
			`UPDATE %s
			 SET data = ?, config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
			target,
		)
		res, err := tx.ExecContext(txCtx, q, raw, id, expectedVersion)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			updated = true
			if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other), id); err != nil {
				return err
			}
		} else {
			// Check if row currently exists in the opposite table (migration case)
			qMove := fmt.Sprintf(`SELECT config_version FROM %s WHERE id = ?`, other)
			var otherVer sql.NullInt64
			scanErr := tx.QueryRowContext(txCtx, qMove, id).Scan(&otherVer)
			if scanErr == nil {
				currVer := NormalizeConfigVersion(otherVer.Int64)
				if currVer == expectedVersion {
					qInsert := fmt.Sprintf(
						`INSERT INTO %s (id, data, config_version, created_at, updated_at)
						 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
						 ON CONFLICT(id) DO UPDATE SET data = excluded.data, config_version = excluded.config_version, updated_at = CURRENT_TIMESTAMP`,
						target,
					)
					if _, err := tx.ExecContext(txCtx, qInsert, id, raw, expectedVersion+1); err != nil {
						return err
					}
					if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other), id); err != nil {
						return err
					}
					updated = true
				}
			}
		}
		var readErr error
		latest, _, readErr = getResourceByIDWithQuerier(txCtx, tx, id)
		return readErr
	})
	if err != nil {
		return updated, nil, err
	}
	return updated, latest, nil
}

// UpdateResourceRuntimeFields updates runtime-only fields in `data` WITHOUT incrementing `config_version`.
func (r *DataRepo) UpdateResourceRuntimeFields(ctx context.Context, id string, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, tbl := range []string{"subscriptions", "nodes"} {
			var raw string
			err := tx.QueryRowContext(txCtx, fmt.Sprintf(`SELECT data FROM %s WHERE id = ?`, tbl), id).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			m := make(map[string]any)
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				return err
			}
			for k, v := range patch {
				if k == "id" || k == "configVersion" || k == "version" {
					continue
				}
				if v == nil && (k == "lastGoodNodeCount" || k == "detectedName") {
					delete(m, k)
					continue
				}
				m[k] = v
			}
			nextRaw, err := json.Marshal(m)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(
				txCtx,
				fmt.Sprintf(`UPDATE %s SET data = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, tbl),
				string(nextRaw),
				id,
			)
			return err
		}
		return nil
	})
}

// GetNodesByIDs loads manual nodes from the `nodes` table keyed by ID.
func (r *DataRepo) GetNodesByIDs(ctx context.Context, ids []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; !ok {
			seen[trimmed] = struct{}{}
			unique = append(unique, trimmed)
		}
	}
	if len(unique) == 0 {
		return out, nil
	}
	for _, chunk := range chunkStrings(unique, defaultSQLInChunkSize) {
		placeholders, args := sqlInClause(nil, chunk)
		rows, err := r.db.Reader.QueryContext(ctx, fmt.Sprintf(`SELECT id, data FROM nodes WHERE id IN (%s)`, placeholders), args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, raw string
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return nil, err
			}
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) == nil && m != nil {
				out[id] = m
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// BatchUpdateNodeRuntime updates probe/network runtime objects on manual nodes using JSON1 without incrementing config_version.
func (r *DataRepo) BatchUpdateNodeRuntime(ctx context.Context, updates []NodeRuntimePatch) error {
	if len(updates) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var stmtBoth, stmtProbeOnly, stmtNetworkOnly *sql.Stmt
		defer func() {
			if stmtBoth != nil {
				_ = stmtBoth.Close()
			}
			if stmtProbeOnly != nil {
				_ = stmtProbeOnly.Close()
			}
			if stmtNetworkOnly != nil {
				_ = stmtNetworkOnly.Close()
			}
		}()

		for _, u := range updates {
			id := strings.TrimSpace(u.ID)
			if id == "" || (u.Probe == nil && u.Network == nil) {
				continue
			}
			switch {
			case u.Probe != nil && u.Network != nil:
				probeJSON, err := json.Marshal(u.Probe)
				if err != nil {
					return err
				}
				netJSON, err := json.Marshal(u.Network)
				if err != nil {
					return err
				}
				if stmtBoth == nil {
					stmtBoth, err = tx.PrepareContext(
						txCtx,
						`UPDATE nodes
						 SET data = json_set(data, '$.probe', json(?), '$.network', json(?)),
						     updated_at = CURRENT_TIMESTAMP
						 WHERE id = ? AND json_valid(data)`,
					)
					if err != nil {
						return err
					}
				}
				if _, err := stmtBoth.ExecContext(txCtx, string(probeJSON), string(netJSON), u.ID); err != nil {
					return err
				}
			case u.Probe != nil:
				probeJSON, err := json.Marshal(u.Probe)
				if err != nil {
					return err
				}
				if stmtProbeOnly == nil {
					stmtProbeOnly, err = tx.PrepareContext(
						txCtx,
						`UPDATE nodes
						 SET data = json_set(data, '$.probe', json(?)),
						     updated_at = CURRENT_TIMESTAMP
						 WHERE id = ? AND json_valid(data)`,
					)
					if err != nil {
						return err
					}
				}
				if _, err := stmtProbeOnly.ExecContext(txCtx, string(probeJSON), u.ID); err != nil {
					return err
				}
			case u.Network != nil:
				netJSON, err := json.Marshal(u.Network)
				if err != nil {
					return err
				}
				if stmtNetworkOnly == nil {
					stmtNetworkOnly, err = tx.PrepareContext(
						txCtx,
						`UPDATE nodes
						 SET data = json_set(data, '$.network', json(?)),
						     updated_at = CURRENT_TIMESTAMP
						 WHERE id = ? AND json_valid(data)`,
					)
					if err != nil {
						return err
					}
				}
				if _, err := stmtNetworkOnly.ExecContext(txCtx, string(netJSON), u.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// HasNodesTableInTx reports whether the `nodes` table exists in the SQLite schema.
func (r *DataRepo) HasNodesTableInTx(txCtx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(
		txCtx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'nodes'`,
	).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func prefixUpperBound(prefix string) (string, bool) {
	if prefix == "" {
		return "", false
	}
	b := []byte(prefix)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xff {
			b[i]++
			return string(b[:i+1]), true
		}
	}
	return "", false
}

// ListNodesByPrefixInTx loads hydrated node records whose id starts with prefix using a primary-key range scan.
func (r *DataRepo) ListNodesByPrefixInTx(txCtx context.Context, tx *sql.Tx, prefix string) (map[string]map[string]any, error) {
	var rows *sql.Rows
	var err error
	if upper, ok := prefixUpperBound(prefix); ok {
		rows, err = tx.QueryContext(
			txCtx,
			`SELECT id, data, config_version FROM nodes WHERE id >= ? AND id < ?`,
			prefix,
			upper,
		)
	} else if prefix != "" {
		rows, err = tx.QueryContext(
			txCtx,
			`SELECT id, data, config_version FROM nodes WHERE id >= ?`,
			prefix,
		)
	} else {
		rows, err = tx.QueryContext(txCtx, `SELECT id, data, config_version FROM nodes`)
	}
	if err != nil {
		return nil, fmt.Errorf("list nodes by prefix %q: %w", prefix, err)
	}
	defer rows.Close()

	result := make(map[string]map[string]any)
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if scanErr := rows.Scan(&id, &raw, &cfgVer); scanErr != nil {
			return nil, fmt.Errorf("scan node %q: %w", prefix, scanErr)
		}
		item, hydErr := HydrateEntity(id, raw, cfgVer)
		if hydErr != nil {
			continue
		}
		result[id] = item
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate nodes by prefix %q: %w", prefix, err)
	}
	return result, nil
}

// UpsertNodeInTx inserts or updates a single node row inside an already-open transaction.
func (r *DataRepo) UpsertNodeInTx(txCtx context.Context, tx *sql.Tx, id string, item map[string]any, cfgVer int64) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("node missing id")
	}
	raw, normalizedVer, err := PrepareEntityForWrite(item)
	if err != nil {
		return err
	}
	if cfgVer < 1 {
		cfgVer = normalizedVer
	}
	_, err = tx.ExecContext(
		txCtx,
		`INSERT INTO nodes (id, data, config_version, created_at, updated_at)
		 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(id) DO UPDATE SET
		   data = excluded.data,
		   config_version = excluded.config_version,
		   updated_at = CURRENT_TIMESTAMP`,
		id,
		raw,
		cfgVer,
	)
	return err
}

// DeleteNodesByIDsInTx removes nodes by ID within an already-open transaction.
func (r *DataRepo) DeleteNodesByIDsInTx(txCtx context.Context, tx *sql.Tx, ids []string) error {
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteResourcesByIDs removes items from both `subscriptions` and `nodes` and deletes their node caches.
func (r *DataRepo) DeleteResourcesByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteResourcesByIDsInTx(txCtx, tx, ids, true)
	})
}

// DeleteResourcesByIDsInTx removes items from `subscriptions` and `nodes` (and optionally their node caches) in an existing transaction.
func (r *DataRepo) DeleteResourcesByIDsInTx(txCtx context.Context, tx *sql.Tx, ids []string, clearNodeCache bool) error {
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return err
		}
		if clearNodeCache {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM cache WHERE key = ?`, BuildSubscriptionNodeCacheKey(id)); err != nil {
				return err
			}
		}
	}
	return nil
}
