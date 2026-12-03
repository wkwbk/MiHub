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
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/db"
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
	svc.SetWebdavTestOptions(backup.WebdavTestOptions{AllowPrivateForTest: true})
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
			sort.Strings(names)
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
	if _, err := backup.NormalizePayload(map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "legacy-backup",
		"scope":   "dataOnly",
		"data":    map[string]any{},
	}); err == nil {
		t.Fatalf("expected NormalizePayload to reject unrecognized backup type")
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

	for _, badVer := range []int{0, 1, -1, 3, 99} {
		if _, err := backup.NormalizePayload(map[string]any{
			"version": badVer,
			"app":     "MiHub",
			"type":    "mihub-backup",
			"scope":   "dataOnly",
			"data":    map[string]any{},
		}); err == nil {
			t.Fatalf("expected NormalizePayload to reject unsupported version %d", badVer)
		}
	}
	if _, err := backup.NormalizePayload(map[string]any{
		"app":   "MiHub",
		"type":  "mihub-backup",
		"scope": "dataOnly",
		"data":  map[string]any{},
	}); err == nil {
		t.Fatalf("expected NormalizePayload to reject payload without version")
	}

	sanitized := backup.SanitizeSettings(map[string]any{
		"fileName":           "KeepMe",
		"cronSecret":         "cron-sec",
		"notifications":      map[string]any{"telegram": map[string]any{"botToken": "123:secret"}},
		"telegramPushConfig": map[string]any{"botToken": "tg-sec"},
		"turnstile":          map[string]any{"secretKey": "ts-sec"},
		"shortLink":          map[string]any{"apiToken": "sl-sec"},
		"externalApi":        map[string]any{"tokens": []any{map[string]any{"token": "ext-sec"}}},
	})
	for _, secretKey := range []string{"cronSecret", "notifications", "telegramPushConfig", "turnstile", "shortLink", "externalApi"} {
		if _, exists := sanitized[secretKey]; exists {
			t.Fatalf("expected SanitizeSettings to strip %q", secretKey)
		}
	}
	if sanitized["fileName"] != "KeepMe" {
		t.Fatalf("expected non-secret fileName preserved, got %v", sanitized["fileName"])
	}
}
