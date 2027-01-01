package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestMode2AgentUserSubscriptionAndCredentialRotation(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Register a real Worker via WebSocket + create Inbound (zero default clients!)
	const wkID = "wk-jp-vip"
	rec := connectRecordingWorker(t, base, wkID, "Tokyo-Edge", "JP", "jp.example.com")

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
	ibObj := ibRes["inbound"].(map[string]any)
	if clients, _ := ibObj["clients"].([]any); len(clients) != 0 {
		t.Fatalf("expected 0 default clients on newly created inbound, got %+v", clients)
	}

	// 2. Manual nodes table stays clean and allows normal CRUD without agent:* blocks.
	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "NormalManual",
		"url":  "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443#NormalManual",
	})
	if code != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %+v", code, nodeRes)
	}
	manualNodeID := nodeRes["data"].(map[string]any)["id"].(string)
	code, delAllRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch-delete", map[string]any{"all": true})
	if code != http.StatusOK {
		t.Fatalf("expected batch-delete all:true 200, got %d %+v", code, delAllRes)
	}
	deletedIDs := delAllRes["data"].(map[string]any)["deletedIds"].([]any)
	if len(deletedIDs) != 1 || deletedIDs[0] != manualNodeID {
		t.Fatalf("expected only manualNodeID %q deleted, got %+v", manualNodeID, deletedIDs)
	}

	// 3. Create Self-Hosted Agent User with explicit Scope -> immediately materializes finished node & pushes to Worker.
	expMs := time.Now().Add(48 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(10 * 1024 * 1024 * 1024)
	code, agentUserRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":      "vip-alice@example.com",
		"totalGB":    totalBytes,
		"expiryTime": expMs,
		"enable":     true,
		"scope": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, agentUserRes)
	}
	agentUserObj := agentUserRes["user"].(map[string]any)
	agentUserID := agentUserObj["id"].(string)
	initialUUID := agentUserObj["uuid"].(string)
	if agentUserObj["nodeCount"] != float64(1) {
		t.Fatalf("expected agent user nodeCount=1, got %+v", agentUserObj["nodeCount"])
	}

	waitUntil(t, 3*time.Second, func() bool {
		push, has := rec.latestPush()
		return has && strings.Contains(push.XrayConfig, initialUUID)
	}, "worker config push with initial agent user UUID")

	// 4. Create Plan referencing selfHostedUsers + create decoupled Subscription User
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "VIP Mode2",
		"enabled":          true,
		"fetchMinInterval": 10,
		"selfHostedUsers":  []string{agentUserID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profileID := profRes["data"].(map[string]any)["id"].(string)

	code, subUserRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "Alice Subscription",
		"kind":   "standard",
		"planId": profileID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d %+v", code, subUserRes)
	}
	subUserData := subUserRes["data"].(map[string]any)["user"].(map[string]any)
	subUserID := subUserData["id"].(string)
	subToken := subUserData["token"].(string)

	// Verify /api/data reports userCount=1 and selfHostedNodeCount=1
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	var enrichedProf map[string]any
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == profileID {
			enrichedProf = p
		}
	}
	if enrichedProf == nil || enrichedProf["userCount"] != float64(1) || enrichedProf["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected userCount=1 & selfHostedNodeCount=1 in /api/data, got %+v", enrichedProf)
	}

	// 5. Populate subscription cache, then rotate self-hosted user UUID via PUT /api/agent/users/{id}.
	memResp1, memBody1 := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.39", "v2rayN/7.0", "", nil)
	if memResp1.StatusCode != http.StatusOK || !strings.Contains(memBody1, initialUUID) {
		t.Fatalf("expected sub to contain initial UUID %s, got status=%d body:\n%s", initialUUID, memResp1.StatusCode, memBody1)
	}

	const rotatedUUID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	code, rotRes := doAdminJSON(t, base, http.MethodPut, "/api/agent/users/"+agentUserID, map[string]any{
		"email":      "vip-alice@example.com",
		"uuid":       rotatedUUID,
		"password":   "rotated-member-password-2026",
		"totalGB":    totalBytes,
		"expiryTime": expMs,
		"enable":     true,
		"scope": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("rotate agent user credentials failed: %d %+v", code, rotRes)
	}

	// Online Worker immediately gets rotated UUID push.
	waitUntil(t, 3*time.Second, func() bool {
		push, has := rec.latestPush()
		return has && strings.Contains(push.XrayConfig, rotatedUUID) && !strings.Contains(push.XrayConfig, initialUUID)
	}, "worker config push with rotated UUID")

	// Subscription link immediately serves rotated UUID (cache invalidated on agent user mutation).
	memResp2, memBody2 := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.39", "v2rayN/7.0", "", nil)
	if memResp2.StatusCode != http.StatusOK || !strings.Contains(memBody2, rotatedUUID) || strings.Contains(memBody2, initialUUID) {
		t.Fatalf("expected rotated UUID immediately, got:\n%s", memBody2)
	}

	// 6. Verify subscription includes live Subscription-Userinfo from referenced agent user & sub-user disable blocks cleanly.
	if err := protocol.WriteWSMessage(context.Background(), rec.conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: wkID,
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				agentUserID: {Up: 4096, Down: 12345},
			},
		},
	}); err != nil {
		t.Fatalf("send telemetry failed: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		snap, found := inst.Master().GetUserSnapshot(agentUserID)
		return found && snap.Down >= 12345
	}, "agent user telemetry ingested")
	subResp, subBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK || !strings.Contains(subBody, "jp.example.com:24443") {
		t.Fatalf("expected sub 200 with self-hosted node, got status=%d body:\n%s", subResp.StatusCode, subBody)
	}
	userInfo := subResp.Header.Get("Subscription-Userinfo")
	wantExp := fmt.Sprintf("expire=%d", expMs/1000)
	wantTotal := fmt.Sprintf("total=%d", totalBytes)
	if !strings.Contains(userInfo, "upload=4096") || !strings.Contains(userInfo, "download=12345") ||
		!strings.Contains(userInfo, wantTotal) || !strings.Contains(userInfo, wantExp) {
		t.Fatalf("expected Subscription-Userinfo with live usage + total + expire sec, got %q", userInfo)
	}

	// Disabling sub-user blocks subscription delivery WITHOUT affecting agent user on Worker!
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+subUserID, map[string]any{"enabled": false})
	if code != http.StatusOK {
		t.Fatalf("disable sub-user failed: %d", code)
	}
	disResp, disBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.32", "v2rayN/7.0", "", nil)
	if disResp.StatusCode != http.StatusOK || strings.Contains(disBody, "jp.example.com:24443") || !strings.Contains(disBody, "127.0.0.1:443") {
		t.Fatalf("expected disabled sub-user to return notice node, got:\n%s", disBody)
	}
	if snap, ok := inst.Master().GetUserSnapshot(agentUserID); !ok || !snap.Enable {
		t.Fatalf("disabling sub-user must NOT disable agent user: ok=%v snap=%+v", ok, snap)
	}
}

func TestAgentUsersBatchOperationsAndProfilePruning(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	const wkID = "wk-batch-users"
	rec := connectRecordingWorker(t, base, wkID, "Batch-Edge", "US", "us.example.com")

	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": wkID,
		"core":     "xray",
		"protocol": "vless",
		"remark":   "US VLESS",
		"port":     25443,
		"enabled":  true,
		"streamSettings": map[string]any{
			"network":  "tcp",
			"security": "none",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %+v", code, ibRes)
	}

	createUser := func(email string) string {
		t.Helper()
		c, res := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
			"email":  email,
			"enable": true,
		})
		if c != http.StatusCreated {
			t.Fatalf("create agent user %s failed: %d %+v", email, c, res)
		}
		return res["user"].(map[string]any)["id"].(string)
	}

	u1 := createUser("batch-u1@example.com")
	u2 := createUser("batch-u2@example.com")

	// Create a profile referencing both self-hosted users.
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "Batch Prune Profile",
		"enabled":          true,
		"fetchMinInterval": 10,
		"selfHostedUsers":  []string{u1, u2},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profileID := profRes["data"].(map[string]any)["id"].(string)

	// 1. Batch set_scope -> both users get nodeCount=1
	code, scopeRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/batch", map[string]any{
		"action": "set_scope",
		"ids":    []string{u1, u2},
		"scope": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("batch set_scope failed: %d %+v", code, scopeRes)
	}
	updatedScope := scopeRes["updatedUsers"].([]any)
	if len(updatedScope) != 2 {
		t.Fatalf("expected 2 updated users on set_scope, got %d", len(updatedScope))
	}
	for _, raw := range updatedScope {
		u := raw.(map[string]any)
		if u["nodeCount"] != float64(1) {
			t.Fatalf("expected nodeCount=1 after batch set_scope, got %+v", u)
		}
	}

	// 2. Batch disable -> both disabled
	code, disRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/batch", map[string]any{
		"action": "disable",
		"ids":    []string{u1, u2},
	})
	if code != http.StatusOK {
		t.Fatalf("batch disable failed: %d %+v", code, disRes)
	}
	for _, uid := range []string{u1, u2} {
		snap, ok := inst.Master().GetUserSnapshot(uid)
		if !ok || snap.Enable {
			t.Fatalf("expected user %s disabled, got ok=%v enable=%v", uid, ok, snap.Enable)
		}
	}

	// 3. Batch enable -> both enabled
	code, enRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/batch", map[string]any{
		"action": "enable",
		"ids":    []string{u1, u2},
	})
	if code != http.StatusOK {
		t.Fatalf("batch enable failed: %d %+v", code, enRes)
	}
	for _, uid := range []string{u1, u2} {
		snap, ok := inst.Master().GetUserSnapshot(uid)
		if !ok || !snap.Enable {
			t.Fatalf("expected user %s enabled, got ok=%v enable=%v", uid, ok, snap.Enable)
		}
	}

	// 4. Ingest traffic for both, then batch reset_traffic
	if err := protocol.WriteWSMessage(context.Background(), rec.conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: wkID,
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				u1: {Up: 1024, Down: 2048},
				u2: {Up: 4096, Down: 8192},
			},
		},
	}); err != nil {
		t.Fatalf("send telemetry failed: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		s1, ok1 := inst.Master().GetUserSnapshot(u1)
		s2, ok2 := inst.Master().GetUserSnapshot(u2)
		return ok1 && ok2 && s1.Down >= 2048 && s2.Down >= 8192
	}, "telemetry ingested for batch users")

	code, resetRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/batch", map[string]any{
		"action": "reset_traffic",
		"ids":    []string{u1, u2},
	})
	if code != http.StatusOK {
		t.Fatalf("batch reset_traffic failed: %d %+v", code, resetRes)
	}
	for _, uid := range []string{u1, u2} {
		snap, ok := inst.Master().GetUserSnapshot(uid)
		if !ok || snap.Up != 0 || snap.Down != 0 || snap.QuotaDisabled {
			t.Fatalf("expected user %s traffic reset, got %+v", uid, snap)
		}
	}

	// 5. Batch delete -> both deleted AND profile selfHostedUsers references pruned
	code, delRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/batch", map[string]any{
		"action": "delete",
		"ids":    []string{u1, u2},
	})
	if code != http.StatusOK {
		t.Fatalf("batch delete failed: %d %+v", code, delRes)
	}
	deletedIDs := delRes["deletedIds"].([]any)
	if len(deletedIDs) != 2 {
		t.Fatalf("expected 2 deletedIds, got %+v", deletedIDs)
	}
	for _, uid := range []string{u1, u2} {
		if _, ok := inst.Master().GetUserSnapshot(uid); ok {
			t.Fatalf("expected user %s to be deleted", uid)
		}
	}

	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == profileID {
			if refs, ok := p["selfHostedUsers"].([]any); ok && len(refs) > 0 {
				t.Fatalf("expected profile selfHostedUsers pruned after batch delete, got %+v", refs)
			}
			return
		}
	}
	t.Fatalf("profile %s not found in /api/data", profileID)
}
