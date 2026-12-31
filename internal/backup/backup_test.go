package backup_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/secrets"
	_ "modernc.org/sqlite"
)

func setupBackupService(t *testing.T) (*backup.Service, *db.DB, *repo.SettingsRepo, *repo.CacheRepo, *repo.DataRepo, *repo.GuestbookRepo, *agent.MasterServer) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)
	gb := repo.NewGuestbookRepo(database)
	master, err := agent.NewMasterServerWithDB(database, "wk-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	svc := backup.NewService(backup.Deps{
		DB:        database,
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
		Agent:     master,
	})
	svc.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})
	return svc, database, settings, cache, data, gb, master
}

func TestV3BackupRestoreAndDryRun(t *testing.T) {
	ctx := context.Background()
	svc, database, settings, cache, data, _, _ := setupBackupService(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "OldName",
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}
	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-old",
		"name":    "OldSub",
		"url":     "https://old.example/sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	// Standard v3 MiHub backup payload containing mixed remote subs + manual nodes + settings.
	v3Payload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{
					"id":      "sub-remote-1",
					"name":    "AirportA",
					"url":     "https://airport-a.example/sub",
					"enabled": true,
				},
				map[string]any{
					"id":      "node-manual-1",
					"name":    "HK Manual",
					"url":     "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#HK",
					"enabled": true,
				},
			},
			"profiles": []any{
				map[string]any{
					"id":            "prof-1",
					"name":          "Default",
					"subscriptions": []any{"sub-remote-1"},
					"manualNodes":   []any{"node-manual-1"},
					"enabled":       true,
				},
			},
			"ruleTemplates": []any{
				map[string]any{"id": "tpl-1", "name": "ACL4SSR"},
			},
			"settings": map[string]any{
				"fileName": "RestoredSub",
			},
			"clients": map[string]any{
				"enabled": true,
				"items":   []any{map[string]any{"id": "clash", "name": "Clash"}},
			},
		},
	}

	// 1. Dry-run preview must compute diff without modifying database rows.
	dryRes, err := svc.Restore(ctx, v3Payload, backup.RestoreOptions{DryRun: true})
	if err != nil {
		t.Fatalf("dryRun restore failed: %v", err)
	}
	if dryRes["dryRun"] != true {
		t.Fatalf("expected dryRun=true, got %#v", dryRes)
	}
	diffMap, _ := dryRes["diff"].(map[string]any)
	subDiff, ok := diffMap["subscriptions"].(backup.CollectionDiff)
	if !ok {
		t.Fatalf("unexpected subDiff type: %T (%#v)", diffMap["subscriptions"], diffMap["subscriptions"])
	}
	if subDiff.Add != 2 || subDiff.Delete != 1 || subDiff.Remote != 1 || subDiff.Manual != 1 {
		t.Fatalf("unexpected subDiff counts: %+v", subDiff)
	}
	stillOld, err := data.ListResources(ctx)
	if err != nil || len(stillOld) != 1 || stillOld[0]["id"] != "sub-old" {
		t.Fatalf("dryRun modified DB unexpectedly: %+v, err=%v", stillOld, err)
	}

	// 2. Real atomic restore.
	res, err := svc.Restore(ctx, v3Payload, backup.RestoreOptions{})
	if err != nil {
		t.Fatalf("real restore failed: %v", err)
	}
	if res["success"] != true {
		t.Fatalf("expected success=true, got %#v", res)
	}

	// Verify table split in SQLite: sub-remote-1 in subscriptions, node-manual-1 in nodes.
	var subCount, nodeCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions`).Scan(&subCount); err != nil {
		t.Fatalf("count subscriptions: %v", err)
	}
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if subCount != 1 || nodeCount != 1 {
		t.Fatalf("expected 1 subscription + 1 manual node after import, got sub=%d node=%d", subCount, nodeCount)
	}

	// Verify pre-restore snapshot stored in cache.
	if _, found, err := cache.GetEntry(ctx, backup.RestoreSnapshotCacheKey); err != nil || !found {
		t.Fatalf("expected pre-restore snapshot in cache, found=%v err=%v", found, err)
	}

	// Verify incoming main settings applied.
	afterSettings, _, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap after restore: %v", err)
	}
	if afterSettings["fileName"] != "RestoredSub" {
		t.Fatalf("expected restored settings, got %#v", afterSettings)
	}
}

func TestExportRestoreWithGuestbookAgentStateAndHotBackup(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, data, gb, master := setupBackupService(t)

	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-1",
		"name":    "Sub1",
		"url":     "https://sub.example/1",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	if err := gb.Upsert(ctx, map[string]any{
		"id":        "gb-1",
		"nickname":  "Alice",
		"content":   "Hello MiHub",
		"status":    "approved",
		"createdAt": "2026-12-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("guestbook Upsert: %v", err)
	}
	if _, err := master.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-9": map[string]any{
					"id":         "wk-9",
					"name":       "SG-Node",
					"region":     "SG",
					"publicHost": "sg.example.com",
				},
			},
		},
	}); err != nil {
		t.Fatalf("seed master snapshot: %v", err)
	}

	inc := true
	exported, err := svc.Export(ctx, backup.ExportOptions{
		Scope:             "dataAndSettings",
		Trigger:           "local-export",
		IncludeAgentState: &inc,
	})
	if err != nil {
		t.Fatalf("Export v3: %v", err)
	}
	if exported.Version != 3 || len(exported.Data.Guestbook) != 1 || len(exported.Data.AgentMasterState) == 0 {
		t.Fatalf("unexpected v3 export payload: version=%d gb=%d agentKeys=%d", exported.Version, len(exported.Data.Guestbook), len(exported.Data.AgentMasterState))
	}

	// Restore into a second clean service instance.
	svc2, _, _, _, _, gb2, master2 := setupBackupService(t)
	rawBytes, _ := json.Marshal(exported)
	var rawObj any
	_ = json.Unmarshal(rawBytes, &rawObj)

	res, err := svc2.Restore(ctx, rawObj, backup.RestoreOptions{Scope: "dataAndSettings"})
	if err != nil {
		t.Fatalf("Restore v3 failed: %v", err)
	}
	restoredInfo, _ := res["restored"].(map[string]any)
	if restoredInfo["agentMasterState"] != true {
		t.Fatalf("expected agentMasterState=true, got %#v", restoredInfo)
	}
	gbs, err := gb2.List(ctx)
	if err != nil || len(gbs) != 1 || gbs[0]["nickname"] != "Alice" {
		t.Fatalf("expected restored guestbook message, got %+v err=%v", gbs, err)
	}
	snap2, err := master2.ExportStateSnapshot()
	if err != nil {
		t.Fatalf("master2 ExportStateSnapshot: %v", err)
	}
	stateMap, _ := snap2["state"].(map[string]any)
	if workers, _ := stateMap["workers"].(map[string]any); workers["wk-9"] == nil {
		t.Fatalf("expected worker wk-9 restored into master2, got %#v", snap2)
	}

	// Verify SQLite hot backup produces valid gzip -> SQLite DB readable with rows intact.
	var gzBuf bytes.Buffer
	if err := svc2.HotBackupGzip(ctx, &gzBuf); err != nil {
		t.Fatalf("HotBackupGzip: %v", err)
	}
	gr, err := gzip.NewReader(&gzBuf)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	dbBytes, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gunzipped db: %v", err)
	}
	if !bytes.HasPrefix(dbBytes, []byte("SQLite format 3\x00")) {
		t.Fatalf("hot backup output is not valid SQLite format")
	}
	hotFile := filepath.Join(t.TempDir(), "hot.db")
	if err := os.WriteFile(hotFile, dbBytes, 0o600); err != nil {
		t.Fatalf("write hotFile: %v", err)
	}
	sqlDB, err := sql.Open("sqlite", hotFile)
	if err != nil {
		t.Fatalf("open hot sqlite: %v", err)
	}
	defer sqlDB.Close()
	var cnt int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM subscriptions`).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("expected 1 subscription in hot backup db, got cnt=%d err=%v", cnt, err)
	}
}

func TestWebdavUploadListPruneAndDownload(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, data, _, _ := setupBackupService(t)

	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-wd",
		"name":    "WebDAVSub",
		"url":     "https://example.com/sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	var mu sync.Mutex
	files := map[string][]byte{
		"/MiHub/mihub-backup-2026-01-01_00-00-00.json": []byte(`{"version":2,"type":"mihub-backup","data":{}}`),
		"/MiHub/mihub-backup-2026-01-02_00-00-00.json": []byte(`{"version":2,"type":"mihub-backup","data":{}}`),
	}
	var deletedPaths []string
	var mkcolCount int

	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic dXNlcjpwYXNz" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			mkcolCount++
			if mkcolCount == 1 {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = body
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(207)
			var names []string
			for p := range files {
				names = append(names, p)
			}
			slices.Sort(names)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			sb.WriteString(`<d:response><d:href>/MiHub/</d:href></d:response>`)
			for _, p := range names {
				sb.WriteString(fmt.Sprintf(`<d:response><d:href>%s</d:href></d:response>`, p))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		case http.MethodDelete:
			delete(files, r.URL.Path)
			deletedPaths = append(deletedPaths, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			b, ok := files[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()

	wdCfg := map[string]any{
		"enabled":          true,
		"endpoint":         davSrv.URL,
		"username":         "user",
		"password":         "pass",
		"remotePath":       "/MiHub/nested",
		"filenameTemplate": "mihub-backup-{datetime}.json",
		"backupScope":      "dataOnly",
		"retentionCount":   2,
	}
	if err := svc.TestWebdav(ctx, wdCfg); err != nil {
		t.Fatalf("TestWebdav failed: %v", err)
	}
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"webdavBackup": wdCfg,
	}); err != nil {
		t.Fatalf("save webdav settings: %v", err)
	}

	runRes, err := svc.RunWebdavBackup(ctx, "manual", "")
	if err != nil {
		t.Fatalf("RunWebdavBackup failed: %v", err)
	}
	uploadedPath, _ := runRes["file"].(string)
	if !strings.HasPrefix(uploadedPath, "/MiHub/nested/mihub-backup-") {
		t.Fatalf("unexpected uploaded path: %q", uploadedPath)
	}
	if len(deletedPaths) != 1 || deletedPaths[0] != "/MiHub/mihub-backup-2026-01-01_00-00-00.json" {
		t.Fatalf("expected oldest backup pruned by retentionCount=2, deletedPaths=%v", deletedPaths)
	}

	entries, err := svc.ListWebdavBackups(ctx)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 backups remaining, got %+v err=%v", entries, err)
	}

	dlRaw, err := svc.DownloadWebdavBackup(ctx, uploadedPath)
	if err != nil {
		t.Fatalf("DownloadWebdavBackup failed: %v", err)
	}
	if dlMap, _ := dlRaw.(map[string]any); dlMap["type"] != "mihub-backup" {
		t.Fatalf("unexpected downloaded backup payload: %#v", dlRaw)
	}

	// Verify non-mihub-backup-* filenames are ignored by ListWebdavBackups.
	mu.Lock()
	files["/MiHub/other-backup-2025-12-31_00-00-00.json"] = []byte(`{"version":3,"type":"mihub-backup","data":{}}`)
	mu.Unlock()
	entriesWithOther, err := svc.ListWebdavBackups(ctx)
	if err != nil || len(entriesWithOther) != 2 {
		t.Fatalf("expected 2 backups ignoring other-backup-*, got %+v err=%v", entriesWithOther, err)
	}

	norm, err := backup.NormalizePayload(map[string]any{
		"version": backup.CurrentVersion,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data":    map[string]any{},
	})
	if err != nil || norm == nil || norm.Version != backup.CurrentVersion {
		t.Fatalf("NormalizePayload(%q) failed: %v", "mihub-backup", err)
	}
	if _, err := backup.NormalizePayload(map[string]any{
		"version": backup.CurrentVersion,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
	}); err == nil {
		t.Fatalf("expected NormalizePayload to reject payload without data map")
	}

	// Path traversal rejection in remotePath and DownloadWebdavBackup.
	for _, bad := range []string{
		"../secret",
		"/MiHub/../../etc/passwd",
		"/MiHub/%2e%2e/secret.json",
		`/MiHub\..\secret.json`,
	} {
		if _, err := backup.NormalizeWebdavPath(bad); err == nil {
			t.Fatalf("expected NormalizeWebdavPath(%q) to fail", bad)
		}
		if _, err := svc.DownloadWebdavBackup(ctx, bad); err == nil {
			t.Fatalf("expected DownloadWebdavBackup(%q) to fail", bad)
		}
		if err := svc.TestWebdav(ctx, map[string]any{
			"endpoint":   davSrv.URL,
			"username":   "user",
			"password":   "pass",
			"remotePath": bad,
		}); err == nil {
			t.Fatalf("expected TestWebdav(remotePath=%q) to fail", bad)
		}
	}
	if clean, err := backup.NormalizeWebdavPath("MiHub/nested/"); err != nil || clean != "/MiHub/nested" {
		t.Fatalf("expected clean path /MiHub/nested, got %q err=%v", clean, err)
	}

	for _, badVer := range []any{nil, -1, 0, 4, 99} {
		raw := map[string]any{
			"app":   "MiHub",
			"type":  "mihub-backup",
			"scope": "dataOnly",
			"data":  map[string]any{},
		}
		if badVer != nil {
			raw["version"] = badVer
		}
		if _, err := backup.NormalizePayload(raw); err == nil {
			t.Fatalf("expected NormalizePayload to reject unsupported version %v", badVer)
		}
	}
}

func TestV3ExportRestoreUnfilteredCredentialsAndSecrets(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, _, _, _ := setupBackupService(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "SourceHub",
		"subPath":  "custom-sub",
		"shortLink": map[string]any{
			"enabled":  true,
			"provider": "sink",
			"apiUrl":   "https://sink.example.com",
			"apiToken": "sink-secret-token",
		},
		"turnstile": map[string]any{
			"enabled":   true,
			"siteKey":   "site-1",
			"secretKey": "turnstile-secret-1",
		},
		"externalApi": map[string]any{
			"enabled": true,
			"tokens":  []any{map[string]any{"name": "ci", "token": "ext-secret-1"}},
		},
		"telegramPushConfig": map[string]any{
			"botToken": "123456:tg-bot-secret",
			"chatId":   "99999",
		},
		"cronSecret": "cron-secret-1",
		"webdavBackup": map[string]any{
			"enabled":  true,
			"password": "wd-secret-password",
		},
		"r2Backup": map[string]any{
			"enabled":         true,
			"secretAccessKey": "r2-secret-key",
		},
	}); err != nil {
		t.Fatalf("PutJSON source settings: %v", err)
	}
	if err := settings.PutJSON(ctx, repo.SettingsKeyAuth, map[string]any{
		"passwordHash": "$argon2id$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"cookieSecret": "cookie-secret-xyz",
		"workerToken":  "worker-token-xyz",
		"twoFactor": map[string]any{
			"enabled": true,
			"secret":  "SOURCE-2FA-SECRET",
		},
	}); err != nil {
		t.Fatalf("PutJSON auth: %v", err)
	}
	if err := settings.PutJSON(ctx, repo.SettingsKeyPanelTLS, map[string]any{
		"enabled": true,
		"domain":  "panel.example.com",
	}); err != nil {
		t.Fatalf("PutJSON panel_tls: %v", err)
	}

	// dataOnly omits settings completely.
	dataOnlyExport, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export(dataOnly): %v", err)
	}
	if dataOnlyExport.Data.Settings != nil || dataOnlyExport.Data.AuthSettings != nil {
		t.Fatalf("expected nil settings in dataOnly export, got %#v", dataOnlyExport.Data.Settings)
	}

	// Default full export includes ALL settings & secrets unfiltered!
	fullExport, err := svc.Export(ctx, backup.ExportOptions{})
	if err != nil {
		t.Fatalf("Export(full): %v", err)
	}
	if fullExport.Version != 3 || fullExport.Scope != "full" {
		t.Fatalf("expected v3 full export, got v=%d scope=%q", fullExport.Version, fullExport.Scope)
	}
	if wd, _ := fullExport.Data.Settings["webdavBackup"].(map[string]any); wd["password"] != "wd-secret-password" {
		t.Fatalf("expected webdavBackup exported unfiltered, got %#v", fullExport.Data.Settings["webdavBackup"])
	}
	if r2, _ := fullExport.Data.Settings["r2Backup"].(map[string]any); r2["secretAccessKey"] != "r2-secret-key" {
		t.Fatalf("expected r2Backup exported unfiltered, got %#v", fullExport.Data.Settings["r2Backup"])
	}
	if fullExport.Data.AuthSettings == nil || fullExport.Data.AuthSettings["cookieSecret"] != "cookie-secret-xyz" {
		t.Fatalf("expected authSettings exported unfiltered, got %#v", fullExport.Data.AuthSettings)
	}
	if tf, _ := fullExport.Data.AuthSettings["twoFactor"].(map[string]any); tf["secret"] != "SOURCE-2FA-SECRET" {
		t.Fatalf("expected twoFactor exported unfiltered in authSettings, got %#v", fullExport.Data.AuthSettings["twoFactor"])
	}
	if fullExport.Data.PanelTLSSettings == nil || fullExport.Data.PanelTLSSettings["domain"] != "panel.example.com" {
		t.Fatalf("expected panelTlsSettings exported unfiltered, got %#v", fullExport.Data.PanelTLSSettings)
	}

	// Restore into a completely fresh service instance -> 100% of secrets & credentials restored verbatim!
	svc2, _, settings2, _, _, _, _ := setupBackupService(t)
	rawFull, _ := json.Marshal(fullExport)
	var genericFull any
	_ = json.Unmarshal(rawFull, &genericFull)
	if _, err := svc2.Restore(ctx, genericFull, backup.RestoreOptions{}); err != nil {
		t.Fatalf("Restore(full): %v", err)
	}

	restoredMain, _, _ := settings2.GetMap(ctx, repo.SettingsKeyMain)
	if restoredMain["subPath"] != "custom-sub" || restoredMain["cronSecret"] != "cron-secret-1" {
		t.Fatalf("expected main secrets restored, got %#v", restoredMain)
	}
	var restoredAuth map[string]any
	if ok, _ := settings2.GetJSON(ctx, repo.SettingsKeyAuth, &restoredAuth); !ok || restoredAuth["workerToken"] != "worker-token-xyz" || restoredAuth["passwordHash"] == "" {
		t.Fatalf("expected auth settings restored unfiltered, ok=%v auth=%#v", ok, restoredAuth)
	}
	if tf, _ := restoredAuth["twoFactor"].(map[string]any); tf["secret"] != "SOURCE-2FA-SECRET" {
		t.Fatalf("expected twoFactor restored unfiltered in authSettings, got %#v", tf)
	}
	var restoredTLS map[string]any
	if ok, _ := settings2.GetJSON(ctx, repo.SettingsKeyPanelTLS, &restoredTLS); !ok || restoredTLS["domain"] != "panel.example.com" {
		t.Fatalf("expected panel_tls restored unfiltered, ok=%v tls=%#v", ok, restoredTLS)
	}
}

func TestWebdavSecretsAndSQLiteSnapshotLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, data, _, _ := setupBackupService(t)

	var mu sync.Mutex
	files := map[string][]byte{
		"/MiHub/mihub-backup-2026-01-01-00-00-00.json":  []byte(`{"version":2,"type":"mihub-backup","data":{}}`),
		"/MiHub/mihub-backup-2026-01-01-00-00-00.db.gz": []byte("old-sqlite"),
	}

	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(207)
			var names []string
			for p := range files {
				names = append(names, p)
			}
			slices.Sort(names)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			for _, p := range names {
				sb.WriteString(fmt.Sprintf(`<d:response><d:href>%s</d:href></d:response>`, p))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = raw
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			b, ok := files[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(files, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "WebdavFull",
		"shortLink": map[string]any{
			"enabled":  true,
			"provider": "sink",
			"apiUrl":   "https://wd-short.example.com",
			"apiToken": "wd-sl-secret",
		},
		"webdavBackup": map[string]any{
			"enabled":             true,
			"endpoint":            davSrv.URL,
			"username":            "user",
			"password":            "pass",
			"remotePath":          "/MiHub",
			"filenameTemplate":    "mihub-backup-{datetime}.json",
			"backupScope":         "dataOnly",
			"includeSqliteBackup": false,
			"retentionCount":      1,
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}
	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-wd-1",
		"name":    "WebdavSub",
		"url":     "https://example.com/wdsub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	incSQLite := true
	runRes, err := svc.RunWebdavBackupWithOptions(ctx, "manual", backup.RemoteRunOptions{
		Scope:               "dataAndSettings",
		IncludeSQLiteBackup: &incSQLite,
	})
	if err != nil {
		t.Fatalf("RunWebdavBackupWithOptions: %v", err)
	}
	jsonPath, _ := runRes["file"].(string)
	sqlitePath, _ := runRes["sqliteFile"].(string)
	if !strings.HasSuffix(jsonPath, ".json") || !strings.HasSuffix(sqlitePath, ".db.gz") {
		t.Fatalf("expected json and sqlite paths, got json=%q sqlite=%q", jsonPath, sqlitePath)
	}

	// Independent retentionCount=1 keeps 1 json + 1 sqlite (total 2).
	entries, err := svc.ListWebdavBackups(ctx)
	if err != nil {
		t.Fatalf("ListWebdavBackups: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries (1 json + 1 sqlite), got %+v", entries)
	}
	kinds := map[string]bool{}
	for _, e := range entries {
		kinds[e.Kind] = true
	}
	if !kinds["json"] || !kinds["sqlite"] {
		t.Fatalf("expected both json and sqlite kinds, got %+v", entries)
	}

	// Download raw .db.gz and verify gzip + SQLite header.
	rawDB, fname, ctype, err := svc.DownloadWebdavRaw(ctx, sqlitePath)
	if err != nil {
		t.Fatalf("DownloadWebdavRaw: %v", err)
	}
	if !strings.HasSuffix(fname, ".db.gz") || ctype != "application/gzip" {
		t.Fatalf("unexpected raw metadata fname=%q ctype=%q", fname, ctype)
	}
	gz, err := gzip.NewReader(bytes.NewReader(rawDB))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	dbBytes, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		t.Fatalf("read gzipped sqlite: %v", err)
	}
	if !strings.HasPrefix(string(dbBytes), "SQLite format 3\x00") {
		t.Fatalf("expected SQLite header in WebDAV snapshot")
	}

	// JSON restore path must reject .db.gz.
	if _, err := svc.DownloadWebdavBackup(ctx, sqlitePath); err == nil {
		t.Fatalf("expected DownloadWebdavBackup to reject .db.gz")
	}

	// Mutate shortLink locally and verify WebDAV restore restores shortLink while preserving webdavBackup.password.
	_ = settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName":  "Mutated",
		"shortLink": map[string]any{"enabled": false, "apiUrl": "", "apiToken": ""},
		"webdavBackup": map[string]any{
			"enabled":    true,
			"endpoint":   davSrv.URL,
			"username":   "user",
			"password":   "pass",
			"remotePath": "/MiHub",
		},
	})
	dlPayload, err := svc.DownloadWebdavBackup(ctx, jsonPath)
	if err != nil {
		t.Fatalf("DownloadWebdavBackup: %v", err)
	}
	if _, err := svc.Restore(ctx, dlPayload, backup.RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	after, _, _ := settings.GetMap(ctx, repo.SettingsKeyMain)
	slAfter, _ := after["shortLink"].(map[string]any)
	if slAfter == nil || slAfter["enabled"] != true || slAfter["apiUrl"] != "https://wd-short.example.com" || slAfter["apiToken"] != "wd-sl-secret" {
		t.Fatalf("expected shortLink synced from WebDAV restore, got %#v", after["shortLink"])
	}
	if wdAfter, _ := after["webdavBackup"].(map[string]any); wdAfter["password"] != "pass" {
		t.Fatalf("expected webdav password preserved, got %#v", wdAfter)
	}

	// Standalone SQLite upload + delete.
	sqRes, err := svc.RunWebdavSQLiteBackup(ctx, "manual")
	if err != nil {
		t.Fatalf("RunWebdavSQLiteBackup: %v", err)
	}
	sqPath2 := fmt.Sprint(sqRes["file"])
	if sqRes["kind"] != "sqlite" || !strings.HasSuffix(sqPath2, ".db.gz") {
		t.Fatalf("unexpected RunWebdavSQLiteBackup result: %+v", sqRes)
	}
	if err := svc.DeleteWebdavBackup(ctx, sqPath2); err != nil {
		t.Fatalf("DeleteWebdavBackup: %v", err)
	}
}

func TestRestoreRunsAfterRestoreHookWithV3Settings(t *testing.T) {
	ctx := context.Background()
	_, database, settings, cache, data, gb, _ := setupBackupService(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "Target",
		"github": map[string]any{
			"token": "ghp_target_old",
			"proxy": "https://mirror.example.com/",
		},
	}); err != nil {
		t.Fatalf("PutJSON target settings: %v", err)
	}

	bus := events.NewBus(nil, 2, 16)
	svc := backup.NewService(backup.Deps{
		DB:        database,
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
		Events:    bus,
	})
	var hookCalled bool
	var hookFileName string
	bus.Subscribe(events.TopicBackupRestored, func(_ context.Context, payload any) {
		ev, ok := payload.(events.BackupRestoredEvent)
		if !ok {
			return
		}
		hookCalled = true
		hookFileName, _ = ev.SettingsMain["fileName"].(string)
	})

	payload := map[string]any{
		"version": backup.CurrentVersion,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
			"settings": map[string]any{
				"fileName": "FromBackup",
			},
		},
	}
	if _, err := svc.Restore(ctx, payload, backup.RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !hookCalled || hookFileName != "FromBackup" {
		t.Fatalf("expected afterRestore hook invoked with restored settings, called=%v fileName=%q", hookCalled, hookFileName)
	}
	after, _, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap after restore: %v", err)
	}
	if after["fileName"] != "FromBackup" {
		t.Fatalf("expected fileName=FromBackup, got %#v", after["fileName"])
	}
}

func TestBackupExportAndRestoreUserShortLinks(t *testing.T) {
	ctx := context.Background()
	svc, db1, _, _, data, _, _ := setupBackupService(t)

	if _, err := db1.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('usr-sl-1', 'standard', 1, 'sl@example.com', '{"id":"usr-sl-1","email":"sl@example.com","kind":"standard","enable":true}')`,
	); err != nil {
		t.Fatalf("seed agent_users: %v", err)
	}
	if err := data.UpsertUserShortLink(ctx, repo.UserShortLinkRecord{
		UserID:    "usr-sl-1",
		Slug:      "vip-demo",
		ShortURL:  "https://s.example.com/vip-demo",
		TargetURL: "https://panel.example.com/sub/tok-sl-1",
		APIURL:    "https://s.example.com",
	}); err != nil {
		t.Fatalf("UpsertUserShortLink: %v", err)
	}

	exported, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(exported.Data.UserShortLinks) != 1 || exported.Data.UserShortLinks[0].Slug != "vip-demo" {
		t.Fatalf("expected 1 exported user short link, got %+v", exported.Data.UserShortLinks)
	}

	rawBytes, err := json.Marshal(exported)
	if err != nil {
		t.Fatalf("Marshal exported: %v", err)
	}
	var exportedMap map[string]any
	if err := json.Unmarshal(rawBytes, &exportedMap); err != nil {
		t.Fatalf("Unmarshal exported: %v", err)
	}
	svc2, db2, _, _, data2, _, _ := setupBackupService(t)
	if _, err := db2.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('usr-sl-1', 'standard', 1, 'sl@example.com', '{"id":"usr-sl-1","email":"sl@example.com","kind":"standard","enable":true}')`,
	); err != nil {
		t.Fatalf("seed agent_users db2: %v", err)
	}
	if _, err := svc2.Restore(ctx, exportedMap, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restored, err := data2.ListAllUserShortLinks(ctx)
	if err != nil {
		t.Fatalf("ListAllUserShortLinks: %v", err)
	}
	if len(restored) != 1 || restored[0].UserID != "usr-sl-1" || restored[0].Slug != "vip-demo" || restored[0].ShortURL != "https://s.example.com/vip-demo" {
		t.Fatalf("unexpected restored user short links: %+v", restored)
	}
}

func TestBackupRoundTripsUserOutletsAndClearsCaches(t *testing.T) {
	ctx := context.Background()
	svc, db1, _, _, data, _, _ := setupBackupService(t)

	if err := data.PutManualNode(ctx, map[string]any{
		"id":      "manual-pure-1",
		"name":    "Pure Manual",
		"url":     "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#Pure",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-dm-1",
		"name":    "DualMode Plan",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	if _, err := db1.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('usr-alice', 'standard', 1, 'alice@example.com', '{"id":"usr-alice","email":"alice@example.com","kind":"standard","enable":true}')`,
	); err != nil {
		t.Fatalf("seed agent_users: %v", err)
	}
	if _, err := data.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:         "usr-alice",
		PlanID:         "prof-dm-1",
		Token:          "tok-member-1",
		NotifyOnAccess: true,
		PortalMode:     "inherit",
	}); err != nil {
		t.Fatalf("UpsertUserSubscription: %v", err)
	}

	// Export must include userSubscriptions with PlanID.
	exported, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(exported.Data.Subscriptions) != 1 || exported.Data.Subscriptions[0]["id"] != "manual-pure-1" {
		t.Fatalf("expected 1 exported subscription, got %+v", exported.Data.Subscriptions)
	}
	if len(exported.Data.UserSubscriptions) != 1 || exported.Data.UserSubscriptions[0].Token != "tok-member-1" || exported.Data.UserSubscriptions[0].PlanID != "prof-dm-1" {
		t.Fatalf("expected userSubscription with PlanID in export, got %+v", exported.Data.UserSubscriptions)
	}

	// Restore into a second service with stale caches and verify TopicBackupRestored fires even on dataOnly.
	_, db2, settings2, cache2, data2, gb2, _ := setupBackupService(t)
	if _, err := db2.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('usr-alice', 'standard', 1, 'alice@example.com', '{"id":"usr-alice","email":"alice@example.com","kind":"standard","enable":true}')`,
	); err != nil {
		t.Fatalf("seed agent_users db2: %v", err)
	}
	cache2.RuntimeSet(repo.RuntimePrefixSubResp+"stale-key", "stale-body", 0)
	cache2.RuntimeSet(repo.RuntimePrefixShareGrace+"stale-share", "stale-grace", 0)
	bus2 := events.NewBus(nil, 2, 16)
	svc2 := backup.NewService(backup.Deps{
		DB:        db2,
		Settings:  settings2,
		Cache:     cache2,
		Data:      data2,
		Guestbook: gb2,
		Events:    bus2,
	})
	hookCalls := 0
	bus2.Subscribe(events.TopicBackupRestored, func(_ context.Context, _ any) {
		hookCalls++
	})

	rawBytes, _ := json.Marshal(exported)
	var exportedMap map[string]any
	_ = json.Unmarshal(rawBytes, &exportedMap)

	if _, err := svc2.Restore(ctx, exportedMap, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if hookCalls != 1 {
		t.Fatalf("expected afterRestore hook called once for dataOnly restore, got %d", hookCalls)
	}
	nodes2, err := data2.ListManualNodes(ctx)
	if err != nil || len(nodes2) != 1 || nodes2[0]["id"] != "manual-pure-1" {
		t.Fatalf("expected only pure manual node after restore, got %+v err=%v", nodes2, err)
	}
	subs2, err := data2.ListAllUserSubscriptions(ctx, 0)
	if err != nil || len(subs2) != 1 || subs2[0].Token != "tok-member-1" || subs2[0].PlanID != "prof-dm-1" {
		t.Fatalf("expected restored userSubscription with PlanID, got %+v err=%v", subs2, err)
	}
	if _, found := cache2.RuntimeGet(repo.RuntimePrefixSubResp + "stale-key"); found {
		t.Fatalf("expected runtime sub_resp cache cleared on restore")
	}
	if _, found := cache2.RuntimeGet(repo.RuntimePrefixShareGrace + "stale-share"); found {
		t.Fatalf("expected runtime share_grace cache cleared on restore")
	}
}

func TestNormalizePayloadRejectsLegacyV1AndV2(t *testing.T) {
	for _, oldVer := range []int{1, 2} {
		_, err := backup.NormalizePayload(map[string]any{
			"version": oldVer,
			"app":     "MiHub",
			"type":    "mihub-backup",
			"data":    map[string]any{},
		})
		if err == nil || !strings.Contains(err.Error(), "不支持的备份版本") {
			t.Fatalf("expected NormalizePayload to reject v%d, got err=%v", oldVer, err)
		}
	}
}

func TestPreRestoreSnapshotBoundedAndEncryptedWithKeyring(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, cache, data, _, _ := setupBackupService(t)
	rawKey, err := secrets.DeriveKey32("backup-snapshot-keyring-secret")
	if err != nil {
		t.Fatalf("DeriveKey32: %v", err)
	}
	kr, err := secrets.NewKeyring(rawKey)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	svc.SetKeyring(kr)

	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-pre-restore",
		"name":    "PreRestoreSub",
		"url":     "https://secret-pre-restore.example/sub?tok=supersecretpre",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"cronSecret": "snap-tok-secret",
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}

	incoming := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
		},
	}
	if _, err := svc.Restore(ctx, incoming, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	entry, found, err := cache.GetEntry(ctx, backup.RestoreSnapshotCacheKey)
	if err != nil || !found || entry == nil {
		t.Fatalf("expected snapshot cache entry, found=%v err=%v", found, err)
	}
	if entry.ExpiresAt == nil {
		t.Fatalf("expected pre-restore snapshot cache entry to have non-nil ExpiresAt TTL")
	}
	remaining := time.Until(time.UnixMilli(*entry.ExpiresAt))
	if remaining < 23*time.Hour || remaining > 25*time.Hour {
		t.Fatalf("expected ~24h TTL on pre-restore snapshot, got %v", remaining)
	}
	if strings.Contains(entry.RawValue, "supersecretpre") || !strings.Contains(entry.RawValue, secrets.CipherPrefix) {
		t.Fatalf("expected keyring-encrypted pre-restore snapshot without plaintext secret, got %s", entry.RawValue)
	}

	snap, snapFound, snapErr := svc.ReadRestoreSnapshot(ctx)
	if snapErr != nil || !snapFound || snap == nil {
		t.Fatalf("ReadRestoreSnapshot: found=%v err=%v", snapFound, snapErr)
	}
	if len(snap.Data.Subscriptions) != 1 || snap.Data.Subscriptions[0]["id"] != "sub-pre-restore" {
		t.Fatalf("unexpected decrypted snapshot subscriptions: %+v", snap.Data.Subscriptions)
	}
}

func TestWebdavXMLPropfindMetadataAndChronologicalPruning(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, _, _, _ := setupBackupService(t)

	type davItem struct {
		body    []byte
		modTime string
	}
	var mu sync.Mutex
	files := map[string]davItem{
		"/MiHub/mihub-backup-z-older.json": {
			body:    []byte(`{"version":3}`),
			modTime: "Mon, 01 Jan 2026 00:00:00 GMT",
		},
		"/MiHub/mihub-backup-a-newer.json": {
			body:    []byte(`{"version":3,"newer":true}`),
			modTime: "Fri, 15 May 2026 12:30:45 GMT",
		},
	}

	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(207)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			// Include a collection directory entry that looks like a .json name to prove <d:collection/> is skipped.
			sb.WriteString(`<d:response><d:href>/MiHub/mihub-backup-dir.json/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
			var keys []string
			for k := range files {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				it := files[k]
				sb.WriteString(fmt.Sprintf(
					`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat><d:propstat><d:prop><d:getetag/></d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat></d:response>`,
					k, len(it.body), it.modTime,
				))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = davItem{
				body:    raw,
				modTime: "Thu, 31 Dec 2026 08:00:00 GMT",
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			delete(files, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"webdavBackup": map[string]any{
			"enabled":          true,
			"endpoint":         davSrv.URL,
			"username":         "user",
			"password":         "pass",
			"remotePath":       "/MiHub",
			"filenameTemplate": "mihub-backup-{datetime}.json",
			"retentionCount":   2,
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}

	entries, err := svc.ListWebdavBackups(ctx)
	if err != nil {
		t.Fatalf("ListWebdavBackups: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 files (collection skipped), got %+v", entries)
	}
	// Must sort by LastModified desc even though "a-newer" < "z-older" alphabetically.
	if entries[0].Name != "mihub-backup-a-newer.json" || entries[0].Size != int64(len(files["/MiHub/mihub-backup-a-newer.json"].body)) || entries[0].LastModified != "2026-05-15T12:30:45Z" {
		t.Fatalf("unexpected newest WebDAV entry: %+v", entries[0])
	}
	if entries[1].Name != "mihub-backup-z-older.json" || entries[1].LastModified != "2026-01-01T00:00:00Z" {
		t.Fatalf("unexpected older WebDAV entry: %+v", entries[1])
	}

	// Running backup with retentionCount=2 must prune z-older (oldest timestamp), keeping the newly uploaded file and a-newer.
	if _, err := svc.RunWebdavBackup(ctx, "manual", "dataOnly"); err != nil {
		t.Fatalf("RunWebdavBackup: %v", err)
	}
	mu.Lock()
	_, olderExists := files["/MiHub/mihub-backup-z-older.json"]
	_, newerExists := files["/MiHub/mihub-backup-a-newer.json"]
	totalCount := len(files)
	mu.Unlock()
	if olderExists || !newerExists || totalCount != 2 {
		t.Fatalf("expected chronological pruning to remove z-older and keep a-newer + latest; older=%v newer=%v total=%d", olderExists, newerExists, totalCount)
	}
}

func TestBackupRestoreSingleTransactionRollbackAtomicity(t *testing.T) {
	ctx := context.Background()
	svc, database, settings, _, data, _, master := setupBackupService(t)

	// Seed baseline state across subscriptions, nodes, profiles, settings, and agent_users.
	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-keep",
		"name":    "KeepSub",
		"url":     "https://keep.example/sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	if err := data.PutManualNode(ctx, map[string]any{
		"id":      "node-keep",
		"name":    "KeepNode",
		"url":     "vless://11111111-1111-1111-1111-111111111111@keep.example:443#Keep",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-keep",
		"name":    "KeepPlan",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "OriginalHub",
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}
	if _, err := master.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"users": map[string]any{
				"usr-keep": map[string]any{"id": "usr-keep", "email": "keep@example.com", "enable": true},
			},
		},
	}); err != nil {
		t.Fatalf("seed master: %v", err)
	}

	// Case 1: Invalid agentMasterState (missing state object) aborts restore BEFORE mutating any table.
	badAgentPayload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "full",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
			"settings":      map[string]any{"fileName": "ShouldRollback"},
			"agentMasterState": map[string]any{
				"notAStateObject": true,
			},
		},
	}
	if _, err := svc.Restore(ctx, badAgentPayload, backup.RestoreOptions{Scope: "full"}); err == nil {
		t.Fatal("expected Restore to fail on invalid agentMasterState")
	}

	// Case 2: Valid agentMasterState, but a SQLite trigger aborts mid-transaction during user_subscriptions insert.
	// Everything written earlier in the SAME transaction (agent_users, subscriptions, profiles, settings) must roll back 100%!
	if _, err := database.Writer.ExecContext(ctx, `
		CREATE TRIGGER fail_user_subs_insert
		BEFORE INSERT ON user_subscriptions
		BEGIN
			SELECT RAISE(ABORT, 'simulated mid-restore failure');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	defer func() {
		_, _ = database.Writer.ExecContext(ctx, `DROP TRIGGER IF EXISTS fail_user_subs_insert`)
	}()

	midFailPayload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "full",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{"id": "sub-new", "name": "NewSub", "url": "https://new.example/sub", "enabled": true},
			},
			"profiles": []any{
				map[string]any{"id": "prof-new", "name": "NewPlan", "enabled": true},
			},
			"userSubscriptions": []any{
				map[string]any{"userId": "usr-new", "planId": "prof-new", "token": "new-tok"},
			},
			"ruleTemplates": []any{},
			"settings":      map[string]any{"fileName": "MutatedMidTx"},
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"users": map[string]any{
						"usr-new": map[string]any{"id": "usr-new", "email": "new@example.com", "enable": true},
					},
				},
			},
		},
	}
	if _, err := svc.Restore(ctx, midFailPayload, backup.RestoreOptions{Scope: "full"}); err == nil {
		t.Fatal("expected Restore to fail when user_subscriptions trigger aborts")
	}

	// Verify 100% rollback of SQLite tables AND in-memory MasterServer state!
	if _, found, _ := data.GetSubscriptionByID(ctx, "sub-keep"); !found {
		t.Fatal("expected sub-keep preserved after mid-transaction rollback")
	}
	if _, found, _ := data.GetSubscriptionByID(ctx, "sub-new"); found {
		t.Fatal("expected sub-new rolled back after mid-transaction failure")
	}
	if _, found, _ := data.GetManualNodeByID(ctx, "node-keep"); !found {
		t.Fatal("expected node-keep preserved after mid-transaction rollback")
	}
	if _, found, _ := data.GetProfileByID(ctx, "prof-keep"); !found {
		t.Fatal("expected prof-keep preserved after mid-transaction rollback")
	}
	if mainCfg, _, _ := settings.GetMap(ctx, repo.SettingsKeyMain); mainCfg["fileName"] != "OriginalHub" {
		t.Fatalf("expected settings[main] rolled back to OriginalHub, got %+v", mainCfg)
	}
	if _, ok := master.GetUserSnapshot("usr-keep"); !ok {
		t.Fatal("expected MasterServer in-memory usr-keep restored on rollback")
	}
	if _, ok := master.GetUserSnapshot("usr-new"); ok {
		t.Fatal("expected MasterServer in-memory usr-new absent on rollback")
	}
}
