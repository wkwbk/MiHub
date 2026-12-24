package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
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
	"github.com/wkwbk/MiHub/internal/events"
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
		SettingsRepo:     settings,
		CacheRepo:        cache,
		EnvAdminPassword: "test-admin-password",
	})
	master, err := agent.NewMasterServerWithDB(database, "test-worker-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	eventBus := events.NewBus(nil, 2, 16)
	backupSvc := backup.NewService(backup.Deps{
		DB:        database,
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
		Agent:     master,
		Events:    eventBus,
	})
	rt := api.NewRouter(api.RouterOptions{
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
		Auth:      authSvc,
		Backup:    backupSvc,
		Master:    master,
		Events:    eventBus,
	})
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	return rt, srv, backupSvc, master, data, settings, cache
}

func TestPhase5BackupRestoreLegacyAndNewDualModeEndToEnd(t *testing.T) {
	ctx := context.Background()

	// 1. v3 backup restore containing selfHostedSource, profileMembers, profileShares, pure manual node, and agentMasterState.
	_, srv1, backupSvc1, master1, data1, settings1, cache1 := setupPhase5TestEnv(t)
	if err := settings1.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken": "sub",
	}); err != nil {
		t.Fatalf("seed settings1: %v", err)
	}
	cache1.RuntimeSet(repo.RuntimePrefixSubResp+"stale-legacy", "stale-value", 0)

	v3Payload := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataOnly",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{
					"id":      "manual-keep-1",
					"name":    "Manual HK",
					"url":     "vless://bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb@203.0.113.5:443#ManualHK",
					"enabled": true,
				},
			},
			"profiles": []any{
				map[string]any{
					"id":          "prof-legacy",
					"name":        "Legacy VIP",
					"linkId":      "legacy-vip",
					"enabled":     true,
					"manualNodes": []any{"manual-keep-1"},
					"selfHostedSource": map[string]any{
						"enabled": true,
					},
				},
			},
			"profileMembers": []any{
				map[string]any{
					"profileId": "prof-legacy",
					"memberId":  "usr-legacy",
					"enabled":   true,
				},
			},
			"profileShares": []any{
				map[string]any{
					"id":        "shr-init-m1",
					"profileId": "prof-legacy",
					"token":     "initmemtok1",
					"shareKind": repo.ShareKindMember,
					"memberId":  "usr-legacy",
					"enabled":   true,
				},
			},
			"ruleTemplates": []any{},
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk-1": map[string]any{
							"id":             "wk-1",
							"name":           "Tokyo-1",
							"publicHost":     "198.51.100.10",
							"connectionMode": "pull",
							"online":         true,
							"lastSeen":       time.Now().UTC().Format(time.RFC3339),
							"tags":           []string{"jp"},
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
							"telemetryKey": "tk_legacy_v3",
							"enable":       true,
						},
					},
				},
			},
		},
	}

	if _, err := backupSvc1.Restore(ctx, v3Payload, backup.RestoreOptions{Scope: "dataOnly"}); err != nil {
		t.Fatalf("restore v3 backup failed: %v", err)
	}

	// Verify nodes table contains only pure manual node.
	manualNodes, err := data1.ListRemoteManualNodes(ctx)
	if err != nil {
		t.Fatalf("ListRemoteManualNodes: %v", err)
	}
	if len(manualNodes) != 1 || manualNodes[0]["id"] != "manual-keep-1" {
		t.Fatalf("expected only manual-keep-1 in nodes table after v3 restore, got %+v", manualNodes)
	}

	// Verify restored profile, member binding, share, and runtime cache invalidation.
	prof, found, err := data1.GetProfileByID(ctx, "prof-legacy")
	if err != nil || !found {
		t.Fatalf("GetProfileByID prof-legacy: found=%v err=%v", found, err)
	}
	if _, hasLegacy := prof["legacyBoundMemberId"]; hasLegacy {
		t.Fatalf("expected legacyBoundMemberId stripped during restore, got %#v", prof["legacyBoundMemberId"])
	}
	sh, present, parseErr := protocol.ParseProfileSelfHostedSource(prof["selfHostedSource"])
	if parseErr != nil || !present || !sh.Enabled {
		t.Fatalf("expected enabled selfHostedSource after legacy restore, got %+v err=%v", sh, parseErr)
	}
	pms, err := data1.ListProfileMembersByProfileID(ctx, "prof-legacy")
	if err != nil || len(pms) != 1 || pms[0].MemberID != "usr-legacy" {
		t.Fatalf("expected usr-legacy bound in profile_members, got %+v err=%v", pms, err)
	}
	shares1, err := data1.ListProfileSharesByProfileID(ctx, "prof-legacy", time.Now().UnixMilli())
	if err != nil || len(shares1) != 1 || shares1[0].ShareKind != repo.ShareKindMember || shares1[0].MemberID != "usr-legacy" {
		t.Fatalf("expected member share auto-created for usr-legacy, got %+v err=%v", shares1, err)
	}
	if _, hasOwner := master1.GetUserSnapshot("usr_owner"); hasOwner {
		t.Fatalf("expected unused residual usr_owner cleaned up during legacy backup normalization")
	}
	legacySnap, ok := master1.GetUserSnapshot("usr-legacy")
	if !ok || legacySnap.TelemetryKey == "" {
		t.Fatalf("expected usr-legacy restored with telemetryKey, got %+v", legacySnap)
	}
	if _, staleFound := cache1.RuntimeGet(repo.RuntimePrefixSubResp + "stale-legacy"); staleFound {
		t.Fatalf("expected runtime sub_resp cache cleared after restore")
	}

	// Reconnect wk-1 over WebSocket and verify anonymous /sub/legacy-vip renders only manual node,
	// while the migrated member share renders both usr-legacy self-hosted node and manual node.
	connectRecordingWorker(t, srv1.URL, "wk-1", "Tokyo-1", "JP", "198.51.100.10")
	respAnon, err := http.Get(srv1.URL + "/sub/legacy-vip?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/legacy-vip: %v", err)
	}
	anonBytes, _ := io.ReadAll(respAnon.Body)
	_ = respAnon.Body.Close()
	if respAnon.StatusCode != http.StatusOK || !strings.Contains(string(anonBytes), "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") || strings.Contains(string(anonBytes), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") {
		t.Fatalf("expected anonymous bare link to contain only manual node, got status=%d body=%q", respAnon.StatusCode, string(anonBytes))
	}

	resp, err := http.Get(srv1.URL + "/sub/" + shares1[0].Token + "?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/%s: %v", shares1[0].Token, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	bodyStr := string(bodyBytes)
	if resp.StatusCode != http.StatusOK || !strings.Contains(bodyStr, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") || !strings.Contains(bodyStr, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatalf("expected migrated member share to contain usr-legacy UUID + manual node UUID, got status=%d body=%q", resp.StatusCode, bodyStr)
	}

	// 2. New v3 backup export -> restore full round-trip into a brand-new Router instance.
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
		Scope:             "full",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		t.Fatalf("Export v3 backup: %v", err)
	}
	if len(exported.Data.ProfileMembers) != 1 || exported.Data.ProfileMembers[0].MemberID != "usr-legacy" {
		t.Fatalf("expected exported profileMembers, got %+v", exported.Data.ProfileMembers)
	}

	_, srv2, backupSvc2, master2, data2, _, _ := setupPhase5TestEnv(t)
	rawExport, _ := json.Marshal(exported)
	var rawObj any
	_ = json.Unmarshal(rawExport, &rawObj)
	if _, err := backupSvc2.Restore(ctx, rawObj, backup.RestoreOptions{Scope: "full"}); err != nil {
		t.Fatalf("Restore v3 backup into instance 2: %v", err)
	}

	if _, ok := master2.GetUserSnapshot("usr-legacy"); !ok {
		t.Fatalf("expected usr-legacy restored on instance 2")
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

	// Attach one real user (must be counted cleanly in memberCount).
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

func TestPhase5FullBackupV3AndEncryptedExportRestoreEndToEnd(t *testing.T) {
	ctx := context.Background()
	_, srv1, backupSvc1, master1, data1, settings1, _ := setupPhase5TestEnv(t)

	jar1, _ := cookiejar.New(nil)
	client1 := &http.Client{Jar: jar1}
	defer client1.CloseIdleConnections()

	// 1. Login with initial password and change password so settings["auth"] holds hashed admin password.
	loginResp, _ := postJSONWithClient(t, client1, srv1.URL, "/api/login", map[string]string{"password": "test-admin-password"})
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/login failed: %d", loginResp.StatusCode)
	}
	chResp, chBody := postJSONWithClient(t, client1, srv1.URL, "/api/auth/password", map[string]string{
		"currentPassword": "test-admin-password",
		"newPassword":     "RotatedAdminPass!99",
	})
	if chResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/auth/password failed: %d %+v", chResp.StatusCode, chBody)
	}
	// Re-login with rotated password so client1 holds a fresh valid cookie.
	loginResp2, _ := postJSONWithClient(t, client1, srv1.URL, "/api/login", map[string]string{"password": "RotatedAdminPass!99"})
	if loginResp2.StatusCode != http.StatusOK {
		t.Fatalf("re-login after password change failed: %d", loginResp2.StatusCode)
	}

	// 2. Seed main secrets, panel_tls + managed cert PEM, share IP window, short link, worker/inbound/user, and traffic history.
	if err := settings1.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken": "sub",
		"myToken":      "sub_tok_v3_secret",
		"botToken":     "987654:tg-bot-secret-xyz",
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []any{
				map[string]any{"name": "ci", "token": "ext_secret_key_v3"},
			},
		},
	}); err != nil {
		t.Fatalf("seed settings.main: %v", err)
	}
	if err := settings1.PutJSON(ctx, "panel_tls", map[string]any{
		"enabled":           true,
		"managedCertDomain": "v3panel.example.com",
		"listen":            "0.0.0.0:18443",
	}); err != nil {
		t.Fatalf("seed panel_tls: %v", err)
	}

	certPEM, keyPEM := generatePanelTestCertPEM(t, "v3panel.example.com")
	upCertResp, upCertBody := postJSONWithClient(t, client1, srv1.URL, "/api/agent/certs/upload", map[string]any{
		"domain":  "v3panel.example.com",
		"certPem": certPEM,
		"keyPem":  keyPEM,
	})
	if upCertResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload managed cert failed: %d %+v", upCertResp.StatusCode, upCertBody)
	}

	if _, err := master1.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-v3": map[string]any{
					"id":         "wk-v3",
					"name":       "V3-Edge",
					"publicHost": "198.51.100.77",
					"online":     true,
					"lastSeen":   time.Now().UTC().Format(time.RFC3339),
				},
			},
			"inbounds": map[string]any{
				"ib-v3": map[string]any{
					"id":       "ib-v3",
					"workerId": "wk-v3",
					"remark":   "V3-VLESS",
					"tag":      "v3-vless",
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
				"usr-v3": map[string]any{
					"id":           "usr-v3",
					"email":        "v3@example.com",
					"uuid":         "dddddddd-dddd-dddd-dddd-dddddddddddd",
					"telemetryKey": "v3@example.com",
					"enable":       true,
				},
			},
		},
	}); err != nil {
		t.Fatalf("ImportStateSnapshot v3: %v", err)
	}

	if err := data1.PutProfile(ctx, map[string]any{
		"id":      "prof-v3",
		"name":    "V3 Profile",
		"linkId":  "v3-vip",
		"enabled": true,
		"selfHostedSource": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	}); err != nil {
		t.Fatalf("PutProfile prof-v3: %v", err)
	}
	if err := data1.UpsertProfileMember(ctx, repo.ProfileMemberRecord{
		ProfileID:      "prof-v3",
		MemberID:       "usr-v3",
		PrimaryShareID: "sh-v3-m1",
	}); err != nil {
		t.Fatalf("UpsertProfileMember: %v", err)
	}
	if _, err := data1.CreateProfileShare(ctx, repo.ProfileShare{
		ID:            "sh-v3-m1",
		ProfileID:     "prof-v3",
		Token:         "v3sharetok",
		ShareKind:     repo.ShareKindMember,
		MemberID:      "usr-v3",
		Enabled:       true,
		IPWindowHours: 24,
	}); err != nil {
		t.Fatalf("CreateProfileShare: %v", err)
	}
	if err := data1.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		nowMs := time.Now().UnixMilli()
		if err := data1.ReplaceAllProfileShareIPsInTx(txCtx, tx, []repo.ProfileShareIPRecord{
			{ShareID: "sh-v3-m1", IPKey: "203.0.113.99", FirstSeenAt: nowMs, LastSeenAt: nowMs, HitCount: 3},
		}); err != nil {
			return err
		}
		return data1.UpsertMemberTrafficDeltaInTx(txCtx, tx, repo.MemberTrafficRecord{
			MemberID: "usr-v3", WorkerID: "wk-v3", InboundID: "ib-v3", Hour: "2026-12-15 10:00", Up: 4096, Down: 8192,
		})
	}); err != nil {
		t.Fatalf("seed share IPs and member traffic history: %v", err)
	}
	if err := data1.UpsertProfileShortLink(ctx, repo.ProfileShortLinkRecord{
		ProfileID: "prof-v3",
		APIURL:    "https://sink.example.com",
		Slug:      "v3slug",
		ShortURL:  "https://sink.example.com/v3slug",
		TargetURL: "https://panel.example.com/sub/v3-vip",
	}); err != nil {
		t.Fatalf("UpsertProfileShortLink: %v", err)
	}

	// 3. Export plaintext v3 via Service and verify full restore onto clean instance 2.
	incAgent := true
	plainExported, err := backupSvc1.Export(ctx, backup.ExportOptions{
		Scope:             "full",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		t.Fatalf("plaintext Export v3: %v", err)
	}
	plainRaw, _ := json.Marshal(plainExported)
	var plainObj any
	_ = json.Unmarshal(plainRaw, &plainObj)

	_, srv2, backupSvc2, _, data2, settings2, _ := setupPhase5TestEnv(t)
	if _, err := backupSvc2.Restore(ctx, plainObj, backup.RestoreOptions{Scope: "full"}); err != nil {
		t.Fatalf("plaintext Restore v3 into instance 2: %v", err)
	}

	// Verify restored password on instance 2 allows login with RotatedAdminPass!99.
	jar2, _ := cookiejar.New(nil)
	client2 := &http.Client{Jar: jar2}
	defer client2.CloseIdleConnections()
	if r, _ := postJSONWithClient(t, client2, srv2.URL, "/api/login", map[string]string{"password": "RotatedAdminPass!99"}); r.StatusCode != http.StatusOK {
		t.Fatalf("expected login on instance 2 with restored passwordHash to succeed, got %d", r.StatusCode)
	}
	// Verify externalApi key works on instance 2.
	extReq, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/ext/v1/profiles", nil)
	extReq.Header.Set("Authorization", "Bearer ext_secret_key_v3")
	extResp, err := http.DefaultClient.Do(extReq)
	if err != nil || extResp.StatusCode != http.StatusOK {
		t.Fatalf("expected restored externalApi token to work on instance 2: status=%v err=%v", extResp, err)
	}
	_ = extResp.Body.Close()

	// Verify panel_tls + managed cert PEM restored cleanly via /api/agent/certs.
	certsReq, _ := http.NewRequest(http.MethodGet, srv2.URL+"/api/agent/certs", nil)
	certsResp, err := client2.Do(certsReq)
	if err != nil {
		t.Fatalf("GET /api/agent/certs on instance 2: %v", err)
	}
	var certsBody map[string]any
	_ = json.NewDecoder(certsResp.Body).Decode(&certsBody)
	_ = certsResp.Body.Close()
	certsList, _ := certsBody["certs"].([]any)
	foundV3Cert := false
	for _, rawC := range certsList {
		if cm, _ := rawC.(map[string]any); cm != nil && cm["domain"] == "v3panel.example.com" {
			foundV3Cert = true
			break
		}
	}
	if certsResp.StatusCode != http.StatusOK || !foundV3Cert {
		t.Fatalf("expected restored managed cert on instance 2, got status=%d body=%+v", certsResp.StatusCode, certsBody)
	}
	if tlsMap, ok, _ := settings2.GetMap(ctx, "panel_tls"); !ok || tlsMap["managedCertDomain"] != "v3panel.example.com" {
		t.Fatalf("expected panel_tls settings restored, got ok=%v map=%+v", ok, tlsMap)
	}
	if ips, err := data2.ListAllProfileShareIPs(ctx); err != nil || len(ips) != 1 || ips[0].IPKey != "203.0.113.99" {
		t.Fatalf("expected profile_share_ips restored, got %+v err=%v", ips, err)
	}
	if links, err := data2.ListAllProfileShortLinks(ctx); err != nil || len(links) != 1 || links[0].Slug != "v3slug" {
		t.Fatalf("expected profile_short_links restored, got %+v err=%v", links, err)
	}
	if hist, err := data2.ListAllMemberTrafficHistory(ctx); err != nil || len(hist) != 1 || hist[0].Down != 8192 {
		t.Fatalf("expected agent_member_traffic_history restored, got %+v err=%v", hist, err)
	}

	// 4. Encrypted export over HTTP POST /api/backup/export -> wrong password rejected without touching instance 3 DB -> right password restores 100%.
	expResp, expBody := postJSONWithClient(t, client1, srv1.URL, "/api/backup/export", map[string]any{
		"encrypted": true,
		"password":  "BackupSecret!2026",
	})
	if expResp.StatusCode != http.StatusOK || expBody["encrypted"] != true {
		t.Fatalf("encrypted export failed: %d %+v", expResp.StatusCode, expBody)
	}
	envBytes, _ := json.Marshal(expBody["exportData"])
	if strings.Contains(string(envBytes), "ext_secret_key_v3") || strings.Contains(string(envBytes), "tg-bot-secret-xyz") {
		t.Fatalf("encrypted HTTP export leaked secret plaintext")
	}

	_, srv3, _, _, data3, _, _ := setupPhase5TestEnv(t)
	if err := data3.PutResource(ctx, map[string]any{
		"id":   "sub-sentinel",
		"type": "subscription",
		"name": "KeepMeOnBadPassword",
		"url":  "https://keep.example.com/sub",
	}); err != nil {
		t.Fatalf("seed sentinel subscription: %v", err)
	}
	jar3, _ := cookiejar.New(nil)
	client3 := &http.Client{Jar: jar3}
	defer client3.CloseIdleConnections()
	if r, _ := postJSONWithClient(t, client3, srv3.URL, "/api/login", map[string]string{"password": "test-admin-password"}); r.StatusCode != http.StatusOK {
		t.Fatalf("login on instance 3 failed: %d", r.StatusCode)
	}

	// Empty password -> 400 and sentinel preserved.
	badResp0, _ := postJSONWithClient(t, client3, srv3.URL, "/api/backup/restore", map[string]any{
		"payload": expBody["exportData"],
	})
	if badResp0.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for encrypted restore without password, got %d", badResp0.StatusCode)
	}
	// Wrong password -> 400 and sentinel preserved.
	badResp1, badBody1 := postJSONWithClient(t, client3, srv3.URL, "/api/backup/restore", map[string]any{
		"payload":  expBody["exportData"],
		"password": "WrongPassword!123",
	})
	if badResp1.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong backup password, got %d %+v", badResp1.StatusCode, badBody1)
	}
	if _, kind, _ := data3.GetResourceByID(ctx, "sub-sentinel"); kind == "" {
		t.Fatalf("expected sentinel data untouched after failed encrypted restore")
	}

	// Correct password -> 200 and full restoration on instance 3.
	okResp, okBody := postJSONWithClient(t, client3, srv3.URL, "/api/backup/restore", map[string]any{
		"payload":  expBody["exportData"],
		"password": "BackupSecret!2026",
	})
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on correct password restore, got %d %+v", okResp.StatusCode, okBody)
	}
	if _, kind, _ := data3.GetResourceByID(ctx, "sub-sentinel"); kind != "" {
		t.Fatalf("expected sentinel replaced after successful full restore, got kind=%q", kind)
	}
	connectRecordingWorker(t, srv3.URL, "wk-v3", "V3-Edge", "", "198.51.100.77")
	subResp3, err := http.Get(srv3.URL + "/sub/v3sharetok?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/v3sharetok on instance 3: %v", err)
	}
	subBytes3, _ := io.ReadAll(subResp3.Body)
	_ = subResp3.Body.Close()
	if subResp3.StatusCode != http.StatusOK || !strings.Contains(string(subBytes3), "dddddddd-dddd-dddd-dddd-dddddddddddd") {
		t.Fatalf("expected restored member subscription to render usr-v3 UUID, got status=%d body=%q", subResp3.StatusCode, string(subBytes3))
	}
}
