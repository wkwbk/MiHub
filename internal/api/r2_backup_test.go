package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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
