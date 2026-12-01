package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/app"
	"github.com/wkwbk/MiSub-Go/internal/backup"
)

func startBatch4App(t *testing.T, cronSecret string) *app.MasterApp {
	t.Helper()
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte(`<!DOCTYPE html><html><head><title>MiSub</title></head><body><div id="app">SPA</div></body></html>`)},
	}
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		AdminToken:    "test-master-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
		CronSecret:    cronSecret,
		StaticFS:      staticFS,
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	instance.Router().ConfigureNetworkTestHooks(true, false, nil, "", "")
	instance.BackupService().SetWebdavTestOptions(backup.WebdavTestOptions{AllowPrivateForTest: true})
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	})
	return instance
}

func TestBatch4TelegramNotificationSetupAndWebhook(t *testing.T) {
	inst := startBatch4App(t, "")
	base := inst.BaseURL()

	var tgMu sync.Mutex
	var sentMessages []map[string]any
	var setMyCommandsCount int
	var setWebhookURL string
	var setMyCommandsLen int

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(b, &payload)

		tgMu.Lock()
		defer tgMu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sentMessages = append(sentMessages, payload)
		case strings.HasSuffix(r.URL.Path, "/setMyCommands"):
			setMyCommandsCount++
			if cmds, ok := payload["commands"].([]any); ok {
				setMyCommandsLen = len(cmds)
			}
		case strings.HasSuffix(r.URL.Path, "/setWebhook"):
			setWebhookURL, _ = payload["url"].(string)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer tgSrv.Close()

	inst.Router().ConfigureTelegramTestBaseURL(tgSrv.URL)

	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	// 1. Webhook when disabled -> 403.
	resp, _ := doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", nil, map[string]any{})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when tg disabled, got %d", resp.StatusCode)
	}

	// Enable TG without secret -> 503.
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"botToken": "bot-tok-1",
		"chatId":   "10001",
		"telegramPushConfig": map[string]any{
			"enabled": true,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save tg settings no secret: %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", nil, map[string]any{})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 missing webhookSecret, got %d", resp.StatusCode)
	}

	// Save full TG config including webhookSecret + allowedUserIds + tight rateLimit for test.
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"botToken": "bot-tok-1",
		"chatId":   "10001",
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"botToken":       "bot-tok-1",
			"webhookSecret":  "tg-secret-xyz",
			"allowedUserIds": []string{"10001"},
			"rateLimit": map[string]any{
				"maxPerMinute": 2,
				"maxPerDay":    10,
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save full tg settings: %d", resp.StatusCode)
	}

	// 2. Test POST /api/test_notification using saved settings.
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/test_notification", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("test_notification failed: %d %s", resp.StatusCode, string(body))
	}

	// 3. Test POST /api/telegram/setup (HTTP skipped webhook, HTTPS calls setWebhook).
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("telegram setup http failed: %d %s", resp.StatusCode, string(body))
	}
	tgMu.Lock()
	if setMyCommandsCount != 1 || setMyCommandsLen != 18 || setWebhookURL != "" {
		tgMu.Unlock()
		t.Fatalf("unexpected setup state on http: cmds=%d(%d) wh=%q", setMyCommandsCount, setMyCommandsLen, setWebhookURL)
	}
	tgMu.Unlock()

	httpsHeaders := map[string]string{
		"Authorization":     "Bearer test-desktop-token",
		"X-Forwarded-Proto": "https",
		"X-Forwarded-Host":  "sub.example.com",
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", httpsHeaders, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("telegram setup https failed: %d %s", resp.StatusCode, string(body))
	}
	tgMu.Lock()
	if setWebhookURL != "https://sub.example.com/api/telegram/webhook" {
		tgMu.Unlock()
		t.Fatalf("expected https setWebhook URL, got %q", setWebhookURL)
	}
	tgMu.Unlock()

	// 4. Webhook wrong secret -> 401.
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", map[string]string{
		"X-Telegram-Bot-Api-Secret-Token": "wrong-secret",
	}, map[string]any{})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong tg secret, got %d", resp.StatusCode)
	}

	whH := map[string]string{"X-Telegram-Bot-Api-Secret-Token": "tg-secret-xyz"}

	// 5. Unauthorized user -> returns 200 {ok:true} and sends denial message.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whH, map[string]any{
		"message": map[string]any{
			"from": map[string]any{"id": 99999},
			"chat": map[string]any{"id": 99999},
			"text": "/status",
		},
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("unauthorized webhook response must still be 200 ok:true, got %d %s", resp.StatusCode, string(body))
	}

	// 6. Authorized user pushes manual node + remote sub URL, hitting maxPerMinute=2 on 3rd push.
	for i, text := range []string{
		"vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#TG-VLESS",
		"https://remote.example.com/sub-from-tg",
		"trojan://pass@1.1.1.1:443#TG-RateLimited",
	} {
		resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whH, map[string]any{
			"message": map[string]any{
				"from": map[string]any{"id": 10001},
				"chat": map[string]any{"id": 10001},
				"text": text,
			},
		})
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
			t.Fatalf("webhook push %d failed: %d %s", i, resp.StatusCode, string(body))
		}
	}

	// 7. Authorized /status & /subs command.
	for _, cmd := range []string{"/status", "/subs"} {
		resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whH, map[string]any{
			"message": map[string]any{
				"from": map[string]any{"id": 10001},
				"chat": map[string]any{"id": 10001},
				"text": cmd,
			},
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("webhook command %s failed: %d %s", cmd, resp.StatusCode, string(body))
		}
	}

	// Confirm manual node + remote sub were persisted while the 3rd rate-limited node was NOT.
	resp, dataBody := doReqWithHeaders(t, http.MethodGet, base+"/api/data", adminH, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get /api/data failed: %d", resp.StatusCode)
	}
	if !strings.Contains(string(dataBody), "TG-VLESS") || !strings.Contains(string(dataBody), "https://remote.example.com/sub-from-tg") {
		t.Fatalf("expected TG pushed items in /api/data, got %s", string(dataBody))
	}
	if strings.Contains(string(dataBody), "TG-RateLimited") {
		t.Fatalf("3rd pushed item should have been rate-limited, got %s", string(dataBody))
	}

	tgMu.Lock()
	var texts []string
	for _, m := range sentMessages {
		if s, ok := m["text"].(string); ok {
			texts = append(texts, s)
		}
	}
	tgMu.Unlock()
	joined := strings.Join(texts, "\n---\n")
	if !strings.Contains(joined, "操作过快") || !strings.Contains(joined, "系统状态") {
		t.Fatalf("expected rate-limit and /status TG messages, got:\n%s", joined)
	}
}

func TestBatch4CronEndpointsAuthAndExecution(t *testing.T) {
	// 1. Unconfigured secret -> 500.
	instNoSecret := startBatch4App(t, "")
	resp, body := doReqWithHeaders(t, http.MethodGet, instNoSecret.BaseURL()+"/cron/maintenance", nil, nil)
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(body), "CRON_SECRET") {
		t.Fatalf("expected 500 when CRON_SECRET unset, got %d %s", resp.StatusCode, string(body))
	}

	// 2. Configured secret -> verify auth, tasks, WebDAV backup, subs, maintenance, rotate-token.
	inst := startBatch4App(t, "cron-secret-99")
	base := inst.BaseURL()
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}

	// Mock upstream & WebDAV.
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString([]byte("vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#CronAPI")))
	}))
	defer upSrv.Close()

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
			sort.Strings(names)
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
			for _, p := range names {
				sb.WriteString(fmt.Sprintf(`<d:response><d:href>%s</d:href></d:response>`, p))
			}
			sb.WriteString(`</d:multistatus>`)
			_, _ = io.WriteString(w, sb.String())
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer davSrv.Close()

	// Seed settings & subscription.
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"myToken": "old-tok-before-cron",
		"webdavBackup": map[string]any{
			"enabled":        true,
			"autoBackup":     true,
			"endpoint":       davSrv.URL,
			"username":       "u",
			"password":       "p",
			"remotePath":     "/MiSub",
			"retentionCount": 3,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed cron settings: %d", resp.StatusCode)
	}
	resp, _ = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name":    "CronSub",
		"url":     upSrv.URL + "/sub",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed cron sub: %d", resp.StatusCode)
	}

	// Bad secret -> 401.
	resp, _ = doReqWithHeaders(t, http.MethodGet, base+"/cron/maintenance?secret=wrong", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong secret, got %d", resp.StatusCode)
	}

	cronH := map[string]string{"Authorization": "Bearer cron-secret-99"}

	// Unknown task -> 400 with availableTasks.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/cron/bogus", cronH, nil)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "availableTasks") {
		t.Fatalf("expected 400 unknown cron task, got %d %s", resp.StatusCode, string(body))
	}

	// /cron/subscriptions via ?secret= query param.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/cron/subscriptions?secret=cron-secret-99", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"refreshed":1`) {
		t.Fatalf("/cron/subscriptions failed: %d %s", resp.StatusCode, string(body))
	}

	// /cron/backup via Bearer header.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/cron/backup", cronH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"skipped":false`) {
		t.Fatalf("/cron/backup failed: %d %s", resp.StatusCode, string(body))
	}

	// /cron/maintenance + force bypass.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/cron/maintenance", cronH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"optimized":true`) {
		t.Fatalf("/cron/maintenance failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/cron/maintenance?force=1", cronH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"forced":true`) {
		t.Fatalf("/cron/maintenance?force=1 failed: %d %s", resp.StatusCode, string(body))
	}

	// /cron/rotate-token?force=1.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/cron/rotate-token?force=1", cronH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("/cron/rotate-token?force=1 failed: %d %s", resp.StatusCode, string(body))
	}
}
