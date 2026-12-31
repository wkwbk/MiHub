package api_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
)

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

func TestMode2AgentUserInboundScopeValidation(t *testing.T) {
	inst, _ := startTestMasterWithRepo(t)
	base := inst.BaseURL()

	code, badRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email": "bad-scope@example.com",
		"scope": map[string]any{
			"enabled": true,
			"mode":    "invalid-mode",
		},
	})
	if code != http.StatusBadRequest || badRes["success"] != false {
		t.Fatalf("expected 400 for invalid scope.mode, got %d %+v", code, badRes)
	}
}

func TestMode2HybridSubscriptionUserInfoAndGraceCacheBypass(t *testing.T) {
	// Mock external airport subscription returning large airport UserInfo + 1 node.
	airportServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=111111; download=222222; total=999999999999; expire=2099999999")
		node := "vless://aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa@airport.example.com:443#Airport-HK"
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(node))))
	}))
	defer airportServer.Close()

	inst, _ := startTestMasterWithRepo(t)
	base := inst.BaseURL()

	// Allow private fetch to local mock airport.
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound: netutil.OutboundPolicy{AllowPrivate: true},
	})

	closeWK := registerLiveTestWorker(t, base, "wk-jp-live", "Tokyo-Live", "JP", "jp-live.example.com")
	defer closeWK()

	// Add tags to online worker + create offline dial worker so SkipOfflineWorkers is exercised.
	code, _ := doAdminJSON(t, base, http.MethodPut, "/api/agent/workers/wk-jp-live", map[string]any{
		"tags": []string{"JP", "Premium"},
	})
	if code != http.StatusOK {
		t.Fatalf("update worker tags failed: %d", code)
	}
	code, dialRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/workers", map[string]any{
		"id":           "wk-jp-offline",
		"name":         "Tokyo-Offline",
		"region":       "JP",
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

	// Create self-hosted agent user with explicit scope + quota + expiry.
	memberExpMs := time.Now().Add(72 * time.Hour).Truncate(time.Second).UnixMilli()
	memberTotalBytes := int64(5 * 1024 * 1024 * 1024)
	memberUUID := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	code, agentUserRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":      "member-vip@example.com",
		"uuid":       memberUUID,
		"enable":     true,
		"totalGB":    memberTotalBytes,
		"expiryTime": memberExpMs,
		"scope": map[string]any{
			"enabled":            true,
			"mode":               "selector",
			"workerTags":         []string{"JP", "Premium"},
			"tagMatchMode":       "all",
			"skipOfflineWorkers": true,
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, agentUserRes)
	}
	agentUserID := agentUserRes["user"].(map[string]any)["id"].(string)

	// Create a Profile combining all 3 finished sources: selfHostedUsers + external airport + manual node.
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":            "Hybrid VIP",
		"enabled":         true,
		"subscriptions":   []string{airportSubID},
		"manualNodes":     []string{manualNodeID},
		"selfHostedUsers": []string{agentUserID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create hybrid profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	// Create Subscription User bound to profID (graceSeconds=120).
	code, suRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":         "VIP Member",
		"kind":         "standard",
		"enabled":      true,
		"token":        "sh_member_vip_tok",
		"graceSeconds": 120,
		"planId":       profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d %+v", code, suRes)
	}
	suObj := suRes["data"].(map[string]any)["user"].(map[string]any)
	subUserID := suObj["id"].(string)
	subToken := suObj["token"].(string)

	// 1. SubUser pull #1: merges self-hosted user's finished online nodes + airport + manual; skips offline worker!
	memResp1, memBody1 := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp1.StatusCode != http.StatusOK {
		t.Fatalf("sub #1 expected 200, got %d", memResp1.StatusCode)
	}
	if !strings.Contains(memBody1, memberUUID+"@jp-live.example.com:24443") ||
		!strings.Contains(memBody1, "airport.example.com:443") ||
		!strings.Contains(memBody1, "sg-manual.example.com:443") {
		t.Fatalf("sub #1 missing expected merged nodes:\n%s", memBody1)
	}
	if strings.Contains(memBody1, "jp-offline.example.com") {
		t.Fatalf("sub #1 should skip offline worker:\n%s", memBody1)
	}
	memUI := memResp1.Header.Get("Subscription-Userinfo")
	wantMergedTotal := fmt.Sprintf("total=%d", memberTotalBytes+999999999999)
	if !strings.Contains(memUI, wantMergedTotal) {
		t.Fatalf("expected merged Subscription-Userinfo total %q, got %q", wantMergedTotal, memUI)
	}

	// 2. SubUser pull #2 within graceSeconds=120 while active -> hits share_grace cache.
	memResp2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp2.Header.Get("X-MiHub-Share-Grace") != "HIT" {
		t.Fatalf("expected active pull #2 to hit share_grace cache, got header=%q", memResp2.Header.Get("X-MiHub-Share-Grace"))
	}

	// 3. Disable SubUser -> pull #3 MUST immediately bypass share_grace cache and block entire subscription (including airport).
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+subUserID, map[string]any{"enabled": false})
	if code != http.StatusOK {
		t.Fatalf("disable sub-user failed: %d", code)
	}
	memResp3, memBody3 := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken+"?target=nodes", "198.51.100.20", "v2rayN/7.0", "", nil)
	if memResp3.Header.Get("X-MiHub-Share-Grace") == "HIT" {
		t.Fatalf("disabled sub-user MUST bypass share_grace cache!")
	}
	if strings.Contains(memBody3, "jp-live.example.com") || strings.Contains(memBody3, "airport.example.com") || strings.Contains(memBody3, "sg-manual.example.com") {
		t.Fatalf("disabled sub-user must be blocked from entire subscription, got:\n%s", memBody3)
	}
	if !strings.Contains(memBody3, "127.0.0.1:443") {
		t.Fatalf("disabled sub-user expected notice node, got:\n%s", memBody3)
	}

	// 4. Re-enable SubUser and verify Browser Portal mode works cleanly.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+subUserID, map[string]any{"enabled": true})
	if code != http.StatusOK {
		t.Fatalf("re-enable sub-user failed: %d", code)
	}
	portalResp, portalHTML := doShareHTTP(t, http.MethodGet, base+"/sub/"+subToken, "198.51.100.21", "Mozilla/5.0", "", map[string]string{
		"Accept": "text/html",
	})
	if portalResp.StatusCode != http.StatusOK || !strings.Contains(portalHTML, "__MIHUB_PORTAL_DATA__") {
		t.Fatalf("expected portal HTML 200 with __MIHUB_PORTAL_DATA__, got status=%d", portalResp.StatusCode)
	}
}

func TestMode2SubProfileInheritancePreviewScopeAndSimulateAPIs(t *testing.T) {
	inst, _ := startTestMasterWithRepo(t)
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

	memberUUID := "dddddddd-dddd-dddd-dddd-dddddddddddd"
	code, agentRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users", map[string]any{
		"email":  "nested-owner@example.com",
		"uuid":   memberUUID,
		"enable": true,
		"scope": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create agent user failed: %d %+v", code, agentRes)
	}
	agentUserID := agentRes["user"].(map[string]any)["id"].(string)

	// Child profile references selfHostedUsers; Parent profile nests Child profile.
	code, childRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":            "Child SelfHosted",
		"enabled":         true,
		"selfHostedUsers": []string{agentUserID},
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

	code, suRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":    "Nested Outlet",
		"enabled": true,
		"token":   "sh_parent_nested",
		"planId":  parentID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub-user failed: %d %+v", code, suRes)
	}
	suObj := suRes["data"].(map[string]any)["user"].(map[string]any)
	subUserID := suObj["id"].(string)
	parentToken := suObj["token"].(string)

	// 1. Nested subProfile renders child's selfHostedUsers nodes.
	resp, body := doShareHTTP(t, http.MethodGet, base+"/sub/"+parentToken+"?target=nodes", "198.51.100.30", "v2rayN/7.0", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, memberUUID+"@sg-child.example.com:25443") {
		t.Fatalf("expected nested subProfile to render agent user UUID %s, got status=%d body:\n%s", memberUUID, resp.StatusCode, body)
	}

	// 2. POST /api/agent/users/preview-scope
	code, prevRes := doAdminJSON(t, base, http.MethodPost, "/api/agent/users/preview-scope", map[string]any{
		"enabled": true,
		"mode":    "all",
	})
	if code != http.StatusOK {
		t.Fatalf("preview-scope failed: %d %+v", code, prevRes)
	}
	summary := prevRes["preview"].(map[string]any)["summary"].(map[string]any)
	if summary["onlineWorkers"] != float64(1) || summary["activeInbounds"] != float64(1) {
		t.Fatalf("unexpected preview summary: %+v", summary)
	}

	// 3. POST /api/tools/subscription-simulate with userId (SubUser) and with planId only.
	code, simMemRes := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"userId": subUserID,
		"target": "nodes",
	})
	if code != http.StatusOK {
		t.Fatalf("simulate with userId failed: %d %+v", code, simMemRes)
	}
	if !strings.Contains(simMemRes["preview"].(string), memberUUID) {
		t.Fatalf("simulate with userId should contain agent user UUID, got %+v", simMemRes["preview"])
	}
	resolvedID := simMemRes["resolvedIdentity"].(map[string]any)
	if resolvedID["userId"] != subUserID || resolvedID["anonymous"] != false {
		t.Fatalf("unexpected resolvedIdentity: %+v", resolvedID)
	}

	code, simPlanRes := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"planId": parentID,
		"target": "nodes",
	})
	if code != http.StatusOK {
		t.Fatalf("simulate with planId failed: %d %+v", code, simPlanRes)
	}
	if !strings.Contains(simPlanRes["preview"].(string), memberUUID) {
		t.Fatalf("simulate with planId should render finished selfHostedUsers nodes, got %+v", simPlanRes["preview"])
	}
	anonIdentity := simPlanRes["resolvedIdentity"].(map[string]any)
	if anonIdentity["anonymous"] != true {
		t.Fatalf("expected anonymous=true when no userId passed, got %+v", anonIdentity)
	}
}
