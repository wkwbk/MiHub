package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/secrets"
)

// SubscriptionCatalog is a cached, strictly read-only snapshot of resources and profiles indexed by ID.
// Callers MUST NOT mutate the returned slices or maps.
type SubscriptionCatalog struct {
	Resources    []map[string]any
	ResourceByID map[string]map[string]any
	Profiles     []map[string]any
	ProfileByID  map[string]map[string]any
	Generation   uint64
}

// PendingShareUsage tracks unflushed write-behind usage increments for an unconstrained share link.
type PendingShareUsage struct {
	Delta      int64
	LastUsedAt int64
	LastIP     string
	LastUA     string
}

// DataRepo provides read/write helpers for subscriptions, nodes, and profiles.
type DataRepo struct {
	db        *db.DB
	keyring   *secrets.Keyring
	catalog   catalogCache
	telemetry telemetryBuffer
}

func NewDataRepo(database *db.DB) *DataRepo {
	return &DataRepo{
		db: database,
	}
}

// SetKeyring configures field-level encryption for sensitive columns such as profile_shares.passcode.
func (r *DataRepo) SetKeyring(k *secrets.Keyring) {
	if r == nil {
		return
	}
	r.keyring = k
}

// CatalogGen returns the current monotonic generation for the subscription catalog snapshot.
func (r *DataRepo) CatalogGen() uint64 {
	if r == nil {
		return 0
	}
	return r.catalog.Gen()
}

// InvalidateCatalog drops the cached read-only subscription catalog snapshot and bumps CatalogGen.
func (r *DataRepo) InvalidateCatalog() {
	if r == nil {
		return
	}
	r.catalog.Invalidate()
}

// GetSubscriptionCatalog returns a cached read-only snapshot of all resources and profiles indexed by ID.
// Callers MUST NOT mutate the returned snapshot or its nested maps.
func (r *DataRepo) GetSubscriptionCatalog(ctx context.Context) (*SubscriptionCatalog, error) {
	if r == nil {
		return &SubscriptionCatalog{
			ResourceByID: map[string]map[string]any{},
			ProfileByID:  map[string]map[string]any{},
		}, nil
	}
	return r.catalog.Get(ctx, func(loadCtx context.Context) ([]map[string]any, []map[string]any, error) {
		resources, err := r.ListResources(loadCtx)
		if err != nil {
			return nil, nil, err
		}
		profiles, err := r.ListProfiles(loadCtx)
		if err != nil {
			return nil, nil, err
		}
		return resources, profiles, nil
	})
}

// RecordProfileDownloadPending buffers a profile downloadCount increment in memory for write-behind batch flushing.
func (r *DataRepo) RecordProfileDownloadPending(profileID string) {
	if r == nil {
		return
	}
	r.telemetry.RecordDownload(profileID)
}

// RecordUnlimitedShareUsePending buffers usage stats for an unconstrained share link in memory for write-behind flushing.
func (r *DataRepo) RecordUnlimitedShareUsePending(in ConsumeShareInput) {
	if r == nil {
		return
	}
	r.telemetry.RecordShareUse(in)
}

// FlushTelemetry atomically persists buffered profile download counts and unconstrained share usages in one SQLite tx.
// On failure, swapped deltas are merged back so counters are never lost.
func (r *DataRepo) FlushTelemetry(ctx context.Context) error {
	if r == nil || r.db == nil {
		return nil
	}
	dlBatch, shBatch := r.telemetry.Swap()
	if len(dlBatch) == 0 && len(shBatch) == 0 {
		return nil
	}

	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if len(dlBatch) > 0 {
			stmt, prepErr := tx.PrepareContext(
				txCtx,
				`UPDATE profiles
				 SET download_count = download_count + ?,
				     updated_at = CURRENT_TIMESTAMP
				 WHERE id = ?`,
			)
			if prepErr != nil {
				return prepErr
			}
			defer stmt.Close()
			for id, delta := range dlBatch {
				if delta <= 0 {
					continue
				}
				if _, execErr := stmt.ExecContext(txCtx, delta, id); execErr != nil {
					return execErr
				}
			}
		}
		if len(shBatch) > 0 {
			stmt, prepErr := tx.PrepareContext(
				txCtx,
				`UPDATE profile_shares
				 SET used_count = used_count + ?,
				     last_used_at = CASE WHEN ? > COALESCE(last_used_at, 0) THEN ? ELSE last_used_at END,
				     last_used_ip = CASE WHEN ? <> '' AND ? >= COALESCE(last_used_at, 0) THEN ? ELSE last_used_ip END,
				     last_used_ua = CASE WHEN ? <> '' AND ? >= COALESCE(last_used_at, 0) THEN ? ELSE last_used_ua END,
				     updated_at = CASE WHEN ? > updated_at THEN ? ELSE updated_at END
				 WHERE id = ?`,
			)
			if prepErr != nil {
				return prepErr
			}
			defer stmt.Close()
			for id, u := range shBatch {
				if u.Delta <= 0 {
					continue
				}
				if _, execErr := stmt.ExecContext(
					txCtx,
					u.Delta,
					u.LastUsedAt, u.LastUsedAt,
					u.LastIP, u.LastUsedAt, u.LastIP,
					u.LastUA, u.LastUsedAt, u.LastUA,
					u.LastUsedAt, u.LastUsedAt,
					id,
				); execErr != nil {
					return execErr
				}
			}
		}
		return nil
	})
	if err != nil {
		// Re-merge deltas so transient failures never silently lose counts.
		r.telemetry.Requeue(dlBatch, shBatch)
		return err
	}
	return nil
}

func (r *DataRepo) overlayProfileDownloadCount(m map[string]any) {
	if r == nil || m == nil {
		return
	}
	id, _ := m["id"].(string)
	if id == "" {
		return
	}
	delta := r.telemetry.DownloadDelta(id)
	if delta <= 0 {
		return
	}
	base, _ := ToInt64(m["downloadCount"])
	m["downloadCount"] = base + delta
}

func (r *DataRepo) overlayShareUsage(sh *ProfileShare) {
	if r == nil || sh == nil || sh.ID == "" {
		return
	}
	u, ok := r.telemetry.ShareDelta(sh.ID)
	if !ok || u.Delta <= 0 {
		return
	}
	sh.UsedCount += u.Delta
	if u.LastUsedAt > 0 && (sh.LastUsedAt == nil || u.LastUsedAt >= *sh.LastUsedAt) {
		ts := u.LastUsedAt
		sh.LastUsedAt = &ts
		if u.LastIP != "" {
			sh.LastUsedIP = u.LastIP
		}
		if u.LastUA != "" {
			sh.LastUsedUA = u.LastUA
		}
	}
}

func (r *DataRepo) clearPendingDownloads(profileIDs ...string) {
	if r == nil {
		return
	}
	r.telemetry.ClearDownloads(profileIDs...)
}

func (r *DataRepo) clearPendingShareUses(shareIDs ...string) {
	if r == nil {
		return
	}
	r.telemetry.ClearShareUses(shareIDs...)
}

// ClearPendingTelemetry discards any buffered unflushed download or share usage counters.
func (r *DataRepo) ClearPendingTelemetry() {
	if r == nil {
		return
	}
	r.telemetry.Clear()
}

// WithTx executes fn inside an immediate SQLite write transaction on the underlying DB.
func (r *DataRepo) WithTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
	return r.db.WithTx(ctx, fn)
}

// ListResources returns merged subscriptions and manual nodes deduplicated by ID (nodes precedence) and sorted by sortIndex.
func (r *DataRepo) ListResources(ctx context.Context) ([]map[string]any, error) {
	subs, err := r.readEntityTable(ctx, "subscriptions")
	if err != nil {
		return nil, err
	}
	nodes, err := r.readEntityTable(ctx, "nodes")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]map[string]any, len(subs)+len(nodes))
	order := make([]string, 0, len(subs)+len(nodes))
	for _, s := range subs {
		id, _ := s["id"].(string)
		if id == "" {
			continue
		}
		byID[id] = s
		order = append(order, id)
	}
	for _, n := range nodes {
		id, _ := n["id"].(string)
		if id == "" {
			continue
		}
		if _, exists := byID[id]; !exists {
			order = append(order, id)
		}
		byID[id] = n
	}
	combined := make([]map[string]any, 0, len(order))
	for _, id := range order {
		combined = append(combined, byID[id])
	}
	SortItemsBySortIndex(combined)
	return combined, nil
}

// ListProfiles returns all profiles with hydrated configVersion sorted by sortIndex.
func (r *DataRepo) ListProfiles(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "profiles")
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		r.overlayProfileDownloadCount(item)
	}
	SortItemsBySortIndex(items)
	return items, nil
}

func (r *DataRepo) readEntityTable(ctx context.Context, table string) ([]map[string]any, error) {
	if table == "profiles" {
		rows, err := r.db.Reader.QueryContext(ctx, `SELECT id, data, config_version, download_count, short_link FROM profiles ORDER BY rowid ASC`)
		if err != nil {
			return nil, fmt.Errorf("query %s: %w", table, err)
		}
		defer rows.Close()

		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, raw, shortLink string
			var cfgVer sql.NullInt64
			var downloadCount int64
			if err := rows.Scan(&id, &raw, &cfgVer, &downloadCount, &shortLink); err != nil {
				return nil, fmt.Errorf("scan %s: %w", table, err)
			}
			item, err := HydrateProfile(id, raw, cfgVer, downloadCount, shortLink)
			if err != nil {
				continue
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate %s: %w", table, err)
		}
		return items, nil
	}

	var query string
	switch table {
	case "subscriptions":
		query = `SELECT id, data, config_version FROM subscriptions ORDER BY rowid ASC`
	case "nodes":
		query = `SELECT id, data, config_version FROM nodes ORDER BY rowid ASC`
	default:
		return nil, fmt.Errorf("unsupported table %q", table)
	}

	rows, err := r.db.Reader.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query %s: %w", table, err)
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if err := rows.Scan(&id, &raw, &cfgVer); err != nil {
			return nil, fmt.Errorf("scan %s: %w", table, err)
		}
		item, err := HydrateEntity(id, raw, cfgVer)
		if err != nil {
			continue
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s: %w", table, err)
	}
	return items, nil
}

const defaultSQLInChunkSize = 200

func chunkStrings(items []string, chunkSize int) [][]string {
	if len(items) == 0 {
		return nil
	}
	if chunkSize <= 0 {
		chunkSize = defaultSQLInChunkSize
	}
	chunks := make([][]string, 0, (len(items)+chunkSize-1)/chunkSize)
	for start := 0; start < len(items); start += chunkSize {
		end := start + chunkSize
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[start:end])
	}
	return chunks
}

func sqlInClause(prefixArgs []any, chunk []string) (string, []any) {
	placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
	args := make([]any, 0, len(prefixArgs)+len(chunk))
	args = append(args, prefixArgs...)
	for _, item := range chunk {
		args = append(args, item)
	}
	return placeholders, args
}
