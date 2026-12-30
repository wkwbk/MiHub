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

func TestPhase3MemberAPIsWorkerTagAutoPushAndKickLifecycle(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	wkRec := connectRecordingWorker(t, base, "wk-jp-1", "Tokyo-1", "JP", "jp1.example.com")

	// Create 1 VLESS inbound on wk-jp-1 (worker has NO tags yet).
	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-jp-1", "core": "xray", "protocol": "vless",
		"remark": "JP VLESS", "port": 24443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %+v", code, ibRes)
	}

	// Create 2 Profiles: P1 matches workerTags:["JP"], P2 matches all.
	code, p1Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "JP Plan", "enabled": true,
		"selfHostedSource": map[string]any{
			"enabled": true, "mode": "selector", "workerTags": []string{"JP"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create P1 failed: %d %+v", code, p1Res)
	}
	p1ID := p1Res["data"].(map[string]any)["id"].(string)

	code, p2Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Backup Plan", "enabled": true,
		"selfHostedSource": map[string]any{"enabled": true, "mode": "all"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create P2 failed: %d %+v", code, p2Res)
	}
	p2ID := p2Res["data"].(map[string]any)["id"].(string)

	// 1. POST /api/members with planIds=[p1ID] -> creates user + 1:1 user_subscription + user_plans.
	code, addRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":   "charlie@example.com",
		"totalGB": int64(2000),
		"enable":  true,
		"planId":  p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("add member failed: %d %+v", code, addRes)
	}
	addData := addRes["data"].(map[string]any)
	memberObj := addData["member"].(map[string]any)
	memberID := memberObj["id"].(string)
	memberUUID := memberObj["uuid"].(string)
	memberTKey := memberObj["telemetryKey"].(string)
	subObj := addData["subscription"].(map[string]any)
	shareToken := subObj["token"].(string)
	if subObj["userId"] != memberID || shareToken == "" {
		t.Fatalf("unexpected subscription: %+v", subObj)
	}

	// 2. Add tag "JP" to wk-jp-1 -> MUST automatically push config containing charlie's UUID & TelemetryKey!
	code, _ = doAdminJSON(t, base, http.MethodPut, "/api/agent/workers/wk-jp-1", map[string]any{
		"tags": []string{"JP"},
	})
	if code != http.StatusOK {
		t.Fatalf("update worker tags failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, memberUUID) && strings.Contains(push.XrayConfig, memberTKey)
	}, "worker config push containing charlie after tagging wk-jp-1 with JP")

	// 3. Verify GET /api/data reports userCount=1 for P1 and 0 for P2.
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == p1ID && p["userCount"] != float64(1) {
			t.Fatalf("expected p1 userCount=1, got %+v", p["userCount"])
		}
		if p["id"] == p2ID && p["userCount"] != float64(0) {
			t.Fatalf("expected p2 userCount=0, got %+v", p["userCount"])
		}
	}

	// 4. Switch member onto P2 (1:N single plan) + verify GET /api/members shows bound plan p2ID, then switch back to p1ID.
	code, reuseRes := doAdminJSON(t, base, http.MethodPatch, "/api/members/"+memberID, map[string]any{
		"planId": p2ID,
	})
	if code != http.StatusOK {
		t.Fatalf("switch member onto P2 failed: %d %+v", code, reuseRes)
	}
	code, globalList := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/members failed: %d", code)
	}
	foundGlobal := false
	for _, raw := range globalList["data"].([]any) {
		item := raw.(map[string]any)
		if item["member"].(map[string]any)["id"] == memberID {
			foundGlobal = true
			if boundPlan, _ := item["plan"].(map[string]any); boundPlan == nil || boundPlan["planId"] != p2ID {
				t.Fatalf("expected member bound to p2ID, got %+v", item["plan"])
			}
		}
	}
	if !foundGlobal {
		t.Fatalf("member not found in GET /api/members")
	}
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+memberID, map[string]any{
		"planId": p1ID,
	})
	if code != http.StatusOK {
		t.Fatalf("restore member onto P1 failed: %d", code)
	}

	// 5. Over-quota telemetry -> auto-disables member, pushes kick_user(TelemetryKey), removes UUID from Xray config, and blocks subscription!
	if err := protocol.WriteWSMessage(context.Background(), wkRec.conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: "wk-jp-1",
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				memberTKey: {Up: 1200, Down: 1200}, // 2400 >= 2000 quota
			},
		},
	}); err != nil {
		t.Fatalf("send over-quota telemetry: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && !strings.Contains(push.XrayConfig, memberUUID) && wkRec.hasKickFor(memberTKey)
	}, "over-quota kick_user and config push removing charlie")

	// Flush telemetry and verify GET /api/members/{id}/traffic-history returns attributed data.
	if err := inst.Master().FlushDirtyTelemetry(); err != nil {
		t.Fatalf("FlushDirtyTelemetry: %v", err)
	}
	code, histRes := doAdminJSON(t, base, http.MethodGet, "/api/members/"+memberID+"/traffic-history?hours=24", nil)
	if code != http.StatusOK || histRes["totalUp"] != float64(1200) || histRes["totalDown"] != float64(1200) {
		t.Fatalf("unexpected member traffic history: %d %+v", code, histRes)
	}

	// Blocked subscription check while quota-disabled.
	subResp, subBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+shareToken+"?target=nodes", "198.51.100.55", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK || strings.Contains(subBody, memberUUID) || !strings.Contains(subBody, "127.0.0.1:443") {
		t.Fatalf("expected quota-disabled member subscription blocked, got status=%d body:\n%s", subResp.StatusCode, subBody)
	}

	// 6. Reset traffic re-enables member and restores credential push!
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/members/"+memberID+"/reset-traffic", map[string]any{"reEnable": true})
	if code != http.StatusOK {
		t.Fatalf("reset traffic failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, memberUUID)
	}, "config push restoring charlie after traffic reset")

	// 7. DELETE /api/members/{memberID} cascades cleanly and removes credential.
	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/members/"+memberID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete global member failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && !strings.Contains(push.XrayConfig, memberUUID)
	}, "config push removing deleted member (no orphan credentials)")

	// 8. POST /api/members supports unbound creation, and PATCH /api/members/{id} binds single planId cleanly.
	code, emptyUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "standalone-user@example.com",
		"planId": "",
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/members with 0 profiles failed: %d %+v", code, emptyUserRes)
	}
	emptyItem := emptyUserRes["data"].(map[string]any)
	emptyID := emptyItem["member"].(map[string]any)["id"].(string)
	emptyUUID := emptyItem["member"].(map[string]any)["uuid"].(string)
	if emptyItem["plan"] != nil {
		t.Fatalf("expected nil bound plan initially, got %+v", emptyItem["plan"])
	}

	// Bind p2ID via PATCH /api/members/{id} -> pushes credential to wk-jp-1!
	code, boundRes := doAdminJSON(t, base, http.MethodPatch, "/api/members/"+emptyID, map[string]any{
		"planId": p2ID,
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH /api/members planId bind failed: %d %+v", code, boundRes)
	}
	code, listAfterBind := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/members after bind failed: %d", code)
	}
	var syncedPlan map[string]any
	for _, raw := range listAfterBind["data"].([]any) {
		item := raw.(map[string]any)
		if item["member"].(map[string]any)["id"] == emptyID {
			syncedPlan, _ = item["plan"].(map[string]any)
		}
	}
	if syncedPlan == nil || syncedPlan["planId"] != p2ID {
		t.Fatalf("expected bound plan p2ID after PATCH, got %+v", syncedPlan)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, emptyUUID)
	}, "worker config push after binding user via PATCH /api/members")

	// POST /api/members with initial planId creates 1:N binding in one call.
	code, singleUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "single-bind@example.com",
		"planId": p2ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/members with planId failed: %d %+v", code, singleUserRes)
	}
	if boundPlan, _ := singleUserRes["data"].(map[string]any)["plan"].(map[string]any); boundPlan == nil || boundPlan["planId"] != p2ID {
		t.Fatalf("expected initial planId binding from POST /api/members, got %+v", singleUserRes["data"])
	}
}

func TestPhase3NestedSubProfileMutationBumpsParentMemberWorker(t *testing.T) {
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

	// Child initially disabled selfHostedSource; Parent nests Child and has member dave.
	code, childRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Child Profile", "enabled": true,
		"selfHostedSource": map[string]any{"enabled": false, "mode": "selector", "workerTags": []string{"SG"}},
	})
	if code != http.StatusCreated {
		t.Fatalf("create child failed: %d", code)
	}
	childID := childRes["data"].(map[string]any)["id"].(string)

	code, parentRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Parent Profile", "enabled": true, "subProfiles": []string{childID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create parent failed: %d", code)
	}
	parentID := parentRes["data"].(map[string]any)["id"].(string)

	code, memRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email": "dave@example.com", "enable": true, "planId": parentID,
	})
	if code != http.StatusCreated {
		t.Fatalf("add dave failed: %d %+v", code, memRes)
	}
	daveUUID := memRes["data"].(map[string]any)["member"].(map[string]any)["uuid"].(string)

	// Enabling selfHostedSource on Child MUST propagate up to Parent's member dave and bump wk-sg-nest!
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+childID, map[string]any{
		"selfHostedSource": map[string]any{"enabled": true, "mode": "selector", "workerTags": []string{"SG"}},
	})
	if code != http.StatusOK {
		t.Fatalf("patch child failed: %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, daveUUID)
	}, "child profile update propagating dave credential to wk-sg-nest")
}

func TestProfileEnrichedPayloadAndMemberKickDisablePreservesFields(t *testing.T) {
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

	// POST /api/profiles must return enriched userCount and selfHostedNodeCount immediately.
	code, profCreate := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "Enriched Plan",
		"enabled":          true,
		"selfHostedSource": map[string]any{"enabled": true, "mode": "all"},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/profiles failed: %d %+v", code, profCreate)
	}
	createdData := profCreate["data"].(map[string]any)
	profileID := createdData["id"].(string)
	if createdData["userCount"] != float64(0) || createdData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected enriched counts on POST /api/profiles, got %+v", createdData)
	}

	// Add member with full metadata + quota fields bound to profileID.
	expMs := time.Now().Add(72 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(20 << 30)
	code, memCreate := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":        "keep-fields@example.com",
		"note":         "DoNotWipe",
		"flow":         "xtls-rprx-vision",
		"expiryTime":   expMs,
		"totalGB":      totalBytes,
		"resetDay":     12,
		"maxOnlineIps": 4,
		"planId":       profileID,
	})
	if code != http.StatusCreated {
		t.Fatalf("add member failed: %d %+v", code, memCreate)
	}
	memberID := memCreate["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// PATCH /api/profiles/{id} must also preserve enriched userCount=1 and selfHostedNodeCount=1.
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

	// POST /api/members/{id}/kick with disable:true must disable without wiping note/flow/quota/expiry/maxOnlineIps.
	code, kickRes := doAdminJSON(t, base, http.MethodPost, "/api/members/"+memberID+"/kick", map[string]any{"disable": true})
	if code != http.StatusOK || kickRes["disabled"] != true {
		t.Fatalf("kick disable=true failed: %d %+v", code, kickRes)
	}
	snap, found := inst.Master().GetUserSnapshot(memberID)
	if !found || snap.Enable {
		t.Fatalf("expected disabled user snapshot, got found=%v snap=%+v", found, snap)
	}
	if snap.Note != "DoNotWipe" || snap.Flow != "xtls-rprx-vision" || snap.ExpiryTime != expMs ||
		snap.TotalGB != totalBytes || snap.ResetDay != 12 || snap.MaxOnlineIPs != 4 {
		t.Fatalf("kick with disable=true wiped member fields: %+v", snap)
	}
}
