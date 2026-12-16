package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

func doReqWithHeaders(t *testing.T, method, url string, headers map[string]string, body any) (*http.Response, []byte) {
	t.Helper()
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("NewRequest(%s %s): %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, url, err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read body(%s %s): %v", method, url, err)
	}
	return resp, b
}

func TestBatch3ExternalAPIAllRoutesAndAuth(t *testing.T) {
	inst := startBatch3App(t)
	base := inst.BaseURL()

	// Mock upstream subscription server.
	rawNodes := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#Ext-HK1",
		"trojan://pass123@1.1.1.1:443#Ext-US2",
	}, "\n")
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1893456000")
		_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString([]byte(rawNodes)))
	}))
	defer upSrv.Close()

	// 1. Disabled by default -> 403.
	resp, body := doReqWithHeaders(t, http.MethodGet, base+"/api/ext/v1/subscriptions", nil, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when externalApi disabled, got %d body=%s", resp.StatusCode, string(body))
	}

	// Enable External API in settings via admin auth.
	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"name": "ci", "token": "ext-secret-1"},
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable externalApi failed: %d %s", resp.StatusCode, string(body))
	}

	// 2. Missing / wrong Bearer -> 401.
	resp, _ = doReqWithHeaders(t, http.MethodGet, base+"/api/ext/v1/subscriptions", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 missing token, got %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodGet, base+"/api/ext/v1/subscriptions", map[string]string{
		"Authorization": "Bearer wrong-token",
	}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong token, got %d", resp.StatusCode)
	}

	extH := map[string]string{"Authorization": "Bearer ext-secret-1"}

	// 3. Unknown route -> 404, unsupported method -> 405.
	resp, _ = doReqWithHeaders(t, http.MethodGet, base+"/api/ext/v1/unknown", extH, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 unknown route, got %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPut, base+"/api/ext/v1/subscriptions", extH, map[string]any{})
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 unsupported method, got %d", resp.StatusCode)
	}

	// 4. Validate + Create + List + Filter + Patch + Refresh subscription.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/subscriptions/validate", extH, map[string]any{
		"url": upSrv.URL + "/sub",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext validate sub failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/subscriptions", extH, map[string]any{
		"name":    "ExtAirport",
		"url":     upSrv.URL + "/sub",
		"tags":    []string{"hk", "fast"},
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("ext create sub failed: %d %s", resp.StatusCode, string(body))
	}
	var subCreate struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	_ = json.Unmarshal(body, &subCreate)
	subID, _ := subCreate.Data["id"].(string)
	if subID == "" {
		t.Fatalf("missing subID in %s", string(body))
	}

	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/ext/v1/subscriptions?tag=hk&enabled=true", extH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), subID) {
		t.Fatalf("ext list sub failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPatch, base+"/api/ext/v1/subscriptions/"+subID, extH, map[string]any{
		"name": "ExtAirport-Updated",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ExtAirport-Updated") {
		t.Fatalf("ext patch sub failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/subscriptions/"+subID+"/refresh", extH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"nodeCount":2`) {
		t.Fatalf("ext refresh sub failed: %d %s", resp.StatusCode, string(body))
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/subscriptions/batch-refresh", extH, map[string]any{})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty batch-refresh, got %d", resp.StatusCode)
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/subscriptions/batch-refresh", extH, map[string]any{
		"subscriptionIds": []string{subID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext batch-refresh failed: %d %s", resp.StatusCode, string(body))
	}

	// 5. Manual node validate, invalid 400, create, get, patch.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/manual-nodes/validate", extH, map[string]any{
		"url": "ss://YWVzLTEyOC1nY206cGFzcw@2.2.2.2:8388#Manual-SS",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext validate node failed: %d %s", resp.StatusCode, string(body))
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/manual-nodes", extH, map[string]any{
		"name": "BadNode",
		"url":  "https://not-a-proxy-uri.example",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid manual node scheme, got %d", resp.StatusCode)
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/manual-nodes", extH, map[string]any{
		"name": "ManualSS",
		"url":  "ss://YWVzLTEyOC1nY206cGFzcw@2.2.2.2:8388#Manual-SS",
		"tags": []string{"manual"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("ext create manual node failed: %d %s", resp.StatusCode, string(body))
	}
	var mnCreate struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(body, &mnCreate)
	nodeID, _ := mnCreate.Data["id"].(string)

	resp, body = doReqWithHeaders(t, http.MethodPatch, base+"/api/ext/v1/manual-nodes/"+nodeID, extH, map[string]any{
		"name": "ManualSS-2",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ManualSS-2") {
		t.Fatalf("ext patch manual node failed: %d %s", resp.StatusCode, string(body))
	}

	// 6. Profile create, ref add/remove, preview, refresh, delete cascade checks.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/profiles", extH, map[string]any{
		"name":            "ExtProfile",
		"linkId":          "extprof",
		"subscriptionIds": []string{subID},
		"manualNodeIds":   []string{nodeID},
		"target":          "clash",
		"enabled":         true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("ext create profile failed: %d %s", resp.StatusCode, string(body))
	}
	var profCreate struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(body, &profCreate)
	profID, _ := profCreate.Data["id"].(string)

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/profiles/"+profID+"/preview", extH, map[string]any{
		"target": "clash",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"subscriptions":1`) || !strings.Contains(string(body), `"ManualSS-2"`) {
		t.Fatalf("ext preview failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/profiles/"+profID+"/refresh", extH, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext refresh profile failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodDelete, base+"/api/ext/v1/profiles/"+profID+"/manual-nodes", extH, map[string]any{
		"manualNodeIds": []string{nodeID},
	})
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), nodeID) {
		t.Fatalf("ext remove profile manual-node failed: %d %s", resp.StatusCode, string(body))
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/profiles/"+profID+"/manual-nodes", extH, map[string]any{
		"manualNodeIds": []string{nodeID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext re-add profile manual-node failed: %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodDelete, base+"/api/ext/v1/profiles/"+profID+"/subscriptions", extH, map[string]any{
		"subscriptionIds": []string{subID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext remove profile sub failed: %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/ext/v1/profiles/"+profID+"/subscriptions", extH, map[string]any{
		"subscriptionIds": []string{subID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ext re-add profile sub failed: %d", resp.StatusCode)
	}

	// Deletes & 404 verification.
	for _, delPath := range []string{
		"/api/ext/v1/profiles/" + profID,
		"/api/ext/v1/manual-nodes/" + nodeID,
		"/api/ext/v1/subscriptions/" + subID,
	} {
		resp, _ = doReqWithHeaders(t, http.MethodDelete, base+delPath, extH, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("delete %s failed: %d", delPath, resp.StatusCode)
		}
		resp, _ = doReqWithHeaders(t, http.MethodGet, base+delPath, extH, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 after delete on %s, got %d", delPath, resp.StatusCode)
		}
	}
}

func TestBatch3BackupAndWebdavHTTPEndpoints(t *testing.T) {
	inst := startBatch3App(t)
	base := inst.BaseURL()
	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	var mu sync.Mutex
	davFiles := map[string][]byte{}
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			davFiles[r.URL.Path] = b
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(207)
			var names []string
			for p := range davFiles {
				names = append(names, p)
			}
			slices.Sort(names)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
			for _, p := range names {
				sb.WriteString(fmt.Sprintf(`<d:response><d:href>%s</d:href></d:response>`, p))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		case http.MethodGet:
			if b, ok := davFiles[r.URL.Path]; ok {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(b)
				return
			}
			http.NotFound(w, r)
		case http.MethodDelete:
			delete(davFiles, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer davSrv.Close()

	// Seed WebDAV config and 1 subscription.
	wdCfg := map[string]any{
		"enabled":          true,
		"endpoint":         davSrv.URL,
		"username":         "admin",
		"password":         "pw123",
		"remotePath":       "/MiHub",
		"filenameTemplate": "mihub-backup-{datetime}.json",
		"backupScope":      "dataAndSettings",
		"retentionCount":   5,
	}
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"fileName":     "HTTPBackupTest",
		"webdavBackup": wdCfg,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name":    "SubOne",
		"url":     "https://example.com/sub1",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sub failed: %d %s", resp.StatusCode, string(body))
	}

	// 1. Export v2 JSON via HTTP.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/export", adminH, map[string]any{
		"scope": "dataAndSettings",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup export failed: %d %s", resp.StatusCode, string(body))
	}
	var expResp struct {
		Success    bool           `json:"success"`
		ExportData map[string]any `json:"exportData"`
	}
	_ = json.Unmarshal(body, &expResp)
	if !expResp.Success || expResp.ExportData == nil || expResp.ExportData["version"] != float64(3) {
		t.Fatalf("invalid export response (expected version=3): %s", string(body))
	}

	// 2. DryRun restore.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/restore", adminH, map[string]any{
		"payload": expResp.ExportData,
		"dryRun":  true,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"dryRun":true`) {
		t.Fatalf("dryRun restore failed: %d %s", resp.StatusCode, string(body))
	}

	// 3. WebDAV test, run, list, restore via HTTP.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/test", adminH, wdCfg)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webdav test failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/run", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webdav run failed: %d %s", resp.StatusCode, string(body))
	}
	var runResp struct {
		Success bool   `json:"success"`
		File    string `json:"file"`
	}
	_ = json.Unmarshal(body, &runResp)
	if !runResp.Success || runResp.File == "" {
		t.Fatalf("unexpected webdav run resp: %s", string(body))
	}

	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/backup/webdav/list", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), runResp.File) {
		t.Fatalf("webdav list failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/backup/webdav/restore", adminH, map[string]any{
		"file":  runResp.File,
		"scope": "dataOnly",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("webdav restore failed: %d %s", resp.StatusCode, string(body))
	}

	// 4. SQLite gzip hot backup download.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/backup/sqlite", adminH, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sqlite backup failed: %d %s", resp.StatusCode, string(body))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("expected application/gzip, got %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, ".db.gz") {
		t.Fatalf("expected .db.gz Content-Disposition, got %q", cd)
	}
	gr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gr.Close()
	sqliteRaw, err := io.ReadAll(gr)
	if err != nil || !bytes.HasPrefix(sqliteRaw, []byte("SQLite format 3\x00")) {
		t.Fatalf("invalid gunzipped sqlite db (len=%d err=%v)", len(sqliteRaw), err)
	}
}

func TestToolsParseNodeAndExportClashHTTPEndpoints(t *testing.T) {
	inst := startBatch3App(t)
	base := inst.BaseURL()
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}

	vlessURL := "vless://11111111-1111-4111-8111-111111111111@cdn.example.com:443?encryption=none&security=tls&type=ws&host=ws.example.com&path=%2Fws#NodeOne"
	// 1. Admin parse-node
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/tools/parse-node", adminH, map[string]any{
		"url":  vlessURL,
		"name": "Custom Node",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse-node failed: %d %s", resp.StatusCode, string(body))
	}
	var parseResp struct {
		Success bool `json:"success"`
		Data    struct {
			Parsed   bool           `json:"parsed"`
			Name     string         `json:"name"`
			Protocol string         `json:"protocol"`
			Server   string         `json:"server"`
			Port     int            `json:"port"`
			Proxy    map[string]any `json:"proxy"`
			YAML     string         `json:"yaml"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parseResp); err != nil || !parseResp.Success || !parseResp.Data.Parsed {
		t.Fatalf("unexpected parse-node response: %s", string(body))
	}
	if parseResp.Data.Name != "Custom Node" || parseResp.Data.Protocol != "VLESS" || parseResp.Data.Server != "cdn.example.com" || parseResp.Data.Port != 443 {
		t.Fatalf("unexpected parsed node metadata: %+v", parseResp.Data)
	}
	if !strings.Contains(parseResp.Data.YAML, "type: vless") || parseResp.Data.Proxy["type"] != "vless" {
		t.Fatalf("expected vless YAML/proxy payload, got yaml=%q proxy=%v", parseResp.Data.YAML, parseResp.Data.Proxy)
	}

	// 2. Unsupported scheme returns parsed=false gracefully (even for unauthenticated caller when public page enabled)
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/parse-node", nil, map[string]any{
		"url": "naive+https://user:pass@naive.example.com:443#NaiveNode",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"parsed":false`) {
		t.Fatalf("expected parsed=false for unsupported naive+https, got %d %s", resp.StatusCode, string(body))
	}

	// 3. When enablePublicPage is false, unauthenticated parse-node returns 404 while admin still succeeds
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"enablePublicPage": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable public page failed: %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/parse-node", nil, map[string]any{
		"url": vlessURL,
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when public page disabled, got %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/parse-node", adminH, map[string]any{
		"url": vlessURL,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin parse-node should still succeed when public page disabled, got %d", resp.StatusCode)
	}

	// 4. export-clash requires admin auth
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/export-clash", nil, map[string]any{
		"nodes": []map[string]any{{"name": "A", "url": vlessURL}},
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated export-clash, got %d", resp.StatusCode)
	}

	// 5. export-clash exports valid YAML, deduplicates names, and reports skipped unsupported nodes
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/export-clash", adminH, map[string]any{
		"syncNodeName": true,
		"nodes": []map[string]any{
			{"name": "HK", "url": vlessURL},
			{"name": "HK", "url": "trojan://secret@hk2.example.com:443?sni=hk2.example.com#HK2"},
			{"name": "NaiveSkip", "url": "naive+https://user:pass@naive.example.com:443#NaiveSkip"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export-clash failed: %d %s", resp.StatusCode, string(body))
	}
	var expClash struct {
		Success bool `json:"success"`
		Data    struct {
			YAML          string   `json:"yaml"`
			ExportedCount int      `json:"exportedCount"`
			SkippedCount  int      `json:"skippedCount"`
			SkippedNames  []string `json:"skippedNames"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &expClash); err != nil || !expClash.Success {
		t.Fatalf("unexpected export-clash response: %s", string(body))
	}
	if expClash.Data.ExportedCount != 2 || expClash.Data.SkippedCount != 1 || len(expClash.Data.SkippedNames) != 1 || expClash.Data.SkippedNames[0] != "NaiveSkip" {
		t.Fatalf("unexpected counts/skipped: %+v", expClash.Data)
	}
	if !strings.Contains(expClash.Data.YAML, "proxies:") || !strings.Contains(expClash.Data.YAML, "name: HK 2") {
		t.Fatalf("expected proxies YAML with deduplicated name HK 2, got:\n%s", expClash.Data.YAML)
	}
}
