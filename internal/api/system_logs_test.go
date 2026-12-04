package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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
		{http.MethodGet, "/api/system/logs/stream"},
		{http.MethodPut, "/api/system/logs/level"},
		{http.MethodGet, "/api/system/logs/download"},
		{http.MethodGet, "/api/system/error_reports"},
		{http.MethodDelete, "/api/system/error_reports"},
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
		if mod == "csrf" && attrs != nil && attrs["reason"] == "origin_not_allowed" {
			sawCSRF = true
		}
		if mod == "http" && attrs != nil && attrs["reason"] == "Origin Not Allowed" {
			sawHTTP = true
		}
	}
	if !sawCSRF || !sawHTTP {
		t.Fatalf("expected correlated csrf(origin_not_allowed) and http(Origin Not Allowed) entries, got %+v", entries)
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

func TestSystemLogsSSEStream(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/system/logs/stream", nil)
	req.Header.Set("Authorization", "Bearer test-desktop-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/system/logs/stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE stream, got %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	sawReady := false
	for !sawReady {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE ready: %v", err)
		}
		if strings.HasPrefix(line, "event: ready") {
			sawReady = true
		}
	}

	// Trigger a live warning log via 401 unauthorized request.
	unauthResp, err := http.Get(baseURL + "/api/logs")
	if err != nil {
		t.Fatalf("GET /api/logs: %v", err)
	}
	unauthResp.Body.Close()

	sawLogEvent := false
	sawAuthData := false
	for i := 0; i < 30; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE log line: %v", err)
		}
		if strings.HasPrefix(line, "event: log") {
			sawLogEvent = true
		}
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"module":"auth"`) {
			var entry map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &entry); err == nil {
				sawAuthData = true
				break
			}
		}
	}
	if !sawLogEvent || !sawAuthData {
		t.Fatalf("expected live SSE log event for auth rejection (sawLogEvent=%v sawAuthData=%v)", sawLogEvent, sawAuthData)
	}
}

func TestSystemErrorReportsLifecycle(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	// Report an error via public endpoint.
	postResp, err := http.Post(
		baseURL+"/api/system/error_report",
		"application/json",
		strings.NewReader(`{"message":"TypeError: undefined","context":"LogsView","url":"http://127.0.0.1/dashboard/logs","stack":"at foo.ts:12"}`),
	)
	if err != nil {
		t.Fatalf("POST /api/system/error_report: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on error_report, got %d", postResp.StatusCode)
	}

	// Admin lists error reports.
	status, listBody := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/error_reports", nil)
	if status != http.StatusOK || listBody["success"] != true {
		t.Fatalf("GET /api/system/error_reports failed: status=%d body=%+v", status, listBody)
	}
	reports, _ := listBody["data"].([]any)
	if len(reports) != 1 {
		t.Fatalf("expected 1 error report, got %d", len(reports))
	}

	// Admin clears error reports.
	status, _ = doAdminJSON(t, baseURL, http.MethodDelete, "/api/system/error_reports", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE /api/system/error_reports failed: %d", status)
	}
	status, afterClear := doAdminJSON(t, baseURL, http.MethodGet, "/api/system/error_reports", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/system/error_reports after clear failed: %d", status)
	}
	afterList, _ := afterClear["data"].([]any)
	if len(afterList) != 0 {
		t.Fatalf("expected 0 error reports after clear, got %d", len(afterList))
	}
}
