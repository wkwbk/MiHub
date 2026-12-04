package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestTelegramInteractiveMenuAndCallbacks(t *testing.T) {
	var (
		mu       sync.Mutex
		tgCalls  []map[string]any
		methods  []string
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
	inst.Router().ConfigureTelegramTestBaseURL(mockTG.URL)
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
		"name":     "测试订阅组",
		"customId": "test-prof",
		"enabled":  true,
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
}
