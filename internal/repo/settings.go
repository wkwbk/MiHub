package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wkwbk/MiSub-Go/internal/db"
)

const (
	SettingsKeyMain          = "main"
	SettingsKeyAuth          = "auth"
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
	encoded, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("settings marshal %q: %w", key, err)
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`INSERT INTO settings (key, value, created_at, updated_at)
			 VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
			key,
			string(encoded),
		)
		return execErr
	})
}

// Delete removes a settings entry by key.
func (r *SettingsRepo) Delete(ctx context.Context, key string) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM settings WHERE key = ?`, key)
		return err
	})
}

// ResetAll deletes all rows in the settings table (matching D1 repos.settings.resetAll).
func (r *SettingsRepo) ResetAll(ctx context.Context) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM settings`)
		return err
	})
}
