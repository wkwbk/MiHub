package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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
}

func NewSettingsRepo(database *db.DB) *SettingsRepo {
	return &SettingsRepo{db: database}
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

// GetMap returns a decoded JSON object for key, or an empty map when absent.
func (r *SettingsRepo) GetMap(ctx context.Context, key string) (map[string]any, bool, error) {
	raw, ok, err := r.GetRaw(ctx, key)
	if err != nil || !ok {
		return map[string]any{}, ok, err
	}
	out := make(map[string]any)
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, true, fmt.Errorf("settings unmarshal map %q: %w", key, err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, true, nil
}

// PutJSON serializes val as JSON and upserts it into settings.
func (r *SettingsRepo) PutJSON(ctx context.Context, key string, val any) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutJSONInTx(txCtx, tx, key, val)
	})
}

// PutJSONInTx serializes val as JSON and upserts it into settings within an existing transaction.
func (r *SettingsRepo) PutJSONInTx(txCtx context.Context, tx *sql.Tx, key string, val any) error {
	encoded, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("settings marshal %q: %w", key, err)
	}
	_, execErr := tx.ExecContext(
		txCtx,
		`INSERT INTO settings (key, value, created_at, updated_at)
		 VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		key,
		string(encoded),
	)
	return execErr
}

// UpdateMapAtomic atomically reads, transforms, and writes a JSON map settings key inside a single transaction.
func (r *SettingsRepo) UpdateMapAtomic(ctx context.Context, key string, fn func(cur map[string]any) (save bool, err error)) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(txCtx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
		cur := make(map[string]any)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("settings atomic read %q: %w", key, err)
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
			return nil
		}
		return r.PutJSONInTx(txCtx, tx, key, cur)
	})
}

// ResetAll deletes all non-auth, non-panel-TLS rows in the settings table while preserving persisted credentials and HTTPS bindings.
func (r *SettingsRepo) ResetAll(ctx context.Context) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(
			txCtx,
			`DELETE FROM settings WHERE key NOT IN (?, ?)`,
			SettingsKeyAuth,
			SettingsKeyPanelTLS,
		)
		return err
	})
}
