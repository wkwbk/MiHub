package api_test

import (
	"context"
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
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
)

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

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}, TelegramBaseURL: tgSrv.URL})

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
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "bot-tok-1",
				"chatId":   "10001",
			},
		},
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
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "bot-tok-1",
				"chatId":   "10001",
			},
		},
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   false,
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

	// 2. Test POST /api/test-notification using saved settings.
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/test-notification", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("test_notification failed: %d %s", resp.StatusCode, string(body))
	}

	// 3. Test POST /api/telegram/setup (HTTP skipped webhook, HTTPS calls setWebhook).
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("telegram setup http failed: %d %s", resp.StatusCode, string(body))
	}
	tgMu.Lock()
	if setMyCommandsCount != 1 || setMyCommandsLen < 12 || setWebhookURL != "" {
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
	_ = inst.Router().WaitTelegramWebhooks(context.Background())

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
		_ = inst.Router().WaitTelegramWebhooks(context.Background())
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
		_ = inst.Router().WaitTelegramWebhooks(context.Background())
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

func TestBatch4UnifiedNotificationsSyncWebhookAndBotIsolation(t *testing.T) {
	inst := startBatch4App(t, "")
	base := inst.BaseURL()
	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	var mu sync.Mutex
	var tgRequests []map[string]any
	var whPayloads []map[string]any
	var whSecrets []string

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(b, &payload)
		mu.Lock()
		tgRequests = append(tgRequests, map[string]any{
			"path":    r.URL.Path,
			"payload": payload,
		})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer tgSrv.Close()

	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(b, &payload)
		mu.Lock()
		whPayloads = append(whPayloads, payload)
		whSecrets = append(whSecrets, r.Header.Get("X-MiHub-Secret"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}, TelegramBaseURL: tgSrv.URL})

	// 1. Save unified notifications via POST /api/settings -> verifies redaction, mirroring, and Master sync.
	savePayload := map[string]any{
		"guestbook": map[string]any{
			"enabled":        true,
			"allowAnonymous": true,
		},
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "111111:UNIFIED-BOT-TOKEN",
				"chatId":   "10001",
			},
			"webhook": map[string]any{
				"enabled": true,
				"url":     whSrv.URL,
				"secret":  "wh-secret-abc",
			},
			"panelEvents": map[string]any{
				"enabled":          true,
				"subscriptionSync": true,
				"tokenRotate":      true,
				"guestbook":        true,
				"settingsUpdate":   false,
			},
			"agentAlerts": map[string]any{
				"enabled":                true,
				"telegramChatIdOverride": "-100998877",
				"events": map[string]any{
					"workerOffline": true,
					"coreError":     false,
					"certExpiring":  true,
					"quotaWarning":  true,
					"maxIpAlert":    false,
				},
			},
		},
		"telegramPushConfig": map[string]any{
			"enabled":       true,
			"useSharedBot":  true,
			"webhookSecret": "tg-wh-secret-1",
		},
	}
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, savePayload)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save unified notifications failed: %d %s", resp.StatusCode, string(body))
	}
	var saveOut map[string]any
	if err := json.Unmarshal(body, &saveOut); err != nil {
		t.Fatalf("unmarshal saveOut: %v", err)
	}
	dataMap := saveOut["data"].(map[string]any)
	notifMap := dataMap["notifications"].(map[string]any)
	tgOut := notifMap["telegram"].(map[string]any)
	whOut := notifMap["webhook"].(map[string]any)
	if tgOut["botToken"] != "" || tgOut["hasBotToken"] != true || tgOut["chatId"] != "10001" || whOut["secret"] != "" || whOut["hasSecret"] != true {
		t.Fatalf("expected unified secrets redacted, got tg=%+v wh=%+v", tgOut, whOut)
	}
	if _, hasLegacy := dataMap["hasBotToken"]; hasLegacy {
		t.Fatalf("expected legacy top-level hasBotToken removed, got %+v", dataMap)
	}
	if strings.Contains(string(body), "UNIFIED-BOT-TOKEN") || strings.Contains(string(body), "wh-secret-abc") {
		t.Fatalf("response leaked plaintext secret: %s", string(body))
	}

	// Verify MasterServer NotifyConfig synced atomically.
	agCfg := inst.Master().NotifyConfig()
	if !agCfg.Enabled ||
		agCfg.TelegramBotToken != "111111:UNIFIED-BOT-TOKEN" ||
		agCfg.TelegramChatID != "-100998877" ||
		agCfg.WebhookURL != whSrv.URL ||
		agCfg.WebhookSecret != "wh-secret-abc" ||
		!agCfg.Events.WorkerOffline ||
		agCfg.Events.CoreError ||
		!agCfg.Events.CertExpiring ||
		!agCfg.Events.QuotaWarning ||
		agCfg.Events.MaxIPAlert {
		t.Fatalf("unexpected synced Master NotifyConfig: %+v", agCfg)
	}

	// Verify settingsUpdate=false did NOT trigger a settings update notification.
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(tgRequests) != 0 || len(whPayloads) != 0 {
		mu.Unlock()
		t.Fatalf("expected no notification when settingsUpdate=false, got tg=%d wh=%d", len(tgRequests), len(whPayloads))
	}
	mu.Unlock()

	// 2. Test POST /api/test-notification for webhook and telegram channels.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/test-notification", adminH, map[string]any{
		"channel": "webhook",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("webhook test_notification failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/test-notification", adminH, map[string]any{
		"channel": "telegram",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"success":true`) {
		t.Fatalf("telegram test_notification failed: %d %s", resp.StatusCode, string(body))
	}
	mu.Lock()
	if len(whPayloads) != 1 || whSecrets[0] != "wh-secret-abc" || whPayloads[0]["source"] != "mihub-panel" || whPayloads[0]["event"] != "test" {
		mu.Unlock()
		t.Fatalf("unexpected webhook test payload/secret: payloads=%+v secrets=%+v", whPayloads, whSecrets)
	}
	if len(tgRequests) != 1 || !strings.Contains(tgRequests[0]["path"].(string), "bot111111:UNIFIED-BOT-TOKEN/sendMessage") {
		mu.Unlock()
		t.Fatalf("unexpected tg test request: %+v", tgRequests)
	}
	tgRequests = nil
	whPayloads = nil
	whSecrets = nil
	mu.Unlock()

	// 3. Shared vs Dedicated Interactive Bot token isolation + fail-closed allowlist.
	// 3a. Shared mode reuses notifications.telegram.botToken on /api/telegram/setup.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{
		"useSharedBot": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shared bot setup failed: %d %s", resp.StatusCode, string(body))
	}
	mu.Lock()
	if len(tgRequests) != 1 || !strings.Contains(tgRequests[0]["path"].(string), "bot111111:UNIFIED-BOT-TOKEN/setMyCommands") {
		mu.Unlock()
		t.Fatalf("expected shared bot token in setMyCommands, got %+v", tgRequests)
	}
	tgRequests = nil
	mu.Unlock()

	// 3b. Dedicated mode without dedicated token returns 400 (NO silent fallback to notifications.telegram.botToken).
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{
		"useSharedBot": false,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when dedicated bot lacks token, got %d %s", resp.StatusCode, string(body))
	}

	// 3c. Fail-closed whitelist: empty allowedUserIds rejects user ID equal to notifications.telegram.chatId ("10001").
	whHeaders := map[string]string{"X-Telegram-Bot-Api-Secret-Token": "tg-wh-secret-1"}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whHeaders, map[string]any{
		"message": map[string]any{
			"from": map[string]any{"id": 10001},
			"chat": map[string]any{"id": 10001},
			"text": "/status",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status failed: %d %s", resp.StatusCode, string(body))
	}
	_ = inst.Router().WaitTelegramWebhooks(context.Background())
	mu.Lock()
	if len(tgRequests) != 1 || !strings.Contains(tgRequests[0]["payload"].(map[string]any)["text"].(string), "未配置白名单") {
		mu.Unlock()
		t.Fatalf("expected fail-closed allowlist denial even when userID == default chatId, got %+v", tgRequests)
	}
	tgRequests = nil
	mu.Unlock()

	// 4. Guestbook panel notification obeys guestbook event switch.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/public/guestbook", nil, map[string]any{
		"nickname": "Tester",
		"content":  "Hello <World>",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public guestbook failed: %d %s", resp.StatusCode, string(body))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		nTG, nWH := len(tgRequests), len(whPayloads)
		mu.Unlock()
		if nTG == 1 && nWH == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(tgRequests) != 1 || len(whPayloads) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 TG and 1 WH notification on guestbook, got tg=%d wh=%d", len(tgRequests), len(whPayloads))
	}
	if !strings.Contains(tgRequests[0]["payload"].(map[string]any)["text"].(string), "&lt;World&gt;") {
		mu.Unlock()
		t.Fatalf("expected HTML-escaped guestbook text in TG payload, got %+v", tgRequests[0])
	}
	if whPayloads[0]["event"] != "guestbook" || whSecrets[0] != "wh-secret-abc" {
		mu.Unlock()
		t.Fatalf("unexpected guestbook webhook payload: %+v", whPayloads[0])
	}
	tgRequests = nil
	whPayloads = nil
	whSecrets = nil
	mu.Unlock()

	// 5. Clear stored secrets via clearBotToken / clearSecret / clearWebhookSecret flags.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":       true,
				"clearBotToken": true,
				"chatId":        "10001",
			},
			"webhook": map[string]any{
				"enabled":     true,
				"url":         whSrv.URL,
				"clearSecret": true,
			},
			"panelEvents": map[string]any{
				"guestbook": false,
			},
			"agentAlerts": map[string]any{
				"enabled": true,
			},
		},
		"telegramPushConfig": map[string]any{
			"enabled":            true,
			"useSharedBot":       false,
			"botToken":           "222222:DEDICATED-BOT",
			"clearWebhookSecret": true,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear secrets save failed: %d %s", resp.StatusCode, string(body))
	}
	var clearedOut map[string]any
	_ = json.Unmarshal(body, &clearedOut)
	cData := clearedOut["data"].(map[string]any)
	cNotif := cData["notifications"].(map[string]any)
	cTG := cNotif["telegram"].(map[string]any)
	cWH := cNotif["webhook"].(map[string]any)
	cPush := cData["telegramPushConfig"].(map[string]any)
	if cTG["hasBotToken"] != false || cWH["hasSecret"] != false || cPush["hasWebhookSecret"] != false || cPush["hasBotToken"] != true || cPush["useSharedBot"] != false {
		t.Fatalf("unexpected cleared flags: data=%+v", cData)
	}
	agAfterClear := inst.Master().NotifyConfig()
	if agAfterClear.TelegramBotToken != "" || agAfterClear.WebhookSecret != "" {
		t.Fatalf("expected Master NotifyConfig cleared too, got %+v", agAfterClear)
	}

	// Dedicated token should now be used when useSharedBot=false.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dedicated bot setup failed: %d %s", resp.StatusCode, string(body))
	}
	mu.Lock()
	if len(tgRequests) != 1 || !strings.Contains(tgRequests[0]["path"].(string), "bot222222:DEDICATED-BOT/setMyCommands") {
		mu.Unlock()
		t.Fatalf("expected dedicated bot token in setMyCommands, got %+v", tgRequests)
	}
	mu.Unlock()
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
			slices.Sort(names)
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
			"remotePath":     "/MiHub",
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

	// Removed /cron/rotate-token task must return 400.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/cron/rotate-token?force=1", cronH, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for removed /cron/rotate-token, got %d %s", resp.StatusCode, string(body))
	}
}

func TestBatch4SubscriptionAccessNotification(t *testing.T) {
	inst := startBatch4App(t, "")
	base := inst.BaseURL()
	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	var mu sync.Mutex
	var tgTexts []string
	var whEvents []string

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		if txt, ok := body["text"].(string); ok {
			tgTexts = append(tgTexts, txt)
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer tgSrv.Close()

	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		if ev, ok := body["event"].(string); ok {
			whEvents = append(whEvents, ev)
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer whSrv.Close()

	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"106.61.241.138","countryCode":"CN","country":"China","city":"Kunming","as":"AS4134 CHINANET-BACKBONE","org":"CHINANET YunNan","isp":"China Telecom"}]`))
	}))
	defer geoSrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound:           netutil.OutboundPolicy{AllowPrivate: true},
		AllowPrivateTcping: true,
		IPAPIEndpoint:      geoSrv.URL,
		TelegramBaseURL:    tgSrv.URL,
	})

	// Configure myToken + enableAccessLog + Telegram + Webhook with subscriptionAccess enabled.
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"myToken":         "subnotifytok",
		"fileName":        "MySharedSub",
		"enableAccessLog": true,
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "123456:SUB-NOTIFY-TOKEN",
				"chatId":   "882158482",
			},
			"webhook": map[string]any{
				"enabled": true,
				"url":     whSrv.URL,
			},
			"panelEvents": map[string]any{
				"enabled":            true,
				"subscriptionAccess": true,
				"settingsUpdate":     false,
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings failed: %d %s", resp.StatusCode, string(body))
	}

	// Create a user with subscription token "subnotifytok".
	uResp, uBody := doReqWithHeaders(t, http.MethodPost, base+"/api/members", adminH, map[string]any{
		"email":       "notify-user@example.com",
		"displayName": "MySharedSub",
		"token":       "subnotifytok",
	})
	if uResp.StatusCode != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", uResp.StatusCode, string(uBody))
	}

	// Simulate a proxy client pulling the shared subscription behind a local proxy with public IP.
	req, _ := http.NewRequest(http.MethodGet, base+"/sub/subnotifytok?target=clash", nil)
	req.Header.Set("User-Agent", "ClashMeta/1.18.0")
	req.Header.Set("X-Real-IP", "106.61.241.138")
	subResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("fetch subscription failed: %v", err)
	}
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on subscription fetch, got %d", subResp.StatusCode)
	}

	// Wait briefly for async notification goroutine.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(tgTexts) >= 1 && len(whEvents) >= 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	mu.Lock()
	if len(tgTexts) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 TG subscription access notification, got %d (%+v)", len(tgTexts), tgTexts)
	}
	msg := tgTexts[0]
	if !strings.Contains(msg, "订阅被访问") || !strings.Contains(msg, "ClashMeta/1.18.0") || !strings.Contains(msg, "MySharedSub") || !strings.Contains(msg, "106.61.241.138") || !strings.Contains(msg, "Kunming") {
		mu.Unlock()
		t.Fatalf("unexpected TG notification body: %s", msg)
	}
	if len(whEvents) != 1 || whEvents[0] != "subscription_access" {
		mu.Unlock()
		t.Fatalf("expected 1 webhook subscription_access event, got %+v", whEvents)
	}
	tgTexts = nil
	whEvents = nil
	mu.Unlock()

	// Verify /api/sub-access/records recorded clientIp, outcome, geo, and source/node metrics matching LogModal.vue.
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/sub-access/records?range=all", adminH, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records failed: %d %s", resp.StatusCode, string(body))
	}
	var logsOut struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &logsOut); err != nil || !logsOut.Success || len(logsOut.Data.Items) == 0 {
		t.Fatalf("unexpected /api/sub-access/records response: %s", string(body))
	}
	entry := logsOut.Data.Items[0]
	if entry["clientIp"] != "106.61.241.138" || entry["outcome"] != "allowed" {
		t.Fatalf("unexpected analytics event clientIp/outcome: %+v", entry)
	}
	if entry["countryCode"] != "CN" || entry["city"] != "Kunming" || entry["asn"] != "4134" {
		t.Fatalf("unexpected analytics event geo: %+v", entry)
	}
	if entry["durationMs"] == nil || entry["nodeCount"] == nil {
		t.Fatalf("unexpected analytics event timing/node metrics: entry=%+v", entry)
	}

	// Per-user notifyOnAccess=false should mute pull notifications even when global subscriptionAccess is enabled.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":          "MutedProfile",
		"enabled":       true,
		"subscriptions": []any{},
		"manualNodes":   []any{},
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("create muted profile failed: %d %s", resp.StatusCode, string(body))
	}
	var createdProf struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &createdProf); err != nil || createdProf.Data == nil {
		t.Fatalf("unmarshal created profile failed: %s", string(body))
	}
	mutedID, _ := createdProf.Data["id"].(string)

	uMutedResp, uMutedBody := doReqWithHeaders(t, http.MethodPost, base+"/api/members", adminH, map[string]any{
		"email":          "MutedPublic",
		"kind":           "public",
		"token":          "muted-prof",
		"notifyOnAccess": false,
		"planId":         mutedID,
	})
	if uMutedResp.StatusCode != http.StatusCreated {
		t.Fatalf("create muted public user failed: %d %s", uMutedResp.StatusCode, string(uMutedBody))
	}
	var createdMutedUser struct {
		Data struct {
			Member struct {
				ID string `json:"id"`
			} `json:"member"`
			Subscription struct {
				NotifyOnAccess bool `json:"notifyOnAccess"`
			} `json:"subscription"`
		} `json:"data"`
	}
	if err := json.Unmarshal(uMutedBody, &createdMutedUser); err != nil || createdMutedUser.Data.Member.ID == "" {
		t.Fatalf("unmarshal created muted user failed: %s", string(uMutedBody))
	}
	if createdMutedUser.Data.Subscription.NotifyOnAccess {
		t.Fatalf("expected created user notifyOnAccess=false, got true")
	}
	mutedUserID := createdMutedUser.Data.Member.ID

	reqMuted, _ := http.NewRequest(http.MethodGet, base+"/sub/muted-prof?target=clash", nil)
	reqMuted.Header.Set("User-Agent", "ClashMeta/1.18.0")
	mutedResp, err := http.DefaultClient.Do(reqMuted)
	if err != nil {
		t.Fatalf("fetch muted user failed: %v", err)
	}
	mutedResp.Body.Close()
	if mutedResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on muted user fetch, got %d", mutedResp.StatusCode)
	}
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	if len(tgTexts) != 0 || len(whEvents) != 0 {
		mu.Unlock()
		t.Fatalf("expected no notification when user notifyOnAccess=false, got tg=%d wh=%d", len(tgTexts), len(whEvents))
	}
	mu.Unlock()

	// Re-enabling notifyOnAccess=true on the user should resume notifications.
	resp, body = doReqWithHeaders(t, http.MethodPatch, base+"/api/members/"+mutedUserID, adminH, map[string]any{
		"notifyOnAccess": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch user notifyOnAccess=true failed: %d %s", resp.StatusCode, string(body))
	}
	reqUnmuted, _ := http.NewRequest(http.MethodGet, base+"/sub/muted-prof?target=clash", nil)
	reqUnmuted.Header.Set("User-Agent", "ClashMeta/1.18.0")
	unmutedResp, err := http.DefaultClient.Do(reqUnmuted)
	if err != nil {
		t.Fatalf("fetch unmuted user failed: %v", err)
	}
	unmutedResp.Body.Close()
	if unmutedResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on unmuted user fetch, got %d", unmutedResp.StatusCode)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(tgTexts) >= 1 && len(whEvents) >= 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	if len(tgTexts) != 1 || !strings.Contains(tgTexts[0], "MutedProfile") || len(whEvents) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 notification after notifyOnAccess=true, got tg=%+v wh=%+v", tgTexts, whEvents)
	}
	tgTexts = nil
	whEvents = nil
	mu.Unlock()

	// Disable subscriptionAccess -> fetching subscription should not notify.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"notifications": map[string]any{
			"panelEvents": map[string]any{
				"subscriptionAccess": false,
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable subscriptionAccess failed: %d %s", resp.StatusCode, string(body))
	}

	req2, _ := http.NewRequest(http.MethodGet, base+"/subnotifytok?target=clash", nil)
	req2.Header.Set("User-Agent", "ClashMeta/1.18.0")
	subResp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("second fetch subscription failed: %v", err)
	}
	subResp2.Body.Close()

	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	if len(tgTexts) != 0 || len(whEvents) != 0 {
		mu.Unlock()
		t.Fatalf("expected no notification when subscriptionAccess=false, got tg=%d wh=%d", len(tgTexts), len(whEvents))
	}
	mu.Unlock()
}
