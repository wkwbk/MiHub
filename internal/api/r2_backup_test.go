package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
)

func TestR2BackupHTTPSettingsAndCronEndpoints(t *testing.T) {
	instance := startBatch3App(t)
	base := instance.BaseURL()
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}

	type mockObj struct {
		body         []byte
		lastModified string
	}
	var mu sync.Mutex
	r2Files := make(map[string]mockObj)
	r2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/mihub-test"), "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if key == "" && r.URL.Query().Get("list-type") == "2" {
				type objXML struct {
					Key          string `xml:"Key"`
					LastModified string `xml:"LastModified"`
					Size         int64  `xml:"Size"`
				}
				var list struct {
					XMLName  xml.Name `xml:"ListBucketResult"`
					Contents []objXML `xml:"Contents"`
				}
				var keys []string
				for k := range r2Files {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				for _, k := range keys {
					list.Contents = append(list.Contents, objXML{
						Key:          k,
						LastModified: r2Files[k].lastModified,
						Size:         int64(len(r2Files[k].body)),
					})
				}
				w.Header().Set("Content-Type", "application/xml")
				_ = xml.NewEncoder(w).Encode(list)
				return
			}
			obj, ok := r2Files[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(obj.body)
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			r2Files[key] = mockObj{
				body:         raw,
				lastModified: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(r2Files, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer r2Srv.Close()

	// 1. Save R2 settings and verify secret redaction & preservation on blank save.
	r2Cfg := map[string]any{
		"enabled":          true,
		"endpoint":         r2Srv.URL,
		"region":           "auto",
		"bucket":           "mihub-test",
		"accessKeyId":      "ak-http-1",
		"secretAccessKey":  "sk-http-secret",
		"prefix":           "MiHub",
		"filenameTemplate": "mihub-backup-{datetime}.json",
		"backupScope":      "dataAndSettings",
		"autoBackup":       true,
		"interval":         "daily",
		"retentionCount":   5,
	}
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"cronSecret": "cron-r2-secret",
		"r2Backup":   r2Cfg,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings: %d %s", resp.StatusCode, string(body))
	}

	// GET /api/settings must redact secretAccessKey and expose hasSecretAccessKey=true.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/settings", adminH, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get settings: %d %s", resp.StatusCode, string(body))
	}
	if strings.Contains(string(body), "sk-http-secret") || !strings.Contains(string(body), `"hasSecretAccessKey":true`) {
		t.Fatalf("expected secretAccessKey redacted in /api/settings, got %s", string(body))
	}

	// GET /api/data must omit r2Backup altogether.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/data", adminH, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "r2Backup") {
		t.Fatalf("expected /api/data to omit r2Backup, got %d %s", resp.StatusCode, string(body))
	}

	// Saving settings with blank secretAccessKey must preserve existing secret.
	r2Blank := map[string]any{}
	for k, v := range r2Cfg {
		r2Blank[k] = v
	}
	r2Blank["secretAccessKey"] = ""
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"r2Backup": r2Blank,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save blank secret settings: %d %s", resp.StatusCode, string(body))
	}

	// Seed 1 subscription.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name":    "R2HttpSub",
		"url":     "https://example.com/r2",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sub: %d %s", resp.StatusCode, string(body))
	}

	// 2. Test R2 connection using saved secret (blank in payload).
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/test", adminH, r2Blank)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("r2 test failed: %d %s", resp.StatusCode, string(body))
	}

	// 3. Run R2 backup, list, restore, delete.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/run", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("r2 run failed: %d %s", resp.StatusCode, string(body))
	}
	var fileKey string
	mu.Lock()
	for k := range r2Files {
		fileKey = k
	}
	mu.Unlock()
	if fileKey == "" {
		t.Fatalf("expected file uploaded to mock R2")
	}

	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/backup/r2/list", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), fileKey) {
		t.Fatalf("r2 list failed: %d %s", resp.StatusCode, string(body))
	}

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/restore", adminH, map[string]any{
		"file":  fileKey,
		"scope": "dataOnly",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("r2 restore failed: %d %s", resp.StatusCode, string(body))
	}

	// 4. Cron /cron/backup?target=r2&force=1
	cronH := map[string]string{"Authorization": "Bearer cron-r2-secret"}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/cron/backup?target=r2&force=1", cronH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"skipped":false`) || !strings.Contains(string(body), `"r2"`) {
		t.Fatalf("/cron/backup?target=r2 failed: %d %s", resp.StatusCode, string(body))
	}

	// 5. Delete R2 object via API.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/delete", adminH, map[string]any{
		"file": fileKey,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("r2 delete failed: %d %s", resp.StatusCode, string(body))
	}

	// 6. Integration secrets sync (shortLink) + SQLite hot backup upload + raw download + delete via HTTP.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"shortLink": map[string]any{
			"enabled":  true,
			"provider": "sink",
			"apiUrl":   "https://short.http.example",
			"apiToken": "http-sl-token",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save shortLink settings: %d %s", resp.StatusCode, string(body))
	}

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/run", adminH, map[string]any{
		"scope":               "dataAndSettings",
		"includeSqliteBackup": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("r2 run with secrets + sqlite failed: %d %s", resp.StatusCode, string(body))
	}
	var runOut map[string]any
	if err := json.Unmarshal(body, &runOut); err != nil {
		t.Fatalf("unmarshal runOut: %v", err)
	}
	jsonKey, _ := runOut["file"].(string)
	sqliteKey, _ := runOut["sqliteFile"].(string)
	if !strings.HasSuffix(jsonKey, ".json") || !strings.HasSuffix(sqliteKey, ".db.gz") {
		t.Fatalf("expected json and sqlite keys, got %#v", runOut)
	}

	// Overwrite shortLink, then restore from R2 JSON backup and verify shortLink restored.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"shortLink": map[string]any{"enabled": false, "apiUrl": "", "apiToken": ""},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear shortLink: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/restore", adminH, map[string]any{
		"file":  jsonKey,
		"scope": "dataAndSettings",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("r2 restore with secrets failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/settings", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "https://short.http.example") || !strings.Contains(string(body), `"hasToken":true`) {
		t.Fatalf("expected shortLink synced after R2 restore, got %d %s", resp.StatusCode, string(body))
	}

	// Standalone SQLite upload endpoint.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/sqlite", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), ".db.gz") {
		t.Fatalf("r2 sqlite upload failed: %d %s", resp.StatusCode, string(body))
	}

	// Raw download endpoint for .db.gz.
	dlReq, _ := http.NewRequest(http.MethodGet, base+"/api/backup/r2/download?file="+url.QueryEscape(sqliteKey), nil)
	dlReq.Header.Set("Authorization", "Bearer test-desktop-token")
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("r2 download request failed: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || dlResp.Header.Get("Content-Type") != "application/gzip" {
		t.Fatalf("r2 download unexpected status=%d ct=%q", dlResp.StatusCode, dlResp.Header.Get("Content-Type"))
	}
	gz, err := gzip.NewReader(bytes.NewReader(dlBytes))
	if err != nil {
		t.Fatalf("downloaded .db.gz invalid gzip: %v", err)
	}
	dbHdr := make([]byte, 16)
	_, _ = io.ReadFull(gz, dbHdr)
	_ = gz.Close()
	if string(dbHdr) != "SQLite format 3\x00" {
		t.Fatalf("downloaded .db.gz missing SQLite header: %q", string(dbHdr))
	}

	// Delete .db.gz via API.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/r2/delete", adminH, map[string]any{
		"file": sqliteKey,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("r2 delete sqlite failed: %d %s", resp.StatusCode, string(body))
	}
}

func TestBackupRestoreRefreshesSessionCookieAndPanelBasePath(t *testing.T) {
	instance := startBatch3App(t)
	base := instance.BaseURL()

	// Seed a mock R2 server with a dataAndSettings backup whose authSettings and panelBasePath differ.
	restoredHash, err := auth.HashPasswordArgon2id("restored-backup-pass-123")
	if err != nil {
		t.Fatalf("HashPasswordArgon2id: %v", err)
	}
	const r2Key = "MiHub/mihub-backup-restore-session.json"
	var r2BackupBytes []byte
	r2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/mihub-test"), "/") == r2Key {
			_, _ = w.Write(r2BackupBytes)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer r2Srv.Close()

	r2Cfg := map[string]any{
		"enabled":         true,
		"endpoint":        r2Srv.URL,
		"region":          "auto",
		"bucket":          "mihub-test",
		"accessKeyId":     "ak-http-1",
		"secretAccessKey": "sk-http-secret",
		"prefix":          "MiHub",
	}
	r2BackupPayload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
			"settings": map[string]any{
				"panelBasePath": "/m-restored99",
				"r2Backup":      r2Cfg,
			},
			"authSettings": map[string]any{
				"passwordHash": restoredHash,
				"cookieSecret": "restored-cookie-secret-99999999999999999999999999999999",
				"workerToken":  "test-worker-token",
			},
		},
	}
	r2BackupBytes, err = json.Marshal(r2BackupPayload)
	if err != nil {
		t.Fatalf("marshal r2 backup: %v", err)
	}

	// Configure R2 settings via admin bearer token.
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"r2Backup": r2Cfg,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save r2 settings: %d %s", resp.StatusCode, string(body))
	}

	// 1. Desktop client bootstraps via /_desktop/bootstrap on default /panel and receives auth_session cookie.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	cookieClient := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	nonce, err := instance.AuthService().IssueDesktopBootstrapNonce()
	if err != nil {
		t.Fatalf("IssueDesktopBootstrapNonce: %v", err)
	}
	bootResp, err := cookieClient.Get(base + "/_desktop/bootstrap?nonce=" + nonce)
	if err != nil {
		t.Fatalf("GET /_desktop/bootstrap: %v", err)
	}
	_ = bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 from /_desktop/bootstrap, got %d", bootResp.StatusCode)
	}

	baseURLParsed, _ := url.Parse(base)
	var oldCookie *http.Cookie
	for _, c := range jar.Cookies(baseURLParsed) {
		if c.Name == auth.CookieName {
			oldCookie = &http.Cookie{Name: c.Name, Value: c.Value}
			break
		}
	}
	if oldCookie == nil || oldCookie.Value == "" {
		t.Fatalf("expected %s cookie after bootstrap", auth.CookieName)
	}

	settingsPageResp, err := cookieClient.Get(base + "/panel/settings")
	if err != nil {
		t.Fatalf("GET /panel/settings: %v", err)
	}
	_ = settingsPageResp.Body.Close()
	if settingsPageResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /panel/settings before restore, got %d", settingsPageResp.StatusCode)
	}

	postJSONWithJar := func(client *http.Client, path string, payload any) (*http.Response, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, reqErr := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(raw))
		if reqErr != nil {
			t.Fatalf("NewRequest %s: %v", path, reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		rResp, doErr := client.Do(req)
		if doErr != nil {
			t.Fatalf("Do %s: %v", path, doErr)
		}
		defer rResp.Body.Close()
		out := make(map[string]any)
		_ = json.NewDecoder(rResp.Body).Decode(&out)
		return rResp, out
	}

	// 2 & 3. Restore from R2 via cookie auth -> rotates auth_session cookie and returns new panelBasePath.
	restoreResp, restoreRes := postJSONWithJar(cookieClient, "/api/backup/r2/restore", map[string]any{
		"file": r2Key,
	})
	if restoreResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on r2 restore, got %d %#v", restoreResp.StatusCode, restoreRes)
	}
	if cc := restoreResp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}
	if restoreRes["panelBasePath"] != "/m-restored99" {
		t.Fatalf("expected panelBasePath '/m-restored99', got %#v", restoreRes["panelBasePath"])
	}
	if restoreRes["sessionRefreshed"] != true {
		t.Fatalf("expected sessionRefreshed=true, got %#v", restoreRes["sessionRefreshed"])
	}
	var refreshedCookie *http.Cookie
	for _, c := range restoreResp.Cookies() {
		if c.Name == auth.CookieName {
			refreshedCookie = c
			break
		}
	}
	if refreshedCookie == nil || refreshedCookie.Value == "" || refreshedCookie.Value == oldCookie.Value {
		t.Fatalf("expected a new refreshed %s cookie in response, got %+v", auth.CookieName, refreshedCookie)
	}

	// 4. Navigating with the jar's refreshed cookie to /m-restored99/settings succeeds with 200 (not 404).
	newPageResp, err := cookieClient.Get(base + "/m-restored99/settings")
	if err != nil {
		t.Fatalf("GET /m-restored99/settings: %v", err)
	}
	_ = newPageResp.Body.Close()
	if newPageResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /m-restored99/settings with refreshed cookie, got %d", newPageResp.StatusCode)
	}

	// 5. Old cookie from before restore must be rejected (404 on panel route, 401 on /api/settings).
	noJarClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	oldPageReq, _ := http.NewRequest(http.MethodGet, base+"/m-restored99/settings", nil)
	oldPageReq.AddCookie(oldCookie)
	oldPageResp, err := noJarClient.Do(oldPageReq)
	if err != nil {
		t.Fatalf("GET /m-restored99/settings with old cookie: %v", err)
	}
	_ = oldPageResp.Body.Close()
	if oldPageResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 with revoked old cookie on /m-restored99/settings, got %d", oldPageResp.StatusCode)
	}

	oldAPIReq, _ := http.NewRequest(http.MethodGet, base+"/api/settings", nil)
	oldAPIReq.AddCookie(oldCookie)
	oldAPIResp, err := noJarClient.Do(oldAPIReq)
	if err != nil {
		t.Fatalf("GET /api/settings with old cookie: %v", err)
	}
	_ = oldAPIResp.Body.Close()
	if oldAPIResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with revoked old cookie on /api/settings, got %d", oldAPIResp.StatusCode)
	}

	// 6. dataOnly restore does NOT refresh auth_session cookie and keeps current panelBasePath.
	dataOnlyResp, dataOnlyRes := postJSONWithJar(cookieClient, "/api/backup/r2/restore", map[string]any{
		"file":  r2Key,
		"scope": "dataOnly",
	})
	if dataOnlyResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on dataOnly r2 restore, got %d %#v", dataOnlyResp.StatusCode, dataOnlyRes)
	}
	if dataOnlyRes["panelBasePath"] != "/m-restored99" {
		t.Fatalf("expected panelBasePath '/m-restored99' on dataOnly restore, got %#v", dataOnlyRes["panelBasePath"])
	}
	if _, hasRefreshed := dataOnlyRes["sessionRefreshed"]; hasRefreshed {
		t.Fatalf("did not expect sessionRefreshed on dataOnly restore, got %#v", dataOnlyRes)
	}
	for _, c := range dataOnlyResp.Cookies() {
		if c.Name == auth.CookieName {
			t.Fatalf("did not expect Set-Cookie %s on dataOnly restore", auth.CookieName)
		}
	}

	// 7. Local /api/backup/restore: dryRun=true does not emit panelBasePath or refresh cookie;
	// non-dryRun with changed authSettings + panelBasePath does refresh cookie and returns new panelBasePath.
	localPayload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
			"settings": map[string]any{
				"panelBasePath": "/m-local77",
			},
			"authSettings": map[string]any{
				"passwordHash": restoredHash,
				"cookieSecret": "local-restored-cookie-secret-888888888888888888888888888",
				"workerToken":  "test-worker-token",
			},
		},
	}

	dryResp, dryRes := postJSONWithJar(cookieClient, "/api/backup/restore", map[string]any{
		"payload": localPayload,
		"dryRun":  true,
	})
	if dryResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on dryRun local restore, got %d %#v", dryResp.StatusCode, dryRes)
	}
	if _, hasPBP := dryRes["panelBasePath"]; hasPBP {
		t.Fatalf("did not expect panelBasePath on dryRun restore, got %#v", dryRes)
	}
	if _, hasRefreshed := dryRes["sessionRefreshed"]; hasRefreshed {
		t.Fatalf("did not expect sessionRefreshed on dryRun restore, got %#v", dryRes)
	}
	for _, c := range dryResp.Cookies() {
		if c.Name == auth.CookieName {
			t.Fatalf("did not expect Set-Cookie %s on dryRun restore", auth.CookieName)
		}
	}

	localResp, localRes := postJSONWithJar(cookieClient, "/api/backup/restore", map[string]any{
		"payload": localPayload,
	})
	if localResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on local restore, got %d %#v", localResp.StatusCode, localRes)
	}
	if cc := localResp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control no-store on local restore, got %q", cc)
	}
	if localRes["panelBasePath"] != "/m-local77" || localRes["sessionRefreshed"] != true {
		t.Fatalf("expected panelBasePath='/m-local77' & sessionRefreshed=true, got %#v", localRes)
	}
	localPageResp, err := cookieClient.Get(base + "/m-local77/settings")
	if err != nil {
		t.Fatalf("GET /m-local77/settings: %v", err)
	}
	_ = localPageResp.Body.Close()
	if localPageResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /m-local77/settings after local restore, got %d", localPageResp.StatusCode)
	}
}
