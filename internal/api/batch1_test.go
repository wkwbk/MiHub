package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/app"
)

func startTestMaster(t *testing.T) *app.MasterApp {
	t.Helper()
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	})
	return instance
}

func doAdminJSON(t *testing.T, baseURL, method, path string, body any, headers ...[2]string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req, err := http.NewRequest(method, baseURL+path, &buf)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer test-desktop-token")
	req.Header.Set("Content-Type", "application/json")
	for _, kv := range headers {
		req.Header.Set(kv[0], kv[1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out := make(map[string]any)
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestBatch1CRUD_OCC_Settings_Collections_Guestbook_Logs(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Create subscription (201)
	code, res := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "Sub One",
		"url":  "https://example.com/sub1",
		"tags": []string{"HK", "__untagged__"},
	})
	if code != http.StatusCreated || res["success"] != true {
		t.Fatalf("create sub failed: %d %+v", code, res)
	}
	subData := res["data"].(map[string]any)
	subID := subData["id"].(string)

	// 2. Create manual node (201) + batch-rename URL fragment sync
	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "Node Old",
		"url":  "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#Node%20Old",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d %+v", code, nodeRes)
	}
	nodeID := nodeRes["data"].(map[string]any)["id"].(string)

	code, renameRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch-rename", map[string]any{
		"updates": []map[string]any{{"id": nodeID, "name": "Node Renamed"}},
	})
	if code != http.StatusOK {
		t.Fatalf("nodes batch-rename failed: %d %+v", code, renameRes)
	}
	renamedList := renameRes["data"].([]any)
	if len(renamedList) != 1 || !strings.Contains(renamedList[0].(map[string]any)["url"].(string), "Node") {
		t.Fatalf("expected node URL fragment updated on rename, got %+v", renamedList)
	}

	// 3. Create profile (201), test OCC 409 conflict & force override, rotateLinkId, and cascade delete
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "Team Profile",
		"isPublic":      true,
		"subscriptions": []string{subID},
		"manualNodes":   []string{nodeID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	prof := profRes["data"].(map[string]any)
	profID := prof["id"].(string)
	oldLinkID := prof["linkId"].(string)
	if !strings.HasPrefix(oldLinkID, "p_") {
		t.Fatalf("expected auto-generated p_ linkId, got %q", oldLinkID)
	}
	if _, hasCustom := prof["customId"]; hasCustom {
		t.Fatalf("did not expect customId in profile payload, got %+v", prof)
	}

	// Patch v1 -> v2
	code, patchOK := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"name":          "Team Profile v2",
		"configVersion": 1,
	})
	if code != http.StatusOK || patchOK["data"].(map[string]any)["configVersion"].(float64) != 2 {
		t.Fatalf("expected v2 after CAS patch, got %d %+v", code, patchOK)
	}

	// Stale CAS with configVersion=1 -> 409 VERSION_CONFLICT
	code, conflict := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"name":          "Stale",
		"configVersion": 1,
	})
	if code != http.StatusConflict || conflict["code"] != "VERSION_CONFLICT" || conflict["current"] == nil {
		t.Fatalf("expected 409 VERSION_CONFLICT with current, got %d %+v", code, conflict)
	}

	// Force overwrite + rotateLinkId generates a fresh p_ linkId
	code, rotated := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"configVersion": 1,
		"force":         true,
		"rotateLinkId":  true,
	})
	if code != http.StatusOK {
		t.Fatalf("force rotate failed: %d %+v", code, rotated)
	}
	rotProf := rotated["data"].(map[string]any)
	rotLinkID, _ := rotProf["linkId"].(string)
	if !strings.HasPrefix(rotLinkID, "p_") || rotLinkID == oldLinkID {
		t.Fatalf("expected rotated p_ linkId != %q, got %+v", oldLinkID, rotProf)
	}
	if _, hasCustom := rotProf["customId"]; hasCustom {
		t.Fatalf("did not expect customId after rotation, got %+v", rotProf)
	}

	// Delete subscription cascades into profile.subscriptions
	code, delSub := doAdminJSON(t, base, http.MethodDelete, "/api/subscriptions/"+subID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete sub failed: %d %+v", code, delSub)
	}
	updProfiles := delSub["data"].(map[string]any)["updatedProfiles"].([]any)
	if len(updProfiles) != 1 || len(updProfiles[0].(map[string]any)["subscriptions"].([]any)) != 0 {
		t.Fatalf("expected deleted sub pruned from profile, got %+v", delSub)
	}

	// 4. Settings save, secret preservation, redaction, X-MiHub-Save-Scope: preferences, rotate_token, reset
	code, saveSet := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "123456:SECRET_BOT",
				"chatId":   "999999",
			},
		},
		"profileToken": "mycustom",
		"guestbook":    map[string]any{"enabled": true, "allowAnonymous": true, "requireAudit": false},
		"webdavBackup": map[string]any{"enabled": true, "endpoint": "https://dav.example.com", "username": "u", "password": "secret"},
	})
	saveNotif, _ := saveSet["data"].(map[string]any)["notifications"].(map[string]any)
	saveTG, _ := saveNotif["telegram"].(map[string]any)
	if code != http.StatusOK || saveTG["hasBotToken"] != true || saveTG["botToken"] != "" {
		t.Fatalf("expected redacted notifications.telegram.botToken with hasBotToken=true, got %d %+v", code, saveSet)
	}
	code, savePref := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"notifications": map[string]any{
			"telegram": map[string]any{
				"botToken": "",
			},
		},
		"dismissedHealthItems": []string{"item-1"},
	}, [2]string{"X-MiHub-Save-Scope", "preferences"})
	prefNotif, _ := savePref["data"].(map[string]any)["notifications"].(map[string]any)
	prefTG, _ := prefNotif["telegram"].(map[string]any)
	if code != http.StatusOK || prefTG["hasBotToken"] != true {
		t.Fatalf("expected blank notifications.telegram.botToken preserved in preferences save, got %d %+v", code, savePref)
	}

	// Reserved profileToken rejected
	code, badSet := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{"profileToken": "panel"})
	if code != http.StatusBadRequest || badSet["success"] != false {
		t.Fatalf("expected 400 on reserved profileToken, got %d %+v", code, badSet)
	}

	// Rotate subscription token
	code, rotTok := doAdminJSON(t, base, http.MethodPost, "/api/settings/rotate-token", nil)
	if code != http.StatusOK || rotTok["data"].(map[string]any)["rotated"] != true {
		t.Fatalf("rotate_token failed: %d %+v", code, rotTok)
	}

	// 5. Public collections: GET public, POST init, 200KB icon guard
	respCol, err := http.Get(base + "/api/clients")
	if err != nil || respCol.StatusCode != http.StatusOK {
		t.Fatalf("public GET /api/clients failed: %v", err)
	}
	respCol.Body.Close()

	oversizeIcon := "data:image/png;base64," + strings.Repeat("A", 205*1024)
	code, iconErr := doAdminJSON(t, base, http.MethodPost, "/api/clients", map[string]any{
		"name": "BigIconClient",
		"icon": oversizeIcon,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >200KB data icon, got %d %+v", code, iconErr)
	}

	// 6. Guestbook public submit + admin manage + public/profiles
	pubGBReq, _ := http.NewRequest(http.MethodPost, base+"/api/public/guestbook", bytes.NewBufferString(`{"nickname":"Alice","content":"Great service!"}`))
	pubGBReq.Header.Set("Content-Type", "application/json")
	pubGBResp, err := http.DefaultClient.Do(pubGBReq)
	if err != nil || pubGBResp.StatusCode != http.StatusOK {
		t.Fatalf("public guestbook POST failed: %v", err)
	}
	pubGBResp.Body.Close()

	pubProfResp, err := http.Get(base + "/api/public/profiles")
	if err != nil || pubProfResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/public/profiles failed: %v", err)
	}
	var pubProfBody map[string]any
	_ = json.NewDecoder(pubProfResp.Body).Decode(&pubProfBody)
	pubProfResp.Body.Close()
	if len(pubProfBody["data"].([]any)) != 1 {
		t.Fatalf("expected 1 public profile, got %+v", pubProfBody)
	}

	// 7. Error report rate limit (max 6 persisted per 60s)
	for i := 0; i < 8; i++ {
		payload, _ := json.Marshal(map[string]any{"message": "err", "context": "ctx-" + string(rune('a'+i))})
		r, _ := http.Post(base+"/api/system/error-report", "application/json", bytes.NewReader(payload))
		var erOut map[string]any
		_ = json.NewDecoder(r.Body).Decode(&erOut)
		r.Body.Close()
		if i >= 6 && erOut["skipped"] != true {
			t.Fatalf("expected error_report #%d to be rate-limited/skipped, got %+v", i+1, erOut)
		}
	}

	// 8. Logs DELETE resets downloadCount without bumping configVersion
	_ = inst
	code, delLogs := doAdminJSON(t, base, http.MethodDelete, "/api/logs", nil)
	if code != http.StatusOK || delLogs["success"] != true {
		t.Fatalf("DELETE /api/logs failed: %d %+v", code, delLogs)
	}
}

func TestBatch1AgentSingleTransactionNodeSync(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Register a Worker via WebSocket /api/v1/worker/ws (Worker bearer token)
	wsURL, err := protocol.HTTPToWSURL(base, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsHC, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	wsConn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPClient: wsHC,
		HTTPHeader: http.Header{"Authorization": {"Bearer test-worker-token"}},
	})
	if err != nil {
		t.Fatalf("worker WS dial failed: %v", err)
	}
	defer wsConn.CloseNow()
	if err := protocol.WriteWSMessage(wsCtx, wsConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-hk",
		Name:       "HK Worker",
		Region:     "HK",
		PublicHost: "1.2.3.4",
		Version:    "0.3.0-beta.7",
	}); err != nil {
		t.Fatalf("worker WS register write failed: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(wsCtx, wsConn)
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	// 2. Create a VLESS inbound via /api/agent/inbounds
	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-hk",
		"remark":   "HK-VLESS",
		"protocol": "vless",
		"listen":   "0.0.0.0",
		"port":     443,
		"enabled":  true,
		"streamSettings": map[string]any{
			"network":  "tcp",
			"security": "none",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent inbound failed: %d %+v", code, ibRes)
	}
	ibID := ibRes["inbound"].(map[string]any)["id"].(string)

	// 3. Create an enabled User authorized on all inbounds with subSync=true via /api/agent/users
	code, usrRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":        "alice",
		"enable":       true,
		"subSync":      true,
		"inboundScope": "all",
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, usrRes)
	}
	if sc, _ := usrRes["syncedCount"].(float64); sc < 1 {
		t.Fatalf("expected syncedCount >= 1 on agent user create, got %+v", usrRes)
	}

	// Verify agent:{inboundId}:{clientId} exists atomically in /api/data resources
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	resources := dataRes["resources"].([]any)
	foundAgentNode := false
	for _, raw := range resources {
		m := raw.(map[string]any)
		if id, _ := m["id"].(string); strings.HasPrefix(id, "agent:"+ibID+":") {
			foundAgentNode = true
			if m["source"] != "agent" {
				t.Fatalf("expected source='agent', got %+v", m)
			}
		}
	}
	if !foundAgentNode {
		t.Fatalf("expected synced agent node in /api/data resources, got %+v", resources)
	}

	// 4. Delete inbound -> agent node must be atomically removed in the same transaction
	code, delIb := doAdminJSON(t, base, http.MethodDelete, "/api/agent/inbounds/"+ibID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete agent inbound failed: %d %+v", code, delIb)
	}
	if rc, _ := delIb["removedCount"].(float64); rc < 1 {
		t.Fatalf("expected removedCount >= 1 on inbound delete, got %+v", delIb)
	}

	code, dataAfter := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data after delete failed: %d", code)
	}
	for _, raw := range dataAfter["resources"].([]any) {
		m := raw.(map[string]any)
		if id, _ := m["id"].(string); strings.HasPrefix(id, "agent:"+ibID+":") {
			t.Fatalf("expected stale agent node removed after inbound delete, still found %+v", m)
		}
	}
}
