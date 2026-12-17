package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestSystemLogsAuthAndQueryFiltering(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	// 1. All admin log center endpoints require authentication.
	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/system/logs"},
		{http.MethodDelete, "/api/system/logs"},
		{http.MethodGet, "/api/system/logs/ws"},
		{http.MethodPut, "/api/system/logs/level"},
		{http.MethodGet, "/api/system/logs/download"},
		{http.MethodGet, "/api/system/error-reports"},
		{http.MethodDelete, "/api/system/error-reports"},
	} {
		req, _ := http.NewRequest(ep.method, baseURL+ep.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", ep.method, ep.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401 without auth, got %d", ep.method, ep.path, resp.StatusCode)
		}
	}

	// 2. Trigger a CSRF 403 rejection (like POST /api/releases/batch with mismatched Origin)
	// and verify structured csrf + http entries share the same reqId.
	csrfReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/releases/batch", strings.NewReader(`{}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Cookie", "auth_session=fake-session")
	csrfReq.Header.Set("Origin", "https://evil.example.com")
	csrfResp, err := http.DefaultClient.Do(csrfReq)
	if err != nil {
		t.Fatalf("POST /api/releases/batch: %v", err)
	}
	csrfResp.Body.Close()
	if csrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on mismatched Origin, got %d", csrfResp.StatusCode)
	}
	reqID := strings.TrimSpace(csrfResp.Header.Get("X-Request-Id"))
	if reqID == "" {
		t.Fatalf("expected X-Request-Id header on response")
	}

	status, body := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/logs?reqId="+reqID, nil)
	if status != http.StatusOK || body["success"] != true {
		t.Fatalf("GET /api/system/logs?reqId=... failed: status=%d body=%+v", status, body)
	}
	data, _ := body["data"].(map[string]any)
	entries, _ := data["entries"].([]any)
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 correlated entries (http + csrf) for reqId=%s, got %d", reqID, len(entries))
	}
	var sawCSRF, sawHTTP bool
	for _, raw := range entries {
		m, _ := raw.(map[string]any)
		mod, _ := m["module"].(string)
		attrs, _ := m["attrs"].(map[string]any)
		if mod == "auth" && attrs != nil && attrs["op"] == "csrf.check" && attrs["reason"] == "origin_not_allowed" {
			sawCSRF = true
		}
		if mod == "http" && attrs != nil && attrs["reason"] == "Origin Not Allowed" {
			sawHTTP = true
		}
	}
	if !sawCSRF || !sawHTTP {
		t.Fatalf("expected correlated auth(op=csrf.check, reason=origin_not_allowed) and http(Origin Not Allowed) entries, got %+v", entries)
	}

	// 3. Hot-switch log level to debug and enable logHttpAll, then verify 200 requests get logged.
	status, levelRes := doAdminJSON(t, baseURL, http.MethodPut, "/api/system/logs/level", map[string]any{
		"level":      "debug",
		"logHttpAll": true,
	})
	if status != http.StatusOK || levelRes["success"] != true {
		t.Fatalf("PUT /api/system/logs/level failed: status=%d body=%+v", status, levelRes)
	}

	status, _ = doAdminJSON(t, baseURL, http.MethodGet, "/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/health failed: %d", status)
	}

	status, filtered := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/logs?module=http&q=/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/system/logs?module=http&q=/api/health failed: %d", status)
	}
	fData, _ := filtered["data"].(map[string]any)
	fEntries, _ := fData["entries"].([]any)
	if len(fEntries) == 0 {
		t.Fatalf("expected /api/health to be logged when logHttpAll=true")
	}

	// 4. Download active log file and reject path traversal.
	dlBadReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/system/logs/download?file=../mihub.db", nil)
	dlBadReq.Header.Set("Authorization", "Bearer test-desktop-token")
	dlBadResp, err := http.DefaultClient.Do(dlBadReq)
	if err != nil {
		t.Fatalf("GET download traversal: %v", err)
	}
	dlBadResp.Body.Close()
	if dlBadResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal download, got %d", dlBadResp.StatusCode)
	}

	dlReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/system/logs/download", nil)
	dlReq.Header.Set("Authorization", "Bearer test-desktop-token")
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("GET download: %v", err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || !strings.Contains(string(dlBytes), "origin_not_allowed") {
		t.Fatalf("expected 200 log download containing origin_not_allowed, status=%d len=%d", dlResp.StatusCode, len(dlBytes))
	}

	// 5. Clear in-memory buffer.
	status, _ = doAdminJSON(t, baseURL, http.MethodDelete, "/api/system/logs", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE /api/system/logs failed: %d", status)
	}
	status, afterClear := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/logs", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/system/logs after clear failed: %d", status)
	}
	acData, _ := afterClear["data"].(map[string]any)
	acEntries, _ := acData["entries"].([]any)
	if len(acEntries) > 2 {
		t.Fatalf("expected cleared buffer to contain only clear/query logs, got %d", len(acEntries))
	}
}

func TestSystemLogsWSStream(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	wsURL, err := protocol.HTTPToWSURL(baseURL, "/api/system/logs/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Cross-origin Cookie WS dial must be rejected with 403 (CSWSH guard).
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	cookieClient := &http.Client{Jar: jar}
	loginResp, _ := postJSONWithClient(t, cookieClient, baseURL, "/api/login", map[string]string{
		"password": "test-admin-password",
	})
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/login expected 200, got %d", loginResp.StatusCode)
	}
	evilConn, evilResp, evilErr := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: cookieClient,
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if evilErr == nil {
		evilConn.CloseNow()
		t.Fatalf("expected cross-origin cookie WS dial to fail")
	}
	if evilResp == nil || evilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin /api/system/logs/ws, got resp=%v err=%v", evilResp, evilErr)
	}
	_ = evilResp.Body.Close()

	// 2. Authenticated admin WS dial receives initial `ready` frame.
	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer test-desktop-token"}},
	})
	if err != nil {
		t.Fatalf("WS dial /api/system/logs/ws: %v (resp=%v)", err, resp)
	}
	defer conn.CloseNow()

	_, readyRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read WS ready: %v", err)
	}
	var readyEnv struct {
		Event string         `json:"event"`
		Data  map[string]any `json:"data"`
	}
	if err := json.Unmarshal(readyRaw, &readyEnv); err != nil {
		t.Fatalf("unmarshal WS ready: %v", err)
	}
	if readyEnv.Event != "ready" {
		t.Fatalf("expected ready event, got %+v", readyEnv)
	}

	// 3. Trigger a live warning log via 401 unauthorized request.
	unauthResp, err := http.Get(baseURL + "/api/sub-access/records")
	if err != nil {
		t.Fatalf("GET /api/sub-access/records: %v", err)
	}
	unauthResp.Body.Close()

	sawLogEvent := false
	for i := 0; i < 30; i++ {
		_, raw, readErr := conn.Read(ctx)
		if readErr != nil {
			t.Fatalf("read WS log frame: %v", readErr)
		}
		var env struct {
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		if env.Event == "log" && env.Data["module"] == "auth" {
			sawLogEvent = true
			break
		}
	}
	if !sawLogEvent {
		t.Fatalf("expected live WS log event for auth rejection")
	}
}

func TestSystemErrorReportsLifecycle(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	// Report an error via public endpoint.
	postResp, err := http.Post(
		baseURL+"/api/system/error-report",
		"application/json",
		strings.NewReader(`{"message":"TypeError: undefined","context":"LogsView","url":"http://127.0.0.1/panel/logs","stack":"at foo.ts:12"}`),
	)
	if err != nil {
		t.Fatalf("POST /api/system/error-report: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on error_report, got %d", postResp.StatusCode)
	}

	// Admin lists error reports.
	status, listBody := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/error-reports", nil)
	if status != http.StatusOK || listBody["success"] != true {
		t.Fatalf("GET /api/system/error-reports failed: status=%d body=%+v", status, listBody)
	}
	reports, _ := listBody["data"].([]any)
	if len(reports) != 1 {
		t.Fatalf("expected 1 error report, got %d", len(reports))
	}

	// Admin clears error reports.
	status, _ = doAdminJSON(t, baseURL, http.MethodDelete, "/api/system/error-reports", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE /api/system/error-reports failed: %d", status)
	}
	status, afterClear := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/error-reports", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/system/error-reports after clear failed: %d", status)
	}
	afterList, _ := afterClear["data"].([]any)
	if len(afterList) != 0 {
		t.Fatalf("expected 0 error reports after clear, got %d", len(afterList))
	}
}

func TestSystemAuditLogsAndDiagnosticsBundle(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	// 1. Unauthorized checks for Phase 3 endpoints.
	for _, ep := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/system/audit-logs"},
		{http.MethodDelete, "/api/system/audit-logs"},
		{http.MethodGet, "/api/system/diagnostics/bundle"},
	} {
		req, _ := http.NewRequest(ep.method, baseURL+ep.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", ep.method, ep.path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401, got %d", ep.method, ep.path, resp.StatusCode)
		}
	}

	// 2. Trigger failed login, successful login, and log level change to generate audit events.
	badLogin, err := http.Post(baseURL+"/api/login", "application/json", strings.NewReader(`{"password":"wrong-password"}`))
	if err != nil {
		t.Fatalf("bad login: %v", err)
	}
	badLogin.Body.Close()
	if badLogin.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", badLogin.StatusCode)
	}

	okLogin, err := http.Post(baseURL+"/api/login", "application/json", strings.NewReader(`{"password":"test-admin-password"}`))
	if err != nil {
		t.Fatalf("ok login: %v", err)
	}
	okLogin.Body.Close()
	if okLogin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid password, got %d", okLogin.StatusCode)
	}

	status, _ := doAdminJSON(t, baseURL, http.MethodPut, "/api/system/logs/level", map[string]any{"level": "debug"})
	if status != http.StatusOK {
		t.Fatalf("PUT /api/system/logs/level failed: %d", status)
	}

	// 3. Query audit logs and verify filters.
	status, auditRes := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/audit-logs?category=auth", nil)
	if status != http.StatusOK || auditRes["success"] != true {
		t.Fatalf("GET /api/system/audit-logs failed: status=%d body=%+v", status, auditRes)
	}
	auditData, _ := auditRes["data"].(map[string]any)
	entries, _ := auditData["entries"].([]any)
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 auth audit entries, got %d", len(entries))
	}

	var sawFail, sawOK bool
	for _, raw := range entries {
		m, _ := raw.(map[string]any)
		if m["action"] == "auth.login_failed" && m["status"] == "failure" {
			sawFail = true
		}
		if m["action"] == "auth.login" && m["status"] == "success" {
			sawOK = true
		}
	}
	if !sawFail || !sawOK {
		t.Fatalf("expected both auth.login_failed and auth.login in audit entries, got %+v", entries)
	}

	// 4. Download redacted diagnostic bundle and inspect zip contents.
	bundleReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/system/diagnostics/bundle", nil)
	bundleReq.Header.Set("Authorization", "Bearer test-desktop-token")
	bundleResp, err := http.DefaultClient.Do(bundleReq)
	if err != nil {
		t.Fatalf("GET /api/system/diagnostics/bundle: %v", err)
	}
	zipBytes, _ := io.ReadAll(bundleResp.Body)
	bundleResp.Body.Close()
	if bundleResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on diagnostic bundle, got %d", bundleResp.StatusCode)
	}
	if ct := bundleResp.Header.Get("Content-Type"); !strings.Contains(ct, "application/zip") {
		t.Fatalf("expected application/zip Content-Type, got %q", ct)
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("open diagnostic zip: %v", err)
	}
	seenFiles := make(map[string]bool)
	for _, f := range zr.File {
		seenFiles[f.Name] = true
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		raw, _ := io.ReadAll(rc)
		rc.Close()
		content := string(raw)
		for _, secret := range []string{"test-admin-password", "test-desktop-token", "test-worker-token", "wrong-password"} {
			if strings.Contains(content, secret) {
				t.Fatalf("diagnostic zip file %s leaked secret %q", f.Name, secret)
			}
		}
	}
	for _, reqFile := range []string{"summary.json", "logs/master-buffer.log", "audit-logs-recent.json", "error-reports-recent.json", "workers-summary.json"} {
		if !seenFiles[reqFile] {
			t.Fatalf("expected %s inside diagnostic zip, got files=%+v", reqFile, seenFiles)
		}
	}

	// 5. Clear audit logs and confirm audit.clear entry remains.
	status, _ = doAdminJSON(t, baseURL, http.MethodDelete, "/api/system/audit-logs", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE /api/system/audit-logs failed: %d", status)
	}
	status, afterClear := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/audit-logs", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/system/audit-logs after clear failed: %d", status)
	}
	acData, _ := afterClear["data"].(map[string]any)
	acEntries, _ := acData["entries"].([]any)
	if len(acEntries) != 1 {
		t.Fatalf("expected 1 audit.clear entry after clear, got %d (%+v)", len(acEntries), acEntries)
	}
}
