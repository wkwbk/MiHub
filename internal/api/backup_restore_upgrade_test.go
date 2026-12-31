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
	"slices"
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

func TestPhase5BackupRestoreV3UpgradeAndV4RoundTripEndToEnd(t *testing.T) {
	ctx := context.Background()

	// 1. v3 backup restore containing selfHostedSource, userSubscriptions, pure manual node, and agentMasterState.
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
					"enabled":     true,
					"manualNodes": []any{"manual-keep-1"},
					"selfHostedSource": map[string]any{
						"enabled": true,
						"mode":    "all",
					},
				},
			},
			"userSubscriptions": []any{
				map[string]any{
					"userId":         "usr-legacy",
					"planId":         "prof-legacy",
					"token":          "initmemtok1",
					"notifyOnAccess": true,
					"portalMode":     "inherit",
				},
				map[string]any{
					"userId":         "usr-pub-pseudo",
					"planId":         "prof-legacy",
					"token":          "pubtok1",
					"notifyOnAccess": false,
					"portalMode":     "inherit",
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
							"kind":         "standard",
							"uuid":         "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
							"telemetryKey": "tk_legacy_v3",
							"enable":       true,
						},
						"usr-pub-pseudo": map[string]any{
							"id":     "usr-pub-pseudo",
							"email":  "PublicShowcase",
							"kind":   "public",
							"enable": true,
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
	manualNodes, err := data1.ListManualNodes(ctx)
	if err != nil {
		t.Fatalf("ListManualNodes: %v", err)
	}
	if len(manualNodes) != 1 || manualNodes[0]["id"] != "manual-keep-1" {
		t.Fatalf("expected only manual-keep-1 in nodes table after v3 restore, got %+v", manualNodes)
	}

	// Verify v3 -> v4 upgrade: profile uses selfHostedUsers, public pseudo-user dropped from agent_users, sub_users migrated.
	prof, found, err := data1.GetProfileByID(ctx, "prof-legacy")
	if err != nil || !found {
		t.Fatalf("GetProfileByID prof-legacy: found=%v err=%v", found, err)
	}
	if _, hasOld := prof["selfHostedSource"]; hasOld {
		t.Fatalf("expected selfHostedSource removed during v3->v4 upgrade, got %+v", prof["selfHostedSource"])
	}
	rawSH, _ := prof["selfHostedUsers"].([]any)
	var shIDs []string
	for _, el := range rawSH {
		if s, ok := el.(string); ok {
			shIDs = append(shIDs, s)
		}
	}
	if !slices.Contains(shIDs, "usr-legacy") {
		t.Fatalf("expected prof-legacy selfHostedUsers to contain usr-legacy, got %+v", prof["selfHostedUsers"])
	}
	sub1, subOk, err := data1.GetSubUserByToken(ctx, "initmemtok1")
	if err != nil || !subOk || sub1 == nil || sub1.PlanID != "prof-legacy" {
		t.Fatalf("expected sub_user migrated with token=initmemtok1 & planId=prof-legacy, got %+v ok=%v err=%v", sub1, subOk, err)
	}
	pubSub, pubOk, err := data1.GetSubUserByToken(ctx, "pubtok1")
	if err != nil || !pubOk || pubSub == nil || pubSub.Kind != repo.SubUserKindPublic {
		t.Fatalf("expected public sub_user migrated with kind=public, got %+v ok=%v err=%v", pubSub, pubOk, err)
	}
	if _, hasPubAgent := master1.GetUserSnapshot("usr-pub-pseudo"); hasPubAgent {
		t.Fatalf("expected public pseudo-user dropped from agent_users during v3->v4 upgrade")
	}
	legacySnap, ok := master1.GetUserSnapshot("usr-legacy")
	if !ok || legacySnap.TelemetryKey == "" || !legacySnap.Scope.Enabled {
		t.Fatalf("expected usr-legacy restored with telemetryKey & enabled scope, got %+v", legacySnap)
	}
	if _, staleFound := cache1.RuntimeGet(repo.RuntimePrefixSubResp + "stale-legacy"); staleFound {
		t.Fatalf("expected runtime sub_resp cache cleared after restore")
	}

	// Reconnect wk-1 over WebSocket and verify the migrated sub_user renders both usr-legacy self-hosted node and manual node.
	connectRecordingWorker(t, srv1.URL, "wk-1", "Tokyo-1", "JP", "198.51.100.10")
	resp, err := http.Get(srv1.URL + "/sub/" + sub1.Token + "?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/%s: %v", sub1.Token, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	bodyStr := string(bodyBytes)
	if resp.StatusCode != http.StatusOK || !strings.Contains(bodyStr, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") || !strings.Contains(bodyStr, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatalf("expected migrated subscription to contain usr-legacy UUID + manual node UUID, got status=%d body=%q", resp.StatusCode, bodyStr)
	}

	// 2. v4 backup export -> restore full round-trip into a brand-new Router instance.
	if _, _, err := data1.RotateSubUserToken(ctx, sub1.ID, "membertok99", time.Now().UnixMilli()); err != nil {
		t.Fatalf("RotateSubUserToken: %v", err)
	}
	incAgent := true
	exported, err := backupSvc1.Export(ctx, backup.ExportOptions{
		Scope:             "full",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		t.Fatalf("Export backup: %v", err)
	}
	if exported.Version != backup.CurrentVersion || len(exported.Data.SubUsers) != 2 {
		t.Fatalf("expected v4 backup with 2 subUsers, got version=%d subUsers=%+v", exported.Version, exported.Data.SubUsers)
	}

	_, srv2, backupSvc2, master2, data2, _, _ := setupPhase5TestEnv(t)
	rawExport, _ := json.Marshal(exported)
	var rawObj any
	_ = json.Unmarshal(rawExport, &rawObj)
	if _, err := backupSvc2.Restore(ctx, rawObj, backup.RestoreOptions{Scope: "full"}); err != nil {
		t.Fatalf("Restore backup into instance 2: %v", err)
	}

	if _, ok := master2.GetUserSnapshot("usr-legacy"); !ok {
		t.Fatalf("expected usr-legacy restored on instance 2")
	}
	restoredSub, okRS, err := data2.GetSubUserByToken(ctx, "membertok99")
	if err != nil || !okRS || restoredSub == nil || restoredSub.PlanID != "prof-legacy" {
		t.Fatalf("expected sub_user with rotated token & planId restored on instance 2, got %+v ok=%v err=%v", restoredSub, okRS, err)
	}

	// Reconnect wk-1 on instance 2 and verify rotated sub_user token works live!
	connectRecordingWorker(t, srv2.URL, "wk-1", "Tokyo-1", "JP", "198.51.100.10")
	resp2, err := http.Get(srv2.URL + "/sub/membertok99?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/membertok99 on instance 2: %v", err)
	}
	bodyBytes2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	bodyStr2 := string(bodyBytes2)
	if resp2.StatusCode != http.StatusOK || !strings.Contains(bodyStr2, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa") || !strings.Contains(bodyStr2, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb") {
		t.Fatalf("expected restored subscription to render self-hosted + manual node, got status=%d body=%q", resp2.StatusCode, bodyStr2)
	}
}

func TestPhase5ExternalOpenAPIMode2ProfilesAndPureManualNodes(t *testing.T) {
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

	sgUser, err := master.CreateMemberUser(ctx, protocol.UpsertUserRequest{
		Email: "sg-owner@example.com",
		Scope: &protocol.InboundScope{
			Enabled:    true,
			Mode:       protocol.ScopeModeSelector,
			WorkerTags: []string{"sg"},
		},
	})
	if err != nil {
		t.Fatalf("CreateMemberUser sgUser: %v", err)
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

	// 2. Reject invalid selfHostedUserIds with 400 self_hosted_user_not_found.
	resp, badProf := doExt(http.MethodPost, "/api/ext/v1/profiles", map[string]any{
		"name":              "Invalid Ref",
		"selfHostedUserIds": []string{"usr-nonexistent"},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for nonexistent selfHostedUserId, got %d %+v", resp.StatusCode, badProf)
	}

	// 3. Create a profile with selfHostedUserIds via /api/ext/v1/profiles.
	resp, createdProf := doExt(http.MethodPost, "/api/ext/v1/profiles", map[string]any{
		"name":              "Ext Mode2 Profile",
		"manualNodeIds":     []string{nodeID},
		"selfHostedUserIds": []string{sgUser.ID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%+v", resp.StatusCode, createdProf)
	}
	profData := createdProf["data"].(map[string]any)
	profID := profData["id"].(string)
	if profData["selfHostedNodeCount"] != float64(1) || profData["userCount"] != float64(0) {
		t.Fatalf("expected selfHostedNodeCount=1 userCount=0, got %+v", profData)
	}
	shIDsOut, _ := profData["selfHostedUserIds"].([]any)
	if len(shIDsOut) != 1 || shIDsOut[0] != sgUser.ID {
		t.Fatalf("expected selfHostedUserIds=[%s] returned in DTO, got %+v", sgUser.ID, profData["selfHostedUserIds"])
	}

	// Attach one decoupled SubUser (must be counted cleanly in userCount).
	if _, err := data.UpsertSubUser(ctx, repo.SubUser{
		ID:             "su-bob",
		Name:           "Bob",
		Kind:           repo.SubUserKindStandard,
		Enabled:        true,
		PlanID:         profID,
		Token:          "bob-tok",
		NotifyOnAccess: true,
		PortalMode:     "inherit",
	}); err != nil {
		t.Fatalf("UpsertSubUser su-bob: %v", err)
	}

	// 4. GET /api/ext/v1/profiles/{id} must report userCount=1 and selfHostedNodeCount=1.
	resp, getProf := doExt(http.MethodGet, "/api/ext/v1/profiles/"+profID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get profile status=%d body=%+v", resp.StatusCode, getProf)
	}
	getData := getProf["data"].(map[string]any)
	if getData["userCount"] != float64(1) || getData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected userCount=1 selfHostedNodeCount=1, got %+v", getData)
	}

	// 5. POST /api/ext/v1/profiles/{id}/preview includes selfHostedNodes in counts.
	resp, previewRes := doExt(http.MethodPost, "/api/ext/v1/profiles/"+profID+"/preview", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview profile status=%d body=%+v", resp.StatusCode, previewRes)
	}
	counts := previewRes["data"].(map[string]any)["counts"].(map[string]any)
	if counts["manualNodes"] != float64(1) || counts["selfHostedNodes"] != float64(1) || counts["totalNodes"] != float64(2) {
		t.Fatalf("unexpected preview counts: %+v", counts)
	}

	// 6. DELETE /api/ext/v1/profiles/{id}/self-hosted-users detaches sgUser -> selfHostedNodeCount drops to 0.
	resp, detachedProf := doExt(http.MethodDelete, "/api/ext/v1/profiles/"+profID+"/self-hosted-users", map[string]any{
		"selfHostedUserIds": []string{sgUser.ID},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detach self-hosted-users status=%d body=%+v", resp.StatusCode, detachedProf)
	}
	if detachedProf["data"].(map[string]any)["selfHostedNodeCount"] != float64(0) {
		t.Fatalf("expected selfHostedNodeCount=0 after detach, got %+v", detachedProf["data"])
	}

	// 7. POST /api/ext/v1/profiles/{id}/self-hosted-users re-attaches sgUser -> selfHostedNodeCount returns to 1.
	resp, attachedProf := doExt(http.MethodPost, "/api/ext/v1/profiles/"+profID+"/self-hosted-users", map[string]any{
		"selfHostedUserIds": []string{sgUser.ID},
	})
	if resp.StatusCode != http.StatusOK || attachedProf["data"].(map[string]any)["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected selfHostedNodeCount=1 after re-attach, got %d %+v", resp.StatusCode, attachedProf)
	}
}

func TestPhase5FullBackupV4AndEncryptedExportRestoreEndToEnd(t *testing.T) {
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

	// 2. Seed main secrets, panel_tls + managed cert PEM, sub_user IP window, short link, worker/inbound/user, and traffic history.
	if err := settings1.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken": "sub",
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "987654:tg-bot-secret-xyz",
			},
		},
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []any{
				map[string]any{"name": "ci", "token": "ext_secret_key_v4"},
			},
		},
	}); err != nil {
		t.Fatalf("seed settings.main: %v", err)
	}
	if err := settings1.PutJSON(ctx, "panel_tls", map[string]any{
		"enabled":           true,
		"managedCertDomain": "v4panel.example.com",
		"listen":            "0.0.0.0:18443",
	}); err != nil {
		t.Fatalf("seed panel_tls: %v", err)
	}

	certPEM, keyPEM := generatePanelTestCertPEM(t, "v4panel.example.com")
	upCertResp, upCertBody := postJSONWithClient(t, client1, srv1.URL, "/api/agent/certs/upload", map[string]any{
		"domain":  "v4panel.example.com",
		"certPem": certPEM,
		"keyPem":  keyPEM,
	})
	if upCertResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload managed cert failed: %d %+v", upCertResp.StatusCode, upCertBody)
	}

	if _, err := master1.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-v4": map[string]any{
					"id":         "wk-v4",
					"name":       "V4-Edge",
					"publicHost": "198.51.100.77",
					"online":     true,
					"lastSeen":   time.Now().UTC().Format(time.RFC3339),
				},
			},
			"inbounds": map[string]any{
				"ib-v4": map[string]any{
					"id":       "ib-v4",
					"workerId": "wk-v4",
					"remark":   "V4-VLESS",
					"tag":      "v4-vless",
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
				"usr-v4": map[string]any{
					"id":           "usr-v4",
					"email":        "v4@example.com",
					"uuid":         "dddddddd-dddd-dddd-dddd-dddddddddddd",
					"telemetryKey": "v4@example.com",
					"enable":       true,
					"scope": map[string]any{
						"enabled": true,
						"mode":    "all",
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("ImportStateSnapshot v4: %v", err)
	}

	if err := data1.PutProfile(ctx, map[string]any{
		"id":              "prof-v4",
		"name":            "V4 Profile",
		"enabled":         true,
		"selfHostedUsers": []string{"usr-v4"},
	}); err != nil {
		t.Fatalf("PutProfile prof-v4: %v", err)
	}
	nowV4 := time.Now().UnixMilli()
	if _, err := data1.UpsertSubUser(ctx, repo.SubUser{
		ID:            "su-v4",
		Name:          "V4 Sub User",
		Kind:          repo.SubUserKindStandard,
		Enabled:       true,
		PlanID:        "prof-v4",
		Token:         "v4sharetok",
		IPWindowHours: 24,
		CreatedAt:     nowV4,
		UpdatedAt:     nowV4,
	}); err != nil {
		t.Fatalf("UpsertSubUser: %v", err)
	}
	if err := data1.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		nowMs := time.Now().UnixMilli()
		if err := data1.ReplaceAllSubUserIPsInTx(txCtx, tx, []repo.SubUserIPRecord{
			{UserID: "su-v4", IPKey: "203.0.113.99", FirstSeenAt: nowMs, LastSeenAt: nowMs, HitCount: 3},
		}); err != nil {
			return err
		}
		return data1.UpsertMemberTrafficDeltaInTx(txCtx, tx, repo.MemberTrafficRecord{
			MemberID: "usr-v4", WorkerID: "wk-v4", InboundID: "ib-v4", Hour: "2026-12-15 10:00", Up: 4096, Down: 8192,
		})
	}); err != nil {
		t.Fatalf("seed sub_user_ips and member traffic history: %v", err)
	}
	if err := data1.UpsertSubUserShortLink(ctx, repo.SubUserShortLinkRecord{
		UserID:    "su-v4",
		APIURL:    "https://sink.example.com",
		Slug:      "v4slug",
		ShortURL:  "https://sink.example.com/v4slug",
		TargetURL: "https://panel.example.com/sub/v4sharetok",
	}); err != nil {
		t.Fatalf("UpsertSubUserShortLink: %v", err)
	}

	// 3. Export plaintext v4 via Service and verify full restore onto clean instance 2.
	incAgent := true
	plainExported, err := backupSvc1.Export(ctx, backup.ExportOptions{
		Scope:             "full",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		t.Fatalf("plaintext Export v4: %v", err)
	}
	plainRaw, _ := json.Marshal(plainExported)
	var plainObj any
	_ = json.Unmarshal(plainRaw, &plainObj)

	_, srv2, backupSvc2, _, data2, settings2, _ := setupPhase5TestEnv(t)
	if _, err := backupSvc2.Restore(ctx, plainObj, backup.RestoreOptions{Scope: "full"}); err != nil {
		t.Fatalf("plaintext Restore v4 into instance 2: %v", err)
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
	extReq.Header.Set("Authorization", "Bearer ext_secret_key_v4")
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
	foundV4Cert := false
	for _, rawC := range certsList {
		if cm, _ := rawC.(map[string]any); cm != nil && cm["domain"] == "v4panel.example.com" {
			foundV4Cert = true
			break
		}
	}
	if certsResp.StatusCode != http.StatusOK || !foundV4Cert {
		t.Fatalf("expected restored managed cert on instance 2, got status=%d body=%+v", certsResp.StatusCode, certsBody)
	}
	if tlsMap, ok, _ := settings2.GetMap(ctx, "panel_tls"); !ok || tlsMap["managedCertDomain"] != "v4panel.example.com" {
		t.Fatalf("expected panel_tls settings restored, got ok=%v map=%+v", ok, tlsMap)
	}
	if ips, err := data2.ListAllSubUserIPs(ctx); err != nil || len(ips) != 1 || ips[0].IPKey != "203.0.113.99" {
		t.Fatalf("expected sub_user_ips restored, got %+v err=%v", ips, err)
	}
	if links, err := data2.ListAllSubUserShortLinks(ctx); err != nil || len(links) != 1 || links[0].Slug != "v4slug" {
		t.Fatalf("expected sub_user_short_links restored, got %+v err=%v", links, err)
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
	if strings.Contains(string(envBytes), "ext_secret_key_v4") || strings.Contains(string(envBytes), "tg-bot-secret-xyz") {
		t.Fatalf("encrypted HTTP export leaked secret plaintext")
	}

	_, srv3, _, _, data3, _, _ := setupPhase5TestEnv(t)
	if err := data3.PutSubscription(ctx, map[string]any{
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
	if _, found, _ := data3.GetSubscriptionByID(ctx, "sub-sentinel"); !found {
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
	if _, found, _ := data3.GetSubscriptionByID(ctx, "sub-sentinel"); found {
		t.Fatalf("expected sentinel replaced after successful full restore")
	}
	connectRecordingWorker(t, srv3.URL, "wk-v4", "V4-Edge", "", "198.51.100.77")
	subResp3, err := http.Get(srv3.URL + "/sub/v4sharetok?target=nodes")
	if err != nil {
		t.Fatalf("GET /sub/v4sharetok on instance 3: %v", err)
	}
	subBytes3, _ := io.ReadAll(subResp3.Body)
	_ = subResp3.Body.Close()
	if subResp3.StatusCode != http.StatusOK || !strings.Contains(string(subBytes3), "dddddddd-dddd-dddd-dddd-dddddddddddd") {
		t.Fatalf("expected restored subscription to render usr-v4 UUID, got status=%d body=%q", subResp3.StatusCode, string(subBytes3))
	}
}
