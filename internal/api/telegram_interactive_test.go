package api_test

import (
	"context"
	"encoding/json"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestTelegramInteractiveMenuAndCallbacks(t *testing.T) {
	var (
		mu      sync.Mutex
		tgCalls []map[string]any
		methods []string
	)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		method := parts[len(parts)-1]
		mu.Lock()
		methods = append(methods, method)
		tgCalls = append(tgCalls, payload)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer mockTG.Close()

	inst := startBatch4App(t, "")
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}, TelegramBaseURL: mockTG.URL})
	base := inst.BaseURL()
	adminH := map[string]string{"Authorization": "Bearer test-desktop-token"}

	// Configure interactive bot + whitelist.
	resp, body := doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "123456:interactive-token",
				"chatId":   "10001",
			},
		},
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   true,
			"webhookSecret":  "interactive-secret",
			"allowedUserIds": []string{"10001"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save settings failed: %d %s", resp.StatusCode, string(body))
	}

	// Create a profile + a tagged manual node + a remote subscription.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":    "测试订阅组",
		"linkId":  "test-prof",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile failed: %d %s", resp.StatusCode, string(body))
	}
	var profResp map[string]any
	_ = json.Unmarshal(body, &profResp)
	profData, _ := profResp["data"].(map[string]any)
	profID, _ := profData["id"].(string)
	if profID == "" {
		t.Fatalf("expected profile id, got %s", string(body))
	}

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/nodes", adminH, map[string]any{
		"name":    "香港节点1",
		"url":     "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#HK1",
		"enabled": true,
		"tags":    []string{"香港"},
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node failed: %d %s", resp.StatusCode, string(body))
	}

	whH := map[string]string{"X-Telegram-Bot-Api-Secret-Token": "interactive-secret"}
	sendMsg := func(text string) {
		t.Helper()
		r, b := doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whH, map[string]any{
			"message": map[string]any{
				"from": map[string]any{"id": 10001},
				"chat": map[string]any{"id": 10001},
				"text": text,
			},
		})
		if r.StatusCode != http.StatusOK {
			t.Fatalf("webhook %q failed: %d %s", text, r.StatusCode, string(b))
		}
		_ = inst.Router().WaitTelegramWebhooks(context.Background())
	}
	sendCB := func(data string) {
		t.Helper()
		r, b := doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/webhook", whH, map[string]any{
			"callback_query": map[string]any{
				"id":   "cb-" + data,
				"from": map[string]any{"id": 10001},
				"data": data,
				"message": map[string]any{
					"message_id": 42,
					"chat":       map[string]any{"id": 10001},
				},
			},
		})
		if r.StatusCode != http.StatusOK {
			t.Fatalf("callback %q failed: %d %s", data, r.StatusCode, string(b))
		}
		_ = inst.Router().WaitTelegramWebhooks(context.Background())
	}

	// 1. /menu returns inline keyboard with MiSub-style buttons.
	sendMsg("/menu")
	mu.Lock()
	if len(tgCalls) == 0 {
		mu.Unlock()
		t.Fatalf("expected sendMessage for /menu")
	}
	lastCall := tgCalls[len(tgCalls)-1]
	rawMenu, _ := json.Marshal(lastCall)
	mu.Unlock()
	menuStr := string(rawMenu)
	for _, want := range []string{"快捷菜单", "节点列表", "机场列表", "标签管理", "全启用", "全禁用", "清空"} {
		if !strings.Contains(menuStr, want) {
			t.Fatalf("expected /menu payload to contain %q, got %s", want, menuStr)
		}
	}

	// 2. Callback flow: cmd_list_node -> tag_node___all__ -> node_action_node_0 -> toggle_node_0.
	sendCB("cmd_list_node")
	sendCB("tag_node___all__")
	sendCB("node_action_node_0")
	sendCB("toggle_node_0")

	// Verify node was toggled to disabled.
	resp, dataBody := doReqWithHeaders(t, http.MethodGet, base+"/api/data", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(dataBody), `"enabled":false`) {
		t.Fatalf("expected node to be disabled after toggle_node_0, got %s", string(dataBody))
	}

	// 3. Bind profile & push a new node -> auto-linked to bound profile.
	sendCB("cmd_bind")
	sendCB("bind_profile_" + profID)
	sendMsg("trojan://secret@1.1.1.1:443#AutoBoundNode")

	resp, dataBody = doReqWithHeaders(t, http.MethodGet, base+"/api/data", adminH, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(dataBody), "AutoBoundNode") {
		t.Fatalf("expected AutoBoundNode in /api/data, got %s", string(dataBody))
	}
	var allData struct {
		Profiles []struct {
			ID          string   `json:"id"`
			ManualNodes []string `json:"manualNodes"`
		} `json:"profiles"`
	}
	_ = json.Unmarshal(dataBody, &allData)
	foundLinked := false
	for _, p := range allData.Profiles {
		if p.ID == profID && len(p.ManualNodes) > 0 {
			foundLinked = true
		}
	}
	if !foundLinked {
		t.Fatalf("expected newly pushed node to be auto-linked to bound profile %s, got %s", profID, string(dataBody))
	}

	// 4. Tag management & batch enable all.
	sendCB("tmls_node")
	sendCB("cmd_enable_all")

	mu.Lock()
	hasEdit := false
	for _, m := range methods {
		if m == "editMessageText" {
			hasEdit = true
			break
		}
	}
	mu.Unlock()
	if !hasEdit {
		t.Fatalf("expected editMessageText to be called for inline callback navigation, got methods=%v", methods)
	}

	// 5. Route plan without exit linkId/shortLink renders default user ?plan=<id> link in /profiles and /sub.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":    "自动短链组",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("create plan failed: %d %s", resp.StatusCode, string(body))
	}
	var p2Resp map[string]any
	_ = json.Unmarshal(body, &p2Resp)
	p2Data, _ := p2Resp["data"].(map[string]any)
	p2UUID, _ := p2Data["id"].(string)
	if p2LinkID, _ := p2Data["linkId"].(string); p2LinkID != "" {
		t.Fatalf("expected empty linkId on pure route plan, got %q", p2LinkID)
	}

	sendMsg("/profiles")
	mu.Lock()
	profMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(profMsg, "方案列表") || !strings.Contains(profMsg, "自动短链组") {
		t.Fatalf("expected /profiles to list 方案列表 and 自动短链组, got %s", profMsg)
	}

	// Create a user bound to p2UUID so /sub <name> renders the user subscription link cleanly.
	code, tgUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "tg-user@example.com",
		"planId": p2UUID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, tgUserRes)
	}
	tgTok := tgUserRes["data"].(map[string]any)["subscription"].(map[string]any)["token"].(string)

	// /sub <name> resolves route plan by name and shows bound user's direct subscription link.
	sendMsg("/sub 自动短链组")
	mu.Lock()
	subMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(subMsg, "/sub/"+tgTok) {
		t.Fatalf("expected /sub by name to show /sub/%s URL, got %s", tgTok, subMsg)
	}

	// cmd_profiles callback works via editMessageText.
	sendCB("cmd_profiles")
	mu.Lock()
	cbProfMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(cbProfMsg, "方案列表") || !strings.Contains(cbProfMsg, "自动短链组") {
		t.Fatalf("expected cmd_profiles callback to render plan list, got %s", cbProfMsg)
	}

	// 6. /search includes status, type icon, index, and protocol; /help lists /import, /export, /sort, /dup.
	sendMsg("/search 香港")
	mu.Lock()
	searchMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(searchMsg, "#1") || !strings.Contains(searchMsg, "VLESS") {
		t.Fatalf("expected /search to show index and protocol, got %s", searchMsg)
	}

	sendMsg("/help")
	mu.Lock()
	helpMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	for _, cmd := range []string{"/import", "/export", "/sort", "/dup"} {
		if !strings.Contains(helpMsg, cmd) {
			t.Fatalf("expected /help to list %s, got %s", cmd, helpMsg)
		}
	}

	// 7. /backup with neither WebDAV nor R2 enabled returns friendly warning instead of failing WebDAV.
	sendMsg("/backup")
	mu.Lock()
	bkpMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(bkpMsg, "未启用任何云端备份") {
		t.Fatalf("expected /backup unconfigured notice, got %s", bkpMsg)
	}

	// 8. Remote sub operations: /copy sub 1, /disable sub 1, /enable sub 1, /info sub 1.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name":    "测试机场",
		"url":     "https://airport.example.com/sub",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sub failed: %d %s", resp.StatusCode, string(body))
	}
	sendMsg("/copy sub 1")
	mu.Lock()
	copySubMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(copySubMsg, "https://airport.example.com/sub") {
		t.Fatalf("expected /copy sub 1 to return subscription URL, got %s", copySubMsg)
	}
	sendMsg("/disable sub 1")
	mu.Lock()
	disSubMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(disSubMsg, "已禁用") || !strings.Contains(disSubMsg, "订阅") {
		t.Fatalf("expected /disable sub 1 confirmation, got %s", disSubMsg)
	}
	sendMsg("/info sub 1")
	mu.Lock()
	infoSubMsg, _ := tgCalls[len(tgCalls)-1]["text"].(string)
	mu.Unlock()
	if !strings.Contains(infoSubMsg, "测试机场") || !strings.Contains(infoSubMsg, "禁用") {
		t.Fatalf("expected /info sub 1 to show disabled subscription detail, got %s", infoSubMsg)
	}

	// 9. POST /api/telegram/setup respects explicit pollingMode=false over saved pollingMode=true and returns mode.
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/settings", adminH, map[string]any{
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   true,
			"pollingMode":    true,
			"webhookSecret":  "interactive-secret",
			"allowedUserIds": []string{"10001"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save pollingMode=true failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{
		"useSharedBot":  true,
		"webhookSecret": "interactive-secret",
		"pollingMode":   false,
	})
	var setupWebhookRes map[string]any
	_ = json.Unmarshal(body, &setupWebhookRes)
	if resp.StatusCode != http.StatusOK || setupWebhookRes["mode"] != "webhook" {
		t.Fatalf("expected mode=webhook when pollingMode=false overrides saved true, got status=%d body=%s", resp.StatusCode, string(body))
	}
	whObj, _ := setupWebhookRes["webhook"].(map[string]any)
	if errMsg, _ := whObj["error"].(string); strings.Contains(errMsg, "Long Polling") {
		t.Fatalf("expected non-polling webhook result, got %+v", whObj)
	}

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/telegram/setup", adminH, map[string]any{
		"useSharedBot":  true,
		"webhookSecret": "interactive-secret",
		"pollingMode":   true,
	})
	var setupPollRes map[string]any
	_ = json.Unmarshal(body, &setupPollRes)
	if resp.StatusCode != http.StatusOK || setupPollRes["mode"] != "polling" {
		t.Fatalf("expected mode=polling when pollingMode=true, got status=%d body=%s", resp.StatusCode, string(body))
	}
}
