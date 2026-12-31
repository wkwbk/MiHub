package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestMode2_EndToEnd_SingleOutletInvariants(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. No built-in default user is auto-created on fresh start.
	code, listRes := doAdminJSON(t, base, http.MethodGet, "/api/sub-users", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-users: %d %+v", code, listRes)
	}
	if arr, ok := listRes["data"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected 0 built-in sub-users on fresh boot, got %+v", listRes["data"])
	}

	// Register a live Worker + VLESS inbound + self-hosted agent user with explicit Scope.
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

	userUUID := "aaaaaaaa-1111-2222-3333-444444444444"
	code, agentUserRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":  "SelfHostedOwner",
		"uuid":   userUUID,
		"enable": true,
		"scope": map[string]any{
			"enabled":            true,
			"mode":               "all",
			"skipOfflineWorkers": true,
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user: %d %+v", code, agentUserRes)
	}
	agentUserID := agentUserRes["user"].(map[string]any)["id"].(string)

	// Create 2 manual nodes and 2 pure route plans (plan1 includes selfHostedUsers + n1, plan2 includes n2).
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
		"name":            "PlanAlpha",
		"manualNodes":     []string{n1ID},
		"selfHostedUsers": []string{agentUserID},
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

	// 2. Single-plan SubUser: binds PlanAlpha, then switches to PlanBeta.
	code, userRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "SinglePlanUser",
		"kind":   "standard",
		"token":  "single_user_tok",
		"planId": p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create single-plan sub-user: %d %+v", code, userRes)
	}
	subUserID := userRes["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	// Output contains finished self-hosted node (userUUID) + PlanNode-A, and NOT PlanNode-B.
	p1Resp, p1Body := doShareHTTP(t, http.MethodGet, base+"/sub/single_user_tok?target=nodes", "198.51.100.1", "v2rayN/7.0", "", nil)
	if p1Resp.StatusCode != http.StatusOK ||
		!strings.Contains(p1Body, userUUID+"@jp-pb.example.com:24443") ||
		!strings.Contains(p1Body, "node-a.example.com:443") ||
		strings.Contains(p1Body, "node-b.example.com:443") {
		t.Fatalf("single-plan alpha mismatch status=%d body:\n%s", p1Resp.StatusCode, p1Body)
	}

	// Switch SubUser to PlanBeta via PATCH /api/sub-users/{id} -> output updates strictly to PlanBeta.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+subUserID, map[string]any{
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

	// 3. Temporary SubUser with after_first_use activates expiry cleanly without touching agent_users.
	code, tempRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":              "TempSubUser",
		"kind":              "temporary",
		"token":             "temp_pb_tok",
		"expireMode":        "after_first_use",
		"expireDurationSec": 7200,
		"graceSeconds":      0,
		"planId":            p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create temporary sub-user: %d %+v", code, tempRes)
	}
	tempID := tempRes["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	tResp, tBody := doShareHTTP(t, http.MethodGet, base+"/sub/temp_pb_tok?target=nodes", "198.51.100.2", "v2rayN/7.0", "", nil)
	if tResp.StatusCode != http.StatusOK || !strings.Contains(tBody, userUUID+"@jp-pb.example.com:24443") {
		t.Fatalf("expected temporary sub-user to render finished self-hosted node, got status=%d body:\n%s", tResp.StatusCode, tBody)
	}
	code, tempGet := doAdminJSON(t, base, http.MethodGet, "/api/sub-users/"+tempID, nil)
	if code != http.StatusOK || tempGet["data"].(map[string]any)["user"].(map[string]any)["expiresAt"] == nil {
		t.Fatalf("expected after_first_use expiresAt set on sub-user, got %d %+v", code, tempGet)
	}

	// 4. Public SubUser: exposed in /api/public/profiles & /api/public/preview, NEVER touches agent_users.
	_, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{"enablePublicPage": true})
	code, pubRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "Public Showcase Plan",
		"kind":   "public",
		"token":  "public_pb_tok",
		"planId": p2ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create public sub-user: %d %+v", code, pubRes)
	}
	pubID := pubRes["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	// Public sub-user must NOT exist in MasterServer agent_users.
	if _, foundInAgent := inst.Master().GetUserSnapshot(pubID); foundInAgent {
		t.Fatalf("public sub-user %s must never exist in agent_users", pubID)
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

	// Admin plan node preview renders real finished nodes from selfHostedUsers + manualNodes without placeholders.
	code, subNodesRes := doAdminJSON(t, base, http.MethodPost, "/api/subscription-nodes", map[string]any{
		"profileId": p1ID,
	})
	if code != http.StatusOK || subNodesRes["success"] != true {
		t.Fatalf("admin plan node preview failed: %d %+v", code, subNodesRes)
	}
	previewJSON, _ := json.Marshal(subNodesRes["nodes"])
	if !strings.Contains(string(previewJSON), userUUID) || !strings.Contains(string(previewJSON), "node-a.example.com") {
		t.Fatalf("expected finished self-hosted + manual nodes in admin preview, got: %s", string(previewJSON))
	}
}

func TestMode2_LegacyV3BackupMigrationAndRetiredRoutes(t *testing.T) {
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
					map[string]any{"id": "p-a", "name": "PlanA", "enabled": true, "manualNodes": []any{"mn-1"}},
					map[string]any{"id": "p-b", "name": "PlanB", "enabled": true, "manualNodes": []any{"mn-2"}},
				},
				"userSubscriptions": []any{
					map[string]any{
						"userId":         "u-alice",
						"planId":         "p-a",
						"token":          "alice_primary",
						"notifyOnAccess": true,
						"portalMode":     "inherit",
					},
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

	// V3 backup upgrades into decoupled sub_users serving bound plan p-a.
	mainResp, mainBody := doShareHTTP(t, http.MethodGet, base+"/sub/alice_primary?target=nodes", "198.51.100.9", "v2rayN/7.0", "", nil)
	if mainResp.StatusCode != http.StatusOK ||
		!strings.Contains(mainBody, "legacy-a.example.com:443") ||
		strings.Contains(mainBody, "legacy-b.example.com:443") {
		t.Fatalf("expected restored primary token to serve primary bound plan p-a only, got status=%d body:\n%s", mainResp.StatusCode, mainBody)
	}

	// Legacy /api/members and /api/profiles/preview-self-hosted-source must be completely retired (404).
	code, _ = doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	if code != http.StatusNotFound {
		t.Fatalf("expected /api/members retired (404), got %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/profiles/preview-self-hosted-source", map[string]any{})
	if code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Fatalf("expected /api/profiles/preview-self-hosted-source retired (404/405), got %d", code)
	}
}
