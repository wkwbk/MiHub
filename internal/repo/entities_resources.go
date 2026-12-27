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

// ListSubscriptions reads the subscriptions table directly, returns both remote and local subscriptions, and sorts by sortIndex.
func (r *DataRepo) ListSubscriptions(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "subscriptions")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if IsSubscriptionRecord(item) {
			out = append(out, item)
		}
	}
	SortItemsBySortIndex(out)
	return out, nil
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
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutManyResourcesInTx(txCtx, tx, items)
	})
	if err == nil {
		r.InvalidateCatalog()
	}
	return err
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
		if IsManualNodeRecord(item) {
			name, proto, enabled, sortIdx := extractNodeColumns(item)
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO nodes (id, name, protocol, enabled, sort_index, data, config_version, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   name = excluded.name,
				   protocol = excluded.protocol,
				   enabled = excluded.enabled,
				   sort_index = excluded.sort_index,
				   data = excluded.data,
				   config_version = excluded.config_version,
				   updated_at = CURRENT_TIMESTAMP`,
				id, name, proto, enabled, sortIdx, raw, cfgVer,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(txCtx, `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
				return err
			}
		} else {
			name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr := extractSubscriptionColumns(item)
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO subscriptions (id, name, url, enabled, source_type, sort_index, node_count, last_error, data, config_version, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   name = excluded.name,
				   url = excluded.url,
				   enabled = excluded.enabled,
				   source_type = excluded.source_type,
				   sort_index = excluded.sort_index,
				   node_count = excluded.node_count,
				   last_error = excluded.last_error,
				   data = excluded.data,
				   config_version = excluded.config_version,
				   updated_at = CURRENT_TIMESTAMP`,
				id, name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr, raw, cfgVer,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// CompareAndSwapResource atomically updates an item in its target table only if COALESCE(config_version,1) == expectedVersion.
// Returns (true, updatedItem, nil) on success, (false, latestItemOrNil, nil) on conflict or concurrent deletion.
func (r *DataRepo) CompareAndSwapResource(ctx context.Context, id string, expectedVersion int64, item map[string]any) (bool, map[string]any, error) {
	id = strings.TrimSpace(id)
	isNode := IsManualNodeRecord(item)
	other := "nodes"
	if isNode {
		other = "subscriptions"
	}
	raw, _, err := PrepareEntityForWrite(item)
	if err != nil {
		return false, nil, err
	}

	var updated bool
	var latest map[string]any
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var res sql.Result
		var execErr error
		if isNode {
			name, proto, enabled, sortIdx := extractNodeColumns(item)
			res, execErr = tx.ExecContext(
				txCtx,
				`UPDATE nodes
				 SET name = ?, protocol = ?, enabled = ?, sort_index = ?, data = ?,
				     config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
				 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
				name, proto, enabled, sortIdx, raw, id, expectedVersion,
			)
		} else {
			name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr := extractSubscriptionColumns(item)
			res, execErr = tx.ExecContext(
				txCtx,
				`UPDATE subscriptions
				 SET name = ?, url = ?, enabled = ?, source_type = ?, sort_index = ?, node_count = ?, last_error = ?, data = ?,
				     config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
				 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
				name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr, raw, id, expectedVersion,
			)
		}
		if execErr != nil {
			return execErr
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
					if isNode {
						name, proto, enabled, sortIdx := extractNodeColumns(item)
						if _, err := tx.ExecContext(
							txCtx,
							`INSERT INTO nodes (id, name, protocol, enabled, sort_index, data, config_version, created_at, updated_at)
							 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
							 ON CONFLICT(id) DO UPDATE SET name = excluded.name, protocol = excluded.protocol, enabled = excluded.enabled, sort_index = excluded.sort_index, data = excluded.data, config_version = excluded.config_version, updated_at = CURRENT_TIMESTAMP`,
							id, name, proto, enabled, sortIdx, raw, expectedVersion+1,
						); err != nil {
							return err
						}
					} else {
						name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr := extractSubscriptionColumns(item)
						if _, err := tx.ExecContext(
							txCtx,
							`INSERT INTO subscriptions (id, name, url, enabled, source_type, sort_index, node_count, last_error, data, config_version, created_at, updated_at)
							 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
							 ON CONFLICT(id) DO UPDATE SET name = excluded.name, url = excluded.url, enabled = excluded.enabled, source_type = excluded.source_type, sort_index = excluded.sort_index, node_count = excluded.node_count, last_error = excluded.last_error, data = excluded.data, config_version = excluded.config_version, updated_at = CURRENT_TIMESTAMP`,
							id, name, rawURL, enabled, sourceType, sortIdx, nodeCount, lastErr, raw, expectedVersion+1,
						); err != nil {
							return err
						}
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
	if updated {
		r.InvalidateCatalog()
	}
	return updated, latest, nil
}

// UpdateResourceRuntimeFields updates runtime-only fields in `data` using SQLite JSON1
// WITHOUT incrementing `config_version`.
func (r *DataRepo) UpdateResourceRuntimeFields(ctx context.Context, id string, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	setParts := make([]string, 0, len(patch))
	setArgs := make([]any, 0, len(patch))
	removeParts := make([]string, 0, 2)
	for k, v := range patch {
		if k == "id" || k == "configVersion" || k == "" {
			continue
		}
		path := `$."` + strings.ReplaceAll(k, `"`, `\"`) + `"`
		if v == nil && (k == "lastGoodNodeCount" || k == "detectedName") {
			removeParts = append(removeParts, path)
			continue
		}
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("marshal runtime field %q: %w", k, err)
		}
		setParts = append(setParts, path)
		setArgs = append(setArgs, string(encoded))
	}
	if len(setParts) == 0 && len(removeParts) == 0 {
		return nil
	}

	var (
		subExtraCols []string
		subExtraArgs []any
	)
	if ncRaw, hasNC := patch["nodeCount"]; hasNC {
		ncVal, _ := ToInt64(ncRaw)
		subExtraCols = append(subExtraCols, "node_count = ?")
		subExtraArgs = append(subExtraArgs, ncVal)
	}
	if leRaw, hasLE := patch["lastError"]; hasLE {
		leVal, _ := leRaw.(string)
		subExtraCols = append(subExtraCols, "last_error = ?")
		subExtraArgs = append(subExtraArgs, leVal)
	}

	subArgs := make([]any, 0, len(setParts)*2+len(removeParts)+len(subExtraArgs)+1)
	nodeArgs := make([]any, 0, len(setParts)*2+len(removeParts)+1)
	expr := "data"
	if len(removeParts) > 0 {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(removeParts)), ",")
		expr = fmt.Sprintf("json_remove(%s, %s)", expr, placeholders)
		for _, p := range removeParts {
			subArgs = append(subArgs, p)
			nodeArgs = append(nodeArgs, p)
		}
	}
	if len(setParts) > 0 {
		pairs := make([]string, len(setParts))
		for i := range setParts {
			pairs[i] = "?, json(?)"
			subArgs = append(subArgs, setParts[i], setArgs[i])
			nodeArgs = append(nodeArgs, setParts[i], setArgs[i])
		}
		expr = fmt.Sprintf("json_set(%s, %s)", expr, strings.Join(pairs, ", "))
	}
	subArgs = append(subArgs, subExtraArgs...)
	subArgs = append(subArgs, id)
	nodeArgs = append(nodeArgs, id)

	subExtraSQL := ""
	if len(subExtraCols) > 0 {
		subExtraSQL = ", " + strings.Join(subExtraCols, ", ")
	}

	var changed bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		qSub := fmt.Sprintf(
			`UPDATE subscriptions SET data = %s%s, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND json_valid(data)`,
			expr, subExtraSQL,
		)
		res, execErr := tx.ExecContext(txCtx, qSub, subArgs...)
		if execErr != nil {
			return execErr
		}
		if n, _ := res.RowsAffected(); n > 0 {
			changed = true
			return nil
		}
		qNode := fmt.Sprintf(
			`UPDATE nodes SET data = %s, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND json_valid(data)`,
			expr,
		)
		res, execErr = tx.ExecContext(txCtx, qNode, nodeArgs...)
		if execErr != nil {
			return execErr
		}
		if n, _ := res.RowsAffected(); n > 0 {
			changed = true
		}
		return nil
	})
	if err == nil && changed {
		r.InvalidateCatalog()
	}
	return err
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
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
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
	if err == nil {
		r.InvalidateCatalog()
	}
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
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteResourcesByIDsInTx(txCtx, tx, ids, true)
	})
	if err == nil {
		r.InvalidateCatalog()
	}
	return err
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
