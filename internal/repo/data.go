package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/db"
)

// DataRepo provides read/write helpers for subscriptions, nodes, and profiles.
type DataRepo struct {
	db *db.DB
}

func NewDataRepo(database *db.DB) *DataRepo {
	return &DataRepo{db: database}
}

// DB exposes the underlying SQLite handle for transactional maintenance hooks.
func (r *DataRepo) DB() *db.DB {
	if r == nil {
		return nil
	}
	return r.db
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
