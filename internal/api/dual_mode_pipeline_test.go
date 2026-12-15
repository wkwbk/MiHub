package api_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func startTestMasterWithRepo(t *testing.T) (*app.MasterApp, *repo.DataRepo) {
	t.Helper()
	dataDir := t.TempDir()
	instance := app.New(app.Options{
		DataDir:       dataDir,
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	database, err := db.Open(context.Background(), filepath.Join(dataDir, db.DefaultFilename))
	if err != nil {
		_ = instance.Shutdown(context.Background())
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	})
	return instance, repo.NewDataRepo(database)
}

func registerLiveTestWorker(t *testing.T, base, wkID, name, region, publicHost string) func() {
	t.Helper()
	wsURL, err := protocol.HTTPToWSURL(base, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsHC, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	wsConn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPClient: wsHC,
		HTTPHeader: http.Header{"Authorization": {"Bearer test-worker-token"}},
	})
	if err != nil {
		t.Fatalf("worker WS dial failed: %v", err)
	}
	if err := protocol.WriteWSMessage(wsCtx, wsConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         wkID,
		Name:       name,
		Region:     region,
		PublicHost: publicHost,
		Version:    "0.4.0-test",
	}); err != nil {
		wsConn.CloseNow()
		t.Fatalf("worker WS register failed: %v", err)
	}
	if ackEnv, err := protocol.ReadWSMessage(wsCtx, wsConn); err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		wsConn.CloseNow()
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}
	go func() {
		for {
			if _, rErr := protocol.ReadWSMessage(context.Background(), wsConn); rErr != nil {
				return
			}
		}
	}()
	return func() { _ = wsConn.CloseNow() }
}

func TestLegacyBoundMemberIDReadOnlyProtection(t *testing.T) {
	inst, dataRepo := startTestMasterWithRepo(t)
	base := inst.BaseURL()

	// 1. External POST cannot forge legacyBoundMemberId.
	code, createRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":                "Normal Profile",
		"legacyBoundMemberId": "usr-forged",
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, createRes)
	}
	prof := createRes["data"].(map[string]any)
	pid := prof["id"].(string)
	if _, forged := prof["legacyBoundMemberId"]; forged {
		t.Fatalf("external POST must NOT allow forging legacyBoundMemberId, got %+v", prof)
	}

	// 2. System-written legacyBoundMemberId must survive normal PATCH updates and resist overwrite.
	ctx := context.Background()
	stored, found, err := dataRepo.GetProfileByID(ctx, pid)
	if err != nil || !found {
		t.Fatalf("GetProfileByID: %v %v", found, err)
	}
	stored["legacyBoundMemberId"] = "usr-migrated-alice"
	if err := dataRepo.PutProfile(ctx, stored); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}

	code, patchRes := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+pid, map[string]any{
		"name":                "Renamed Profile",
		"legacyBoundMemberId": "usr-hijack",
	})
	if code != http.StatusOK {
		t.Fatalf("patch profile failed: %d %+v", code, patchRes)
	}
	patched := patchRes["data"].(map[string]any)
	if patched["legacyBoundMemberId"] != "usr-migrated-alice" {
		t.Fatalf("legacyBoundMemberId must be preserved read-only across PATCH, got %+v", patched["legacyBoundMemberId"])
	}
}

func TestDualModeSubscriptionUserInfoIsolationAndGraceCacheBypass(t *testing.T) {
	// Mock external airport subscription returning large airport UserInfo + 1 node.
	airportServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=111111; download=222222; total=999999999999; expire=2099999999")
		node := "vless://aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa@airport.example.com:443#Airport-HK"
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(node))))
	}))
	defer airportServer.Close()

	inst, dataRepo := startTestMasterWithRepo(t)
	base := inst.BaseURL()

	// Allow private fetch to local mock airport.
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound: netutil.OutboundPolicy{AllowPrivate: true},
	})

	closeWK := registerLiveTestWorker(t, base, "wk-jp-live", "Tokyo-Live", "JP", "jp-live.example.com")
	defer closeWK()

	// Add tags to online worker + create offline dial worker so SkipOfflineWorkers is exercised.
	code, _ := doAdminJSON(t, base, http.MethodPut, "/api/agent/workers/wk-jp-live", map[string]any{
		"group": "Asia",
		"tags":  []string{"JP", "Premium"},
	})
	if code != http.StatusOK {
		t.Fatalf("update worker tags failed: %d", code)
	}
	code, dialRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/workers", map[string]any{
		"id":           "wk-jp-offline",
		"name":         "Tokyo-Offline",
		"region":       "JP",
		"group":        "Asia",
		"tags":         []string{"JP", "Premium"},
		"publicHost":   "jp-offline.example.com",
		"dialEndpoint": "http://127.0.0.1:19999",
	})
	if code != http.StatusCreated {
		t.Fatalf("create offline dial worker failed: %d %+v", code, dialRes)
	}

	// Create 1 inbound on online worker and 1 inbound on offline worker.
	for _, item := range []struct {
		wkID, remark string
		port         int
	}{
		{"wk-jp-live", "JP-Online-VLESS", 24443},
		{"wk-jp-offline", "JP-Offline-VLESS", 24444},
	} {
		code, res := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
			"workerId": item.wkID, "core": "xray", "protocol": "vless",
			"remark": item.remark, "port": item.port, "enabled": true,
			"streamSettings": map[string]any{"network": "tcp", "security": "none"},
		})
		if code != http.StatusCreated {
			t.Fatalf("create inbound %s failed: %d %+v", item.remark, code, res)
		}
	}

	// Create 1 external airport subscription + 1 pure manual node.
	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "ExternalAirport", "url": airportServer.URL, "enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create airport sub failed: %d %+v", code, subRes)
	}
	airportSubID := subRes["data"].(map[string]any)["id"].(string)

	code, manualRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "Manual-SG", "url": "vless://bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb@sg-manual.example.com:443#Manual-SG", "enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %+v", code, manualRes)
	}
	manualNodeID := manualRes["data"].(map[string]any)["id"].(string)

	// Create a Profile combining all 3 sources: selfHostedSource + external airport + manual node.
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "Hybrid VIP",
		"enabled":       true,
		"subscriptions": []string{airportSubID},
		"manualNodes":   []string{manualNodeID},
		"selfHostedSource": map[string]any{
			"enabled":            true,
			"mode":               "selector",
			"workerTags":         []string{"JP", "Premium"},
			"tagMatchMode":       "all",
			"skipOfflineWorkers": true,
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create hybrid profile failed: %d %+v", code, profRes)
	}
	profData := profRes["data"].(map[string]any)
	profID := profData["id"].(string)
	profLinkID := profData["linkId"].(string)

	// Create distribution member usr-vip with explicit TotalGB & ExpiryTime.
	memberExpMs := time.Now().Add(72 * time.Hour).Truncate(time.Second).UnixMilli()
	memberTotalBytes := int64(5 * 1024 * 1024 * 1024)
	memberUUID := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	code, memRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":      "member-vip@example.com",
		"uuid":       memberUUID,
		"enable":     true,
		"subSync":    false,
		"totalGB":    memberTotalBytes,
		"expiryTime": memberExpMs,
	})
	if code != http.StatusCreated {
		t.Fatalf("create member user failed: %d %+v", code, memRes)
	}
	memberID := memRes["user"].(map[string]any)["id"].(string)

	// Attach member share with graceSeconds=120.
	memberShare, err := dataRepo.CreateProfileShare(context.Background(), repo.ProfileShare{
		ProfileID:    profID,
		Token:        "sh_member_vip_tok",
		ShareKind:    repo.ShareKindMember,
		MemberID:     memberID,
		Remark:       "VIP Member",
		Enabled:      true,
		GraceSeconds: 120,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare member: %v", err)
	}

	// 1. Bare link pull (profile linkId) & temporary share & global myToken:
	// NEVER inject hidden default credentials; skip auth-requiring self-hosted VLESS while preserving airport + manual (and clientless WG if present),
	// and aggregate external airport UserInfo!
	code, wgIbRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-jp-live", "core": "xray", "protocol": "wireguard",
		"remark": "JP-WG", "port": 51820, "enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create WG inbound failed: %d %+v", code, wgIbRes)
	}

	bareResp, bareBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+profLinkID+"?target=nodes", "198.51.100.10", "v2rayN/7.0", "", nil)
	if bareResp.StatusCode != http.StatusOK {
		t.Fatalf("bare profile sub expected 200, got %d", bareResp.StatusCode)
	}
	if !strings.Contains(bareBody, "airport.example.com:443") ||
		!strings.Contains(bareBody, "sg-manual.example.com:443") ||
		!strings.Contains(bareBody, "jp-live.example.com:51820") ||
		!strings.Contains(bareBody, "wireguard://") {
		t.Fatalf("bare sub missing airport/manual/wireguard nodes:\n%s", bareBody)
	}
	if strings.Contains(bareBody, "jp-live.example.com:24443") || strings.Contains(bareBody, memberUUID) {
		t.Fatalf("bare sub MUST skip auth-requiring self-hosted VLESS node:\n%s", bareBody)
	}
	if strings.Contains(bareBody, "jp-offline.example.com") {
		t.Fatalf("bare sub should skip offline worker:\n%s", bareBody)
	}
	if !strings.Contains(bareResp.Header.Get("Subscription-Userinfo"), "total=999999999999") {
		t.Fatalf("bare sub should aggregate airport UserInfo, got %q", bareResp.Header.Get("Subscription-Userinfo"))
	}

	// Temporary share (no MemberID) behaves identically for self-hosted auth-skipping.
	tempShare, err := dataRepo.CreateProfileShare(context.Background(), repo.ProfileShare{
		ProfileID: profID,
		Token:     "sh_temp_anon_tok",
		ShareKind: repo.ShareKindTemporary,
		Remark:    "Temp Anon",
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare temp: %v", err)
	}
	tempResp, tempBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+tempShare.Token+"?target=nodes", "198.51.100.11", "v2rayN/7.0", "", nil)
	if tempResp.StatusCode != http.StatusOK ||
		!strings.Contains(tempBody, "airport.example.com:443") ||
		!strings.Contains(tempBody, "jp-live.example.com:51820") ||
		strings.Contains(tempBody, "jp-live.example.com:24443") {
		t.Fatalf("temp share unexpected output:\n%s", tempBody)
	}

	// Global myToken link only outputs airports + manual nodes, never any user's self-hosted creds.
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{"myToken": "myglobal99"})
	if code != http.StatusOK {
		t.Fatalf("set mytoken failed: %d", code)
	}
	globalResp, globalBody := doShareHTTP(t, http.MethodGet, base+"/sub/myglobal99?target=nodes", "198.51.100.12", "v2rayN/7.0", "", nil)
	if globalResp.StatusCode != http.StatusOK ||
		!strings.Contains(globalBody, "airport.example.com:443") ||
		!strings.Contains(globalBody, "sg-manual.example.com:443") ||
		strings.Contains(globalBody, "jp-live.example.com:24443") ||
		strings.Contains(globalBody, memberUUID) {
		t.Fatalf("global myToken link unexpected output:\n%s", globalBody)
	}

	// 1b. Unlimited & non-expiring bound user (totalGB=0, expiryTime=0):
	// gets auth self-hosted UUID node + aggregates external airport UserInfo on hybrid profile,
	// and outputs own upload/download on a pure self-hosted profile.
	unlimitedUUID := "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	code, unlimRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email": "unlimited-user@example.com", "uuid": unlimitedUUID, "enable": true, "totalGB": 0, "expiryTime": 0,
	})
	if code != http.StatusCreated {
		t.Fatalf("create unlimited user failed: %d %+v", code, unlimRes)
	}
	unlimitedID := unlimRes["user"].(map[string]any)["id"].(string)
	unlimitedShare, err := dataRepo.CreateProfileShare(context.Background(), repo.ProfileShare{
		ProfileID: profID,
		Token:     "sh_unlimited_tok",
		ShareKind: repo.ShareKindMember,
		MemberID:  unlimitedID,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare unlimited: %v", err)
	}
	unlimResp, unlimBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+unlimitedShare.Token+"?target=nodes", "198.51.100.13", "v2rayN/7.0", "", nil)
	if unlimResp.StatusCode != http.StatusOK || !strings.Contains(unlimBody, unlimitedUUID+"@jp-live.example.com:24443") {
		t.Fatalf("unlimited user missing auth self-hosted node:\n%s", unlimBody)
	}
	if !strings.Contains(unlimResp.Header.Get("Subscription-Userinfo"), "total=999999999999") {
		t.Fatalf("unlimited user on hybrid profile should aggregate airport UserInfo, got %q", unlimResp.Header.Get("Subscription-Userinfo"))
	}

	// Pure self-hosted profile with same unlimited user emits own upload/download when no airport UserInfo exists.
	code, pureProfRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "Pure SelfHosted Unlimited", "enabled": true,
		"selfHostedSource": map[string]any{"enabled": true, "mode": "all", "skipOfflineWorkers": true},
	})
	if code != http.StatusCreated {
		t.Fatalf("create pure profile failed: %d %+v", code, pureProfRes)
	}
	pureProfID := pureProfRes["data"].(map[string]any)["id"].(string)
	pureShare, err := dataRepo.CreateProfileShare(context.Background(), repo.ProfileShare{
		ProfileID: pureProfID, Token: "sh_pure_unlim", ShareKind: repo.ShareKindMember, MemberID: unlimitedID, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare pure: %v", err)
	}
	pureResp, pureBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+pureShare.Token+"?target=nodes", "198.51.100.14", "v2rayN/7.0", "", nil)
	if pureResp.StatusCode != http.StatusOK || !strings.Contains(pureBody, unlimitedUUID+"@jp-live.example.com:24443") {
		t.Fatalf("unlimited user pure profile missing self-hosted node:\n%s", pureBody)
	}
	pureUI := pureResp.Header.Get("Subscription-Userinfo")
	if !strings.Contains(pureUI, "upload=0") || !strings.Contains(pureUI, "download=0") || !strings.Contains(pureUI, "total=0") || strings.Contains(pureUI, "999999999999") {
		t.Fatalf("unlimited user pure profile expected own upload/download with total=0 and no airport quota, got %q", pureUI)
	}

	// 2. Member pull #1: uses member UUID + airport + manual; UserInfo strictly isolated to member (NO airport total/expire).
	memResp1, memBody1 := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberShare.Token+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp1.StatusCode != http.StatusOK {
		t.Fatalf("member sub #1 expected 200, got %d", memResp1.StatusCode)
	}
	if !strings.Contains(memBody1, memberUUID+"@jp-live.example.com:24443") ||
		!strings.Contains(memBody1, "airport.example.com:443") ||
		!strings.Contains(memBody1, "sg-manual.example.com:443") {
		t.Fatalf("member sub #1 missing expected merged nodes:\n%s", memBody1)
	}
	memUI := memResp1.Header.Get("Subscription-Userinfo")
	wantMemberTotal := fmt.Sprintf("total=%d", memberTotalBytes)
	wantMemberExp := fmt.Sprintf("expire=%d", memberExpMs/1000)
	if !strings.Contains(memUI, wantMemberTotal) || !strings.Contains(memUI, wantMemberExp) ||
		strings.Contains(memUI, "999999999999") || strings.Contains(memUI, "2099999999") {
		t.Fatalf("member Subscription-Userinfo must be strictly isolated from airport, got %q", memUI)
	}

	// 3. Member pull #2 within graceSeconds=120 while active -> hits share_grace cache.
	memResp2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberShare.Token+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp2.Header.Get("X-MiHub-Share-Grace") != "HIT" {
		t.Fatalf("expected active member pull #2 to hit share_grace cache, got header=%q", memResp2.Header.Get("X-MiHub-Share-Grace"))
	}

	// 4. Disable member -> pull #3 MUST immediately bypass share_grace cache and block entire subscription (including airport).
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/agent/users/"+memberID+"/toggle", map[string]any{"enabled": false})
	if code != http.StatusOK {
		t.Fatalf("disable member failed: %d", code)
	}
	memResp3, memBody3 := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberShare.Token+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp3.Header.Get("X-MiHub-Share-Grace") == "HIT" {
		t.Fatalf("disabled member MUST bypass share_grace cache!")
	}
	if strings.Contains(memBody3, "jp-live.example.com") || strings.Contains(memBody3, "airport.example.com") || strings.Contains(memBody3, "sg-manual.example.com") {
		t.Fatalf("disabled member must be blocked from entire subscription, got:\n%s", memBody3)
	}
	if !strings.Contains(memBody3, "127.0.0.1:443") {
		t.Fatalf("disabled member expected notice node, got:\n%s", memBody3)
	}
	if !strings.Contains(memResp3.Header.Get("Subscription-Userinfo"), wantMemberTotal) {
		t.Fatalf("disabled member response should still carry real Subscription-Userinfo, got %q", memResp3.Header.Get("Subscription-Userinfo"))
	}

	// 5. Re-enable member and verify Browser Portal mode reuses member identity & isolated traffic info.
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/agent/users/"+memberID+"/toggle", map[string]any{"enabled": true})
	if code != http.StatusOK {
		t.Fatalf("re-enable member failed: %d", code)
	}
	portalResp, portalHTML := doShareHTTP(t, http.MethodGet, base+"/sub/"+memberShare.Token, "198.51.100.21", "Mozilla/5.0", "", map[string]string{
		"Accept": "text/html",
	})
	if portalResp.StatusCode != http.StatusOK || !strings.Contains(portalHTML, "__MIHUB_PORTAL_DATA__") {
		t.Fatalf("expected portal HTML 200 with __MIHUB_PORTAL_DATA__, got status=%d", portalResp.StatusCode)
	}
	if strings.Contains(portalHTML, "999999999999") {
		t.Fatalf("portal payload must NOT leak external airport total traffic for quota-isolated member")
	}
}

func TestSubProfileIdentityInheritanceAndPreviewSimulateAPIs(t *testing.T) {
	inst, dataRepo := startTestMasterWithRepo(t)
	base := inst.BaseURL()

	closeWK := registerLiveTestWorker(t, base, "wk-sg-child", "SG-Child", "SG", "sg-child.example.com")
	defer closeWK()

	code, _ := doAdminJSON(t, base, http.MethodPost, "/api/agent/inbounds", map[string]any{
		"workerId": "wk-sg-child", "core": "xray", "protocol": "vless",
		"remark": "SG Child VLESS", "port": 25443, "enabled": true,
		"streamSettings": map[string]any{"network": "tcp", "security": "none"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create child inbound failed: %d", code)
	}

	// Child profile has selfHostedSource; Parent profile nests Child profile.
	code, childRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":    "Child SelfHosted",
		"enabled": true,
		"selfHostedSource": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create child profile failed: %d %+v", code, childRes)
	}
	childID := childRes["data"].(map[string]any)["id"].(string)

	code, parentRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "Parent Wrapper",
		"enabled":     true,
		"subProfiles": []string{childID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create parent profile failed: %d %+v", code, parentRes)
	}
	parentID := parentRes["data"].(map[string]any)["id"].(string)

	memberUUID := "dddddddd-dddd-dddd-dddd-dddddddddddd"
	code, memRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email": "nested-member@example.com", "uuid": memberUUID, "enable": true, "subSync": false,
	})
	if code != http.StatusCreated {
		t.Fatalf("create member failed: %d %+v", code, memRes)
	}
	memberID := memRes["user"].(map[string]any)["id"].(string)

	parentShare, err := dataRepo.CreateProfileShare(context.Background(), repo.ProfileShare{
		ProfileID: parentID, Token: "sh_parent_nested", ShareKind: repo.ShareKindMember, MemberID: memberID, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare parent: %v", err)
	}

	// 1. Nested subProfile MUST inherit parent member's UUID.
	resp, body := doShareHTTP(t, http.MethodGet, base+"/sub/"+parentShare.Token+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, memberUUID+"@sg-child.example.com:25443") {
		t.Fatalf("expected nested subProfile to inherit member UUID %s, got status=%d body:\n%s", memberUUID, resp.StatusCode, body)
	}

	// 2. POST /api/profiles/preview-self-hosted-source
	code, prevRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/preview-self-hosted-source", map[string]any{
		"selfHostedSource": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("preview-self-hosted-source failed: %d %+v", code, prevRes)
	}
	summary := prevRes["summary"].(map[string]any)
	if summary["onlineWorkers"] != float64(1) || summary["activeInbounds"] != float64(1) {
		t.Fatalf("unexpected preview summary: %+v", summary)
	}

	// 3. POST /api/tools/subscription-simulate with explicit memberId vs anonymous bare link (no memberId).
	code, simMemRes := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"profileId": parentID,
		"memberId":  memberID,
		"target":    "nodes",
	})
	if code != http.StatusOK {
		t.Fatalf("simulate with memberId failed: %d %+v", code, simMemRes)
	}
	if !strings.Contains(simMemRes["preview"].(string), memberUUID) {
		t.Fatalf("simulate with memberId should contain member UUID, got %+v", simMemRes["preview"])
	}
	resolvedID := simMemRes["resolvedIdentity"].(map[string]any)
	if resolvedID["memberId"] != memberID || resolvedID["isMemberShare"] != true || resolvedID["anonymous"] != false {
		t.Fatalf("unexpected resolvedIdentity: %+v", resolvedID)
	}

	code, simAnonRes := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"profileId": parentID,
		"target":    "nodes",
	})
	if code != http.StatusOK {
		t.Fatalf("simulate anonymous bare link failed: %d %+v", code, simAnonRes)
	}
	if strings.Contains(simAnonRes["preview"].(string), memberUUID) || strings.Contains(simAnonRes["preview"].(string), "sg-child.example.com:25443") {
		t.Fatalf("simulate without memberId must skip auth self-hosted nodes, got %+v", simAnonRes["preview"])
	}
	anonIdentity := simAnonRes["resolvedIdentity"].(map[string]any)
	if anonIdentity["anonymous"] != true || simAnonRes["skippedAuthSelfHostedCount"] != float64(1) || simAnonRes["selfHostedSkippedReason"] != "no_user_selected" {
		t.Fatalf("expected anonymous metadata with skippedAuthSelfHostedCount=1, got %+v", simAnonRes)
	}
}
