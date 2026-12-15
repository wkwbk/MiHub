package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func setupPhase5TestEnv(t *testing.T) (*api.Router, *httptest.Server, *backup.Service, *agent.MasterServer, *repo.DataRepo, *repo.SettingsRepo, *repo.CacheRepo) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)
	gb := repo.NewGuestbookRepo(database)
	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo: settings,
	})
	master, err := agent.NewMasterServerWithDB(database, "test-worker-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	backupSvc := backup.NewService(database, settings, cache, data, gb, master)
	rt := api.NewRouter(api.RouterOptions{
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
		Auth:      authSvc,
		Backup:    backupSvc,
		Master:    master,
	})
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	return rt, srv, backupSvc, master, data, settings, cache
}

func TestPhase5BackupRestoreLegacyAndNewDualModeEndToEnd(t *testing.T) {
	ctx := context.Background()

	// 1. Legacy backup restore containing agent:* nodes, agentUserId profile, and pre-dualmode agentMasterState.
	_, srv1, backupSvc1, master1, data1, settings1, cache1 := setupPhase5TestEnv(t)
	if err := settings1.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken": "sub",
	}); err != nil {
		t.Fatalf("seed settings1: %v", err)
	}
	_ = cache1.PutJSON(ctx, repo.CachePrefixSubResp+"stale-legacy", "stale-value", nil)

	legacyPayload := map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{
					"id":      "agent:ib-legacy:usr-legacy",
					"name":    "Legacy Synced Node",
					"url":     "vless://aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa@198.51.100.10:443#LegacyNode",
					"source":  "agent",
					"enabled": true,
				},
				map[string]any{
					"id":      "manual-keep-1",
					"name":    "Manual HK",
					"url":     "vless://bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb@203.0.113.5:443#ManualHK",
					"enabled": true,
				},
			},
			"profiles": []any{
				map[string]any{
					"id":            "prof-legacy",
					"name":          "Legacy VIP",
					"linkId":        "legacy-vip",
					"enabled":       true,
					"agentUserId":   "usr-legacy",
					"agentAutoSync": true,
					"manualNodes":   []any{"agent:ib-legacy:usr-legacy", "manual-keep-1"},
				},
			},
			"ruleTemplates": []any{},
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk-1": map[string]any{
							"id":         "wk-1",
							"name":       "Tokyo-1",
							"publicHost": "198.51.100.10",
							"online":     true,
							"lastSeen":   time.Now().UTC().Format(time.RFC3339),
							"tags":       []string{"jp"},
						},
					},
					"inbounds": map[string]any{
						"ib-legacy": map[string]any{
							"id":       "ib-legacy",
							"workerId": "wk-1",
							"remark":   "JP-VLESS",
							"tag":      "vless-443",
							"protocol": "vless",
							"port":     443,
							"listen":   "0.0.0.0",
							"enabled":  true,
							"streamSettings": map[string]any{
								"network":  "tcp",
								"security": "none",
							},
						},
					},
					"users": map[string]any{
						"usr-legacy": map[string]any{
							"id":           "usr-legacy",
							"email":        "legacy@example.com",
							"uuid":         "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
							"enable":       true,
							"inboundScope": "all",
						},
					},
				},
			},
		},
	}

	if _, err := backupSvc1.Restore(ctx, legacyPayload, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("restore legacy backup failed: %v", err)
	}

	// Verify nodes table is 100% pure (zero agent:* rows).
	manualNodes, err := data1.ListRemoteManualNodes(ctx)
	if err != nil {
		t.Fatalf("ListRemoteManualNodes: %v", err)
	}
	if len(manualNodes) != 1 || manualNodes[0]["id"] != "manual-keep-1" {
		t.Fatalf("expected only manual-keep-1 in nodes table after legacy restore, got %+v", manualNodes)
	}

	// Verify MigrateDualModeV2 migrated profile & member bindings & usr_owner & auth matrix.
	prof, found, err := data1.GetProfileByID(ctx, "prof-legacy")
	if err != nil || !found {
		t.Fatalf("GetProfileByID prof-legacy: found=%v err=%v", found, err)
	}
	if prof["legacyBoundMemberId"] != "usr-legacy" {
		t.Fatalf("expected legacyBoundMemberId=usr-legacy, got %#v", prof["legacyBoundMemberId"])
	}
	sh, present, parseErr := protocol.ParseProfileSelfHostedSource(prof["selfHostedSource"])
	if parseErr != nil || !present || !sh.Enabled {
		t.Fatalf("expected enabled selfHostedSource after legacy restore, got %+v err=%v", sh, parseErr)
	}
	pms, err := data1.ListProfileMembersByProfileID(ctx, "prof-legacy")
	if err != nil || len(pms) != 1 || pms[0].MemberID != "usr-legacy" {
		t.Fatalf("expected usr-legacy bound in profile_members, got %+v err=%v", pms, err)
	}
	ownerSnap, ok := master1.GetUserSnapshot(protocol.OwnerUserID)
	if !ok || !ownerSnap.IsOwner {
		t.Fatalf("expected usr_owner created during post-restore migration")
	}
	legacySnap, ok := master1.GetUserSnapshot("usr-legacy")
	if !ok || legacySnap.AuthMode != protocol.UserAuthModeProfile || legacySnap.TelemetryKey == "" {
		t.Fatalf("expected usr-legacy migrated to profile mode with telemetryKey, got %+v", legacySnap)
	}
	if _, staleFound, _ := cache1.GetEntry(ctx, repo.CachePrefixSubResp+"stale-legacy"); staleFound {
		t.Fatalf("expected sub_resp cache cleared after restore")
	}

	// Reconnect wk-1 over WebSocket (just like a real Worker reconnecting after Master restore)
	// and verify live subscription pull returns both legacy member self-hosted node and manual node.
	connectRecordingWorker(t, srv1.URL, "wk-1", "Tokyo-1", "JP", "198.51.100.10")
	resp, err := http.Get(srv1.URL + "/sub/legacy-vip?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/legacy-vip: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	bodyStr := string(bodyBytes)
	if resp.StatusCode != http.StatusOK || !strings.Contains(bodyStr, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") || !strings.Contains(bodyStr, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatalf("expected migrated subscription to contain usr-legacy UUID + manual node UUID, got status=%d body=%q", resp.StatusCode, bodyStr)
	}

	// 2. New dual-mode backup export -> restore full round-trip into a brand-new Router instance.
	if _, err := data1.CreateProfileShare(ctx, repo.ProfileShare{
		ID:        "sh-legacy-m1",
		ProfileID: "prof-legacy",
		Token:     "membertok99",
		ShareKind: repo.ShareKindMember,
		MemberID:  "usr-legacy",
		Enabled:   true,
	}); err != nil {
		t.Fatalf("CreateProfileShare: %v", err)
	}
	incAgent := true
	exported, err := backupSvc1.Export(ctx, backup.ExportOptions{
		Scope:             "dataAndSettings",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		t.Fatalf("Export dual-mode backup: %v", err)
	}
	if len(exported.Data.ProfileMembers) != 1 || exported.Data.ProfileMembers[0].MemberID != "usr-legacy" {
		t.Fatalf("expected exported profileMembers, got %+v", exported.Data.ProfileMembers)
	}

	_, srv2, backupSvc2, master2, data2, _, _ := setupPhase5TestEnv(t)
	rawExport, _ := json.Marshal(exported)
	var rawObj any
	_ = json.Unmarshal(rawExport, &rawObj)
	if _, err := backupSvc2.Restore(ctx, rawObj, backup.RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore dual-mode backup into instance 2: %v", err)
	}

	// Verify usr-legacy kept AuthMode="profile" (not downgraded to direct by MigrateDualModeV2 Force run!).
	restoredUser, ok := master2.GetUserSnapshot("usr-legacy")
	if !ok || restoredUser.AuthMode != protocol.UserAuthModeProfile {
		t.Fatalf("expected usr-legacy to retain AuthMode=profile after new backup restore, got %+v", restoredUser)
	}
	restoredMembers, err := data2.ListAllProfileMembers(ctx)
	if err != nil || len(restoredMembers) != 1 || restoredMembers[0].MemberID != "usr-legacy" {
		t.Fatalf("expected profile_members restored on instance 2, got %+v err=%v", restoredMembers, err)
	}

	// Reconnect wk-1 on instance 2 and verify member share link works live!
	connectRecordingWorker(t, srv2.URL, "wk-1", "Tokyo-1", "JP", "198.51.100.10")
	resp2, err := http.Get(srv2.URL + "/sub/membertok99?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/membertok99 on instance 2: %v", err)
	}
	bodyBytes2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	bodyStr2 := string(bodyBytes2)
	if resp2.StatusCode != http.StatusOK || !strings.Contains(bodyStr2, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") || !strings.Contains(bodyStr2, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatalf("expected restored member share to render self-hosted + manual node, got status=%d body=%q", resp2.StatusCode, bodyStr2)
	}
}

func TestPhase5ExternalOpenAPIDualModeProfilesAndPureManualNodes(t *testing.T) {
	ctx := context.Background()
	_, srv, _, master, data, settings, _ := setupPhase5TestEnv(t)

	const extToken = "ext-tok-phase5-123"
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []any{
				map[string]any{"name": "ci", "token": extToken},
			},
		},
	}); err != nil {
		t.Fatalf("seed externalApi settings: %v", err)
	}
	if _, err := master.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-sg": map[string]any{
					"id":         "wk-sg",
					"name":       "SG-1",
					"publicHost": "203.0.113.20",
					"online":     true,
					"lastSeen":   time.Now().UTC().Format(time.RFC3339),
					"tags":       []string{"sg", "edge"},
				},
			},
			"inbounds": map[string]any{
				"ib-sg-1": map[string]any{
					"id":       "ib-sg-1",
					"workerId": "wk-sg",
					"remark":   "SG-VLESS",
					"tag":      "sg-vless",
					"protocol": "vless",
					"port":     443,
					"listen":   "0.0.0.0",
					"enabled":  true,
					"streamSettings": map[string]any{
						"network":  "tcp",
						"security": "none",
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("seed master snapshot: %v", err)
	}
	_, _, _ = master.EnsureOwnerUser(ctx)

	doExt := func(method, path string, body any) (*http.Response, map[string]any) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+extToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp, out
	}

	// 1. Create a pure manual node via /api/ext/v1/manual-nodes and verify list contains only pure manual nodes.
	resp, createdNode := doExt(http.MethodPost, "/api/ext/v1/manual-nodes", map[string]any{
		"name": "Ext Manual Node",
		"url":  "vless://cccccccc-cccc-cccc-cccc-cccccccccccc@198.51.100.30:443#ExtManual",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create manual node status=%d body=%+v", resp.StatusCode, createdNode)
	}
	nodeID := createdNode["data"].(map[string]any)["id"].(string)

	resp, listNodes := doExt(http.MethodGet, "/api/ext/v1/manual-nodes", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list manual nodes status=%d", resp.StatusCode)
	}
	nodeItems := listNodes["data"].([]any)
	if len(nodeItems) != 1 || nodeItems[0].(map[string]any)["id"] != nodeID {
		t.Fatalf("expected pure manual node list, got %+v", nodeItems)
	}

	// 2. Create a profile with selfHostedSource via /api/ext/v1/profiles.
	resp, createdProf := doExt(http.MethodPost, "/api/ext/v1/profiles", map[string]any{
		"name":          "Ext DualMode Profile",
		"manualNodeIds": []string{nodeID},
		"selfHostedSource": map[string]any{
			"enabled":    true,
			"mode":       "selector",
			"workerTags": []string{"sg"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%+v", resp.StatusCode, createdProf)
	}
	profData := createdProf["data"].(map[string]any)
	profID := profData["id"].(string)
	if profData["selfHostedNodeCount"] != float64(1) || profData["memberCount"] != float64(0) {
		t.Fatalf("expected selfHostedNodeCount=1 memberCount=0, got %+v", profData)
	}
	shMap, _ := profData["selfHostedSource"].(map[string]any)
	if shMap == nil || shMap["enabled"] != true || shMap["mode"] != "selector" {
		t.Fatalf("expected selfHostedSource returned in DTO, got %+v", profData["selfHostedSource"])
	}

	// Attach usr_owner (must be excluded from memberCount) + one real member (must be counted).
	_ = data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{ProfileID: profID, MemberID: protocol.OwnerUserID})
	_ = data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{ProfileID: profID, MemberID: "usr-bob"})

	// 3. GET /api/ext/v1/profiles/{id} must report memberCount=1 and selfHostedNodeCount=1.
	resp, getProf := doExt(http.MethodGet, "/api/ext/v1/profiles/"+profID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get profile status=%d body=%+v", resp.StatusCode, getProf)
	}
	getData := getProf["data"].(map[string]any)
	if getData["memberCount"] != float64(1) || getData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected memberCount=1 selfHostedNodeCount=1, got %+v", getData)
	}

	// 4. POST /api/ext/v1/profiles/{id}/preview includes selfHostedNodes in counts.
	resp, previewRes := doExt(http.MethodPost, "/api/ext/v1/profiles/"+profID+"/preview", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview profile status=%d body=%+v", resp.StatusCode, previewRes)
	}
	counts := previewRes["data"].(map[string]any)["counts"].(map[string]any)
	if counts["manualNodes"] != float64(1) || counts["selfHostedNodes"] != float64(1) || counts["totalNodes"] != float64(2) {
		t.Fatalf("unexpected preview counts: %+v", counts)
	}

	// 5. PATCH /api/ext/v1/profiles/{id} to disable selfHostedSource -> selfHostedNodeCount drops to 0.
	resp, patchedProf := doExt(http.MethodPatch, "/api/ext/v1/profiles/"+profID, map[string]any{
		"selfHostedSource": map[string]any{
			"enabled": false,
			"mode":    "all",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch profile status=%d body=%+v", resp.StatusCode, patchedProf)
	}
	patchedData := patchedProf["data"].(map[string]any)
	if patchedData["selfHostedNodeCount"] != float64(0) {
		t.Fatalf("expected selfHostedNodeCount=0 after disabling selfHostedSource, got %+v", patchedData)
	}
}
