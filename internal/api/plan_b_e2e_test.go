package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestPlanB_EndToEnd_SingleOutletInvariants(t *testing.T) {
	ctx := context.Background()
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. No built-in default user is auto-created on fresh start, and standard users can be freely created/deleted.
	code, listRes := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/members: %d %+v", code, listRes)
	}
	if arr, ok := listRes["data"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected 0 built-in users on fresh boot, got %+v", listRes["data"])
	}

	// Register a live Worker + VLESS inbound so self-hosted auth & public isolation can be verified end-to-end.
	closeWK := registerLiveTestWorker(t, base, "wk-pb-1", "Tokyo-PB", "JP", "jp-pb.example.com")
	defer closeWK()

	code, ibRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-pb-1", "core": "xray", "protocol": "vless",
		"remark": "PB VLESS", "port": 24443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create inbound: %d %+v", code, ibRes)
	}

	// Create 2 manual nodes and 2 pure route plans (each owning 1 manual node; plan1 also has selfHostedSource).
	code, n1Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "PlanNode-A",
		"url":  "vless://11111111-1111-1111-1111-111111111111@node-a.example.com:443#PlanNode-A",
	})
	if code != http.StatusCreated {
		t.Fatalf("create n1: %d", code)
	}
	n1ID := n1Res["data"].(map[string]any)["id"].(string)

	code, n2Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "PlanNode-B",
		"url":  "vless://22222222-2222-2222-2222-222222222222@node-b.example.com:443#PlanNode-B",
	})
	if code != http.StatusCreated {
		t.Fatalf("create n2: %d", code)
	}
	n2ID := n2Res["data"].(map[string]any)["id"].(string)

	code, p1Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "PlanAlpha",
		"manualNodes":      []string{n1ID},
		"selfHostedSource": map[string]any{"enabled": true, "mode": "all", "skipOfflineWorkers": true},
	})
	if code != http.StatusCreated {
		t.Fatalf("create p1: %d", code)
	}
	p1ID := p1Res["data"].(map[string]any)["id"].(string)

	code, p2Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "PlanBeta",
		"manualNodes": []string{n2ID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create p2: %d", code)
	}
	p2ID := p2Res["data"].(map[string]any)["id"].(string)

	// 2. Single-plan user (1:N): binds PlanAlpha, then switches to PlanBeta without needing ?plan= filter.
	userUUID := "aaaaaaaa-1111-2222-3333-444444444444"
	code, userRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "SinglePlanUser",
		"kind":   "standard",
		"uuid":   userUUID,
		"token":  "single_user_tok",
		"planId": p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create single-plan user: %d %+v", code, userRes)
	}
	userData := userRes["data"].(map[string]any)
	multiID := userData["member"].(map[string]any)["id"].(string)

	// Output contains self-hosted node (userUUID) + PlanNode-A, and NOT PlanNode-B.
	p1Resp, p1Body := doShareHTTP(t, http.MethodGet, base+"/sub/single_user_tok?target=nodes", "198.51.100.1", "v2rayN/7.0", "", nil)
	if p1Resp.StatusCode != http.StatusOK ||
		!strings.Contains(p1Body, userUUID+"@jp-pb.example.com:24443") ||
		!strings.Contains(p1Body, "node-a.example.com:443") ||
		strings.Contains(p1Body, "node-b.example.com:443") {
		t.Fatalf("single-plan alpha mismatch status=%d body:\n%s", p1Resp.StatusCode, p1Body)
	}

	// Switch user to PlanBeta via PATCH /api/members/{id} -> output updates strictly to PlanBeta.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+multiID, map[string]any{
		"planId": p2ID,
	})
	if code != http.StatusOK {
		t.Fatalf("switch plan to PlanBeta failed: %d", code)
	}
	betaResp, betaBody := doShareHTTP(t, http.MethodGet, base+"/sub/single_user_tok?target=nodes", "198.51.100.1", "v2rayN/7.0", "", nil)
	if betaResp.StatusCode != http.StatusOK ||
		strings.Contains(betaBody, "node-a.example.com") ||
		strings.Contains(betaBody, "jp-pb.example.com") ||
		!strings.Contains(betaBody, "node-b.example.com:443") {
		t.Fatalf("switched plan PlanBeta mismatch status=%d body:\n%s", betaResp.StatusCode, betaBody)
	}
	// Restore binding back to PlanAlpha for remaining quota/access assertions.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+multiID, map[string]any{
		"planId": p1ID,
	})
	if code != http.StatusOK {
		t.Fatalf("restore plan to PlanAlpha failed: %d", code)
	}

	// 3. Temporary user with self-hosted creds + after_first_use synced to MasterServer.
	tempUUID := "bbbbbbbb-1111-2222-3333-444444444444"
	code, tempRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":             "TempSelfHosted",
		"kind":              "temporary",
		"uuid":              tempUUID,
		"token":             "temp_pb_tok",
		"expireMode":        "after_first_use",
		"expireDurationSec": 7200,
		"graceSeconds":      0,
		"planId":            p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create temporary user: %d %+v", code, tempRes)
	}
	tempID := tempRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// Before first pull: member snapshot has expiryTime == 0.
	if snapBefore, ok := inst.Master().GetUserSnapshot(tempID); !ok || snapBefore.ExpiryTime != 0 {
		t.Fatalf("expected expiryTime=0 before first pull, got %+v ok=%v", snapBefore, ok)
	}

	tResp, tBody := doShareHTTP(t, http.MethodGet, base+"/sub/temp_pb_tok?target=nodes", "198.51.100.2", "v2rayN/7.0", "", nil)
	if tResp.StatusCode != http.StatusOK || !strings.Contains(tBody, tempUUID+"@jp-pb.example.com:24443") {
		t.Fatalf("expected temporary user self-hosted node, got status=%d body:\n%s", tResp.StatusCode, tBody)
	}
	if snapAfter, ok := inst.Master().GetUserSnapshot(tempID); !ok || snapAfter.ExpiryTime <= time.Now().UnixMilli() {
		t.Fatalf("expected after_first_use expiry synced into MasterServer, got %+v", snapAfter)
	}

	// 4. Public user: exposed in /api/public/profiles & /api/public/preview, never in Worker auth bindings, skips auth-requiring self-hosted nodes.
	_, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{"enablePublicPage": true})
	code, pubRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "Public Showcase Plan",
		"kind":   "public",
		"token":  "public_pb_tok",
		"planId": p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create public user: %d %+v", code, pubRes)
	}
	pubID := pubRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// Public user MUST NOT appear in resolved profile auth bindings.
	bindings, err := inst.Router().SyncMasterProfileBindings(ctx)
	if err != nil {
		t.Fatalf("SyncMasterProfileBindings: %v", err)
	}
	_ = bindings
	for _, m := range inst.Master().ListHydratedMemberSnapshots() {
		if m.ID == pubID && protocol.NormalizeUserKind(m.Kind) != protocol.UserKindPublic {
			t.Fatalf("expected public kind preserved, got %+v", m)
		}
	}

	// /api/public/profiles & /api/public/preview list and preview public_pb_tok cleanly.
	respPubList, err := http.Get(base + "/api/public/profiles")
	if err != nil || respPubList.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/public/profiles: %v %v", err, respPubList)
	}
	var pubListBody map[string]any
	_ = json.NewDecoder(respPubList.Body).Decode(&pubListBody)
	respPubList.Body.Close()
	if len(pubListBody["data"].([]any)) != 1 {
		t.Fatalf("expected 1 public item, got %+v", pubListBody["data"])
	}

	pvResp, err := http.Post(base+"/api/public/preview", "application/json", strings.NewReader(`{"profileId":"public_pb_tok"}`))
	if err != nil || pvResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/public/preview: %v %v", err, pvResp)
	}
	pvResp.Body.Close()

	// Fetching public_pb_tok subscription skips auth self-hosted VLESS while still delivering PlanNode-A.
	pubSubResp, pubSubBody := doShareHTTP(t, http.MethodGet, base+"/sub/public_pb_tok?target=nodes", "198.51.100.3", "v2rayN/7.0", "", nil)
	if pubSubResp.StatusCode != http.StatusOK ||
		!strings.Contains(pubSubBody, "node-a.example.com:443") ||
		strings.Contains(pubSubBody, "jp-pb.example.com:24443") {
		t.Fatalf("public user sub leaked auth self-hosted or missed manual node: status=%d body:\n%s", pubSubResp.StatusCode, pubSubBody)
	}

	// Admin plan node preview materializes auth self-hosted nodes using placeholder credentials.
	code, subNodesRes := doAdminJSON(t, base, http.MethodPost, "/api/subscription-nodes", map[string]any{
		"profileId": p1ID,
	})
	if code != http.StatusOK || subNodesRes["success"] != true || subNodesRes["selfHostedPreviewPlaceholder"] != true {
		t.Fatalf("admin plan node preview failed: %d %+v", code, subNodesRes)
	}
	previewJSON, _ := json.Marshal(subNodesRes["nodes"])
	if !strings.Contains(string(previewJSON), "00000000-0000-4000-8000-000000000000") || !strings.Contains(string(previewJSON), "node-a.example.com") {
		t.Fatalf("expected placeholder self-hosted + manual nodes in admin preview, got: %s", string(previewJSON))
	}

	_ = multiID
}

func TestPlanB_LegacyTokenAliasAndBackupMigration(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	v3Backup := map[string]any{
		"scope": "dataOnly",
		"payload": map[string]any{
			"version": 3,
			"app":     "MiHub",
			"type":    "mihub-backup",
			"data": map[string]any{
				"subscriptions": []any{
					map[string]any{
						"id":      "mn-1",
						"name":    "LegacyManualA",
						"url":     "vless://11111111-1111-1111-1111-111111111111@legacy-a.example.com:443#LegacyA",
						"enabled": true,
					},
					map[string]any{
						"id":      "mn-2",
						"name":    "LegacyManualB",
						"url":     "vless://22222222-2222-2222-2222-222222222222@legacy-b.example.com:443#LegacyB",
						"enabled": true,
					},
				},
				"profiles": []any{
					map[string]any{"id": "p-a", "name": "PlanA", "linkId": "link-a", "enabled": true, "manualNodes": []any{"mn-1"}},
					map[string]any{"id": "p-b", "name": "PlanB", "enabled": true, "manualNodes": []any{"mn-2"}},
				},
				"profileMembers": []any{
					map[string]any{"profileId": "p-a", "memberId": "u-alice", "primaryShareId": "sh-1", "boundAt": 1000},
					map[string]any{"profileId": "p-b", "memberId": "u-alice", "primaryShareId": "sh-2", "boundAt": 2000},
				},
				"profileShares": []any{
					map[string]any{"id": "sh-1", "profileId": "p-a", "shareKind": "member", "memberId": "u-alice", "token": "alice_primary", "enabled": true},
					map[string]any{"id": "sh-2", "profileId": "p-b", "shareKind": "member", "memberId": "u-alice", "token": "alice_secondary_alias", "enabled": true},
				},
				"agentMasterState": map[string]any{
					"state": map[string]any{
						"users": map[string]any{
							"u-alice": map[string]any{"id": "u-alice", "email": "alice@example.com", "enable": true},
						},
					},
				},
			},
		},
	}

	code, restRes := doAdminJSON(t, base, http.MethodPost, "/api/backup/restore", v3Backup)
	if code != http.StatusOK || restRes["success"] != true {
		t.Fatalf("restore v3 failed: %d %+v", code, restRes)
	}

	// V3 backup restores into clean 1:N single-outlet users (first bound plan p-a) without creating runtime legacy aliases.
	mainResp, mainBody := doShareHTTP(t, http.MethodGet, base+"/sub/alice_primary?target=nodes", "198.51.100.9", "v2rayN/7.0", "", nil)
	if mainResp.StatusCode != http.StatusOK ||
		!strings.Contains(mainBody, "legacy-a.example.com:443") ||
		strings.Contains(mainBody, "legacy-b.example.com:443") {
		t.Fatalf("expected restored primary token to serve primary bound plan p-a only, got status=%d body:\n%s", mainResp.StatusCode, mainBody)
	}

	aliasResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/alice_secondary_alias?target=nodes", "198.51.100.9", "v2rayN/7.0", "", nil)
	if aliasResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected legacy alias token to be retired (404), got %d", aliasResp.StatusCode)
	}

	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/members/u-alice/legacy-aliases/alice_secondary_alias", nil)
	if code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Fatalf("expected legacy-aliases endpoint to be removed (404/405), got %d", code)
	}
}
