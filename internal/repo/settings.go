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
	"github.com/wkwbk/MiHub/internal/secrets"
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

var (
	mainSecretPaths = [][]string{
		{"myToken"},
		{"cronSecret"},
		{"botToken"},
		{"webdavBackup", "password"},
		{"webdavBackup", "encryptionPassword"},
		{"r2Backup", "accessKeyId"},
		{"r2Backup", "secretAccessKey"},
		{"r2Backup", "encryptionPassword"},
		{"notifications", "telegram", "botToken"},
		{"notifications", "webhook", "secret"},
		{"telegramPushConfig", "botToken"},
		{"telegramPushConfig", "webhookSecret"},
		{"shortLink", "apiToken"},
		{"github", "token"},
		{"turnstile", "secretKey"},
		{"twoFactor", "secret"},
		{"twoFactor", "pendingSecret"},
	}
	authSecretPaths = [][]string{
		{"cookieSecret"},
		{"workerToken"},
	}
)

// SettingsRepo manages JSON blobs stored in the settings table.
type SettingsRepo struct {
	db      *db.DB
	keyring *secrets.Keyring

	snapMu     sync.RWMutex
	mainSnap   map[string]any // read-only snapshot; nil when invalidated
	mainSnapOK bool
	snapGen    atomic.Uint64
}

func NewSettingsRepo(database *db.DB) *SettingsRepo {
	return &SettingsRepo{db: database}
}

// SetKeyring configures envelope encryption for secret fields inside settings[main] and settings[auth].
func (r *SettingsRepo) SetKeyring(k *secrets.Keyring) {
	if r == nil {
		return
	}
	r.keyring = k
	r.InvalidateSnapshot()
}

func settingsSecretPathsForKey(key string) [][]string {
	switch key {
	case SettingsKeyMain:
		return mainSecretPaths
	case SettingsKeyAuth:
		return authSecretPaths
	default:
		return nil
	}
}

func (r *SettingsRepo) encryptSettingsRawJSON(key string, rawJSON []byte) ([]byte, error) {
	if r == nil || r.keyring == nil {
		return rawJSON, nil
	}
	paths := settingsSecretPathsForKey(key)
	if len(paths) == 0 {
		return rawJSON, nil
	}
	var m map[string]any
	if err := json.Unmarshal(rawJSON, &m); err != nil || m == nil {
		return rawJSON, nil
	}
	encMap, changed, err := r.keyring.EncryptMapPaths(m, paths)
	if err != nil {
		return nil, fmt.Errorf("encrypt settings %q: %w", key, err)
	}
	if !changed {
		return rawJSON, nil
	}
	out, err := json.Marshal(encMap)
	if err != nil {
		return nil, fmt.Errorf("marshal encrypted settings %q: %w", key, err)
	}
	return out, nil
}

func (r *SettingsRepo) decryptSettingsRawJSON(key string, rawJSON []byte) ([]byte, error) {
	if r == nil || r.keyring == nil {
		return rawJSON, nil
	}
	paths := settingsSecretPathsForKey(key)
	if len(paths) == 0 {
		return rawJSON, nil
	}
	var m map[string]any
	if err := json.Unmarshal(rawJSON, &m); err != nil || m == nil {
		return rawJSON, nil
	}
	decMap, err := r.keyring.DecryptMapPaths(m, paths)
	if err != nil {
		return nil, fmt.Errorf("decrypt settings %q: %w", key, err)
	}
	out, err := json.Marshal(decMap)
	if err != nil {
		return nil, fmt.Errorf("marshal decrypted settings %q: %w", key, err)
	}
	return out, nil
}

// MigratePlaintextSecrets encrypts any legacy plaintext credentials in settings[main] and settings[auth]
// in place without incrementing config_version.
func (r *SettingsRepo) MigratePlaintextSecrets(ctx context.Context) error {
	if r == nil || r.keyring == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, key := range []string{SettingsKeyMain, SettingsKeyAuth} {
			var raw string
			err := tx.QueryRowContext(txCtx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("migrate settings read %q: %w", key, err)
			}
			var m map[string]any
			if unmErr := json.Unmarshal([]byte(raw), &m); unmErr != nil || m == nil {
				continue
			}
			encMap, changed, encErr := r.keyring.EncryptMapPaths(m, settingsSecretPathsForKey(key))
			if encErr != nil {
				return fmt.Errorf("migrate settings encrypt %q: %w", key, encErr)
			}
			if !changed {
				continue
			}
			encoded, marshalErr := json.Marshal(encMap)
			if marshalErr != nil {
				return fmt.Errorf("migrate settings marshal %q: %w", key, marshalErr)
			}
			if _, updErr := tx.ExecContext(txCtx, `UPDATE settings SET value = ? WHERE key = ?`, string(encoded), key); updErr != nil {
				return fmt.Errorf("migrate settings update %q: %w", key, updErr)
			}
		}
		return nil
	})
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
	dec, decErr := r.decryptSettingsRawJSON(key, []byte(raw))
	if decErr != nil {
		return "", true, decErr
	}
	return string(dec), true, nil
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
	dec, decErr := r.decryptSettingsRawJSON(key, []byte(raw))
	if decErr != nil {
		return nil, ver, true, decErr
	}
	out := make(map[string]any)
	if err := json.Unmarshal(dec, &out); err != nil {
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
	enc, encErr := r.encryptSettingsRawJSON(key, rawJSON)
	if encErr != nil {
		return encErr
	}
	_, execErr := tx.ExecContext(
		txCtx,
		`INSERT INTO settings (key, value, config_version, created_at, updated_at)
		 VALUES (?, ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET
		   value = excluded.value,
		   config_version = COALESCE(settings.config_version, 1) + 1,
		   updated_at = CURRENT_TIMESTAMP`,
		key,
		string(enc),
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
	encoded, err = r.encryptSettingsRawJSON(key, encoded)
	if err != nil {
		return false, 0, err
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
			dec, decErr := r.decryptSettingsRawJSON(key, []byte(raw))
			if decErr != nil {
				return decErr
			}
			if unmErr := json.Unmarshal(dec, &cur); unmErr != nil {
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
		encoded, encErr := r.encryptSettingsRawJSON(key, encoded)
		if encErr != nil {
			return encErr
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
			dec, decErr := r.decryptSettingsRawJSON(key, []byte(raw))
			if decErr != nil {
				return nil, decErr
			}
			out[key] = json.RawMessage(dec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("settings list all rows: %w", err)
	}
	return out, nil
}
