package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type phase5TGTransport struct {
	mu       sync.Mutex
	messages []string
	inner    http.RoundTripper
}

func (tr *phase5TGTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.EqualFold(req.URL.Hostname(), "api.telegram.org") {
		if req.Body != nil {
			b, _ := io.ReadAll(req.Body)
			var payload map[string]any
			if json.Unmarshal(b, &payload) == nil {
				if txt, ok := payload["text"].(string); ok {
					tr.mu.Lock()
					tr.messages = append(tr.messages, txt)
					tr.mu.Unlock()
				}
			}
		}
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":1}}`)),
		}
		resp.Header.Set("Content-Type", "application/json")
		return resp, nil
	}
	if tr.inner != nil {
		return tr.inner.RoundTrip(req)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (tr *phase5TGTransport) lastMessage() string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.messages) == 0 {
		return ""
	}
	return tr.messages[len(tr.messages)-1]
}

func (tr *phase5TGTransport) allMessages() []string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]string(nil), tr.messages...)
}

func TestPhase5BackupCronAccessLogsAndTelegramBot(t *testing.T) {
	inst := startBatch2App(t)
	tgRT := &phase5TGTransport{}
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true, Transport: tgRT}})
	base := inst.BaseURL()

	// Mock upstream with Clash-UA-gated Subscription-Userinfo (near expiry & high traffic)
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expTs := time.Now().Add(24 * time.Hour).Unix()
		if strings.Contains(strings.ToLower(r.Header.Get("User-Agent")), "clash") {
			w.Header().Set("Subscription-Userinfo", "upload=950; download=0; total=1000; expire="+func() string {
				return time.Unix(expTs, 0).Format("2006") // fallback unused; use numeric seconds:
			}())
		}
		// Write exact unix seconds header cleanly
		w.Header().Del("Subscription-Userinfo")
		if strings.Contains(strings.ToLower(r.Header.Get("User-Agent")), "clash") {
			w.Header().Set("Subscription-Userinfo", "upload=950; download=0; total=1000; expire=1893456000")
		}
		raw := strings.Join([]string{
			"ss://YWVzLTI1Ni1nY206cGFzcw@1.1.1.1:8388#CronA",
			"ss://YWVzLTI1Ni1nY206cGFzcw@2.2.2.2:8388#CronB",
		}, "\n")
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
	}))
	defer upSrv.Close()

	// 1. Restore via canonical {"payload": mihub-backup} wrapper
	restoreReqBody := map[string]any{
		"scope": "dataAndSettings",
		"payload": map[string]any{
			"version": 3,
			"app":     "MiHub",
			"type":    "mihub-backup",
			"data": map[string]any{
				"subscriptions": []any{
					map[string]any{
						"id":        "sub-cron-1",
						"name":      "CronSub1",
						"url":       upSrv.URL + "/sub",
						"enabled":   true,
						"nodeCount": 20, // diff=18 -> significant node count change alert
					},
				},
				"profiles": []any{
					map[string]any{
						"id":            "prof-cron-1",
						"linkId":        "cronp",
						"name":          "CronProfile",
						"enabled":       true,
						"subscriptions": []any{"sub-cron-1"},
					},
				},
				"settings": map[string]any{
					"notifications": map[string]any{
						"telegram": map[string]any{
							"enabled":  true,
							"botToken": "12345:legacy-bot",
							"chatId":   "10001",
						},
						"panelEvents": map[string]any{
							"enabled":          true,
							"subscriptionSync": true,
							"tokenRotate":      true,
						},
					},
					"telegramPushConfig": map[string]any{
						"enabled":        true,
						"botToken":       "12345:legacy-bot",
						"webhookSecret":  "tg-wh-5",
						"allowAllUsers":  true,
						"allowedUserIds": []string{"10001"},
					},
					"enableAccessLog":          true,
					"accessLogPersistenceMode": "light",
					"profileToken":             "sub5",
					"cronSecret":               "cron-sec-5",
					"notifyThresholdDays":      3,
					"notifyThresholdPercent":   90,
				},
			},
		},
	}
	code, res := doAdminJSON(t, base, http.MethodPost, "/api/backup/restore", restoreReqBody)
	if code != http.StatusOK || res["success"] != true {
		t.Fatalf("restore via payload wrapper failed: %d %+v", code, res)
	}

	// 2. Cron auth fallback (?secret= valid even if Authorization Bearer invalid) + dual-UA + node-change + traffic warning + UTC+8 timestamp
	cronReq, _ := http.NewRequest(http.MethodGet, base+"/cron/subscriptions?secret=cron-sec-5&force=true", nil)
	cronReq.Header.Set("Authorization", "Bearer wrong")
	cronResp, err := http.DefaultClient.Do(cronReq)
	if err != nil {
		t.Fatalf("cron request failed: %v", err)
	}
	var cronMap map[string]any
	_ = json.NewDecoder(cronResp.Body).Decode(&cronMap)
	_ = cronResp.Body.Close()
	if cronResp.StatusCode != http.StatusOK || cronMap["refreshed"].(float64) != 1 {
		t.Fatalf("expected cron success with ?secret fallback, got %d %+v", cronResp.StatusCode, cronMap)
	}
	syncMsg := tgRT.lastMessage()
	if !strings.Contains(syncMsg, "UTC+8") || !strings.Contains(syncMsg, "流量预警") || !strings.Contains(syncMsg, "节点数显著变动") {
		t.Fatalf("expected UTC+8 + traffic warning + node change in cron sync TG message, got:\n%s", syncMsg)
	}

	// 3. Maintenance orphan cache pruning
	_, _ = http.Get(base + "/cron/maintenance?secret=cron-sec-5")

	// Create explicit user bound to prof-cron-1 with token "cronp".
	code, userRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "cron-user@example.com",
		"token":  "cronp",
		"planId": "prof-cron-1",
	})
	if code != http.StatusCreated {
		t.Fatalf("create cron user failed: %d %+v", code, userRes)
	}

	// 4. Access logs schema (format/type/details successCount/failCount), internal UA skip, and full recording (no light dedup drop)
	botReq, _ := http.NewRequest(http.MethodGet, base+"/sub5/cronp?target=clash", nil)
	botReq.Header.Set("User-Agent", "TelegramBot (like TwitterBot)")
	if rBot, err := http.DefaultClient.Do(botReq); err == nil {
		_ = rBot.Body.Close()
	}

	for i := 0; i < 2; i++ {
		cReq, _ := http.NewRequest(http.MethodGet, base+"/sub5/cronp?target=clash", nil)
		cReq.Header.Set("User-Agent", "clash-verge/v1.7.7")
		cResp, err := http.DefaultClient.Do(cReq)
		if err != nil {
			t.Fatalf("sub fetch %d failed: %v", i, err)
		}
		_ = cResp.Body.Close()
	}
	time.Sleep(80 * time.Millisecond)

	code, logsRes := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all", nil)
	if code != http.StatusOK {
		t.Fatalf("get analytics events failed: %d", code)
	}
	pageMap, _ := logsRes["data"].(map[string]any)
	logItems, _ := pageMap["items"].([]any)
	if len(logItems) != 2 {
		t.Fatalf("expected 2 analytics event entries (TelegramBot skipped & both Clash pulls recorded), got %d: %+v", len(logItems), logItems)
	}
	firstLog := logItems[0].(map[string]any)
	if firstLog["targetFormat"] != "clash" || firstLog["accessType"] != "user" {
		t.Fatalf("unexpected enriched analytics event fields: %+v", firstLog)
	}
	successCount, _ := firstLog["successCount"].(float64)
	failCount, hasFail := firstLog["failCount"].(float64)
	if successCount != 1 || (hasFail && failCount != 0) {
		t.Fatalf("expected source successCount=1 & failCount=0 (not node count), got %+v", firstLog)
	}

	// 5. Telegram webhook: mixed text import + dup skip, /dup + clean, /sort, /export, /delete 1,2, allowAllUsers admin guard
	sendWH := func(uid int64, text string) {
		body := map[string]any{
			"message": map[string]any{
				"from": map[string]any{"id": uid},
				"chat": map[string]any{"id": uid},
				"text": text,
			},
		}
		rawB, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, base+"/api/telegram/webhook", strings.NewReader(string(rawB)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "tg-wh-5")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("webhook %q err: %v", text, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("webhook %q status: %d", text, resp.StatusCode)
		}
		_ = inst.Router().WaitTelegramWebhooks(context.Background())
	}

	// Mixed import with duplicate node URI & extra sub URL with trailing punctuation
	sendWH(10001, "trojan://pw@8.8.8.8:443#N1\ntrojan://pw@8.8.8.8:443#N1\n导入这个：https://mixed.example.com/feed).")
	if !strings.Contains(tgRT.lastMessage(), "新增节点: <b>1</b> | 新增订阅: <b>1</b> | 跳过重复: <b>1</b>") {
		t.Fatalf("unexpected mixed import summary: %s", tgRT.lastMessage())
	}

	// Add second node with same host/port/password (different name) -> /dup detects & cleans
	sendWH(10001, "trojan://pw@8.8.8.8:443#N1-Clone\ntrojan://pw2@7.7.7.7:443#Alpha")
	sendWH(10001, "/dup clean")
	if !strings.Contains(tgRT.lastMessage(), "已清理 <b>1</b> 个重复手动节点") {
		t.Fatalf("expected 1 duplicate cleaned, got: %s", tgRT.lastMessage())
	}

	sendWH(10001, "/sort name")
	if !strings.Contains(tgRT.lastMessage(), "已按 <code>name</code>") {
		t.Fatalf("expected /sort name confirmation, got: %s", tgRT.lastMessage())
	}

	sendWH(10001, "/export raw")
	if !strings.Contains(tgRT.lastMessage(), "trojan://") {
		t.Fatalf("expected /export raw node output, got: %s", tgRT.lastMessage())
	}

	// Non-admin user blocked from /backup even with allowAllUsers: true
	sendWH(55555, "/backup")
	if !strings.Contains(tgRT.lastMessage(), "仅管理员可执行此命令") {
		t.Fatalf("expected non-admin blocked on /backup, got: %s", tgRT.lastMessage())
	}

	// Multi-target /delete 1,2
	sendWH(10001, "/delete 1,2")
	if !strings.Contains(tgRT.lastMessage(), "已删除 <b>2</b> 个节点") {
		t.Fatalf("expected 2 nodes deleted via /delete 1,2, got: %s", tgRT.lastMessage())
	}
}
