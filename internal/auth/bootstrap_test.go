package auth_test

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestGenerateRandomSecretsUnambiguousAndStrong(t *testing.T) {
	pw, err := auth.GenerateRandomPassword(16)
	if err != nil {
		t.Fatalf("GenerateRandomPassword: %v", err)
	}
	if len(pw) != 16 {
		t.Fatalf("expected 16-char password, got %d (%q)", len(pw), pw)
	}
	if strings.ContainsAny(pw, "0Oo1Il") {
		t.Fatalf("password %q contains ambiguous characters", pw)
	}
	hasUpper := regexp.MustCompile(`[A-Z]`).MatchString(pw)
	hasLower := regexp.MustCompile(`[a-z]`).MatchString(pw)
	hasDigit := regexp.MustCompile(`[0-9]`).MatchString(pw)
	if !hasUpper || !hasLower || !hasDigit {
		t.Fatalf("password %q missing character classes", pw)
	}

	panelPath, err := auth.GenerateRandomPanelPath()
	if err != nil {
		t.Fatalf("GenerateRandomPanelPath: %v", err)
	}
	if !regexp.MustCompile(`^/m-[a-z2-9]{8}$`).MatchString(panelPath) {
		t.Fatalf("unexpected random panel path %q", panelPath)
	}

	subTok, err := auth.GenerateRandomSubToken(16)
	if err != nil {
		t.Fatalf("GenerateRandomSubToken: %v", err)
	}
	if !regexp.MustCompile(`^[a-z2-9]{16}$`).MatchString(subTok) {
		t.Fatalf("unexpected sub token %q", subTok)
	}

	hexTok, err := auth.GenerateRandomHex(32)
	if err != nil {
		t.Fatalf("GenerateRandomHex: %v", err)
	}
	if len(hexTok) != 64 {
		t.Fatalf("expected 64-char hex, got %d", len(hexTok))
	}
}

func TestInitDatabaseIdempotencyAndForce(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	res1, err := auth.InitDatabase(ctx, database, dir, false)
	if err != nil {
		t.Fatalf("InitDatabase 1: %v", err)
	}
	if res1.AlreadyInitialized {
		t.Fatalf("expected first init to report AlreadyInitialized=false")
	}
	if len(res1.AdminPassword) != 16 || len(res1.SubToken) != 16 || len(res1.WorkerToken) != 64 {
		t.Fatalf("unexpected init result lengths: %+v", res1)
	}
	if !strings.HasPrefix(res1.PanelPath, "/m-") || res1.LoginPath != res1.PanelPath+"/login" {
		t.Fatalf("expected stealth panel path /m-* and /m-*/login, got panel=%q login=%q", res1.PanelPath, res1.LoginPath)
	}

	settingsRepo := repo.NewSettingsRepo(database)
	authSvc := auth.NewService(auth.ServiceOptions{SettingsRepo: settingsRepo})
	ok, err := authSvc.VerifyAdminPassword(ctx, res1.AdminPassword)
	if err != nil || !ok {
		t.Fatalf("expected generated password to verify against stored Argon2id hash: ok=%v err=%v", ok, err)
	}
	stored1, err := authSvc.GetStoredAuth(ctx)
	if err != nil {
		t.Fatalf("GetStoredAuth: %v", err)
	}
	if len(stored1.CookieSecret) != 64 || stored1.WorkerToken != res1.WorkerToken || !strings.HasPrefix(stored1.PasswordHash, "$argon2id$") {
		t.Fatalf("unexpected stored auth config: %+v", stored1)
	}
	main1, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap main: %v", err)
	}
	if main1["panelBasePath"] != res1.PanelPath || main1["myToken"] != res1.SubToken {
		t.Fatalf("unexpected stored main settings: %+v", main1)
	}
	if _, hasLegacy := main1["customLoginPath"]; hasLegacy {
		t.Fatalf("expected customLoginPath not written by InitDatabase: %+v", main1)
	}

	// Second init without --force must NOT overwrite anything.
	res2, err := auth.InitDatabase(ctx, database, dir, false)
	if err != nil {
		t.Fatalf("InitDatabase 2: %v", err)
	}
	if !res2.AlreadyInitialized || res2.AdminPassword != "" || res2.PanelPath != res1.PanelPath || res2.LoginPath != res1.LoginPath {
		t.Fatalf("expected idempotent init skip, got %+v", res2)
	}
	stored2, _ := authSvc.GetStoredAuth(ctx)
	if stored2 != stored1 {
		t.Fatalf("expected stored auth unchanged on repeat init: %+v != %+v", stored2, stored1)
	}

	// Preserve existing non-default myToken on --force.
	main1["myToken"] = "custom-user-sub-token"
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, main1); err != nil {
		t.Fatalf("PutJSON main: %v", err)
	}
	resForce, err := auth.InitDatabase(ctx, database, dir, true)
	if err != nil {
		t.Fatalf("InitDatabase force: %v", err)
	}
	if resForce.AlreadyInitialized || resForce.AdminPassword == res1.AdminPassword || resForce.WorkerToken == res1.WorkerToken {
		t.Fatalf("expected force init to rotate credentials, got %+v", resForce)
	}
	if resForce.SubToken != "custom-user-sub-token" {
		t.Fatalf("expected custom myToken preserved on force init, got %q", resForce.SubToken)
	}
}

func TestResetPasswordPathDisable2FAAndReadInfo(t *testing.T) {
	ctx := context.Background()
	emptyDir := t.TempDir()

	// ReadInstanceInfo on uninitialized directory must not create mihub.db.
	emptyInfo, err := auth.ReadInstanceInfo(ctx, emptyDir)
	if err != nil {
		t.Fatalf("ReadInstanceInfo empty: %v", err)
	}
	if emptyInfo.DBExists || emptyInfo.HasPassword || emptyInfo.TwoFactorEnabled || emptyInfo.PanelPath != "/panel" || emptyInfo.LoginPath != "/panel/login" {
		t.Fatalf("unexpected empty instance info: %+v", emptyInfo)
	}
	if _, statErr := os.Stat(db.ResolvePath(emptyDir)); !os.IsNotExist(statErr) {
		t.Fatalf("expected ReadInstanceInfo not to create DB file, statErr=%v", statErr)
	}

	dir := t.TempDir()
	database, err := db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	res, err := auth.InitDatabase(ctx, database, dir, false)
	if err != nil {
		t.Fatalf("InitDatabase: %v", err)
	}

	settingsRepo := repo.NewSettingsRepo(database)
	authSvc := auth.NewService(auth.ServiceOptions{SettingsRepo: settingsRepo})
	beforeAuth, _ := authSvc.GetStoredAuth(ctx)

	// ResetPassword validation & CookieSecret rotation (WorkerToken preserved).
	if err := auth.ResetPassword(ctx, database, "short"); err == nil {
		t.Fatal("expected ResetPassword to reject <8 char password")
	}
	if err := auth.ResetPassword(ctx, database, "new-strong-password-99"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	afterAuth, _ := authSvc.GetStoredAuth(ctx)
	if afterAuth.CookieSecret == beforeAuth.CookieSecret {
		t.Fatal("expected ResetPassword to rotate CookieSecret")
	}
	if afterAuth.WorkerToken != beforeAuth.WorkerToken {
		t.Fatal("expected ResetPassword to preserve WorkerToken")
	}
	if ok, _ := authSvc.VerifyAdminPassword(ctx, res.AdminPassword); ok {
		t.Fatal("expected old password rejected after reset")
	}
	if ok, _ := authSvc.VerifyAdminPassword(ctx, "new-strong-password-99"); !ok {
		t.Fatal("expected new password accepted after reset")
	}

	// ResetPanelPath validation, collision check, default /panel reset & random generation.
	for _, badPath := range []string{"no-slash", "/login", "/api/test", "/dashboard", "/panel/sub", "/_desktop/bootstrap", "/bad?x=1", "/"} {
		if _, err := auth.ResetPanelPath(ctx, database, badPath); err == nil {
			t.Fatalf("expected ResetPanelPath(%q) to fail", badPath)
		}
	}
	// Collision with profileToken fails.
	mainColl, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	mainColl["profileToken"] = "mysub"
	_ = settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, mainColl)
	if _, err := auth.ResetPanelPath(ctx, database, "/mysub"); err == nil {
		t.Fatal("expected ResetPanelPath(/mysub) to fail when profileToken=mysub")
	}

	// Reset to built-in default /panel persists "" in DB.
	defReset, err := auth.ResetPanelPath(ctx, database, "/panel")
	if err != nil || defReset != "/panel" {
		t.Fatalf("ResetPanelPath(/panel): %q err=%v", defReset, err)
	}
	mainAfterDef, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if mainAfterDef["panelBasePath"] != "" {
		t.Fatalf("expected panelBasePath='' in DB when reset to /panel, got %#v", mainAfterDef["panelBasePath"])
	}

	explicit, err := auth.ResetPanelPath(ctx, database, "/gate-alpha/")
	if err != nil || explicit != "/gate-alpha" {
		t.Fatalf("ResetPanelPath explicit: %q err=%v", explicit, err)
	}
	generated, err := auth.ResetPanelPath(ctx, database, "")
	if err != nil || !strings.HasPrefix(generated, "/m-") {
		t.Fatalf("ResetPanelPath random: %q err=%v", generated, err)
	}

	// DisableTwoFactor clears enabled flag & secret.
	mainMap, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	mainMap["twoFactor"] = map[string]any{
		"enabled":            true,
		"secret":             "JBSWY3DPEHPK3PXP",
		"pendingSecret":      "JBSWY3DPEHPK3PXP",
		"recoveryCodeHashes": []string{"hash1"},
	}
	_ = settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, mainMap)

	infoBefore, err := auth.ReadInstanceInfo(ctx, dir)
	if err != nil || !infoBefore.DBExists || !infoBefore.HasPassword || !infoBefore.TwoFactorEnabled || infoBefore.PanelPath != generated || infoBefore.LoginPath != generated+"/login" {
		t.Fatalf("unexpected infoBefore: %+v err=%v", infoBefore, err)
	}

	if err := auth.DisableTwoFactor(ctx, database); err != nil {
		t.Fatalf("DisableTwoFactor: %v", err)
	}
	infoAfter, err := auth.ReadInstanceInfo(ctx, dir)
	if err != nil || infoAfter.TwoFactorEnabled {
		t.Fatalf("expected TwoFactorEnabled=false after disable, got %+v err=%v", infoAfter, err)
	}
	mainAfter, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	tfAfter := auth.ExtractTwoFactorConfig(mainAfter)
	if tfAfter.Enabled || tfAfter.Secret != "" || tfAfter.PendingSecret != "" || len(tfAfter.RecoveryCodeHashes) != 0 {
		t.Fatalf("expected 2FA config completely cleared, got %+v", tfAfter)
	}
}

func TestEnsureWorkerTokenPersistence(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestAuthService(t, auth.ServiceOptions{})

	tok1, err := svc.EnsureWorkerToken(ctx)
	if err != nil || len(tok1) != 64 {
		t.Fatalf("EnsureWorkerToken 1: %q err=%v", tok1, err)
	}
	tok2, err := svc.EnsureWorkerToken(ctx)
	if err != nil || tok2 != tok1 {
		t.Fatalf("expected persisted worker token stable: %q != %q", tok1, tok2)
	}
}

func TestMigrateLegacyPanelBasePath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()
	settingsRepo := repo.NewSettingsRepo(database)

	// 1. Custom gate migrates cleanly & removes customLoginPath idempotently.
	_ = settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"customLoginPath": "/secret-ops/",
		"fileName":        "KeepMe",
	})
	if err := auth.MigrateLegacyPanelBasePath(ctx, settingsRepo); err != nil {
		t.Fatalf("MigrateLegacyPanelBasePath 1: %v", err)
	}
	m1, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if m1["panelBasePath"] != "/secret-ops" || m1["fileName"] != "KeepMe" {
		t.Fatalf("unexpected migrated map: %+v", m1)
	}
	if _, hasOld := m1["customLoginPath"]; hasOld {
		t.Fatalf("expected customLoginPath deleted after migration: %+v", m1)
	}
	// Idempotent second call is a no-op.
	if auth.MigrateLegacyPanelBasePathInMap(m1) {
		t.Fatalf("expected MigrateLegacyPanelBasePathInMap to return false on second pass")
	}

	// 2. Legacy /login normalizes to empty (default /panel).
	_ = settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"customLoginPath": "/login",
	})
	if err := auth.MigrateLegacyPanelBasePath(ctx, settingsRepo); err != nil {
		t.Fatalf("MigrateLegacyPanelBasePath 2: %v", err)
	}
	m2, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if m2["panelBasePath"] != "" {
		t.Fatalf("expected /login migrated to empty string, got %#v", m2["panelBasePath"])
	}

	// 3. Colliding customLoginPath with profileToken falls back to empty (default /panel) so login cannot be locked out.
	_ = settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken":    "sub",
		"customLoginPath": "/sub",
	})
	if err := auth.MigrateLegacyPanelBasePath(ctx, settingsRepo); err != nil {
		t.Fatalf("MigrateLegacyPanelBasePath 3: %v", err)
	}
	m3, _, _ := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if m3["panelBasePath"] != "" {
		t.Fatalf("expected colliding legacy path /sub to fall back to '', got %#v", m3["panelBasePath"])
	}
}
