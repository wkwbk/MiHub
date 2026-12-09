package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestAgentUserDedicatedProfileAndManagedNodeProtection(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Register a real Worker via WebSocket + create Inbound & Agent User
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
	const wkID = "wk-jp-vip"
	if err := protocol.WriteWSMessage(wsCtx, wsConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         wkID,
		Name:       "Tokyo-Edge",
		Region:     "JP",
		PublicHost: "jp.example.com",
		Version:    "0.3.0-beta.7",
	}); err != nil {
		t.Fatalf("worker WS register write failed: %v", err)
	}
	if ackEnv, err := protocol.ReadWSMessage(wsCtx, wsConn); err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}
	go func() {
		for {
			if _, rErr := protocol.ReadWSMessage(wsCtx, wsConn); rErr != nil {
				return
			}
		}
	}()

	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": wkID,
		"core":     "xray",
		"protocol": "vless",
		"remark":   "JP VLESS",
		"port":     24443,
		"enabled":  true,
		"streamSettings": map[string]any{
			"network":  "tcp",
			"security": "none",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %+v", code, ibRes)
	}
	ibID := ibRes["inbound"].(map[string]any)["id"].(string)

	expMs := time.Now().Add(48 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(10 * 1024 * 1024 * 1024) // 10 GiB in bytes
	code, usrRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":        "vip-alice@example.com",
		"enable":       true,
		"subSync":      true,
		"totalGB":      totalBytes,
		"expiryTime":   expMs,
		"inboundScope": "all",
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, usrRes)
	}
	userID := usrRes["user"].(map[string]any)["id"].(string)
	managedNodeID := fmt.Sprintf("agent:%s:%s", ibID, userID)

	// 2. Managed Node Protection on /api/nodes/*
	// 2a. Cannot spoof source:"agent" when creating manual node
	code, spoofRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name":   "NormalManual",
		"url":    "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#NormalManual",
		"source": "agent",
	})
	if code != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %+v", code, spoofRes)
	}
	manualNodeData := spoofRes["data"].(map[string]any)
	manualNodeID := manualNodeData["id"].(string)
	if manualNodeData["source"] == "agent" {
		t.Fatalf("expected source:'agent' stripped from manual node create, got %+v", manualNodeData)
	}

	// 2b. PATCH protected fields on managed node -> 403; sortIndex/colorTag -> 200
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/nodes/"+managedNodeID, map[string]any{
		"name": "Hijacked Name",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 patching managed node name, got %d", code)
	}
	code, patchColorRes := doAdminJSON(t, base, http.MethodPatch, "/api/nodes/"+managedNodeID, map[string]any{
		"sortIndex": 5,
		"colorTag":  "sky",
	})
	if code != http.StatusOK || patchColorRes["data"].(map[string]any)["colorTag"] != "sky" {
		t.Fatalf("expected sortIndex/colorTag allowed on managed node, got %d %+v", code, patchColorRes)
	}

	// 2c. DELETE managed node -> 403
	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/nodes/"+managedNodeID, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting managed node, got %d", code)
	}

	// 2d. Batch ops: targeting only managed -> 403; all:true -> skips managed cleanly
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch", map[string]any{
		"action": "disable",
		"ids":    []string{managedNodeID},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 disabling only managed node, got %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch-rename", map[string]any{
		"updates": []map[string]any{{"id": managedNodeID, "name": "Hacked"}},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 batch-renaming managed node, got %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch-tags", map[string]any{
		"updates": []map[string]any{{"id": managedNodeID, "tags": []string{"Hack"}}},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 batch-tagging managed node, got %d", code)
	}
	code, delAllRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch-delete", map[string]any{
		"all": true,
	})
	if code != http.StatusOK {
		t.Fatalf("expected batch-delete all:true 200 skipping managed, got %d %+v", code, delAllRes)
	}
	delData := delAllRes["data"].(map[string]any)
	deletedIDs := delData["deletedIds"].([]any)
	if len(deletedIDs) != 1 || deletedIDs[0] != manualNodeID {
		t.Fatalf("expected only manualNodeID %q deleted, got %+v", manualNodeID, deletedIDs)
	}
	if skipped, _ := delData["skippedManagedCount"].(float64); skipped < 1 {
		t.Fatalf("expected skippedManagedCount >= 1, got %+v", delData)
	}

	// 3. Dedicated Profile from Agent User (404 missing, 201 create, 200 idempotent)
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/profiles/from-agent-user", map[string]any{
		"userId": "usr-nonexistent",
	})
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent userId, got %d", code)
	}

	code, profRes1 := doAdminJSON(t, base, http.MethodPost, "/api/profiles/from-agent-user", map[string]any{
		"userId": userID,
	})
	if code != http.StatusCreated || profRes1["created"] != true {
		t.Fatalf("expected 201 created dedicated profile, got %d %+v", code, profRes1)
	}
	profData := profRes1["data"].(map[string]any)
	if profData["isPublic"] != false || profData["agentUserId"] != userID || profData["agentAutoSync"] != true {
		t.Fatalf("unexpected dedicated profile attributes: %+v", profData)
	}
	linkID := profData["linkId"].(string)

	code, profRes2 := doAdminJSON(t, base, http.MethodPost, "/api/profiles/from-agent-user", map[string]any{
		"userId": userID,
	})
	if code != http.StatusOK || profRes2["created"] != false || profRes2["data"].(map[string]any)["id"] != profData["id"] {
		t.Fatalf("expected 200 idempotent return of existing dedicated profile, got %d %+v", code, profRes2)
	}

	// Verify /api/data enrichment for bound profile
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	var enrichedProf map[string]any
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == profData["id"] {
			enrichedProf = p
		}
	}
	if enrichedProf == nil || enrichedProf["agentUserEmail"] != "vip-alice@example.com" || enrichedProf["agentUserNodeCount"] != float64(1) {
		t.Fatalf("expected enriched agentUser metadata in /api/data, got %+v", enrichedProf)
	}

	// 4. Send real worker telemetry via WS telemetry frame & verify dynamic nodes + Subscription-Userinfo
	if err := protocol.WriteWSMessage(wsCtx, wsConn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: wkID,
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				"vip-alice@example.com": {Up: 4096, Down: 12345},
			},
		},
	}); err != nil {
		t.Fatalf("worker heartbeat write failed: %v", err)
	}
	// Wait briefly for Master hub goroutine to ingest WS heartbeat telemetry
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := inst.Master().GetUserSnapshot(userID); ok && snap.Down >= 12345 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	subResp, subBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK {
		t.Fatalf("expected dedicated sub 200, got %d", subResp.StatusCode)
	}
	if !strings.Contains(subBody, "jp.example.com:24443") || (!strings.Contains(subBody, "vip-alice@example.com") && !strings.Contains(subBody, "vip-alice%40example.com")) {
		t.Fatalf("expected live agent inbound node in dedicated profile output, got:\n%s", subBody)
	}
	userInfo := subResp.Header.Get("Subscription-Userinfo")
	wantExp := fmt.Sprintf("expire=%d", expMs/1000)
	wantTotal := fmt.Sprintf("total=%d", totalBytes)
	if !strings.Contains(userInfo, "upload=4096") || !strings.Contains(userInfo, "download=12345") ||
		!strings.Contains(userInfo, wantTotal) || !strings.Contains(userInfo, wantExp) {
		t.Fatalf("expected Subscription-Userinfo with live usage + total + expire sec, got %q", userInfo)
	}

	// 5. Disable subSync on user -> manual nodes removed, but dedicated profile still serves hydrated links!
	code, _ = doAdminJSON(t, base, http.MethodPut, "/api/agent/users/"+userID, map[string]any{
		"email":        "vip-alice@example.com",
		"inboundScope": "all",
		"totalGB":      totalBytes,
		"expiryTime":   expMs,
		"subSync":      false,
	})
	if code != http.StatusOK {
		t.Fatalf("update user subSync=false failed: %d", code)
	}
	subRespNoSync, subBodyNoSync := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?target=nodes", "198.51.100.31", "v2rayN/7.0", "", nil)
	if subRespNoSync.StatusCode != http.StatusOK || !strings.Contains(subBodyNoSync, "jp.example.com:24443") {
		t.Fatalf("expected dedicated profile to fall back to hydrated user links when subSync=false, got status=%d body:\n%s", subRespNoSync.StatusCode, subBodyNoSync)
	}

	// 6. Disable/Expire agent user -> dedicated profile shows expired notice node AND still reports Subscription-Userinfo
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/agent/users/"+userID+"/toggle", map[string]any{"enable": false})
	if code != http.StatusOK {
		t.Fatalf("toggle user disable failed: %d", code)
	}
	disResp, disBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?target=nodes", "198.51.100.32", "v2rayN/7.0", "", nil)
	if disResp.StatusCode != http.StatusOK || strings.Contains(disBody, "jp.example.com:24443") || !strings.Contains(disBody, "127.0.0.1:443") {
		t.Fatalf("expected disabled bound user dedicated profile to return notice node without real link, got:\n%s", disBody)
	}
	if disResp.Header.Get("Subscription-Userinfo") == "" {
		t.Fatalf("expected Subscription-Userinfo still present on disabled/expired bound user response")
	}
}
