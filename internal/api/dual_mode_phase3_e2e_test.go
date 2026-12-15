package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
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
		if cmd.Action == "kick_user" && (cmd.Payload == key || cmd.Email == key) {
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
						ID:             wkID,
						ConfigVersion:  push.ConfigVersion,
						AppliedVersion: push.ConfigVersion,
						OK:             true,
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

	// 1. POST /api/profiles/{p1ID}/members -> creates member + primaryShare(member).
	code, addRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+p1ID+"/members", map[string]any{
		"email":   "charlie@example.com",
		"totalGB": int64(2000),
		"enable":  true,
	})
	if code != http.StatusCreated {
		t.Fatalf("add member failed: %d %+v", code, addRes)
	}
	addData := addRes["data"].(map[string]any)
	memberObj := addData["member"].(map[string]any)
	memberID := memberObj["id"].(string)
	memberUUID := memberObj["uuid"].(string)
	memberTKey := memberObj["telemetryKey"].(string)
	shareObj := addData["primaryShare"].(map[string]any)
	shareToken := shareObj["token"].(string)
	if shareObj["shareKind"] != repo.ShareKindMember || shareObj["memberId"] != memberID {
		t.Fatalf("unexpected primaryShare: %+v", shareObj)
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

	// 3. Verify GET /api/profiles/{p1ID}/members & /api/data memberCount.
	code, listRes := doAdminJSON(t, base, http.MethodGet, "/api/profiles/"+p1ID+"/members", nil)
	if code != http.StatusOK || len(listRes["data"].([]any)) != 1 {
		t.Fatalf("unexpected profile members list: %d %+v", code, listRes)
	}
	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	for _, rawP := range dataRes["profiles"].([]any) {
		p := rawP.(map[string]any)
		if p["id"] == p1ID && p["memberCount"] != float64(1) {
			t.Fatalf("expected p1 memberCount=1, got %+v", p["memberCount"])
		}
		if p["id"] == p2ID && p["memberCount"] != float64(0) {
			t.Fatalf("expected p2 memberCount=0, got %+v", p["memberCount"])
		}
	}

	// 4. Mount SAME member onto P2 (N:M reuse) + verify GET /api/members shows 2 profiles.
	code, reuseRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+p2ID+"/members", map[string]any{
		"memberId": memberID,
	})
	if code != http.StatusCreated {
		t.Fatalf("reuse member on P2 failed: %d %+v", code, reuseRes)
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
			if len(item["profiles"].([]any)) != 2 {
				t.Fatalf("expected member bound to 2 profiles, got %+v", item["profiles"])
			}
		}
	}
	if !foundGlobal {
		t.Fatalf("member not found in GET /api/members")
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

	// 8. POST /api/members supports 0-profile creation, and PATCH /api/members/{id} syncs N:M profileIds cleanly.
	code, emptyUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":      "standalone-user@example.com",
		"profileIds": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/members with 0 profiles failed: %d %+v", code, emptyUserRes)
	}
	emptyItem := emptyUserRes["data"].(map[string]any)
	emptyID := emptyItem["member"].(map[string]any)["id"].(string)
	emptyUUID := emptyItem["member"].(map[string]any)["uuid"].(string)
	if projs, _ := emptyItem["profiles"].([]any); len(projs) != 0 {
		t.Fatalf("expected 0 profile bindings initially, got %+v", projs)
	}

	// Bind both p1ID and p2ID via PATCH /api/members/{id} -> generates member shares and pushes credential to wk-jp-1!
	code, boundRes := doAdminJSON(t, base, http.MethodPatch, "/api/members/"+emptyID, map[string]any{
		"profileIds": []string{p1ID, p2ID},
	})
	if code != http.StatusOK || boundRes["data"].(map[string]any)["authMode"] != "profile" {
		t.Fatalf("PATCH /api/members profileIds bind failed: %d %+v", code, boundRes)
	}
	code, listAfterBind := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/members after bind failed: %d", code)
	}
	var syncedProfiles []any
	for _, raw := range listAfterBind["data"].([]any) {
		item := raw.(map[string]any)
		if item["member"].(map[string]any)["id"] == emptyID {
			syncedProfiles, _ = item["profiles"].([]any)
		}
	}
	if len(syncedProfiles) != 2 {
		t.Fatalf("expected 2 bound profiles after PATCH, got %+v", syncedProfiles)
	}
	waitUntil(t, 3*time.Second, func() bool {
		push, ok := wkRec.latestPush()
		return ok && strings.Contains(push.XrayConfig, emptyUUID)
	}, "worker config push after binding user via PATCH /api/members")

	// POST /api/members with multiple initial profileIds -> creates N:M bindings in one call.
	code, multiUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":      "multi-bind@example.com",
		"profileIds": []string{p1ID, p2ID},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/members with profileIds failed: %d %+v", code, multiUserRes)
	}
	if projs, _ := multiUserRes["data"].(map[string]any)["profiles"].([]any); len(projs) != 2 {
		t.Fatalf("expected 2 initial profile bindings from POST /api/members, got %+v", multiUserRes["data"])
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

	code, memRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+parentID+"/members", map[string]any{
		"email": "dave@example.com", "enable": true,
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

func TestPhase3StartupMigrationCreatesBackupAndPrunesLegacyAgentNodes(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	// Seed a legacy database BEFORE starting MasterApp.
	database, err := db.Open(ctx, db.ResolvePath(dataDir))
	if err != nil {
		t.Fatalf("db.Open seed: %v", err)
	}
	dataRepo := repo.NewDataRepo(database)
	seedMaster, err := agent.NewMasterServerWithDB(database, "test-worker-token", "", dataDir)
	if err != nil {
		t.Fatalf("seed master: %v", err)
	}
	if _, err := seedMaster.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-legacy": map[string]any{"id": "wk-legacy", "name": "Legacy-JP", "region": "JP", "publicHost": "legacy.example.com"},
			},
			"inbounds": map[string]any{
				"ib-legacy": map[string]any{
					"id": "ib-legacy", "workerId": "wk-legacy", "core": "xray", "protocol": "vless",
					"tag": "vless-443", "remark": "Legacy VLESS", "port": 443, "enabled": true,
					"streamSettings": map[string]any{"network": "tcp", "security": "none"},
				},
			},
			"users": map[string]any{
				"usr-legacy": map[string]any{
					"id": "usr-legacy", "email": "legacy@example.com", "uuid": "99999999-9999-9999-9999-999999999999",
					"password": "p", "enable": true, "subSync": true, "inboundScope": "all",
				},
			},
		},
	}); err != nil {
		t.Fatalf("seed ImportStateSnapshot: %v", err)
	}
	_ = dataRepo.PutResource(ctx, map[string]any{
		"id": "agent:ib-legacy:usr-legacy", "name": "Legacy VLESS", "url": "vless://9999@legacy.example.com:443#l",
		"isManualNode": true, "source": "agent", "enabled": true,
	})
	_ = dataRepo.PutResource(ctx, map[string]any{
		"id": "manual-keep", "name": "Keep Manual", "url": "vless://1111@keep.example.com:443#keep",
		"isManualNode": true, "enabled": true,
	})
	_ = dataRepo.PutProfile(ctx, map[string]any{
		"id": "prof-legacy", "linkId": "p_legacy_keep", "name": "Legacy Sub", "enabled": true,
		"agentUserId": "usr-legacy", "agentAutoSync": true,
	})
	_ = seedMaster.Close()
	_ = database.Close()

	// Now start MasterApp -> must create backup, migrate profile, prune agent:*, keep manual-keep, and serve subscription!
	instance := app.New(app.Options{
		DataDir:       dataDir,
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
	})
	if err := instance.Start(ctx); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(shutCtx)
	}()

	// 1. Pre-migration backup file MUST exist and be non-empty.
	backupPath := filepath.Join(dataDir, "mihub_pre_dualmode_backup.db")
	st, err := os.Stat(backupPath)
	if err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty pre-dualmode SQLite backup at %s, err=%v", backupPath, err)
	}

	// 2. Manual nodes in /api/data must contain ONLY manual-keep (agent:* pruned).
	code, dataRes := doAdminJSON(t, instance.BaseURL(), http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data: %d", code)
	}
	resources := dataRes["resources"].([]any)
	if len(resources) != 1 || resources[0].(map[string]any)["id"] != "manual-keep" {
		t.Fatalf("expected only manual-keep after startup migration, got %+v", resources)
	}

	// 3. Connect legacy worker online and verify legacy subscription linkId STILL serves usr-legacy UUID seamlessly!
	_ = connectRecordingWorker(t, instance.BaseURL(), "wk-legacy", "Legacy-JP", "JP", "legacy.example.com")
	subResp, subBody := doShareHTTP(t, http.MethodGet, instance.BaseURL()+"/sub/p_legacy_keep?target=nodes", "198.51.100.66", "v2rayN/7.0", "", nil)
	if subResp.StatusCode != http.StatusOK || !strings.Contains(subBody, "99999999-9999-9999-9999-999999999999@legacy.example.com:443") {
		t.Fatalf("expected legacy linkId to keep serving usr-legacy UUID after migration, got status=%d body:\n%s", subResp.StatusCode, subBody)
	}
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

	// POST /api/profiles must return enriched shareCount, memberCount, selfHostedNodeCount immediately.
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
	if createdData["shareCount"] != float64(0) || createdData["memberCount"] != float64(0) || createdData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected enriched counts on POST /api/profiles, got %+v", createdData)
	}

	// Add member with full metadata + quota fields.
	expMs := time.Now().Add(72 * time.Hour).Truncate(time.Second).UnixMilli()
	totalBytes := int64(20 << 30)
	code, memCreate := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profileID+"/members", map[string]any{
		"email":        "keep-fields@example.com",
		"note":         "DoNotWipe",
		"flow":         "xtls-rprx-vision",
		"expiryTime":   expMs,
		"totalGB":      totalBytes,
		"resetDay":     12,
		"maxOnlineIps": 4,
	})
	if code != http.StatusCreated {
		t.Fatalf("add member failed: %d %+v", code, memCreate)
	}
	memberID := memCreate["data"].(map[string]any)["memberId"].(string)

	// PATCH /api/profiles/{id} must also preserve enriched shareCount=1, memberCount=1, selfHostedNodeCount=1.
	code, profPatch := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profileID, map[string]any{
		"name": "Enriched Plan Updated",
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH /api/profiles failed: %d %+v", code, profPatch)
	}
	patchedData := profPatch["data"].(map[string]any)
	if patchedData["shareCount"] != float64(1) || patchedData["memberCount"] != float64(1) || patchedData["selfHostedNodeCount"] != float64(1) {
		t.Fatalf("expected shareCount=1, memberCount=1, selfHostedNodeCount=1 on PATCH /api/profiles, got %+v", patchedData)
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
