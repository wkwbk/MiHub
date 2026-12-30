package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/secrets"
)

func TestWave1AStartupSecretMigrationAndAtRestEncryption(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := db.ResolvePath(dataDir)

	const (
		plainWDPass     = "wd-plain-pass-wave1a"
		plainR2Secret   = "r2-plain-secret-wave1a"
		plainGHToken    = "gh-plain-tok-wave1a"
		plainCookieSec  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		plainWorkerAuth = "auth-worker-tok-wave1a"
		plainPasscode   = "plain-share-passcode-123"
		plainAgentTok   = "plain-worker-tok"
		plainCFToken    = "cf-plain-tok"
		plainAliAK      = "ak-plain"
		plainAliSK      = "sk-plain"
	)

	// 1. Seed legacy plaintext rows into SQLite before MasterApp boots.
	seedDB, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open(seed): %v", err)
	}
	seedClosed := false
	defer func() {
		if !seedClosed {
			_ = seedDB.Close()
		}
	}()
	mainJSON, _ := json.Marshal(map[string]any{
		"github": map[string]any{
			"token": plainGHToken,
		},
		"webdavBackup": map[string]any{
			"enabled":  true,
			"endpoint": "https://dav.example.com",
			"username": "user1",
			"password": plainWDPass,
		},
		"r2Backup": map[string]any{
			"enabled":         true,
			"accountId":       "acc_123456",
			"bucket":          "backups",
			"accessKeyId":     "r2_ak_1",
			"secretAccessKey": plainR2Secret,
		},
	})
	authJSON, _ := json.Marshal(map[string]any{
		"cookieSecret": plainCookieSec,
		"workerToken":  plainWorkerAuth,
	})
	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT OR REPLACE INTO settings (key, value, config_version) VALUES (?, ?, 1), (?, ?, 1)`,
		"main", string(mainJSON),
		"auth", string(authJSON),
	); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT INTO profiles (id, data, config_version) VALUES (?, ?, 1)`,
		"prof_1", `{"id":"prof_1","name":"TestProfile","enabled":true}`,
	); err != nil {
		t.Fatalf("seed profile: %v", err)
	}
	nowMs := time.Now().UnixMilli()
	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data, updated_at) VALUES (?, 'temporary', 1, ?, ?, '2026-01-01T00:00:00Z')`,
		"usr_1", "ShareUser1", `{"id":"usr_1","email":"ShareUser1","kind":"temporary","enable":true,"uuid":"11111111-2222-3333-4444-555555555555","password":"pw-1"}`,
	); err != nil {
		t.Fatalf("seed agent_user: %v", err)
	}
	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT INTO user_subscriptions (user_id, token, passcode, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"usr_1", "share-tok-1", plainPasscode, nowMs, nowMs,
	); err != nil {
		t.Fatalf("seed user_subscription: %v", err)
	}
	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT INTO agent_workers (id, name, data) VALUES (?, ?, ?)`,
		"wk_1", "Worker1", `{"id":"wk_1","name":"Worker1","token":"`+plainAgentTok+`"}`,
	); err != nil {
		t.Fatalf("seed agent_worker: %v", err)
	}
	if _, err := seedDB.Writer.ExecContext(ctx,
		`INSERT INTO agent_dns_providers (id, name, type, config_json, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		"dns_1", "PrimaryDNS", "cloudflare", `{"apiToken":"`+plainCFToken+`","accessKeyId":"`+plainAliAK+`","accessKeySecret":"`+plainAliSK+`"}`,
	); err != nil {
		t.Fatalf("seed agent_dns_provider: %v", err)
	}
	_ = seedDB.Close()
	seedClosed = true

	// 2. First boot with MasterKey triggers startup plaintext migration.
	const masterKey = "test-master-key-wave1a"
	instance1 := app.New(app.Options{
		Mode:                  app.AppModeServer,
		DataDir:               dataDir,
		DisableTLS:            true,
		ListenAddr:            "127.0.0.1:0",
		AuthMode:              app.AuthModeCookie,
		AdminPassword:         "test-admin-password",
		MasterKey:             masterKey,
		DisableLoginTurnstile: true,
	})
	if err := instance1.Start(ctx); err != nil {
		t.Fatalf("instance1.Start: %v", err)
	}

	// Verify API sees decrypted values / masked presence cleanly after boot.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar:       jar,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	loginReq, _ := http.NewRequest(http.MethodPost, instance1.BaseURL()+"/api/login", bytes.NewBufferString(`{"password":"test-admin-password"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp, err := client.Do(loginReq)
	if err != nil {
		t.Fatalf("login1: %v", err)
	}
	_, _ = io.Copy(io.Discard, loginResp.Body)
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 login1, got %d", loginResp.StatusCode)
	}

	respSettings, err := client.Get(instance1.BaseURL() + "/api/settings")
	if err != nil {
		t.Fatalf("GET /api/settings (boot 1): %v", err)
	}
	var settingsOut map[string]any
	if err := json.NewDecoder(respSettings.Body).Decode(&settingsOut); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	_, _ = io.Copy(io.Discard, respSettings.Body)
	respSettings.Body.Close()
	wdOut, _ := settingsOut["webdavBackup"].(map[string]any)
	r2Out, _ := settingsOut["r2Backup"].(map[string]any)
	if wdOut["hasPassword"] != true || r2Out["hasSecretAccessKey"] != true {
		t.Fatalf("expected hasPassword=true and hasSecretAccessKey=true on boot 1, got wd=%+v r2=%+v", wdOut, r2Out)
	}

	client.CloseIdleConnections()
	shutCtx1, shutCancel1 := context.WithTimeout(ctx, 10*time.Second)
	if err := instance1.Shutdown(shutCtx1); err != nil {
		shutCancel1()
		t.Fatalf("instance1.Shutdown: %v", err)
	}
	shutCancel1()

	// 3. Inspect raw SQLite rows directly: zero plaintext strings may remain, all fields must use enc:v1:, config_version must remain 1.
	inspectDB, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open(inspect): %v", err)
	}
	inspectClosed := false
	defer func() {
		if !inspectClosed {
			_ = inspectDB.Close()
		}
	}()
	var rawMain, rawAuth string
	var mainCfgVer int64
	if err := inspectDB.Reader.QueryRowContext(ctx, `SELECT value, config_version FROM settings WHERE key = 'main'`).Scan(&rawMain, &mainCfgVer); err != nil {
		t.Fatalf("query raw settings main: %v", err)
	}
	if err := inspectDB.Reader.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'auth'`).Scan(&rawAuth); err != nil {
		t.Fatalf("query raw settings auth: %v", err)
	}
	if mainCfgVer != 1 {
		t.Fatalf("expected settings main config_version to stay 1 after migration, got %d", mainCfgVer)
	}
	for _, secret := range []string{plainWDPass, plainR2Secret, plainGHToken} {
		if strings.Contains(rawMain, secret) {
			t.Fatalf("raw settings[main] leaked plaintext secret %q: %s", secret, rawMain)
		}
	}
	for _, secret := range []string{plainCookieSec, plainWorkerAuth} {
		if strings.Contains(rawAuth, secret) {
			t.Fatalf("raw settings[auth] leaked plaintext secret %q: %s", secret, rawAuth)
		}
	}
	var parsedMain map[string]any
	if err := json.Unmarshal([]byte(rawMain), &parsedMain); err != nil {
		t.Fatalf("parse rawMain: %v", err)
	}
	if gh, _ := parsedMain["github"].(map[string]any); !secrets.IsEncrypted(strFromMap(gh, "token")) {
		t.Fatalf("expected encrypted github.token, got %+v", gh)
	}
	if wd, _ := parsedMain["webdavBackup"].(map[string]any); !secrets.IsEncrypted(strFromMap(wd, "password")) {
		t.Fatalf("expected encrypted webdavBackup.password, got %+v", wd)
	}
	if r2, _ := parsedMain["r2Backup"].(map[string]any); !secrets.IsEncrypted(strFromMap(r2, "secretAccessKey")) {
		t.Fatalf("expected encrypted r2Backup.secretAccessKey, got %+v", r2)
	}
	var parsedAuth map[string]any
	if err := json.Unmarshal([]byte(rawAuth), &parsedAuth); err != nil {
		t.Fatalf("parse rawAuth: %v", err)
	}
	if !secrets.IsEncrypted(strFromMap(parsedAuth, "cookieSecret")) || !secrets.IsEncrypted(strFromMap(parsedAuth, "workerToken")) {
		t.Fatalf("expected encrypted cookieSecret and workerToken, got %+v", parsedAuth)
	}

	var rawPasscode string
	if err := inspectDB.Reader.QueryRowContext(ctx, `SELECT passcode FROM user_subscriptions WHERE user_id = 'usr_1'`).Scan(&rawPasscode); err != nil {
		t.Fatalf("query raw user_subscription passcode: %v", err)
	}
	if strings.Contains(rawPasscode, plainPasscode) || !secrets.IsEncrypted(rawPasscode) {
		t.Fatalf("expected encrypted user_subscriptions.passcode, got %q", rawPasscode)
	}

	var rawWorkerData string
	if err := inspectDB.Reader.QueryRowContext(ctx, `SELECT data FROM agent_workers WHERE id = 'wk_1'`).Scan(&rawWorkerData); err != nil {
		t.Fatalf("query raw agent_workers.data: %v", err)
	}
	if strings.Contains(rawWorkerData, plainAgentTok) {
		t.Fatalf("raw agent_workers.data leaked plaintext token: %s", rawWorkerData)
	}
	var wkMap map[string]any
	if err := json.Unmarshal([]byte(rawWorkerData), &wkMap); err != nil {
		t.Fatalf("parse rawWorkerData: %v", err)
	}
	if !secrets.IsEncrypted(strFromMap(wkMap, "token")) {
		t.Fatalf("expected encrypted agent_workers.data token, got %q", strFromMap(wkMap, "token"))
	}

	var rawDNSConfig string
	if err := inspectDB.Reader.QueryRowContext(ctx, `SELECT config_json FROM agent_dns_providers WHERE id = 'dns_1'`).Scan(&rawDNSConfig); err != nil {
		t.Fatalf("query raw agent_dns_providers.config_json: %v", err)
	}
	for _, secret := range []string{plainCFToken, plainAliAK, plainAliSK} {
		if strings.Contains(rawDNSConfig, secret) {
			t.Fatalf("raw agent_dns_providers.config_json leaked plaintext secret %q: %s", secret, rawDNSConfig)
		}
	}
	var dnsMap map[string]any
	if err := json.Unmarshal([]byte(rawDNSConfig), &dnsMap); err != nil {
		t.Fatalf("parse rawDNSConfig: %v", err)
	}
	for _, field := range []string{"apiToken", "accessKeyId", "accessKeySecret"} {
		if !secrets.IsEncrypted(strFromMap(dnsMap, field)) {
			t.Fatalf("expected encrypted DNS field %s, got %+v", field, dnsMap)
		}
	}
	_ = inspectDB.Close()
	inspectClosed = true

	// 4. Restart MasterApp cleanly with the same DataDir + MasterKey and verify login + decrypted reads work end-to-end.
	instance2 := app.New(app.Options{
		Mode:                  app.AppModeServer,
		DataDir:               dataDir,
		DisableTLS:            true,
		ListenAddr:            "127.0.0.1:0",
		AuthMode:              app.AuthModeCookie,
		AdminPassword:         "test-admin-password",
		MasterKey:             masterKey,
		DisableLoginTurnstile: true,
	})
	if err := instance2.Start(ctx); err != nil {
		t.Fatalf("instance2.Start: %v", err)
	}
	jar2, _ := cookiejar.New(nil)
	client2 := &http.Client{
		Jar:       jar2,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	defer func() {
		client2.CloseIdleConnections()
		sCtx, sCancel := context.WithTimeout(ctx, 10*time.Second)
		defer sCancel()
		_ = instance2.Shutdown(sCtx)
	}()
	loginReq2, _ := http.NewRequest(http.MethodPost, instance2.BaseURL()+"/api/login", bytes.NewBufferString(`{"password":"test-admin-password"}`))
	loginReq2.Header.Set("Content-Type", "application/json")
	loginResp2, err := client2.Do(loginReq2)
	if err != nil {
		t.Fatalf("login2: %v", err)
	}
	_, _ = io.Copy(io.Discard, loginResp2.Body)
	loginResp2.Body.Close()
	if loginResp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 login2 after restart, got %d", loginResp2.StatusCode)
	}

	respSettings2, err := client2.Get(instance2.BaseURL() + "/api/settings")
	if err != nil {
		t.Fatalf("GET /api/settings (boot 2): %v", err)
	}
	var settingsOut2 map[string]any
	if err := json.NewDecoder(respSettings2.Body).Decode(&settingsOut2); err != nil {
		t.Fatalf("decode settings2: %v", err)
	}
	_, _ = io.Copy(io.Discard, respSettings2.Body)
	respSettings2.Body.Close()
	wdOut2, _ := settingsOut2["webdavBackup"].(map[string]any)
	r2Out2, _ := settingsOut2["r2Backup"].(map[string]any)
	if wdOut2["hasPassword"] != true || r2Out2["hasSecretAccessKey"] != true {
		t.Fatalf("expected hasPassword=true and hasSecretAccessKey=true on boot 2, got wd=%+v r2=%+v", wdOut2, r2Out2)
	}

	respMembers, err := client2.Get(instance2.BaseURL() + "/api/members")
	if err != nil {
		t.Fatalf("GET members: %v", err)
	}
	var membersPayload struct {
		Data []struct {
			Member struct {
				ID string `json:"id"`
			} `json:"member"`
			Subscription *struct {
				Passcode string `json:"passcode"`
			} `json:"subscription"`
		} `json:"data"`
	}
	if err := json.NewDecoder(respMembers.Body).Decode(&membersPayload); err != nil {
		respMembers.Body.Close()
		t.Fatalf("decode members: %v", err)
	}
	_, _ = io.Copy(io.Discard, respMembers.Body)
	respMembers.Body.Close()
	foundUserPass := ""
	for _, item := range membersPayload.Data {
		if item.Member.ID == "usr_1" && item.Subscription != nil {
			foundUserPass = item.Subscription.Passcode
			break
		}
	}
	if foundUserPass != plainPasscode {
		t.Fatalf("expected decrypted user subscription passcode %q after reload, got %q (payload=%+v)", plainPasscode, foundUserPass, membersPayload.Data)
	}
}

func strFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}
