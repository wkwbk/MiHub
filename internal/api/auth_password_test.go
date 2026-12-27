package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
)

func postJSONWithClient(t *testing.T, client *http.Client, baseURL, path string, payload any) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			t.Fatalf("encode JSON: %v", err)
		}
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+path, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", baseURL)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	out := make(map[string]any)
	_ = json.NewDecoder(resp.Body).Decode(&out)
	_ = resp.Body.Close()
	return resp, out
}

func TestChangePasswordRotatesCookieSecretAndRevokesOtherSessions(t *testing.T) {
	inst := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeCookie,
		AdminPassword: "initial-env-password",
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	})

	base := inst.BaseURL()

	// Unauthenticated request -> 401.
	unauthResp, _ := postJSONWithClient(t, http.DefaultClient, base, "/api/auth/password", map[string]string{
		"currentPassword": "initial-env-password",
		"newPassword":     "updated-pass-123",
	})
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", unauthResp.StatusCode)
	}

	// Sign in as two independent browser sessions A and B.
	jarA, _ := cookiejar.New(nil)
	jarB, _ := cookiejar.New(nil)
	clientA := &http.Client{Jar: jarA}
	clientB := &http.Client{Jar: jarB}

	if resp, _ := postJSONWithClient(t, clientA, base, "/api/login", map[string]string{"password": "initial-env-password"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("login A failed: %d", resp.StatusCode)
	}
	if resp, _ := postJSONWithClient(t, clientB, base, "/api/login", map[string]string{"password": "initial-env-password"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("login B failed: %d", resp.StatusCode)
	}

	// Wrong currentPassword -> 403 (must NOT invalidate valid session A).
	wrongResp, wrongBody := postJSONWithClient(t, clientA, base, "/api/auth/password", map[string]string{
		"currentPassword": "wrong-current-password",
		"newPassword":     "updated-pass-123",
	})
	if wrongResp.StatusCode != http.StatusForbidden || wrongBody["code"] != "INVALID_CURRENT_PASSWORD" {
		t.Fatalf("expected 403 INVALID_CURRENT_PASSWORD, got %d %+v", wrongResp.StatusCode, wrongBody)
	}
	if checkA, _ := clientA.Get(base + "/api/settings"); checkA.StatusCode != http.StatusOK {
		t.Fatalf("expected session A to stay valid after wrong currentPassword, got %d", checkA.StatusCode)
	} else {
		_ = checkA.Body.Close()
	}

	// Too short newPassword -> 400.
	shortResp, _ := postJSONWithClient(t, clientA, base, "/api/auth/password", map[string]string{
		"currentPassword": "initial-env-password",
		"newPassword":     "short7",
	})
	if shortResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on short newPassword, got %d", shortResp.StatusCode)
	}

	// Valid change password -> 200, sets single refreshed auth_session cookie, revokes session B.
	okResp, okBody := postJSONWithClient(t, clientA, base, "/api/auth/password", map[string]string{
		"currentPassword": "initial-env-password",
		"newPassword":     "updated-pass-123",
	})
	if okResp.StatusCode != http.StatusOK || okBody["success"] != true {
		t.Fatalf("change password failed: %d %+v", okResp.StatusCode, okBody)
	}
	if cc := okResp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}
	sessionCookieCount := 0
	for _, c := range okResp.Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			sessionCookieCount++
		}
	}
	if sessionCookieCount != 1 {
		t.Fatalf("expected exactly 1 refreshed %s cookie, got %d (%+v)", auth.CookieName, sessionCookieCount, okResp.Cookies())
	}

	// Browser A continues working with refreshed cookie; Browser B is immediately revoked (401).
	settingsA, _ := clientA.Get(base + "/api/settings")
	settingsA.Body.Close()
	if settingsA.StatusCode != http.StatusOK {
		t.Fatalf("expected Browser A refreshed cookie valid (200), got %d", settingsA.StatusCode)
	}
	settingsB, _ := clientB.Get(base + "/api/settings")
	settingsB.Body.Close()
	if settingsB.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected Browser B old cookie revoked (401), got %d", settingsB.StatusCode)
	}

	// Old password login fails; new password login succeeds.
	jarC, _ := cookiejar.New(nil)
	clientC := &http.Client{Jar: jarC}
	if rOld, _ := postJSONWithClient(t, clientC, base, "/api/login", map[string]string{"password": "initial-env-password"}); rOld.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old env password rejected (401), got %d", rOld.StatusCode)
	}
	if rNew, _ := postJSONWithClient(t, clientC, base, "/api/login", map[string]string{"password": "updated-pass-123"}); rNew.StatusCode != http.StatusOK {
		t.Fatalf("expected new password login to succeed (200), got %d", rNew.StatusCode)
	}

	// Changing password a second time against Argon2id hash revokes clientC as well.
	if r2, _ := postJSONWithClient(t, clientA, base, "/api/auth/password", map[string]string{
		"currentPassword": "updated-pass-123",
		"newPassword":     "third-password-456",
	}); r2.StatusCode != http.StatusOK {
		t.Fatalf("second password change failed: %d", r2.StatusCode)
	}
	checkC, _ := clientC.Get(base + "/api/settings")
	checkC.Body.Close()
	if checkC.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected clientC revoked after second password change (401), got %d", checkC.StatusCode)
	}

	// Factory reset must preserve settings['auth'] so password still works.
	if resetResp, _ := postJSONWithClient(t, clientA, base, "/api/settings/reset", nil); resetResp.StatusCode != http.StatusOK {
		t.Fatalf("factory reset failed: %d", resetResp.StatusCode)
	}
	jarD, _ := cookiejar.New(nil)
	clientD := &http.Client{Jar: jarD}
	if rAfterReset, _ := postJSONWithClient(t, clientD, base, "/api/login", map[string]string{"password": "third-password-456"}); rAfterReset.StatusCode != http.StatusOK {
		t.Fatalf("expected login to succeed after factory reset (200), got %d", rAfterReset.StatusCode)
	}
}

func TestWorkerTokenAutoPersistenceAndAgentConfig(t *testing.T) {
	dataDir := t.TempDir()
	inst1 := app.New(app.Options{
		Mode:          app.AppModeDesktop,
		DataDir:       dataDir,
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		AdminPassword: "pw",
	})
	if err := inst1.Start(context.Background()); err != nil {
		t.Fatalf("inst1.Start: %v", err)
	}
	base1 := inst1.BaseURL()

	code, cfgBody := doAdminJSON(t, base1, http.MethodGet, "/api/agent/config", nil)
	if code != http.StatusOK || cfgBody["success"] != true {
		t.Fatalf("GET /api/agent/config failed: %d %+v", code, cfgBody)
	}
	cfgMap := cfgBody["config"].(map[string]any)
	workerTok1, _ := cfgMap["workerToken"].(string)
	if len(workerTok1) != 64 || cfgMap["hasToken"] != true {
		t.Fatalf("expected 64-char auto-generated workerToken, got %+v", cfgMap)
	}

	// Worker WS registration succeeds with persisted workerToken, fails with non-matching token.
	wsURL1, err := protocol.HTTPToWSURL(base1, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsHC1, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	wsCtx1, wsCancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel1()

	badConn, respBad, badErr := websocket.Dial(wsCtx1, wsURL1, &websocket.DialOptions{
		HTTPClient: wsHC1,
		HTTPHeader: http.Header{"Authorization": {"Bearer dev-master-token"}},
	})
	if badErr == nil {
		badConn.CloseNow()
		t.Fatalf("expected invalid token rejected on worker WS endpoint")
	}
	if respBad == nil || respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected invalid token rejected on worker endpoint (401), got %v (err=%v)", respBad, badErr)
	}

	// Legacy external /api/v1/workers panel route must not be mounted.
	reqLegacy, _ := http.NewRequest(http.MethodGet, base1+"/api/v1/workers", nil)
	reqLegacy.Header.Set("Authorization", "Bearer dev-master-token")
	respLegacy, _ := http.DefaultClient.Do(reqLegacy)
	respLegacy.Body.Close()
	if respLegacy.StatusCode == http.StatusOK {
		t.Fatalf("legacy external /api/v1/workers route should not return 200")
	}

	okConn, _, err := websocket.Dial(wsCtx1, wsURL1, &websocket.DialOptions{
		HTTPClient: wsHC1,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + workerTok1}},
	})
	if err != nil {
		t.Fatalf("expected auto-persisted workerToken accepted for WS dial, got err=%v", err)
	}
	if err := protocol.WriteWSMessage(wsCtx1, okConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID: "wk-1", Name: "JP-1", Region: "JP", PublicHost: "1.2.3.4", OS: "linux", Arch: "amd64", Version: "1.0.0",
	}); err != nil {
		okConn.CloseNow()
		t.Fatalf("WS register write failed: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(wsCtx1, okConn)
	okConn.CloseNow()
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	ctxStop, cancelStop := context.WithTimeout(context.Background(), 5*time.Second)
	_ = inst1.Shutdown(ctxStop)
	cancelStop()

	// Restart MasterApp on same dataDir and verify exact same workerToken is loaded.
	inst2 := app.New(app.Options{
		Mode:          app.AppModeDesktop,
		DataDir:       dataDir,
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		AdminPassword: "pw",
	})
	if err := inst2.Start(context.Background()); err != nil {
		t.Fatalf("inst2.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = inst2.Shutdown(ctx)
	}()

	code2, cfgBody2 := doAdminJSON(t, inst2.BaseURL(), http.MethodGet, "/api/agent/config", nil)
	if code2 != http.StatusOK {
		t.Fatalf("GET /api/agent/config 2 failed: %d", code2)
	}
	workerTok2, _ := cfgBody2["config"].(map[string]any)["workerToken"].(string)
	if workerTok2 != workerTok1 {
		t.Fatalf("expected persisted workerToken across restart (%q != %q)", workerTok2, workerTok1)
	}
}

func TestMissingPasswordStartupHint(t *testing.T) {
	var serverLogs bytes.Buffer
	inst := app.New(app.Options{
		DataDir:    t.TempDir(),
		ListenAddr: "127.0.0.1:0",
		AuthMode:   app.AuthModeCookie,
		Logger:     log.New(&serverLogs, "", 0),
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = inst.Shutdown(ctx)
	cancel()

	if !strings.Contains(serverLogs.String(), `未检测到管理员密码，请先执行 "mihub-master init" 初始化，或设置 ADMIN_PASSWORD 环境变量`) {
		t.Fatalf("expected missing password startup hint in logs, got %q", serverLogs.String())
	}

	// Desktop mode must NOT emit the CLI init warning.
	var desktopLogs bytes.Buffer
	desktopInst := app.New(app.Options{
		Mode:         app.AppModeDesktop,
		DataDir:      t.TempDir(),
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     app.AuthModeDual,
		DesktopToken: "desk-token",
		Logger:       log.New(&desktopLogs, "", 0),
	})
	if err := desktopInst.Start(context.Background()); err != nil {
		t.Fatalf("desktopInst.Start: %v", err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	_ = desktopInst.Shutdown(ctx2)
	cancel2()

	if strings.Contains(desktopLogs.String(), "mihub-master init") {
		t.Fatalf("did not expect CLI init hint in desktop mode logs, got %q", desktopLogs.String())
	}
}
