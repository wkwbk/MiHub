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

func TestDualModeMemberSubscriptionAndOwnerCredentialRotation(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Register a real Worker via WebSocket + create Inbound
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

	// 2. Verify legacy POST /api/profiles/from-agent-user is permanently removed (404).
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/profiles/from-agent-user", map[string]any{
		"userId": "usr-any",
	})
	if code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 404/405 after removing /api/profiles/from-agent-user, got %d", code)
	}

	// 3. Manual nodes table stays clean and allows normal CRUD without agent:* blocks.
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

	// 4. Create Profile with selfHostedSource + add distribution member
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "VIP Dual-Mode",
		"enabled":          true,
		"isPublic":         false,
		"fetchMinInterval": 10,
		"selfHostedSource": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profData := profRes["data"].(map[string]any)
	profileID := profData["id"].(string)
	linkID := profData["linkId"].(string)

	expMs := time.Now().Add(48 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(10 * 1024 * 1024 * 1024)
	code, addMemRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profileID+"/members", map[string]any{
		"email":      "vip-alice@example.com",
		"totalGB":    totalBytes,
		"expiryTime": expMs,
	})
	if code != http.StatusCreated {
		t.Fatalf("add profile member failed: %d %+v", code, addMemRes)
	}
	memData := addMemRes["data"].(map[string]any)
	memberID := memData["memberId"].(string)
	memberToken := memData["primaryShare"].(map[string]any)["token"].(string)

	// Verify /api/data reports memberCount=1 and selfHostedNodeCount=1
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
	if enrichedProf == nil || enrichedProf["memberCount"] != float64(1) || enrichedProf["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected memberCount=1 & selfHostedNodeCount=1 in /api/data, got %+v", enrichedProf)
	}

	// 5. Verify temporary share & bare profile link skip auth-requiring self-hosted nodes (no hidden default identity),
	// while bound member credential rotation pushes new UUID to online Worker and invalidates member caches!
	code, tempShareRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profileID+"/shares", map[string]any{
		"remark":       "temp-anon-share",
		"graceSeconds": 120,
		"expireMode":   "never",
	})
	if code != http.StatusCreated {
		t.Fatalf("create temporary share failed: %d %+v", code, tempShareRes)
	}
	tempToken := tempShareRes["data"].(map[string]any)["token"].(string)

	memberBefore, ok := inst.Master().GetUserSnapshot(memberID)
	if !ok || memberBefore.UUID == "" {
		t.Fatalf("expected member snapshot")
	}

	// Bare link & temporary share must skip auth-requiring self-hosted inbound cleanly.
	bareResp, bareBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?target=nodes", "198.51.100.40", "v2rayN/7.0", "", nil)
	if bareResp.StatusCode != http.StatusOK || strings.Contains(bareBody, "jp.example.com:24443") {
		t.Fatalf("expected bare link to skip auth self-hosted node, got status=%d body:\n%s", bareResp.StatusCode, bareBody)
	}
	tempResp, tempBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+tempToken+"?target=nodes", "198.51.100.41", "v2rayN/7.0", "", nil)
	if tempResp.StatusCode != http.StatusOK || strings.Contains(tempBody, "jp.example.com:24443") {
		t.Fatalf("expected temporary share to skip auth self-hosted node, got status=%d body:\n%s", tempResp.StatusCode, tempBody)
	}

	// Populate member subscription cache before rotating UUID.
	memResp1, memBody1 := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberToken+"?target=nodes", "198.51.100.39", "v2rayN/7.0", "", nil)
	if memResp1.StatusCode != http.StatusOK || !strings.Contains(memBody1, memberBefore.UUID) {
		t.Fatalf("expected member sub to contain initial UUID %s, got status=%d body:\n%s", memberBefore.UUID, memResp1.StatusCode, memBody1)
	}

	// Rotate bound member UUID & password via PATCH /api/members/{memberID}.
	const rotatedMemberUUID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	code, rotRes := doAdminJSON(t, base, http.MethodPatch, "/api/members/"+memberID, map[string]any{
		"uuid":     rotatedMemberUUID,
		"password": "rotated-member-password-2026",
	})
	if code != http.StatusOK {
		t.Fatalf("rotate member credentials failed: %d %+v", code, rotRes)
	}

	// Assert online Worker immediately received a WS config push containing the new member UUID.
	waitUntil(t, 3*time.Second, func() bool {
		push, has := rec.latestPush()
		return has && strings.Contains(push.XrayConfig, rotatedMemberUUID) && !strings.Contains(push.XrayConfig, memberBefore.UUID)
	}, "worker config push with rotated member UUID")

	// Assert member link (previously in share grace / resp cache) immediately serves the rotated UUID!
	memResp2, memBody2 := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberToken+"?target=nodes", "198.51.100.39", "v2rayN/7.0", "", nil)
	if memResp2.StatusCode != http.StatusOK || !strings.Contains(memBody2, rotatedMemberUUID) || strings.Contains(memBody2, memberBefore.UUID) {
		t.Fatalf("expected rotated member UUID immediately, got:\n%s", memBody2)
	}

	// 6. Verify member subscription includes live Subscription-Userinfo & disables cleanly
	if err := protocol.WriteWSMessage(context.Background(), rec.conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID: wkID,
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				memberID: {Up: 4096, Down: 12345},
			},
		},
	}); err != nil {
		t.Fatalf("send telemetry failed: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		snap, found := inst.Master().GetUserSnapshot(memberID)
		return found && snap.Down >= 12345
	}, "member telemetry ingested")
	subResp, subBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberToken+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK || !strings.Contains(subBody, "jp.example.com:24443") {
		t.Fatalf("expected member sub 200 with self-hosted node, got status=%d body:\n%s", subResp.StatusCode, subBody)
	}
	userInfo := subResp.Header.Get("Subscription-Userinfo")
	wantExp := fmt.Sprintf("expire=%d", expMs/1000)
	wantTotal := fmt.Sprintf("total=%d", totalBytes)
	if !strings.Contains(userInfo, "upload=4096") || !strings.Contains(userInfo, "download=12345") ||
		!strings.Contains(userInfo, wantTotal) || !strings.Contains(userInfo, wantExp) {
		t.Fatalf("expected Subscription-Userinfo with live usage + total + expire sec, got %q", userInfo)
	}

	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profileID+"/members/"+memberID, map[string]any{"enable": false})
	if code != http.StatusOK {
		t.Fatalf("disable member failed: %d", code)
	}
	disResp, disBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberToken+"?target=nodes", "198.51.100.32", "v2rayN/7.0", "", nil)
	if disResp.StatusCode != http.StatusOK || strings.Contains(disBody, "jp.example.com:24443") || !strings.Contains(disBody, "127.0.0.1:443") {
		t.Fatalf("expected disabled member to return notice node, got:\n%s", disBody)
	}
	_ = context.Background()
}
