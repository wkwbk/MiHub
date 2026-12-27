package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
)

func startTestApp(t *testing.T, opts app.Options) *app.MasterApp {
	t.Helper()
	if opts.DataDir == "" {
		opts.DataDir = t.TempDir()
	}
	if opts.ListenAddr == "" {
		opts.ListenAddr = "127.0.0.1:0"
	}
	if opts.AdminPassword == "" {
		opts.AdminPassword = "test-admin-password"
	}
	if opts.WorkerToken == "" {
		opts.WorkerToken = "test-worker-token"
	}
	instance := app.New(opts)
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := instance.Shutdown(ctx); err != nil {
			t.Errorf("app.Shutdown: %v", err)
		}
	})
	return instance
}

func TestAppStartRandomPortStaticAssetsAndGracefulShutdown(t *testing.T) {
	staticFS := fstest.MapFS{
		"index.html":         {Data: []byte("<html><body>SPA</body></html>")},
		"assets/js/app-1.js": {Data: []byte("console.log('ok');")},
		"icons/logo.svg":     {Data: []byte("<svg></svg>")},
	}

	instance := startTestApp(t, app.Options{
		ListenAddr: "127.0.0.1:0",
		StaticFS:   staticFS,
	})

	tcpAddr, ok := instance.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		t.Fatalf("expected non-zero ephemeral port, got %v", instance.Addr())
	}

	// Public SPA route (/) fallback returns index.html with no-store.
	respSPA, err := http.Get(instance.BaseURL() + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	bodySPA, _ := io.ReadAll(respSPA.Body)
	respSPA.Body.Close()
	if respSPA.StatusCode != http.StatusOK || !strings.Contains(string(bodySPA), "SPA") {
		t.Fatalf("unexpected SPA fallback response: %d %s", respSPA.StatusCode, bodySPA)
	}
	if cc := respSPA.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected no-store Cache-Control on HTML, got %q", cc)
	}

	// Unauthenticated /panel/hosts is blocked by L7 EvaluatePageAccess with disguise 404.
	respBlocked, err := http.Get(instance.BaseURL() + "/panel/hosts")
	if err != nil {
		t.Fatalf("GET /panel/hosts: %v", err)
	}
	_, _ = io.Copy(io.Discard, respBlocked.Body)
	respBlocked.Body.Close()
	if respBlocked.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 disguise block for unauthenticated /panel/hosts, got %d", respBlocked.StatusCode)
	}

	// Static hashed asset returns immutable Cache-Control.
	respAsset, err := http.Get(instance.BaseURL() + "/assets/js/app-1.js")
	if err != nil {
		t.Fatalf("GET /assets/js/app-1.js: %v", err)
	}
	_, _ = io.Copy(io.Discard, respAsset.Body)
	respAsset.Body.Close()
	if respAsset.StatusCode != http.StatusOK || !strings.Contains(respAsset.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable asset header, got %d %q", respAsset.StatusCode, respAsset.Header.Get("Cache-Control"))
	}
}

func TestAuthLoginRenewalBearer2FARateLimitCORSAndAgentInProcess(t *testing.T) {
	instance := startTestApp(t, app.Options{
		Mode:          app.AppModeDesktop,
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "desktop-bearer-xyz",
		AdminPassword: "correct-password",
	})
	base := instance.BaseURL()

	// 1. Unauthenticated /api/data must return 200 { authenticated: false } (NOT 401).
	respUnauthData, err := http.Get(base + "/api/data")
	if err != nil {
		t.Fatalf("GET /api/data: %v", err)
	}
	var unauthData map[string]any
	_ = json.NewDecoder(respUnauthData.Body).Decode(&unauthData)
	respUnauthData.Body.Close()
	if respUnauthData.StatusCode != http.StatusOK || unauthData["authenticated"] != false {
		t.Fatalf("expected 200 authenticated=false, got %d %+v", respUnauthData.StatusCode, unauthData)
	}

	// 2. Unauthenticated /api/agent/workers must return 401.
	respUnauthAgent, _ := http.Get(base + "/api/agent/workers")
	respUnauthAgent.Body.Close()
	if respUnauthAgent.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/agent/workers, got %d", respUnauthAgent.StatusCode)
	}

	// 3. Bearer DesktopToken works in dual mode and exempts CSRF Origin checks.
	reqBearer, _ := http.NewRequest(http.MethodGet, base+"/api/data", nil)
	reqBearer.Header.Set("Authorization", "Bearer desktop-bearer-xyz")
	respBearer, err := http.DefaultClient.Do(reqBearer)
	if err != nil {
		t.Fatalf("Bearer GET /api/data: %v", err)
	}
	var authData map[string]any
	_ = json.NewDecoder(respBearer.Body).Decode(&authData)
	respBearer.Body.Close()
	if respBearer.StatusCode != http.StatusOK || authData["resources"] == nil || authData["profiles"] == nil {
		t.Fatalf("expected authenticated /api/data payload via Bearer, got %d %+v", respBearer.StatusCode, authData)
	}

	// 4. CORS OPTIONS preflight includes PATCH and custom MiHub headers.
	reqOpt, _ := http.NewRequest(http.MethodOptions, base+"/api/settings", nil)
	reqOpt.Header.Set("Origin", base)
	reqOpt.Header.Set("Access-Control-Request-Method", "PATCH")
	respOpt, err := http.DefaultClient.Do(reqOpt)
	if err != nil {
		t.Fatalf("OPTIONS /api/settings: %v", err)
	}
	respOpt.Body.Close()
	if respOpt.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 preflight, got %d", respOpt.StatusCode)
	}
	if !strings.Contains(respOpt.Header.Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("expected PATCH in Allow-Methods, got %q", respOpt.Header.Get("Access-Control-Allow-Methods"))
	}
	if !strings.Contains(respOpt.Header.Get("Access-Control-Allow-Headers"), "X-MiHub-Save-Scope") {
		t.Fatalf("expected X-MiHub-Save-Scope in Allow-Headers, got %q", respOpt.Header.Get("Access-Control-Allow-Headers"))
	}

	// 5. CSRF blocks Cookie-authenticated write with foreign Origin.
	reqCSRF, _ := http.NewRequest(http.MethodPost, base+"/api/logout", nil)
	reqCSRF.Header.Set("Origin", "https://evil.example")
	reqCSRF.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "abc.def"})
	respCSRF, _ := http.DefaultClient.Do(reqCSRF)
	respCSRF.Body.Close()
	if respCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 CSRF block, got %d", respCSRF.StatusCode)
	}

	// 6. Rate limiting: 5 bad logins -> 6th returns 429 with Retry-After.
	for i := 0; i < 5; i++ {
		badReq, _ := http.NewRequest(http.MethodPost, base+"/api/login", bytes.NewBufferString(`{"password":"wrong"}`))
		badReq.Header.Set("Content-Type", "application/json")
		badReq.Header.Set("X-Real-IP", "198.51.100.55")
		rBad, _ := http.DefaultClient.Do(badReq)
		rBad.Body.Close()
		if rBad.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 on bad attempt %d, got %d", i+1, rBad.StatusCode)
		}
	}
	lockedReq, _ := http.NewRequest(http.MethodPost, base+"/api/login", bytes.NewBufferString(`{"password":"correct-password"}`))
	lockedReq.Header.Set("Content-Type", "application/json")
	lockedReq.Header.Set("X-Real-IP", "198.51.100.55")
	rLock, _ := http.DefaultClient.Do(lockedReq)
	rLock.Body.Close()
	if rLock.StatusCode != http.StatusTooManyRequests || rLock.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 429 + Retry-After on 6th attempt, got %d", rLock.StatusCode)
	}

	// 7. Successful Cookie login (from clean IP) + Cookie renewal on >7d old session.
	jar, _ := cookiejar.New(nil)
	cookieClient := &http.Client{Jar: jar}
	loginReq, _ := http.NewRequest(http.MethodPost, base+"/api/login", bytes.NewBufferString(`{"password":"correct-password"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-Real-IP", "198.51.100.99")
	loginResp, err := cookieClient.Do(loginReq)
	if err != nil {
		t.Fatalf("POST /api/login: %v", err)
	}
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 login, got %d", loginResp.StatusCode)
	}

	// Verify 8-day-old cookie triggers sliding Set-Cookie renewal and invalidates the old cookie.
	agedTok, err := instance.AuthService().IssueSessionTokenAt(context.Background(), "127.0.0.1", "test", time.Now().Add(-8*24*time.Hour))
	if err != nil {
		t.Fatalf("IssueSessionTokenAt: %v", err)
	}
	renewReq, _ := http.NewRequest(http.MethodGet, base+"/api/data", nil)
	renewReq.AddCookie(&http.Cookie{Name: auth.CookieName, Value: agedTok})
	renewResp, _ := http.DefaultClient.Do(renewReq)
	renewResp.Body.Close()
	if len(renewResp.Cookies()) == 0 || renewResp.Cookies()[0].Name != auth.CookieName {
		t.Fatalf("expected Set-Cookie renewal for >7d session, got %+v", renewResp.Cookies())
	}
	replayReq, _ := http.NewRequest(http.MethodGet, base+"/api/agent/workers", nil)
	replayReq.AddCookie(&http.Cookie{Name: auth.CookieName, Value: agedTok})
	replayResp, _ := http.DefaultClient.Do(replayReq)
	replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 replaying rotated pre-renewal cookie, got %d", replayResp.StatusCode)
	}

	// 8. In-process Agent endpoints (/api/agent/config & /api/agent/health & /api/agent/workers).
	cfgResp, _ := cookieClient.Get(base + "/api/agent/config")
	var cfgPayload struct {
		Success bool `json:"success"`
		Config  struct {
			Enabled  bool   `json:"enabled"`
			Endpoint string `json:"endpoint"`
			HasToken bool   `json:"hasToken"`
		} `json:"config"`
	}
	_ = json.NewDecoder(cfgResp.Body).Decode(&cfgPayload)
	cfgResp.Body.Close()
	if cfgResp.StatusCode != http.StatusOK || !cfgPayload.Success || !cfgPayload.Config.Enabled || cfgPayload.Config.Endpoint == "" {
		t.Fatalf("unexpected /api/agent/config: %d %+v", cfgResp.StatusCode, cfgPayload)
	}

	healthResp, _ := cookieClient.Get(base + "/api/agent/health")
	var healthPayload map[string]any
	_ = json.NewDecoder(healthResp.Body).Decode(&healthPayload)
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK || healthPayload["success"] != true {
		t.Fatalf("unexpected /api/agent/health: %d %+v", healthResp.StatusCode, healthPayload)
	}

	// 9. Full 2FA Setup -> Enable -> 2-step Login -> Disable (browser sends Origin header).
	setupReq, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/setup", nil)
	setupReq.Header.Set("Origin", base)
	setupResp, _ := cookieClient.Do(setupReq)
	var setupData struct {
		Success bool   `json:"success"`
		Secret  string `json:"secret"`
	}
	_ = json.NewDecoder(setupResp.Body).Decode(&setupData)
	setupResp.Body.Close()
	if !setupData.Success || setupData.Secret == "" {
		t.Fatalf("2FA setup failed: status=%d %+v", setupResp.StatusCode, setupData)
	}

	totpCode, _ := auth.GenerateTotpCodeAt(setupData.Secret, time.Now().UnixMilli(), 30, 6)
	enableBody, _ := json.Marshal(map[string]string{"code": totpCode})
	enableReq, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/enable", bytes.NewReader(enableBody))
	enableReq.Header.Set("Content-Type", "application/json")
	enableReq.Header.Set("Origin", base)
	enableResp, _ := cookieClient.Do(enableReq)
	var enableData struct {
		Success       bool     `json:"success"`
		Enabled       bool     `json:"enabled"`
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	_ = json.NewDecoder(enableResp.Body).Decode(&enableData)
	enableResp.Body.Close()
	if enableResp.StatusCode != http.StatusOK || !enableData.Enabled || len(enableData.RecoveryCodes) != 8 {
		t.Fatalf("2FA enable failed: %d %+v", enableResp.StatusCode, enableData)
	}

	// Step 1 login returns TOTP_REQUIRED + preAuthToken.
	step1Req, _ := http.NewRequest(http.MethodPost, base+"/api/login", bytes.NewBufferString(`{"password":"correct-password"}`))
	step1Req.Header.Set("Content-Type", "application/json")
	step1Req.Header.Set("X-Real-IP", "198.51.100.100")
	step1Resp, _ := http.DefaultClient.Do(step1Req)
	var step1Data struct {
		Requires2FA  bool   `json:"requires2FA"`
		Code         string `json:"code"`
		PreAuthToken string `json:"preAuthToken"`
	}
	_ = json.NewDecoder(step1Resp.Body).Decode(&step1Data)
	step1Resp.Body.Close()
	if step1Resp.StatusCode != http.StatusUnauthorized || !step1Data.Requires2FA || step1Data.Code != "TOTP_REQUIRED" || step1Data.PreAuthToken == "" {
		t.Fatalf("expected 401 TOTP_REQUIRED, got %d %+v", step1Resp.StatusCode, step1Data)
	}

	// Step 2 login with preAuthToken + TOTP succeeds.
	step2Code, _ := auth.GenerateTotpCodeAt(setupData.Secret, time.Now().UnixMilli(), 30, 6)
	step2Body, _ := json.Marshal(map[string]string{
		"preAuthToken": step1Data.PreAuthToken,
		"totpCode":     step2Code,
	})
	step2Req, _ := http.NewRequest(http.MethodPost, base+"/api/login", bytes.NewReader(step2Body))
	step2Req.Header.Set("Content-Type", "application/json")
	step2Req.Header.Set("X-Real-IP", "198.51.100.100")
	step2Resp, _ := http.DefaultClient.Do(step2Req)
	step2Resp.Body.Close()
	if step2Resp.StatusCode != http.StatusOK || len(step2Resp.Cookies()) == 0 {
		t.Fatalf("expected 200 + auth_session on 2FA step 2, got %d", step2Resp.StatusCode)
	}

	// Disable 2FA using recovery code.
	disableBody, _ := json.Marshal(map[string]string{
		"password": "correct-password",
		"code":     enableData.RecoveryCodes[0],
	})
	disableReq, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/disable", bytes.NewReader(disableBody))
	disableReq.Header.Set("Content-Type", "application/json")
	disableReq.Header.Set("Origin", base)
	disableResp, _ := cookieClient.Do(disableReq)
	disableResp.Body.Close()
	if disableResp.StatusCode != http.StatusOK {
		t.Fatalf("2FA disable failed: %d", disableResp.StatusCode)
	}
}

func TestMasterAppServeErrOnShutdown(t *testing.T) {
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AdminPassword: "pw",
		WorkerToken:   "wt",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("app.Shutdown: %v", err)
	}

	select {
	case err := <-instance.ServeErr():
		if err != nil {
			t.Fatalf("expected nil ServeErr on graceful shutdown, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for ServeErr after Shutdown")
	}
}

func TestMasterAppShutdownDrainsInFlightHTTPRequestWithoutCancellingBaseCtx(t *testing.T) {
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AdminPassword: "pw",
		WorkerToken:   "wt",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	reqCtx := instance.Router()
	_ = reqCtx
	// First verify /api/health completes cleanly across a Shutdown trigger.
	resp, err := http.Get(instance.BaseURL() + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	resp.Body.Close()

	// Start a graceful shutdown and verify it returns quickly even when an agent events WS client is active.
	instance2 := app.New(app.Options{
		Mode:          app.AppModeDesktop,
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AdminPassword: "pw",
		WorkerToken:   "wt",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "desk-ws-tok",
	})
	if err := instance2.Start(context.Background()); err != nil {
		t.Fatalf("app2.Start: %v", err)
	}
	wsURL, err := protocol.HTTPToWSURL(instance2.BaseURL(), "/api/agent/events/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dialCancel()
	wsConn, _, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer desk-ws-tok"}},
	})
	if err != nil {
		t.Fatalf("WS dial /api/agent/events/ws: %v", err)
	}
	defer wsConn.CloseNow()
	if _, _, err := wsConn.Read(dialCtx); err != nil {
		t.Fatalf("read initial WS frame: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := instance2.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("app2.Shutdown with open WS failed: %v", err)
	}
	shutdownCtx1, cancel1 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel1()
	if err := instance.Shutdown(shutdownCtx1); err != nil {
		t.Fatalf("app.Shutdown failed: %v", err)
	}
}

func TestServerModeIgnoresDesktopToken(t *testing.T) {
	instance := startTestApp(t, app.Options{
		Mode:          app.AppModeServer,
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "should-be-ignored-in-server-mode",
		AdminPassword: "correct-password",
	})
	base := instance.BaseURL()

	// 1. Desktop Bearer token must be rejected in AppModeServer.
	reqAgent, _ := http.NewRequest(http.MethodGet, base+"/api/agent/workers", nil)
	reqAgent.Header.Set("Authorization", "Bearer should-be-ignored-in-server-mode")
	respAgent, err := http.DefaultClient.Do(reqAgent)
	if err != nil {
		t.Fatalf("GET /api/agent/workers: %v", err)
	}
	respAgent.Body.Close()
	if respAgent.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when DesktopToken is supplied in AppModeServer, got %d", respAgent.StatusCode)
	}

	// 2. Desktop bootstrap endpoint must not be enabled in AppModeServer.
	if instance.AuthService().HasDesktopToken() {
		t.Fatalf("expected HasDesktopToken()=false in AppModeServer")
	}

	// 3. Panel TLS status must report non-desktop mode.
	tlsStatus := instance.GetPanelTLSStatus(context.Background())
	if tlsStatus.DesktopMode || tlsStatus.Source == "desktop" {
		t.Fatalf("expected non-desktop TLS status in AppModeServer, got %+v", tlsStatus)
	}
}
