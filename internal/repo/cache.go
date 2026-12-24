package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/cache"
	"github.com/wkwbk/MiHub/internal/db"
)

const (
	CachePrefixPublicPreview  = "public_preview_"
	CacheKeyWebdavLastChecked = "mihub_webdav_backup_last_checked"
	CacheKeyR2LastChecked     = "mihub_r2_backup_last_checked"

	RuntimePrefixSubNodes   = "mem_sub_nodes:"
	RuntimePrefixSubResp    = "sub_resp:"
	RuntimePrefixSubGuard   = "sub_guard:"
	RuntimePrefixShareGrace = "share_grace:"
	RuntimePrefixCNCloudIP  = "cn_cloud_ip:"
	RuntimePrefixResolveDom = "resolve_dom:"

	defaultRuntimeCacheEntries = 4096
)

// CacheEntry holds a cache value together with storage metadata.
type CacheEntry struct {
	Key       string
	RawValue  string
	ExpiresAt *int64
	UpdatedAt string
}

// CacheRepo manages restart-durable SQLite cache entries and bounded in-memory L1 runtime caches.
type CacheRepo struct {
	db      *db.DB
	runtime *cache.Store
}

func NewCacheRepo(database *db.DB) *CacheRepo {
	return &CacheRepo{
		db:      database,
		runtime: cache.New(defaultRuntimeCacheEntries),
	}
}

// RuntimeGet retrieves an entry from the in-memory L1 runtime cache.
func (r *CacheRepo) RuntimeGet(key string) (any, bool) {
	if r == nil || r.runtime == nil {
		return nil, false
	}
	return r.runtime.Get(key)
}

// RuntimeGetWithTTL retrieves an entry and its remaining TTL from the L1 runtime cache.
func (r *CacheRepo) RuntimeGetWithTTL(key string) (any, time.Duration, bool) {
	if r == nil || r.runtime == nil {
		return nil, 0, false
	}
	return r.runtime.GetWithTTL(key)
}

// RuntimeSet stores an entry in the L1 runtime cache with optional ttl (<= 0 means no expiry).
func (r *CacheRepo) RuntimeSet(key string, val any, ttl time.Duration) {
	if r == nil || r.runtime == nil {
		return
	}
	r.runtime.Set(key, val, ttl)
}

// RuntimeDelete removes a single entry from the L1 runtime cache.
func (r *CacheRepo) RuntimeDelete(key string) {
	if r == nil || r.runtime == nil {
		return
	}
	r.runtime.Delete(key)
}

// RuntimeDeleteByPrefix removes L1 runtime cache entries matching any prefix.
func (r *CacheRepo) RuntimeDeleteByPrefix(prefixes ...string) int {
	if r == nil || r.runtime == nil {
		return 0
	}
	return r.runtime.DeleteByPrefix(prefixes...)
}

// RuntimeDeleteFunc removes L1 runtime cache entries matching fn.
func (r *CacheRepo) RuntimeDeleteFunc(fn func(key string) bool) int {
	if r == nil || r.runtime == nil {
		return 0
	}
	return r.runtime.DeleteFunc(fn)
}

// RuntimeClear clears all L1 runtime cache entries and bumps the runtime epoch.
func (r *CacheRepo) RuntimeClear() {
	if r == nil || r.runtime == nil {
		return
	}
	r.runtime.Clear()
}

// RuntimeEpoch returns the current monotonic L1 runtime invalidation epoch.
func (r *CacheRepo) RuntimeEpoch() uint64 {
	if r == nil || r.runtime == nil {
		return 0
	}
	return r.runtime.Epoch()
}

// BumpRuntimeEpoch increments and returns the L1 runtime invalidation epoch.
func (r *CacheRepo) BumpRuntimeEpoch() uint64 {
	if r == nil || r.runtime == nil {
		return 0
	}
	return r.runtime.BumpEpoch()
}

// GetEntry reads a raw cache entry including updated_at/expires_at metadata.
// Returns (entry, false, nil) if missing or expired.
func (r *CacheRepo) GetEntry(ctx context.Context, key string) (*CacheEntry, bool, error) {
	entry, exists, expired, err := r.GetEntryAllowExpired(ctx, key)
	if err != nil || !exists || expired {
		return nil, false, err
	}
	return entry, true, nil
}

// GetEntryAllowExpired reads a cache entry even if its expires_at timestamp has passed.
// Returns (entry, exists, isExpired, err).
func (r *CacheRepo) GetEntryAllowExpired(ctx context.Context, key string) (*CacheEntry, bool, bool, error) {
	var raw, updatedAt string
	var expiresAt sql.NullInt64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT value, expires_at, COALESCE(updated_at, '') FROM cache WHERE key = ?`,
		key,
	).Scan(&raw, &expiresAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, false, nil
	}
	if err != nil {
		return nil, false, false, fmt.Errorf("cache get %q: %w", key, err)
	}
	var expPtr *int64
	isExpired := false
	if expiresAt.Valid && expiresAt.Int64 > 0 {
		v := expiresAt.Int64
		expPtr = &v
		if time.Now().UnixMilli() >= expiresAt.Int64 {
			isExpired = true
		}
	}
	return &CacheEntry{
		Key:       key,
		RawValue:  raw,
		ExpiresAt: expPtr,
		UpdatedAt: updatedAt,
	}, true, isExpired, nil
}

// GetJSON reads a cache entry and validates expiration (Unix ms). Expired entries return found=false.
func (r *CacheRepo) GetJSON(ctx context.Context, key string, dst any) (bool, error) {
	entry, found, err := r.GetEntry(ctx, key)
	if err != nil || !found {
		return found, err
	}
	if dst != nil {
		if err := json.Unmarshal([]byte(entry.RawValue), dst); err != nil {
			return false, fmt.Errorf("cache unmarshal %q: %w", key, err)
		}
	}
	return true, nil
}

// PutJSON stores val in cache with an optional expiresAtMs (nil or <=0 for non-expiring).
func (r *CacheRepo) PutJSON(ctx context.Context, key string, val any, expiresAtMs *int64) error {
	encoded, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("cache marshal %q: %w", key, err)
	}
	var exp sql.NullInt64
	if expiresAtMs != nil && *expiresAtMs > 0 {
		exp = sql.NullInt64{Int64: *expiresAtMs, Valid: true}
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`INSERT INTO cache (key, value, expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			   value = excluded.value,
			   expires_at = excluded.expires_at,
			   updated_at = CURRENT_TIMESTAMP`,
			key,
			string(encoded),
			exp,
		)
		return execErr
	})
}

// PutJSONBatch marshals and upserts multiple cache entries with the same expiration inside a single SQLite transaction.
func (r *CacheRepo) PutJSONBatch(ctx context.Context, items map[string]any, expiresAtMs *int64) error {
	if len(items) == 0 {
		return nil
	}
	var exp sql.NullInt64
	if expiresAtMs != nil && *expiresAtMs > 0 {
		exp = sql.NullInt64{Int64: *expiresAtMs, Valid: true}
	}
	type preparedRow struct {
		key string
		val string
	}
	rows := make([]preparedRow, 0, len(items))
	for k, v := range items {
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("cache marshal %q: %w", k, err)
		}
		rows = append(rows, preparedRow{
			key: k,
			val: string(encoded),
		})
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(
			txCtx,
			`INSERT INTO cache (key, value, expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			   value = excluded.value,
			   expires_at = excluded.expires_at,
			   updated_at = CURRENT_TIMESTAMP`,
		)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, row := range rows {
			if _, err := stmt.ExecContext(txCtx, row.key, row.val, exp); err != nil {
				return err
			}
		}
		return nil
	})
}

// ProtectiveCacheMeta summarizes cached node metadata extracted directly in SQLite.
type ProtectiveCacheMeta struct {
	UpdatedAt string
	NodeCount *int
}

// GetProtectiveCacheMetaBatch reads updatedAt and nodeCount metadata for the given unexpired cache keys
// in chunked SQL queries using SQLite JSON1, avoiding transferring multi-MB node payloads into Go.
func (r *CacheRepo) GetProtectiveCacheMetaBatch(ctx context.Context, keys []string) (map[string]ProtectiveCacheMeta, error) {
	if len(keys) == 0 {
		return map[string]ProtectiveCacheMeta{}, nil
	}
	unique := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		unique = append(unique, k)
	}
	if len(unique) == 0 {
		return map[string]ProtectiveCacheMeta{}, nil
	}

	out := make(map[string]ProtectiveCacheMeta, len(unique))
	nowMs := time.Now().UnixMilli()
	const chunkSize = 200
	for start := 0; start < len(unique); start += chunkSize {
		end := start + chunkSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, 0, len(chunk)+1)
		for _, k := range chunk {
			args = append(args, k)
		}
		args = append(args, nowMs)
		query := fmt.Sprintf(
			`SELECT key,
			        CASE WHEN json_valid(value) THEN COALESCE(CAST(json_extract(value, '$.updatedAt') AS TEXT), '') ELSE '' END,
			        COALESCE(updated_at, ''),
			        CASE
			          WHEN json_valid(value) AND json_type(value, '$.nodeCount') IN ('integer', 'real') THEN CAST(json_extract(value, '$.nodeCount') AS INTEGER)
			          ELSE NULL
			        END
			 FROM cache
			 WHERE key IN (%s)
			   AND (expires_at IS NULL OR expires_at <= 0 OR expires_at > ?)`,
			placeholders,
		)
		rows, err := r.db.Reader.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("cache protective meta batch: %w", err)
		}
		for rows.Next() {
			var (
				key        string
				jsonUpdAt  string
				rowUpdAt   string
				nodeCountN sql.NullInt64
			)
			if scanErr := rows.Scan(&key, &jsonUpdAt, &rowUpdAt, &nodeCountN); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("cache protective meta scan: %w", scanErr)
			}
			updAt := jsonUpdAt
			if updAt == "" {
				updAt = rowUpdAt
			}
			var countPtr *int
			if nodeCountN.Valid {
				c := int(nodeCountN.Int64)
				countPtr = &c
			}
			out[key] = ProtectiveCacheMeta{
				UpdatedAt: updAt,
				NodeCount: countPtr,
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("cache protective meta iterate: %w", err)
		}
		_ = rows.Close()
	}
	return out, nil
}

// ConsumeKey atomically deletes an active (non-expired) cache entry and reports whether a row was consumed.
func (r *CacheRepo) ConsumeKey(ctx context.Context, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	nowMs := time.Now().UnixMilli()
	var consumed bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM cache WHERE key = ? AND (expires_at IS NULL OR expires_at <= 0 OR expires_at > ?)`,
			key,
			nowMs,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		consumed = n > 0
		return nil
	})
	return consumed, err
}

// Delete removes a cache entry.
func (r *CacheRepo) Delete(ctx context.Context, key string) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM cache WHERE key = ?`, key)
		return err
	})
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

func deleteByPrefixInTx(txCtx context.Context, tx *sql.Tx, prefix string) (int64, error) {
	if prefix == "" {
		return 0, nil
	}
	var res sql.Result
	var err error
	if upper, ok := prefixUpperBound(prefix); ok {
		res, err = tx.ExecContext(
			txCtx,
			`DELETE FROM cache WHERE key >= ? AND key < ?`,
			prefix,
			upper,
		)
	} else {
		res, err = tx.ExecContext(
			txCtx,
			`DELETE FROM cache WHERE key >= ?`,
			prefix,
		)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteByPrefix removes all cache entries whose key starts with prefix using a primary-key range scan.
func (r *CacheRepo) DeleteByPrefix(ctx context.Context, prefix string) (int64, error) {
	return r.DeleteByPrefixes(ctx, []string{prefix})
}

// DeleteByPrefixes removes all cache entries matching any prefix in prefixes within a single transaction.
func (r *CacheRepo) DeleteByPrefixes(ctx context.Context, prefixes []string) (int64, error) {
	var clean []string
	for _, p := range prefixes {
		if p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return 0, nil
	}
	var affected int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, prefix := range clean {
			n, err := deleteByPrefixInTx(txCtx, tx, prefix)
			if err != nil {
				return err
			}
			affected += n
		}
		return nil
	})
	return affected, err
}

func deleteNodeCachesInTx(txCtx context.Context, tx *sql.Tx, preserveKeys map[string]struct{}) (int64, error) {
	if len(preserveKeys) == 0 {
		res, err := tx.ExecContext(txCtx, `DELETE FROM cache WHERE key GLOB 'node_cache_*'`)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}
	if len(preserveKeys) <= defaultSQLInChunkSize {
		placeholders := make([]string, 0, len(preserveKeys))
		args := make([]any, 0, len(preserveKeys))
		for k := range preserveKeys {
			placeholders = append(placeholders, "?")
			args = append(args, k)
		}
		q := fmt.Sprintf(
			`DELETE FROM cache WHERE key GLOB 'node_cache_*' AND key NOT IN (%s)`,
			strings.Join(placeholders, ","),
		)
		res, err := tx.ExecContext(txCtx, q, args...)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}

	rows, err := tx.QueryContext(txCtx, `SELECT key FROM cache WHERE key GLOB 'node_cache_*'`)
	if err != nil {
		return 0, err
	}
	var toDelete []string
	for rows.Next() {
		var k string
		if sErr := rows.Scan(&k); sErr != nil {
			_ = rows.Close()
			return 0, sErr
		}
		if _, keep := preserveKeys[k]; !keep {
			toDelete = append(toDelete, k)
		}
	}
	if rErr := rows.Err(); rErr != nil {
		_ = rows.Close()
		return 0, rErr
	}
	_ = rows.Close()

	var total int64
	for _, chunk := range chunkStrings(toDelete, defaultSQLInChunkSize) {
		ph, args := sqlInClause(nil, chunk)
		res, execErr := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM cache WHERE key IN (%s)`, ph), args...)
		if execErr != nil {
			return total, execErr
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// DeleteNodeCaches clears all node_cache_* entries except any keys explicitly listed in preserveKeys.
func (r *CacheRepo) DeleteNodeCaches(ctx context.Context, preserveKeys map[string]struct{}) (int64, error) {
	var affected int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		n, err := deleteNodeCachesInTx(txCtx, tx, preserveKeys)
		affected = n
		return err
	})
	return affected, err
}

// DeleteOrphanNodeCaches deletes node_cache_subscription_<id> keys whose ID is not in validIDs.
func (r *CacheRepo) DeleteOrphanNodeCaches(ctx context.Context, validIDs map[string]struct{}) (int64, error) {
	validCacheKeys := make(map[string]struct{}, len(validIDs))
	for id := range validIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			validCacheKeys[BuildSubscriptionNodeCacheKey(trimmed)] = struct{}{}
		}
	}

	var affected int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(txCtx, `SELECT key FROM cache WHERE key GLOB 'node_cache_*'`)
		if err != nil {
			return err
		}
		var toDelete []string
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				_ = rows.Close()
				return err
			}
			if !strings.HasPrefix(k, "node_cache_subscription_") {
				continue
			}
			if _, ok := validCacheKeys[k]; !ok {
				toDelete = append(toDelete, k)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		for _, chunk := range chunkStrings(toDelete, 400) {
			placeholders, args := sqlInClause(nil, chunk)
			res, err := tx.ExecContext(txCtx, `DELETE FROM cache WHERE key IN (`+placeholders+`)`, args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			affected += n
		}
		return nil
	})
	return affected, err
}

// DeleteExpired removes expired rows from the cache table and returns the number of deleted rows.
func (r *CacheRepo) DeleteExpired(ctx context.Context) (int64, error) {
	nowMs := time.Now().UnixMilli()
	var affected int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`DELETE FROM cache WHERE expires_at IS NOT NULL AND expires_at > 0 AND expires_at <= ?`,
			nowMs,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		affected = n
		return nil
	})
	return affected, err
}

// AcquireLock attempts to acquire a named TTL lock atomically in SQLite.
// Returns (true, nil) if acquired, or (false, nil) if another holder currently owns an unexpired lock.
func (r *CacheRepo) AcquireLock(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	nowMs := time.Now().UnixMilli()
	expMs := nowMs + ttl.Milliseconds()
	acquired := false

	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var existingExp sql.NullInt64
		err := tx.QueryRowContext(txCtx, `SELECT expires_at FROM cache WHERE key = ?`, key).Scan(&existingExp)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && (!existingExp.Valid || existingExp.Int64 <= 0 || existingExp.Int64 > nowMs) {
			acquired = false
			return nil
		}
		val, _ := json.Marshal(map[string]any{
			"lockedAt":  time.UnixMilli(nowMs).UTC().Format(time.RFC3339),
			"expiresAt": expMs,
		})
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO cache (key, value, expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			   value = excluded.value,
			   expires_at = excluded.expires_at,
			   updated_at = CURRENT_TIMESTAMP`,
			key,
			string(val),
			expMs,
		); err != nil {
			return err
		}
		acquired = true
		return nil
	})
	return acquired, err
}

// UpdateJSONAtomic executes fn inside an exclusive SQLite write transaction against the current
// unexpired cache entry for key. If write is true, it upserts nextVal with optional expiresAtMs.
func (r *CacheRepo) UpdateJSONAtomic(
	ctx context.Context,
	key string,
	fn func(raw []byte, found bool) (nextVal any, expiresAtMs *int64, write bool, err error),
) error {
	nowMs := time.Now().UnixMilli()
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var raw string
		var expiresAt sql.NullInt64
		err := tx.QueryRowContext(txCtx, `SELECT value, expires_at FROM cache WHERE key = ?`, key).Scan(&raw, &expiresAt)
		found := false
		var rawBytes []byte
		if err == nil {
			if !expiresAt.Valid || expiresAt.Int64 <= 0 || expiresAt.Int64 > nowMs {
				found = true
				rawBytes = []byte(raw)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("cache atomic read %q: %w", key, err)
		}

		nextVal, nextExp, write, cbErr := fn(rawBytes, found)
		if cbErr != nil {
			return cbErr
		}
		if !write {
			return nil
		}

		encoded, err := json.Marshal(nextVal)
		if err != nil {
			return fmt.Errorf("cache atomic marshal %q: %w", key, err)
		}
		var exp sql.NullInt64
		if nextExp != nil && *nextExp > 0 {
			exp = sql.NullInt64{Int64: *nextExp, Valid: true}
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO cache (key, value, expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			   value = excluded.value,
			   expires_at = excluded.expires_at,
			   updated_at = CURRENT_TIMESTAMP`,
			key,
			string(encoded),
			exp,
		); err != nil {
			return fmt.Errorf("cache atomic write %q: %w", key, err)
		}
		return nil
	})
}

// InvalidateNodeCaches clears derived node, response, guard, and preview caches while preserving
// protective node_cache_* entries for enabled remote subscriptions (except excludeSubIDs).
func InvalidateNodeCaches(ctx context.Context, cache *CacheRepo, data *DataRepo, excludeSubIDs ...string) {
	if cache == nil {
		return
	}
	excluded := make(map[string]struct{}, len(excludeSubIDs))
	for _, id := range excludeSubIDs {
		if t := strings.TrimSpace(id); t != "" {
			excluded[t] = struct{}{}
		}
	}
	preserve := make(map[string]struct{})
	preserveRuntime := make(map[string]struct{})
	if data != nil {
		if subs, err := data.ListRemoteSubscriptions(ctx); err == nil {
			for _, sub := range subs {
				enc, _ := sub["enableNodeCache"].(bool)
				if !enc {
					continue
				}
				id, _ := sub["id"].(string)
				id = strings.TrimSpace(id)
				if id == "" {
					continue
				}
				if _, skip := excluded[id]; skip {
					continue
				}
				preserve[BuildSubscriptionNodeCacheKey(id)] = struct{}{}
				preserveRuntime[RuntimePrefixSubNodes+id] = struct{}{}
			}
		}
	}
	_ = cache.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := deleteNodeCachesInTx(txCtx, tx, preserve); err != nil {
			return err
		}
		if _, err := deleteByPrefixInTx(txCtx, tx, CachePrefixPublicPreview); err != nil {
			return err
		}
		return nil
	})
	cache.RuntimeDeleteByPrefix(RuntimePrefixSubResp, RuntimePrefixSubGuard)
	cache.RuntimeDeleteFunc(func(key string) bool {
		if !strings.HasPrefix(key, RuntimePrefixSubNodes) {
			return false
		}
		_, keep := preserveRuntime[key]
		return !keep
	})
	cache.BumpRuntimeEpoch()
}
