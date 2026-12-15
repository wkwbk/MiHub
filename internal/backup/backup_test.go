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

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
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

	svc := backup.NewService(database, settings, cache, data, gb, master)
	svc.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})
	return svc, database, settings, cache, data, gb, master
}

func TestV2BackupSecretPreservationAndDryRun(t *testing.T) {
	ctx := context.Background()
	svc, database, settings, cache, data, _, _ := setupBackupService(t)

	// Target already has 2FA secret, WebDAV password, and an existing sub that will be replaced.
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "OldName",
		"twoFactor": map[string]any{
			"enabled": true,
			"secret":  "TARGET-2FA-SECRET-DO-NOT-OVERWRITE",
		},
		"webdavBackup": map[string]any{
			"enabled":  true,
			"endpoint": "https://dav.target.example",
			"password": "target-secret-password",
		},
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}
	if err := data.PutResource(ctx, map[string]any{
		"id":      "sub-old",
		"name":    "OldSub",
		"url":     "https://old.example/sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource: %v", err)
	}

	// Standard v2 MiHub backup payload containing mixed remote subs + manual nodes + leaked sensitive keys.
	v2Payload := map[string]any{
		"version": 2,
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
				"fileName":      "MigratedSub",
				"myToken":       "migrated-tok",
				"adminPassword": "should-be-stripped",
				"cookieSecret":  "should-be-stripped",
				"twoFactor":     map[string]any{"enabled": false, "secret": "STALE-2FA"},
				"webdavBackup":  map[string]any{"password": "STALE-WD-PASSWORD"},
			},
			"clients": map[string]any{
				"enabled": true,
				"items":   []any{map[string]any{"id": "clash", "name": "Clash"}},
			},
		},
	}

	// 1. Dry-run preview must compute diff without modifying database rows.
	dryRes, err := svc.Restore(ctx, v2Payload, backup.RestoreOptions{DryRun: true})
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
	res, err := svc.Restore(ctx, v2Payload, backup.RestoreOptions{})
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

	// Verify target secrets preserved & incoming sensitive keys stripped.
	afterSettings, _, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap after restore: %v", err)
	}
	if afterSettings["fileName"] != "MigratedSub" {
		t.Fatalf("expected fileName=MigratedSub, got %#v", afterSettings["fileName"])
	}
	if _, leaked := afterSettings["adminPassword"]; leaked {
		t.Fatalf("adminPassword should have been stripped")
	}
	if tf, _ := afterSettings["twoFactor"].(map[string]any); tf["secret"] != "TARGET-2FA-SECRET-DO-NOT-OVERWRITE" {
		t.Fatalf("target twoFactor overwritten: %#v", tf)
	}
	if wd, _ := afterSettings["webdavBackup"].(map[string]any); wd["password"] != "target-secret-password" {
		t.Fatalf("target webdavBackup overwritten: %#v", wd)
	}
}

func TestV2ExportRestoreWithGuestbookAgentStateAndHotBackup(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, data, gb, master := setupBackupService(t)

	if err := data.PutResource(ctx, map[string]any{
		"id":      "sub-1",
		"name":    "Sub1",
		"url":     "https://sub.example/1",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource: %v", err)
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
		t.Fatalf("Export v2: %v", err)
	}
	if exported.Version != 2 || len(exported.Data.Guestbook) != 1 || len(exported.Data.AgentMasterState) == 0 {
		t.Fatalf("unexpected v2 export payload: version=%d gb=%d agentKeys=%d", exported.Version, len(exported.Data.Guestbook), len(exported.Data.AgentMasterState))
	}

	// Restore into a second clean service instance.
	svc2, _, _, _, _, gb2, master2 := setupBackupService(t)
	rawBytes, _ := json.Marshal(exported)
	var rawObj any
	_ = json.Unmarshal(rawBytes, &rawObj)

	res, err := svc2.Restore(ctx, rawObj, backup.RestoreOptions{Scope: "dataAndSettings"})
	if err != nil {
		t.Fatalf("Restore v2 failed: %v", err)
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

	if err := data.PutResource(ctx, map[string]any{
		"id":      "sub-wd",
		"name":    "WebDAVSub",
		"url":     "https://example.com/sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource: %v", err)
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
	files["/MiHub/other-backup-2025-12-31_00-00-00.json"] = []byte(`{"version":2,"type":"mihub-backup","data":{}}`)
	mu.Unlock()
	entriesWithOther, err := svc.ListWebdavBackups(ctx)
	if err != nil || len(entriesWithOther) != 2 {
		t.Fatalf("expected 2 backups ignoring other-backup-*, got %+v err=%v", entriesWithOther, err)
	}

	norm, err := backup.NormalizePayload(map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data":    map[string]any{},
	})
	if err != nil || norm == nil {
		t.Fatalf("NormalizePayload(%q) failed: %v", "mihub-backup", err)
	}
	for _, badType := range []string{"legacy-backup", "misub-backup"} {
		if _, err := backup.NormalizePayload(map[string]any{
			"version": 2,
			"app":     "MiHub",
			"type":    badType,
			"scope":   "dataOnly",
			"data":    map[string]any{},
		}); err == nil {
			t.Fatalf("expected NormalizePayload to reject unrecognized backup type %q", badType)
		}
	}
	if _, err := backup.NormalizePayload(map[string]any{
		"version": 2,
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

	for _, badVer := range []any{nil, -1, 0, 1, 3, 99} {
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
	if got, err := backup.NormalizePayload(map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data":    map[string]any{},
	}); err != nil || got == nil {
		t.Fatalf("expected NormalizePayload to accept version=2, got err=%v", err)
	}

	sanitized := backup.SanitizeSettings(map[string]any{
		"fileName":           "KeepMe",
		"adminPassword":      "strip-admin",
		"cookieSecret":       "strip-cookie",
		"twoFactor":          map[string]any{"enabled": true, "secret": "strip-2fa"},
		"r2Backup":           map[string]any{"secretAccessKey": "strip-r2"},
		"webdavBackup":       map[string]any{"password": "strip-wd"},
		"cronSecret":         "cron-sec",
		"notifications":      map[string]any{"telegram": map[string]any{"botToken": "123:secret"}},
		"telegramPushConfig": map[string]any{"botToken": "tg-sec"},
		"turnstile":          map[string]any{"secretKey": "ts-sec"},
		"shortLink":          map[string]any{"enabled": true, "apiUrl": "https://s.example.com/api", "apiToken": "sl-sec"},
		"externalApi":        map[string]any{"tokens": []any{map[string]any{"token": "ext-sec"}}},
	})
	for _, alwaysStrip := range []string{"adminPassword", "cookieSecret", "twoFactor", "r2Backup", "webdavBackup"} {
		if _, exists := sanitized[alwaysStrip]; exists {
			t.Fatalf("expected SanitizeSettings to strip %q", alwaysStrip)
		}
	}
	for _, intKey := range []string{"cronSecret", "notifications", "telegramPushConfig", "turnstile", "shortLink", "externalApi"} {
		if _, exists := sanitized[intKey]; !exists {
			t.Fatalf("expected SanitizeSettings to preserve integration key %q", intKey)
		}
	}
	if sanitized["fileName"] != "KeepMe" {
		t.Fatalf("expected non-secret fileName preserved, got %v", sanitized["fileName"])
	}
}

func TestV2ExportRestoreIntegrationSettingsPreserved(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, _, _, _ := setupBackupService(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "SourceHub",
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
		"cronSecret": "cron-secret-1",
		"twoFactor": map[string]any{
			"enabled": true,
			"secret":  "SOURCE-2FA-SECRET",
		},
	}); err != nil {
		t.Fatalf("PutJSON source settings: %v", err)
	}

	// dataOnly omits settings completely.
	dataOnlyExport, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export(dataOnly): %v", err)
	}
	if dataOnlyExport.Data.Settings != nil {
		t.Fatalf("expected nil settings in dataOnly export, got %#v", dataOnlyExport.Data.Settings)
	}

	// dataAndSettings includes integration configs/secrets, while still excluding twoFactor.
	fullExport, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataAndSettings"})
	if err != nil {
		t.Fatalf("Export(dataAndSettings): %v", err)
	}
	if _, exists := fullExport.Data.Settings["twoFactor"]; exists {
		t.Fatalf("twoFactor must always be stripped")
	}
	sl, _ := fullExport.Data.Settings["shortLink"].(map[string]any)
	if sl == nil || sl["apiUrl"] != "https://sink.example.com" || sl["apiToken"] != "sink-secret-token" {
		t.Fatalf("expected shortLink preserved in export, got %#v", fullExport.Data.Settings["shortLink"])
	}

	// Overwrite local settings on target, then restore fullExport -> shortLink/turnstile/cronSecret restored, target 2FA kept.
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName":   "TargetHub",
		"shortLink":  map[string]any{"enabled": false, "apiUrl": "", "apiToken": ""},
		"cronSecret": "target-cron",
		"twoFactor":  map[string]any{"enabled": true, "secret": "TARGET-2FA-SECRET"},
	}); err != nil {
		t.Fatalf("PutJSON target settings: %v", err)
	}

	rawFull, err := json.Marshal(fullExport)
	if err != nil {
		t.Fatalf("marshal fullExport: %v", err)
	}
	var genericFull any
	if err := json.Unmarshal(rawFull, &genericFull); err != nil {
		t.Fatalf("unmarshal fullExport: %v", err)
	}
	if _, err := svc.Restore(ctx, genericFull, backup.RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore(fullExport): %v", err)
	}
	restored, _, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap after restore: %v", err)
	}
	restoredSL, _ := restored["shortLink"].(map[string]any)
	if restoredSL == nil || restoredSL["enabled"] != true || restoredSL["apiUrl"] != "https://sink.example.com" || restoredSL["apiToken"] != "sink-secret-token" {
		t.Fatalf("expected shortLink restored, got %#v", restored["shortLink"])
	}
	if restored["cronSecret"] != "cron-secret-1" {
		t.Fatalf("expected cronSecret restored, got %#v", restored["cronSecret"])
	}
	if tf, _ := restored["twoFactor"].(map[string]any); tf["secret"] != "TARGET-2FA-SECRET" {
		t.Fatalf("expected target 2FA preserved, got %#v", tf)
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
	if err := data.PutResource(ctx, map[string]any{
		"id":      "sub-wd-1",
		"name":    "WebdavSub",
		"url":     "https://example.com/wdsub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource: %v", err)
	}

	incSQLite := true
	runRes, err := svc.RunWebdavBackupWithOptions(ctx, "manual", backup.WebdavRunOptions{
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

func TestRestorePreservesGitHubSettingsAndRunsAfterRestoreHook(t *testing.T) {
	ctx := context.Background()
	svc, _, settings, _, _, _, _ := setupBackupService(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "Target",
		"github": map[string]any{
			"token": "ghp_target_keep",
			"proxy": "https://mirror.example.com/",
		},
	}); err != nil {
		t.Fatalf("PutJSON target settings: %v", err)
	}

	var hookCalled bool
	var hookFileName string
	svc.SetAfterRestoreHook(func(_ context.Context, latest map[string]any) {
		hookCalled = true
		hookFileName, _ = latest["fileName"].(string)
	})

	payload := map[string]any{
		"version": 2,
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
	gh, _ := after["github"].(map[string]any)
	if gh == nil || gh["token"] != "ghp_target_keep" || gh["proxy"] != "https://mirror.example.com/" {
		t.Fatalf("expected github config preserved, got %#v", after["github"])
	}
}

func TestBackupExportAndRestoreProfileShortLinks(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, data, _, _ := setupBackupService(t)

	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-sl-1",
		"name":    "ShortLink Profile",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	if err := data.UpsertProfileShortLink(ctx, repo.ProfileShortLinkRecord{
		ProfileID: "prof-sl-1",
		Slug:      "vip-demo",
		ShortURL:  "https://s.example.com/vip-demo",
		TargetURL: "https://panel.example.com/sub/prof-sl-1",
		APIURL:    "https://s.example.com",
	}); err != nil {
		t.Fatalf("UpsertProfileShortLink: %v", err)
	}

	exported, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(exported.Data.ProfileShortLinks) != 1 || exported.Data.ProfileShortLinks[0].Slug != "vip-demo" {
		t.Fatalf("expected 1 exported profile short link, got %+v", exported.Data.ProfileShortLinks)
	}

	rawBytes, err := json.Marshal(exported)
	if err != nil {
		t.Fatalf("Marshal exported: %v", err)
	}
	var exportedMap map[string]any
	if err := json.Unmarshal(rawBytes, &exportedMap); err != nil {
		t.Fatalf("Unmarshal exported: %v", err)
	}
	svc2, _, _, _, data2, _, _ := setupBackupService(t)
	if _, err := svc2.Restore(ctx, exportedMap, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restored, err := data2.ListAllProfileShortLinks(ctx)
	if err != nil {
		t.Fatalf("ListAllProfileShortLinks: %v", err)
	}
	if len(restored) != 1 || restored[0].ProfileID != "prof-sl-1" || restored[0].Slug != "vip-demo" || restored[0].ShortURL != "https://s.example.com/vip-demo" {
		t.Fatalf("unexpected restored profile short links: %+v", restored)
	}
}

func TestV2BackupStripsLegacyAgentNodesAndRoundTripsProfileMembers(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, data, _, _ := setupBackupService(t)

	// Seed a pure manual node plus a stray legacy agent:* row in nodes table.
	if err := data.PutResource(ctx, map[string]any{
		"id":      "manual-pure-1",
		"name":    "Pure Manual",
		"url":     "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#Pure",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource manual: %v", err)
	}
	if err := data.PutResource(ctx, map[string]any{
		"id":      "agent:ib-1:usr-old",
		"name":    "Legacy Agent Node",
		"url":     "vless://22222222-2222-2222-2222-222222222222@1.1.1.1:443#Legacy",
		"source":  "agent",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource legacy agent: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-dm-1",
		"name":    "DualMode Profile",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	if _, err := data.CreateProfileShare(ctx, repo.ProfileShare{
		ID:        "sh-member-1",
		ProfileID: "prof-dm-1",
		Token:     "tok-member-1",
		ShareKind: repo.ShareKindMember,
		MemberID:  "usr-alice",
		Enabled:   true,
	}); err != nil {
		t.Fatalf("CreateProfileShare: %v", err)
	}
	if err := data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{
		ProfileID:      "prof-dm-1",
		MemberID:       "usr-alice",
		PrimaryShareID: "sh-member-1",
	}); err != nil {
		t.Fatalf("UpsertProfileMember: %v", err)
	}

	// Export must exclude agent:* nodes and include profileMembers + member share fields.
	exported, err := svc.Export(ctx, backup.ExportOptions{Scope: "dataOnly"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(exported.Data.Subscriptions) != 1 || exported.Data.Subscriptions[0]["id"] != "manual-pure-1" {
		t.Fatalf("expected exported subscriptions to strip agent:* rows, got %+v", exported.Data.Subscriptions)
	}
	if len(exported.Data.ProfileMembers) != 1 || exported.Data.ProfileMembers[0].MemberID != "usr-alice" {
		t.Fatalf("expected 1 exported profileMember, got %+v", exported.Data.ProfileMembers)
	}
	if len(exported.Data.ProfileShares) != 1 || exported.Data.ProfileShares[0].ShareKind != repo.ShareKindMember || exported.Data.ProfileShares[0].MemberID != "usr-alice" {
		t.Fatalf("expected member shareKind/memberId in export, got %+v", exported.Data.ProfileShares)
	}

	// Restore into a second service with stale caches and verify afterRestore hook fires even on dataOnly.
	svc2, _, _, cache2, data2, _, _ := setupBackupService(t)
	_ = cache2.PutJSON(ctx, repo.CachePrefixSubResp+"stale-key", "stale-body", nil)
	_ = cache2.PutJSON(ctx, repo.CachePrefixShareGrace+"stale-share", "stale-grace", nil)
	hookCalls := 0
	svc2.SetAfterRestoreHook(func(ctx context.Context, settings map[string]any) {
		hookCalls++
	})

	rawBytes, _ := json.Marshal(exported)
	var exportedMap map[string]any
	_ = json.Unmarshal(rawBytes, &exportedMap)
	// Inject a legacy agent:* record into incoming payload to verify Restore strips it as well.
	dataMap := exportedMap["data"].(map[string]any)
	dataMap["subscriptions"] = append(dataMap["subscriptions"].([]any), map[string]any{
		"id":      "agent:ib-9:usr-9",
		"name":    "Injected Legacy Agent Node",
		"url":     "vless://33333333-3333-3333-3333-333333333333@9.9.9.9:443#Injected",
		"enabled": true,
	})

	if _, err := svc2.Restore(ctx, exportedMap, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if hookCalls != 1 {
		t.Fatalf("expected afterRestore hook called once for dataOnly restore, got %d", hookCalls)
	}
	nodes2, err := data2.ListRemoteManualNodes(ctx)
	if err != nil || len(nodes2) != 1 || nodes2[0]["id"] != "manual-pure-1" {
		t.Fatalf("expected only pure manual node after restore, got %+v err=%v", nodes2, err)
	}
	members2, err := data2.ListAllProfileMembers(ctx)
	if err != nil || len(members2) != 1 || members2[0].MemberID != "usr-alice" || members2[0].PrimaryShareID != "sh-member-1" {
		t.Fatalf("expected restored profileMembers, got %+v err=%v", members2, err)
	}
	shares2, err := data2.ListAllProfileShares(ctx)
	if err != nil || len(shares2) != 1 || shares2[0].ShareKind != repo.ShareKindMember || shares2[0].MemberID != "usr-alice" {
		t.Fatalf("expected restored member share, got %+v err=%v", shares2, err)
	}
	if _, found, _ := cache2.GetEntry(ctx, repo.CachePrefixSubResp+"stale-key"); found {
		t.Fatalf("expected sub_resp cache cleared on restore")
	}
	if _, found, _ := cache2.GetEntry(ctx, repo.CachePrefixShareGrace+"stale-share"); found {
		t.Fatalf("expected share_grace cache cleared on restore")
	}
}
