package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wkwbk/MiHub/internal/db"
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
	db *db.DB

	catalogMu  sync.RWMutex
	catalog    *SubscriptionCatalog
	catalogGen atomic.Uint64

	telemetryMu      sync.Mutex
	pendingDownloads map[string]int64
	pendingShareUses map[string]PendingShareUsage
}

func NewDataRepo(database *db.DB) *DataRepo {
	return &DataRepo{
		db:               database,
		pendingDownloads: make(map[string]int64),
		pendingShareUses: make(map[string]PendingShareUsage),
	}
}

// CatalogGen returns the current monotonic generation for the subscription catalog snapshot.
func (r *DataRepo) CatalogGen() uint64 {
	if r == nil {
		return 0
	}
	return r.catalogGen.Load()
}

// InvalidateCatalog drops the cached read-only subscription catalog snapshot and bumps CatalogGen.
func (r *DataRepo) InvalidateCatalog() {
	if r == nil {
		return
	}
	r.catalogMu.Lock()
	r.catalog = nil
	r.catalogMu.Unlock()
	r.catalogGen.Add(1)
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
	r.catalogMu.RLock()
	if r.catalog != nil {
		cat := r.catalog
		r.catalogMu.RUnlock()
		return cat, nil
	}
	r.catalogMu.RUnlock()

	genBefore := r.catalogGen.Load()
	resources, err := r.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := r.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	resByID := make(map[string]map[string]any, len(resources))
	for _, it := range resources {
		if id, _ := it["id"].(string); id != "" {
			resByID[id] = it
		}
	}
	profByID := make(map[string]map[string]any, len(profiles))
	for _, it := range profiles {
		if id, _ := it["id"].(string); id != "" {
			profByID[id] = it
		}
	}
	cat := &SubscriptionCatalog{
		Resources:    resources,
		ResourceByID: resByID,
		Profiles:     profiles,
		ProfileByID:  profByID,
		Generation:   genBefore,
	}

	r.catalogMu.Lock()
	if r.catalogGen.Load() == genBefore {
		r.catalog = cat
		r.catalogMu.Unlock()
		return cat, nil
	}
	if r.catalog != nil {
		existing := r.catalog
		r.catalogMu.Unlock()
		return existing, nil
	}
	cat.Generation = r.catalogGen.Load()
	r.catalogMu.Unlock()
	return cat, nil
}

// RecordProfileDownloadPending buffers a profile downloadCount increment in memory for write-behind batch flushing.
func (r *DataRepo) RecordProfileDownloadPending(profileID string) {
	if r == nil {
		return
	}
	id := strings.TrimSpace(profileID)
	if id == "" {
		return
	}
	r.telemetryMu.Lock()
	if r.pendingDownloads == nil {
		r.pendingDownloads = make(map[string]int64)
	}
	r.pendingDownloads[id]++
	r.telemetryMu.Unlock()
}

// RecordUnlimitedShareUsePending buffers usage stats for an unconstrained share link in memory for write-behind flushing.
func (r *DataRepo) RecordUnlimitedShareUsePending(in ConsumeShareInput) {
	if r == nil {
		return
	}
	shareID := strings.TrimSpace(in.ShareID)
	if shareID == "" {
		return
	}
	ua := strings.TrimSpace(in.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	ip := strings.TrimSpace(in.ClientIP)
	nowMs := in.NowMs

	r.telemetryMu.Lock()
	if r.pendingShareUses == nil {
		r.pendingShareUses = make(map[string]PendingShareUsage)
	}
	cur := r.pendingShareUses[shareID]
	cur.Delta++
	if nowMs >= cur.LastUsedAt {
		cur.LastUsedAt = nowMs
		if ip != "" {
			cur.LastIP = ip
		}
		if ua != "" {
			cur.LastUA = ua
		}
	}
	r.pendingShareUses[shareID] = cur
	r.telemetryMu.Unlock()
}

// FlushTelemetry atomically persists buffered profile download counts and unconstrained share usages in one SQLite tx.
// On failure, swapped deltas are merged back so counters are never lost.
func (r *DataRepo) FlushTelemetry(ctx context.Context) error {
	if r == nil || r.db == nil {
		return nil
	}
	r.telemetryMu.Lock()
	if len(r.pendingDownloads) == 0 && len(r.pendingShareUses) == 0 {
		r.telemetryMu.Unlock()
		return nil
	}
	dlBatch := r.pendingDownloads
	shBatch := r.pendingShareUses
	r.pendingDownloads = make(map[string]int64)
	r.pendingShareUses = make(map[string]PendingShareUsage)
	r.telemetryMu.Unlock()

	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if len(dlBatch) > 0 {
			stmt, prepErr := tx.PrepareContext(
				txCtx,
				`UPDATE profiles
				 SET data = json_set(data, '$.downloadCount', COALESCE(CAST(json_extract(data, '$.downloadCount') AS INTEGER), 0) + ?),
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
		r.telemetryMu.Lock()
		for id, delta := range dlBatch {
			r.pendingDownloads[id] += delta
		}
		for id, u := range shBatch {
			cur := r.pendingShareUses[id]
			cur.Delta += u.Delta
			if u.LastUsedAt > cur.LastUsedAt {
				cur.LastUsedAt = u.LastUsedAt
				if u.LastIP != "" {
					cur.LastIP = u.LastIP
				}
				if u.LastUA != "" {
					cur.LastUA = u.LastUA
				}
			} else {
				if cur.LastIP == "" && u.LastIP != "" {
					cur.LastIP = u.LastIP
				}
				if cur.LastUA == "" && u.LastUA != "" {
					cur.LastUA = u.LastUA
				}
			}
			r.pendingShareUses[id] = cur
		}
		r.telemetryMu.Unlock()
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
	r.telemetryMu.Lock()
	delta := r.pendingDownloads[id]
	r.telemetryMu.Unlock()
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
	r.telemetryMu.Lock()
	u, ok := r.pendingShareUses[sh.ID]
	r.telemetryMu.Unlock()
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
	r.telemetryMu.Lock()
	defer r.telemetryMu.Unlock()
	if len(profileIDs) == 0 {
		clear(r.pendingDownloads)
		return
	}
	for _, id := range profileIDs {
		delete(r.pendingDownloads, strings.TrimSpace(id))
	}
}

func (r *DataRepo) clearPendingShareUses(shareIDs ...string) {
	if r == nil || len(shareIDs) == 0 {
		return
	}
	r.telemetryMu.Lock()
	defer r.telemetryMu.Unlock()
	for _, id := range shareIDs {
		delete(r.pendingShareUses, strings.TrimSpace(id))
	}
}

// ClearPendingTelemetry discards any buffered unflushed download or share usage counters.
func (r *DataRepo) ClearPendingTelemetry() {
	if r == nil {
		return
	}
	r.telemetryMu.Lock()
	defer r.telemetryMu.Unlock()
	clear(r.pendingDownloads)
	clear(r.pendingShareUses)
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
	var query string
	switch table {
	case "subscriptions":
		query = `SELECT id, data, config_version FROM subscriptions ORDER BY rowid ASC`
	case "nodes":
		query = `SELECT id, data, config_version FROM nodes ORDER BY rowid ASC`
	case "profiles":
		query = `SELECT id, data, config_version FROM profiles ORDER BY rowid ASC`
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
