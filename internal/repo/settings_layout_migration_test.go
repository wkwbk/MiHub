package repo_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/secrets"
)

func TestMigrateLegacySettingsLayoutPreservesEncryptedSecretsAndVersion(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)

	rawKey, err := secrets.DeriveKey32("layout-migration-test-key")
	if err != nil {
		t.Fatalf("DeriveKey32: %v", err)
	}
	ring, err := secrets.NewKeyring(rawKey)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	settingsRepo.SetKeyring(ring)

	// Seed a legacy settings[main] row containing encrypted twoFactor secret, encrypted root botToken,
	// legacy myToken/tokenAutoRotate, and runtime backup status fields, at config_version = 7.
	enc2FASecret, err := ring.EncryptString("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("EncryptString 2fa: %v", err)
	}
	encBotToken, err := ring.EncryptString("123456:legacy-root-bot-token")
	if err != nil {
		t.Fatalf("EncryptString botToken: %v", err)
	}
	legacyMain := map[string]any{
		"fileName":        "MiHubLegacy",
		"myToken":         "old-sub-token",
		"tokenAutoRotate": map[string]any{"enabled": true},
		"botToken":        encBotToken,
		"twoFactor": map[string]any{
			"enabled":            true,
			"secret":             enc2FASecret,
			"recoveryCodeHashes": []string{"hash-a"},
		},
		"webdavBackup": map[string]any{
			"enabled":           true,
			"endpoint":          "https://dav.example.com",
			"lastCheckedAt":     "2026-10-01T00:00:00Z",
			"lastBackupAt":      "2026-10-02T00:00:00Z",
			"lastBackupStatus":  "success",
			"lastBackupMessage": "uploaded",
			"lastBackupFile":    "/MiHub/bak.json",
		},
		"r2Backup": map[string]any{
			"enabled":      true,
			"bucket":       "bkt",
			"lastBackupAt": "2026-10-03T00:00:00Z",
		},
	}
	rawLegacyMain, _ := json.Marshal(legacyMain)
	if _, err := database.Writer.ExecContext(
		ctx,
		`INSERT INTO settings (key, value, config_version, created_at, updated_at) VALUES (?, ?, 7, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		repo.SettingsKeyMain,
		string(rawLegacyMain),
	); err != nil {
		t.Fatalf("insert legacy main: %v", err)
	}
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyAuth, map[string]any{
		"cookieSecret": "cookie-sec",
		"workerToken":  "worker-tok",
	}); err != nil {
		t.Fatalf("seed auth: %v", err)
	}
	if err := cacheRepo.PutJSON(ctx, "mihub_webdav_backup_last_checked", "2026-11-05T00:00:00Z", nil); err != nil {
		t.Fatalf("seed legacy cache key: %v", err)
	}

	// Run one-time startup migration.
	if err := settingsRepo.MigrateLegacySettingsLayout(ctx); err != nil {
		t.Fatalf("MigrateLegacySettingsLayout: %v", err)
	}

	// 1. settings[main] config_version must remain 7, legacy keys removed, botToken migrated to notifications.telegram.botToken.
	mainAfter, mainVer, ok, err := settingsRepo.GetMapWithVersion(ctx, repo.SettingsKeyMain)
	if err != nil || !ok {
		t.Fatalf("GetMapWithVersion(main): ok=%v err=%v", ok, err)
	}
	if mainVer != 7 {
		t.Fatalf("expected config_version preserved at 7, got %d", mainVer)
	}
	for _, removed := range []string{"twoFactor", "botToken", "myToken", "tokenAutoRotate"} {
		if _, exists := mainAfter[removed]; exists {
			t.Fatalf("expected %q removed from settings[main], got %+v", removed, mainAfter[removed])
		}
	}
	notif, _ := mainAfter["notifications"].(map[string]any)
	tg, _ := notif["telegram"].(map[string]any)
	if tg == nil || tg["botToken"] != "123456:legacy-root-bot-token" {
		t.Fatalf("expected root botToken migrated into notifications.telegram.botToken, got %+v", notif)
	}
	wdAfter, _ := mainAfter["webdavBackup"].(map[string]any)
	for _, f := range repo.BackupRuntimeStatusFields {
		if _, exists := wdAfter[f]; exists {
			t.Fatalf("expected runtime backup field %q removed from settings[main].webdavBackup", f)
		}
	}

	// 2. settings[auth] received decrypted+re-encrypted twoFactor while preserving cookieSecret/workerToken.
	authAfter, okAuth, err := settingsRepo.GetMap(ctx, repo.SettingsKeyAuth)
	if err != nil || !okAuth {
		t.Fatalf("GetMap(auth): ok=%v err=%v", okAuth, err)
	}
	tfAfter, _ := authAfter["twoFactor"].(map[string]any)
	if tfAfter == nil || tfAfter["enabled"] != true || tfAfter["secret"] != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("expected twoFactor migrated to settings[auth], got %+v", authAfter)
	}
	if authAfter["cookieSecret"] != "cookie-sec" || authAfter["workerToken"] != "worker-tok" {
		t.Fatalf("expected existing auth fields preserved, got %+v", authAfter)
	}
	var rawAuthDB string
	if err := database.Reader.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, repo.SettingsKeyAuth).Scan(&rawAuthDB); err != nil {
		t.Fatalf("read raw auth row: %v", err)
	}
	if strings.Contains(rawAuthDB, "JBSWY3DPEHPK3PXP") {
		t.Fatalf("expected twoFactor.secret encrypted at rest in settings[auth], got raw %s", rawAuthDB)
	}

	// 3. settings[backup_status] received backup runtime fields (with newer cache lastCheckedAt) and legacy cache key purged.
	stAfter, okSt, err := settingsRepo.GetMap(ctx, repo.SettingsKeyBackupStatus)
	if err != nil || !okSt {
		t.Fatalf("GetMap(backup_status): ok=%v err=%v", okSt, err)
	}
	wdSt, _ := stAfter["webdavBackup"].(map[string]any)
	r2St, _ := stAfter["r2Backup"].(map[string]any)
	if wdSt == nil || wdSt["lastCheckedAt"] != "2026-11-05T00:00:00Z" || wdSt["lastBackupFile"] != "/MiHub/bak.json" || wdSt["lastBackupStatus"] != "success" {
		t.Fatalf("unexpected migrated webdavBackup status: %+v", wdSt)
	}
	if r2St == nil || r2St["lastBackupAt"] != "2026-10-03T00:00:00Z" {
		t.Fatalf("unexpected migrated r2Backup status: %+v", r2St)
	}
	if found, _ := cacheRepo.GetJSON(ctx, "mihub_webdav_backup_last_checked", nil); found {
		t.Fatal("expected legacy cache key mihub_webdav_backup_last_checked deleted after migration")
	}

	// 4. Re-running MigrateLegacySettingsLayout is a clean no-op.
	if err := settingsRepo.MigrateLegacySettingsLayout(ctx); err != nil {
		t.Fatalf("second MigrateLegacySettingsLayout: %v", err)
	}
	_, mainVer2, _, _ := settingsRepo.GetMapWithVersion(ctx, repo.SettingsKeyMain)
	if mainVer2 != 7 {
		t.Fatalf("expected idempotent migration to keep config_version=7, got %d", mainVer2)
	}
}
