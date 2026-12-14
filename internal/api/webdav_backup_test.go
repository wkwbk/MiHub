package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWebdavBackupSecretsSQLiteAndDeleteEndpoints(t *testing.T) {
	instance := startBatch3App(t)
	base := instance.BaseURL()
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}

	var mu sync.Mutex
	davFiles := make(map[string][]byte)
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(207)
			var keys []string
			for k := range davFiles {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			for _, k := range keys {
				sb.WriteString(fmt.Sprintf(`<d:response><d:href>%s</d:href></d:response>`, k))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			davFiles[r.URL.Path] = raw
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			raw, ok := davFiles[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(raw)
		case http.MethodDelete:
			delete(davFiles, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davSrv.Close()

	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"shortLink": map[string]any{
			"enabled":  true,
			"provider": "sink",
			"apiUrl":   "https://wd-http.example.com",
			"apiToken": "wd-http-token",
		},
		"webdavBackup": map[string]any{
			"enabled":          true,
			"endpoint":         davSrv.URL,
			"username":         "user",
			"password":         "pass",
			"remotePath":       "/MiHub",
			"filenameTemplate": "mihub-backup-{datetime}.json",
			"backupScope":      "dataOnly",
			"retentionCount":   5,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings: %d %s", resp.StatusCode, string(body))
	}

	// Run WebDAV backup with live scope + includeSqliteBackup overrides.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/run", adminH, map[string]any{
		"scope":               "dataAndSettings",
		"includeSqliteBackup": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webdav run failed: %d %s", resp.StatusCode, string(body))
	}
	var runOut map[string]any
	if err := json.Unmarshal(body, &runOut); err != nil {
		t.Fatalf("unmarshal runOut: %v", err)
	}
	jsonFile, _ := runOut["file"].(string)
	sqliteFile, _ := runOut["sqliteFile"].(string)
	if !strings.HasSuffix(jsonFile, ".json") || !strings.HasSuffix(sqliteFile, ".db.gz") {
		t.Fatalf("expected json and sqlite file paths, got %#v", runOut)
	}

	// Mutate shortLink, restore from WebDAV JSON, verify shortLink synced.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"shortLink": map[string]any{"enabled": false, "apiUrl": "", "apiToken": ""},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear shortLink: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/restore", adminH, map[string]any{
		"file":  jsonFile,
		"scope": "dataAndSettings",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webdav restore failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/settings", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "https://wd-http.example.com") || !strings.Contains(string(body), `"hasToken":true`) {
		t.Fatalf("expected shortLink synced after WebDAV restore, got %d %s", resp.StatusCode, string(body))
	}

	// Standalone SQLite upload endpoint.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/sqlite", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), ".db.gz") {
		t.Fatalf("webdav sqlite upload failed: %d %s", resp.StatusCode, string(body))
	}

	// List includes both json and sqlite entries.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/backup/webdav/list", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"sqlite"`) || !strings.Contains(string(body), `"kind":"json"`) {
		t.Fatalf("webdav list missing expected kinds: %d %s", resp.StatusCode, string(body))
	}

	// Raw download endpoint for .db.gz.
	dlReq, _ := http.NewRequest(http.MethodGet, base+"/api/backup/webdav/download?file="+url.QueryEscape(sqliteFile), nil)
	dlReq.Header.Set("Authorization", "Bearer test-desktop-token")
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("webdav download request failed: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || dlResp.Header.Get("Content-Type") != "application/gzip" {
		t.Fatalf("webdav download unexpected status=%d ct=%q", dlResp.StatusCode, dlResp.Header.Get("Content-Type"))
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
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/delete", adminH, map[string]any{
		"file": sqliteFile,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("webdav delete failed: %d %s", resp.StatusCode, string(body))
	}
}
