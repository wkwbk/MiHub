package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/wkwbk/MiHub/internal/db"
)

const (
	SettingsKeyMain          = "main"
	SettingsKeyAuth          = "auth"
	SettingsKeyPanelTLS      = "panel_tls"
	SettingsKeyRuleTemplates = "rule_templates"
	SettingsKeyClients       = "clients"
	SettingsKeyPublicCores   = "public_cores"
	SettingsKeyPublicLinks   = "public_links"
)

// SettingsRepo manages JSON blobs stored in the settings table.
type SettingsRepo struct {
	db *db.DB

	snapMu     sync.RWMutex
	mainSnap   map[string]any // read-only snapshot; nil when invalidated
	mainSnapOK bool
	snapGen    atomic.Uint64
}

func NewSettingsRepo(database *db.DB) *SettingsRepo {
	return &SettingsRepo{db: database}
}

// InvalidateSnapshot drops the cached read-only main settings snapshot and bumps the monotonic generation.
func (r *SettingsRepo) InvalidateSnapshot() {
	if r == nil {
		return
	}
	r.snapMu.Lock()
	r.mainSnap = nil
	r.mainSnapOK = false
	r.snapMu.Unlock()
	r.snapGen.Add(1)
}

// GetMainSnapshot returns a cached, strictly read-only snapshot of SettingsKeyMain and its generation.
// Callers MUST NOT mutate the returned map; clone it before modifying.
func (r *SettingsRepo) GetMainSnapshot(ctx context.Context) (map[string]any, uint64, error) {
	if r == nil {
		return map[string]any{}, 0, nil
	}
	r.snapMu.RLock()
	if r.mainSnapOK {
		snap := r.mainSnap
		gen := r.snapGen.Load()
		r.snapMu.RUnlock()
		return snap, gen, nil
	}
	r.snapMu.RUnlock()

	genBefore := r.snapGen.Load()
	m, _, err := r.GetMap(ctx, SettingsKeyMain)
	if err != nil {
		return nil, r.snapGen.Load(), err
	}
	if m == nil {
		m = map[string]any{}
	}

	r.snapMu.Lock()
	if r.snapGen.Load() == genBefore {
		r.mainSnap = m
		r.mainSnapOK = true
		gen := r.snapGen.Load()
		r.snapMu.Unlock()
		return m, gen, nil
	}
	if r.mainSnapOK {
		snap := r.mainSnap
		gen := r.snapGen.Load()
		r.snapMu.Unlock()
		return snap, gen, nil
	}
	gen := r.snapGen.Load()
	r.snapMu.Unlock()
	return m, gen, nil
}

// GetRaw fetches the raw JSON string for key. Returns ("", false, nil) if not found.
func (r *SettingsRepo) GetRaw(ctx context.Context, key string) (string, bool, error) {
	var raw string
	err := r.db.Reader.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("settings get %q: %w", key, err)
	}
	return raw, true, nil
}

// GetJSON decodes the settings JSON value into dst. Returns (false, nil) if key does not exist.
func (r *SettingsRepo) GetJSON(ctx context.Context, key string, dst any) (bool, error) {
	raw, ok, err := r.GetRaw(ctx, key)
	if err != nil || !ok {
		return ok, err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return true, fmt.Errorf("settings unmarshal %q: %w", key, err)
	}
	return true, nil
}

// GetMapWithVersion returns a decoded JSON object for key along with its optimistic-concurrency config_version.
// When key is absent, returns an empty map with version 1 and ok=false.
func (r *SettingsRepo) GetMapWithVersion(ctx context.Context, key string) (map[string]any, int64, bool, error) {
	var raw string
	var ver int64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT value, COALESCE(config_version, 1) FROM settings WHERE key = ?`,
		key,
	).Scan(&raw, &ver)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]any{}, 1, false, nil
	}
	if err != nil {
		return nil, 0, false, fmt.Errorf("settings get %q: %w", key, err)
	}
	out := make(map[string]any)
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, ver, true, fmt.Errorf("settings unmarshal map %q: %w", key, err)
	}
	if out == nil {
		out = map[string]any{}
	}
	if ver < 1 {
		ver = 1
	}
	return out, ver, true, nil
}

// GetMap returns a decoded JSON object for key, or an empty map when absent.
func (r *SettingsRepo) GetMap(ctx context.Context, key string) (map[string]any, bool, error) {
	out, _, ok, err := r.GetMapWithVersion(ctx, key)
	return out, ok, err
}

// PutJSON serializes val as JSON and upserts it into settings.
func (r *SettingsRepo) PutJSON(ctx context.Context, key string, val any) error {
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutJSONInTx(txCtx, tx, key, val)
	})
	if err == nil && key == SettingsKeyMain {
		r.InvalidateSnapshot()
	}
	return err
}

// SettingsBatchEntry represents one key-value pair written together in a single transaction.
type SettingsBatchEntry struct {
	Key string
	Val any
}

// PutJSONBatch serializes and upserts multiple settings entries atomically in a single transaction.
func (r *SettingsRepo) PutJSONBatch(ctx context.Context, entries []SettingsBatchEntry) error {
	if len(entries) == 0 {
		return nil
	}
	touchedMain := false
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, entry := range entries {
			if entry.Key == SettingsKeyMain {
				touchedMain = true
			}
			if err := r.PutJSONInTx(txCtx, tx, entry.Key, entry.Val); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && touchedMain {
		r.InvalidateSnapshot()
	}
	return err
}

// PutJSONInTx serializes val as JSON and upserts it into settings within an existing transaction.
func (r *SettingsRepo) PutJSONInTx(txCtx context.Context, tx *sql.Tx, key string, val any) error {
	encoded, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("settings marshal %q: %w", key, err)
	}
	return r.PutRawJSONInTx(txCtx, tx, key, encoded)
}

// PutRawJSONInTx upserts pre-encoded JSON bytes into settings within an existing transaction.
func (r *SettingsRepo) PutRawJSONInTx(txCtx context.Context, tx *sql.Tx, key string, rawJSON json.RawMessage) error {
	_, execErr := tx.ExecContext(
		txCtx,
		`INSERT INTO settings (key, value, config_version, created_at, updated_at)
		 VALUES (?, ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET
		   value = excluded.value,
		   config_version = COALESCE(settings.config_version, 1) + 1,
		   updated_at = CURRENT_TIMESTAMP`,
		key,
		string(rawJSON),
	)
	return execErr
}

// CompareAndSwapJSON atomically updates settings[key] only if COALESCE(config_version, 1) == expectedVersion.
// Returns updated=true and the new version on success, or updated=false and the current version on version conflict.
func (r *SettingsRepo) CompareAndSwapJSON(ctx context.Context, key string, expectedVersion int64, val any) (bool, int64, error) {
	encoded, err := json.Marshal(val)
	if err != nil {
		return false, 0, fmt.Errorf("settings marshal %q: %w", key, err)
	}
	var updated bool
	var currentVer int64
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var cur int64
		scanErr := tx.QueryRowContext(
			txCtx,
			`SELECT COALESCE(config_version, 1) FROM settings WHERE key = ?`,
			key,
		).Scan(&cur)
		if errors.Is(scanErr, sql.ErrNoRows) {
			if expectedVersion != 1 {
				currentVer = 1
				updated = false
				return nil
			}
			if _, insErr := tx.ExecContext(
				txCtx,
				`INSERT INTO settings (key, value, config_version, created_at, updated_at)
				 VALUES (?, ?, 2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
				key,
				string(encoded),
			); insErr != nil {
				return insErr
			}
			currentVer = 2
			updated = true
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("settings cas read %q: %w", key, scanErr)
		}
		if cur != expectedVersion {
			currentVer = cur
			updated = false
			return nil
		}
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE settings
			 SET value = ?, config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE key = ? AND COALESCE(config_version, 1) = ?`,
			string(encoded),
			key,
			expectedVersion,
		)
		if execErr != nil {
			return execErr
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			currentVer = cur
			updated = false
			return nil
		}
		currentVer = cur + 1
		updated = true
		return nil
	})
	if err == nil && updated && key == SettingsKeyMain {
		r.InvalidateSnapshot()
	}
	return updated, currentVer, err
}

// UpdateMapAtomicWithVersion atomically reads, transforms, and writes a JSON map settings key
// inside a single transaction, returning the resulting config_version.
func (r *SettingsRepo) UpdateMapAtomicWithVersion(ctx context.Context, key string, fn func(cur map[string]any) (save bool, err error)) (int64, error) {
	var resultVer int64
	if err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var raw string
		var curVer int64 = 1
		err := tx.QueryRowContext(txCtx, `SELECT value, COALESCE(config_version, 1) FROM settings WHERE key = ?`, key).Scan(&raw, &curVer)
		cur := make(map[string]any)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("settings atomic read %q: %w", key, err)
		}
		if curVer < 1 {
			curVer = 1
		}
		if err == nil && raw != "" {
			if unmErr := json.Unmarshal([]byte(raw), &cur); unmErr != nil {
				return fmt.Errorf("settings atomic unmarshal %q: %w", key, unmErr)
			}
			if cur == nil {
				cur = make(map[string]any)
			}
		}
		save, fnErr := fn(cur)
		if fnErr != nil {
			return fnErr
		}
		if !save {
			resultVer = curVer
			return nil
		}
		encoded, marshalErr := json.Marshal(cur)
		if marshalErr != nil {
			return fmt.Errorf("settings marshal %q: %w", key, marshalErr)
		}
		var newVer int64
		if scanErr := tx.QueryRowContext(
			txCtx,
			`INSERT INTO settings (key, value, config_version, created_at, updated_at)
			 VALUES (?, ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			   value = excluded.value,
			   config_version = COALESCE(settings.config_version, 1) + 1,
			   updated_at = CURRENT_TIMESTAMP
			 RETURNING config_version`,
			key,
			string(encoded),
		).Scan(&newVer); scanErr != nil {
			return scanErr
		}
		if newVer < 1 {
			newVer = 1
		}
		resultVer = newVer
		return nil
	}); err != nil {
		return 0, err
	}
	if key == SettingsKeyMain {
		r.InvalidateSnapshot()
	}
	return resultVer, nil
}

// UpdateMapAtomic atomically reads, transforms, and writes a JSON map settings key inside a single transaction.
func (r *SettingsRepo) UpdateMapAtomic(ctx context.Context, key string, fn func(cur map[string]any) (save bool, err error)) error {
	_, err := r.UpdateMapAtomicWithVersion(ctx, key, fn)
	return err
}

// ResetAllWithMain atomically clears resettable settings rows and seeds the default main settings object in one transaction.
func (r *SettingsRepo) ResetAllWithMain(ctx context.Context, defaultMain map[string]any) error {
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := r.resetAllInTx(txCtx, tx); err != nil {
			return err
		}
		return r.PutJSONInTx(txCtx, tx, SettingsKeyMain, defaultMain)
	})
	if err == nil {
		r.InvalidateSnapshot()
	}
	return err
}

func (r *SettingsRepo) resetAllInTx(txCtx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(
		txCtx,
		`DELETE FROM settings WHERE key NOT IN (?, ?)`,
		SettingsKeyAuth,
		SettingsKeyPanelTLS,
	)
	return err
}

// ListAllRaw returns all persisted key->JSON rows from the settings table ordered by key.
func (r *SettingsRepo) ListAllRaw(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := r.db.Reader.QueryContext(ctx, `SELECT key, value FROM settings ORDER BY key ASC`)
	if err != nil {
		return nil, fmt.Errorf("settings list all: %w", err)
	}
	defer rows.Close()

	out := make(map[string]json.RawMessage)
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, fmt.Errorf("settings list all scan: %w", err)
		}
		if json.Valid([]byte(raw)) {
			out[key] = json.RawMessage(raw)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("settings list all rows: %w", err)
	}
	return out, nil
}
