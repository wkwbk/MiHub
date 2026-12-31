package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

type recordedWorkerSession struct {
	mu       sync.Mutex
	pushes   []protocol.WorkerConfigPush
	commands []protocol.WorkerCommand
	conn     *websocket.Conn
}

func (r *recordedWorkerSession) latestPush() (protocol.WorkerConfigPush, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pushes) == 0 {
		return protocol.WorkerConfigPush{}, false
	}
	return r.pushes[len(r.pushes)-1], true
}

func (r *recordedWorkerSession) pushCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pushes)
}

func (r *recordedWorkerSession) hasKickFor(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, cmd := range r.commands {
		if cmd.Action == "kick_user" && cmd.Payload == key {
			return true
		}
	}
	return false
}

func connectRecordingWorker(t *testing.T, base, wkID, name, region, publicHost string) *recordedWorkerSession {
	t.Helper()
	wsURL, err := protocol.HTTPToWSURL(base, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsHC, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	wsCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPClient: wsHC,
		HTTPHeader: http.Header{"Authorization": {"Bearer test-worker-token"}},
	})
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	if err := protocol.WriteWSMessage(wsCtx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID: wkID, Name: name, Region: region, PublicHost: publicHost, Version: "0.4.0",
	}); err != nil {
		_ = conn.CloseNow()
		t.Fatalf("WS register: %v", err)
	}
	if ack, err := protocol.ReadWSMessage(wsCtx, conn); err != nil || ack.Type != protocol.WSMsgRegisterAck {
		_ = conn.CloseNow()
		t.Fatalf("expected register_ack, got %+v err=%v", ack, err)
	}

	rec := &recordedWorkerSession{conn: conn}
	t.Cleanup(func() { _ = conn.CloseNow() })
	go func() {
		for {
			env, rErr := protocol.ReadWSMessage(context.Background(), conn)
			if rErr != nil {
				return
			}
			switch env.Type {
			case protocol.WSMsgConfigPush:
				var push protocol.WorkerConfigPush
				if json.Unmarshal(env.Payload, &push) == nil {
					rec.mu.Lock()
					rec.pushes = append(rec.pushes, push)
					rec.mu.Unlock()
					_ = protocol.WriteWSMessage(context.Background(), conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
						ID:          wkID,
						ConfigHash:  push.ConfigHash,
						AppliedHash: push.ConfigHash,
						OK:          true,
					})
				}
			case protocol.WSMsgCommand:
				var cmd protocol.WorkerCommand
				if json.Unmarshal(env.Payload, &cmd) == nil {
					rec.mu.Lock()
					rec.commands = append(rec.commands, cmd)
					rec.mu.Unlock()
				}
			}
		}
	}()
	return rec
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", desc)
}

func TestMode2AgentUserScopeAutoPushKickAndPlanPruningLifecycle(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	wkRec := connectRecordingWorker(t, base, "wk-jp-1", "Tokyo-1", "JP", "jp1.example.com")

	// Create 1 VLESS inbound on wk-jp-1 (worker has NO tags yet; 0 default clients).
	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-jp-1", "core": "xray", "protocol": "vless",
		"remark": "JP VLESS", "port": 24443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %+v", code, ibRes)
	}

	// 1. Create self-hosted Agent User charlie with Scope matching workerTags:["JP"].
	code, addRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":   "charlie@example.com",
		"totalGB": int64(2000),
		"enable":  true,
		"scope": map[string]any{
			"enabled":    true,
			"mode":       "selector",
			"workerTags": []string{"JP"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, addRes)
	}
	userObj := addRes["user"].(map[string]any)
	agentUserID := userObj["id"].(string)
	agentUUID := userObj["uuid"].(string)
	agentTKey := userObj["telemetryKey"].(string)

	// 2. Add tag "JP" to wk-jp-1 -> MUST automatically push config containing charlie's UUID & TelemetryKey!
	code, _ = doAdminJSON(t, base, http.MethodPut, "/api/agent/workers/wk-jp-1", map[string]any{
		"tags": []string{"JP"},
	})
	if code != http.StatusOK {
		t.Fatalf("update worker tags failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, agentUUID) && strings.Contains(push.XrayConfig, agentTKey)
	}, "worker config push containing charlie after tagging wk-jp-1 with JP")

	// 3. Create Plan P1 referencing charlie and Plan P2 without selfHostedUsers; bind 1 SubUser to P1.
	code, p1Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "JP Plan", "enabled": true,
		"selfHostedUsers": []string{agentUserID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create P1 failed: %d %+v", code, p1Res)
	}
	p1ID := p1Res["data"].(map[string]any)["id"].(string)

	code, p2Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Empty Plan", "enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create P2 failed: %d %+v", code, p2Res)
	}
	p2ID := p2Res["data"].(map[string]any)["id"].(string)

	code, suRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "Charlie Sub Outlet",
		"kind":   "standard",
		"planId": p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d %+v", code, suRes)
	}
	suData := suRes["data"].(map[string]any)
	suID := suData["user"].(map[string]any)["id"].(string)
	shareToken := suData["user"].(map[string]any)["token"].(string)

	// Verify GET /api/data reports userCount=1 & selfHostedNodeCount=1 for P1 and 0 for P2.
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == p1ID && (p["userCount"] != float64(1) || p["selfHostedNodeCount"] != float64(1)) {
			t.Fatalf("expected p1 userCount=1 selfHostedNodeCount=1, got %+v", p)
		}
		if p["id"] == p2ID && (p["userCount"] != float64(0) || p["selfHostedNodeCount"] != float64(0)) {
			t.Fatalf("expected p2 userCount=0 selfHostedNodeCount=0, got %+v", p)
		}
	}

	// Switch SubUser onto P2 and back to P1 via PATCH /api/sub-users/{id}.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+suID, map[string]any{"planId": p2ID})
	if code != http.StatusOK {
		t.Fatalf("switch sub-user onto P2 failed: %d", code)
	}
	code, subUsersList := doAdminJSON(t, base, http.MethodGet, "/api/sub-users", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-users failed: %d", code)
	}
	foundSub := false
	for _, raw := range subUsersList["data"].([]any) {
		item := raw.(map[string]any)
		if item["user"].(map[string]any)["id"] == suID {
			foundSub = true
			if boundPlan, _ := item["plan"].(map[string]any); boundPlan == nil || boundPlan["planId"] != p2ID {
				t.Fatalf("expected sub-user bound to p2ID, got %+v", item["plan"])
			}
		}
	}
	if !foundSub {
		t.Fatalf("sub-user not found in GET /api/sub-users")
	}
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+suID, map[string]any{"planId": p1ID})
	if code != http.StatusOK {
		t.Fatalf("restore sub-user onto P1 failed: %d", code)
	}

	// 4. Over-quota telemetry -> auto-disables charlie, pushes kick_user(TelemetryKey), removes UUID from Xray config, and marks pure self-hosted sub expired!
	if err := protocol.WriteWSMessage(context.Background(), wkRec.conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: "wk-jp-1",
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				agentTKey: {Up: 1200, Down: 1200}, // 2400 >= 2000 quota
			},
		},
	}); err != nil {
		t.Fatalf("send over-quota telemetry: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && !strings.Contains(push.XrayConfig, agentUUID) && wkRec.hasKickFor(agentTKey)
	}, "over-quota kick_user and config push removing charlie")

	// Flush telemetry and verify GET /api/agent/users/{id}/traffic-history returns attributed data.
	if err := inst.Master().FlushDirtyTelemetry(); err != nil {
		t.Fatalf("FlushDirtyTelemetry: %v", err)
	}
	code, histRes := doAdminJSON(t, base, http.MethodGet, "/api/agent/users/"+agentUserID+"/traffic-history?hours=24", nil)
	if code != http.StatusOK {
		t.Fatalf("GET agent user traffic history failed: %d %+v", code, histRes)
	}
	histItems, _ := histRes["items"].([]any)
	if len(histItems) == 0 || histItems[0].(map[string]any)["up"] != float64(1200) || histItems[0].(map[string]any)["down"] != float64(1200) {
		t.Fatalf("unexpected agent user traffic history: %+v", histRes)
	}

	// Pure self-hosted subscription check while quota-disabled -> emits expired notice node without charlie UUID.
	subResp, subBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+shareToken+"?target=nodes", "198.51.100.55", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK || strings.Contains(subBody, agentUUID) || !strings.Contains(subBody, "127.0.0.1:443") {
		t.Fatalf("expected quota-disabled pure self-hosted subscription to show notice node, got status=%d body:\n%s", subResp.StatusCode, subBody)
	}

	// 5. Reset traffic re-enables charlie and restores credential push!
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/agent/users/"+agentUserID+"/reset-traffic", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("reset traffic failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, agentUUID)
	}, "config push restoring charlie after traffic reset")

	// 6. DELETE /api/agent/users/{id} removes credential from Worker AND prunes selfHostedUsers from P1!
	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/agent/users/"+agentUserID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete agent user failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && !strings.Contains(push.XrayConfig, agentUUID)
	}, "config push removing deleted agent user")

	code, dataAfterDel := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data after delete failed: %d", code)
	}
	for _, rawP := range dataAfterDel["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == p1ID {
			if sh, _ := p["selfHostedUsers"].([]any); len(sh) != 0 {
				t.Fatalf("expected deleted agent user pruned from P1.selfHostedUsers, got %+v", sh)
			}
		}
	}
}

func TestMode2PlanMutationDoesNotTouchWorkerAndNestedSubProfileRendersSelfHostedUsers(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	wkRec := connectRecordingWorker(t, base, "wk-sg-nest", "SG-Nest", "SG", "sg-nest.example.com")
	code, _ := doAdminJSON(t, base, http.MethodPut, "/api/agent/workers/wk-sg-nest", map[string]any{"tags": []string{"SG"}})
	if code != http.StatusOK {
		t.Fatalf("tag worker failed: %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-sg-nest", "core": "xray", "protocol": "vless",
		"remark": "SG Nest VLESS", "port": 25443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d", code)
	}

	// Create self-hosted user dave with Scope matching SG tag -> pushes immediately.
	code, daveRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email": "dave@example.com", "enable": true,
		"scope": map[string]any{"enabled": true, "mode": "selector", "workerTags": []string{"SG"}},
	})
	if code != http.StatusCreated {
		t.Fatalf("create dave failed: %d %+v", code, daveRes)
	}
	daveObj := daveRes["user"].(map[string]any)
	daveID := daveObj["id"].(string)
	daveUUID := daveObj["uuid"].(string)

	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, daveUUID)
	}, "worker config push containing dave")

	pushesBeforePlanEdits := wkRec.pushCount()

	// Create Child Plan, Parent Plan nesting Child Plan, and SubUser -> ZERO additional worker pushes!
	code, childRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Child Profile", "enabled": true,
		"selfHostedUsers": []string{daveID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create child failed: %d %+v", code, childRes)
	}
	childID := childRes["data"].(map[string]any)["id"].(string)

	code, parentRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Parent Profile", "enabled": true, "subProfiles": []string{childID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create parent failed: %d %+v", code, parentRes)
	}
	parentID := parentRes["data"].(map[string]any)["id"].(string)

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name": "Dave Outlet", "planId": parentID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d %+v", code, subRes)
	}
	subTok := subRes["data"].(map[string]any)["user"].(map[string]any)["token"].(string)

	// Give any stray async goroutine a moment, then assert ZERO extra worker pushes occurred.
	time.Sleep(150 * time.Millisecond)
	if got := wkRec.pushCount(); got != pushesBeforePlanEdits {
		t.Fatalf("Mode 2 zero-coupling violated: plan/sub-user edits triggered worker push (%d -> %d)", pushesBeforePlanEdits, got)
	}

	// Pulling Parent Plan's SubUser renders dave's finished node from nested Child Plan!
	resp, body := doShareHTTP(t, http.MethodGet, base+"/sub/"+subTok+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, daveUUID+"@sg-nest.example.com:25443") {
		t.Fatalf("expected nested child selfHostedUsers rendered, got status=%d body:\n%s", resp.StatusCode, body)
	}
}

func TestProfileEnrichedPayloadAndAgentUserTogglePreservesFields(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	_ = connectRecordingWorker(t, base, "wk-enrich-1", "Tokyo-Enrich", "JP", "enrich.example.com")
	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-enrich-1", "core": "xray", "protocol": "vless",
		"remark": "Enrich VLESS", "port": 26443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %+v", code, ibRes)
	}

	expMs := time.Now().Add(72 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(20 << 30)
	code, userCreate := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":        "keep-fields@example.com",
		"note":         "DoNotWipe",
		"flow":         "xtls-rprx-vision",
		"expiryTime":   expMs,
		"totalGB":      totalBytes,
		"resetDay":     12,
		"maxOnlineIps": 4,
		"scope":        map[string]any{"enabled": true, "mode": "all"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, userCreate)
	}
	agentUserID := userCreate["user"].(map[string]any)["id"].(string)

	// POST /api/profiles must return enriched userCount and selfHostedNodeCount immediately.
	code, profCreate := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":            "Enriched Plan",
		"enabled":         true,
		"selfHostedUsers": []string{agentUserID},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/profiles failed: %d %+v", code, profCreate)
	}
	createdData := profCreate["data"].(map[string]any)
	profileID := createdData["id"].(string)
	if createdData["userCount"] != float64(0) || createdData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected enriched counts on POST /api/profiles, got %+v", createdData)
	}

	// Bind 1 SubUser to profileID.
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "Enriched Sub",
		"planId": profileID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d", code)
	}

	// PATCH /api/profiles/{id} must preserve enriched userCount=1 and selfHostedNodeCount=1.
	code, profPatch := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profileID, map[string]any{
		"name": "Enriched Plan Updated",
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH /api/profiles failed: %d %+v", code, profPatch)
	}
	patchedData := profPatch["data"].(map[string]any)
	if patchedData["userCount"] != float64(1) || patchedData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected userCount=1, selfHostedNodeCount=1 on PATCH /api/profiles, got %+v", patchedData)
	}

	// POST /api/agent/users/{id}/toggle enable=false must disable without wiping note/flow/quota/expiry/maxOnlineIps.
	code, toggleRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/"+agentUserID+"/toggle", map[string]any{"enable": false})
	if code != http.StatusOK || toggleRes["success"] != true {
		t.Fatalf("toggle enable=false failed: %d %+v", code, toggleRes)
	}
	snap, found := inst.Master().GetUserSnapshot(agentUserID)
	if !found || snap.Enable {
		t.Fatalf("expected disabled user snapshot, got found=%v snap=%+v", found, snap)
	}
	if snap.Note != "DoNotWipe" || snap.Flow != "xtls-rprx-vision" || snap.ExpiryTime != expMs ||
		snap.TotalGB != totalBytes || snap.ResetDay != 12 || snap.MaxOnlineIPs != 4 {
		t.Fatalf("toggle enable=false wiped agent user fields: %+v", snap)
	}
}
