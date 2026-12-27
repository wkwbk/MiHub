package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestCORSTighteningProdAndWildcardCredentials(t *testing.T) {
	noop := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// 1. Prod mode (allowDevOrigins=false) rejects :5173 loopback origin on preflight and omits ACAO on GET.
	prodHandler := api.CORSMiddlewareWithDev(nil, false, noop)
	req := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:18080/api/data", nil)
	req.Host = "127.0.0.1:18080"
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()
	prodHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for :5173 in prod mode, got %d", rec.Code)
	}

	// 2. Dev mode (allowDevOrigins=true) allows :5173 on loopback host.
	devHandler := api.CORSMiddlewareWithDev(nil, true, noop)
	recDev := httptest.NewRecorder()
	devHandler.ServeHTTP(recDev, req)
	if recDev.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for :5173 in dev mode, got %d", recDev.Code)
	}
	if recDev.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("expected credentials allowed for explicit dev origin")
	}

	// 3. Wildcard CORS_ORIGINS=* must never emit Access-Control-Allow-Credentials: true.
	wildHandler := api.CORSMiddlewareWithDev([]string{"*"}, false, noop)
	wildReq := httptest.NewRequest(http.MethodGet, "https://sub.example.com/api/data", nil)
	wildReq.Host = "sub.example.com"
	wildReq.Header.Set("Origin", "https://evil.example.com")
	recWild := httptest.NewRecorder()
	wildHandler.ServeHTTP(recWild, wildReq)
	if recWild.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected literal '*', got %q", recWild.Header().Get("Access-Control-Allow-Origin"))
	}
	if recWild.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("wildcard CORS must NOT set Access-Control-Allow-Credentials, got %q", recWild.Header().Get("Access-Control-Allow-Credentials"))
	}
}

func TestTwoFactorPreAuthAttemptLimitAndReplay(t *testing.T) {
	inst := app.New(app.Options{
		Mode:          app.AppModeDesktop,
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "desk-tok",
		AdminPassword: "pw-secret",
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	}()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	base := inst.BaseURL()

	// Setup & enable 2FA via admin desktop bearer token
	reqSetup, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/setup", nil)
	reqSetup.Header.Set("Authorization", "Bearer desk-tok")
	respSetup, err := client.Do(reqSetup)
	if err != nil {
		t.Fatalf("2fa setup: %v", err)
	}
	var setupPayload map[string]any
	if err := json.NewDecoder(respSetup.Body).Decode(&setupPayload); err != nil {
		respSetup.Body.Close()
		t.Fatalf("decode 2fa setup: %v", err)
	}
	respSetup.Body.Close()
	secret, _ := setupPayload["secret"].(string)
	if secret == "" {
		t.Fatalf("missing secret in 2fa setup: %+v", setupPayload)
	}

	codeNow, err := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	if err != nil {
		t.Fatalf("GenerateTotpCodeAt: %v", err)
	}
	reqEnable, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/enable", strings.NewReader(`{"code":"`+codeNow+`"}`))
	reqEnable.Header.Set("Authorization", "Bearer desk-tok")
	reqEnable.Header.Set("Content-Type", "application/json")
	respEnable, err := client.Do(reqEnable)
	if err != nil {
		t.Fatalf("2fa enable: %v", err)
	}
	respEnable.Body.Close()
	if respEnable.StatusCode != http.StatusOK {
		t.Fatalf("2fa enable status = %d", respEnable.StatusCode)
	}

	// Step 1: password login produces preAuthToken
	resp1, body1 := postJSONWithClient(t, client, base, "/api/login", map[string]any{"password": "pw-secret"})
	if resp1.StatusCode != http.StatusUnauthorized || body1["code"] != "TOTP_REQUIRED" {
		t.Fatalf("expected TOTP_REQUIRED, got %d %+v", resp1.StatusCode, body1)
	}
	preAuth, _ := body1["preAuthToken"].(string)
	if preAuth == "" {
		t.Fatalf("expected preAuthToken")
	}

	// Step 2: valid TOTP login succeeds, then replaying same TOTP step must fail.
	freshCode, _ := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	respOK, _ := postJSONWithClient(t, client, base, "/api/login", map[string]any{
		"preAuthToken": preAuth,
		"totpCode":     freshCode,
	})
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on first TOTP use, got %d", respOK.StatusCode)
	}

	// Obtain a fresh preAuthToken and try replaying the exact same TOTP code (and 5 wrong attempts)
	_, body2 := postJSONWithClient(t, client, base, "/api/login", map[string]any{"password": "pw-secret"})
	preAuth2, _ := body2["preAuthToken"].(string)
	respReplay, _ := postJSONWithClient(t, client, base, "/api/login", map[string]any{
		"preAuthToken": preAuth2,
		"totpCode":     freshCode,
	})
	if respReplay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected replayed TOTP code rejected, got %d", respReplay.StatusCode)
	}

	// 3 more bad attempts on preAuth2 (attempts 2..4) return TOTP_INVALID; the 5th bad attempt revokes preAuth2.
	for i := 0; i < 3; i++ {
		respTry, bodyTry := postJSONWithClient(t, client, base, "/api/login", map[string]any{
			"preAuthToken": preAuth2,
			"totpCode":     "000000",
		})
		if respTry.StatusCode != http.StatusUnauthorized || bodyTry["code"] != "TOTP_INVALID" {
			t.Fatalf("attempt %d expected 401 TOTP_INVALID, got %d %+v", i+2, respTry.StatusCode, bodyTry)
		}
	}
	respRevoke, bodyRevoke := postJSONWithClient(t, client, base, "/api/login", map[string]any{
		"preAuthToken": preAuth2,
		"totpCode":     "000000",
	})
	if respRevoke.StatusCode != http.StatusUnauthorized || bodyRevoke["code"] != "TOTP_SESSION_EXPIRED" {
		t.Fatalf("5th failure expected preAuthToken revoked (401 TOTP_SESSION_EXPIRED), got %d %+v", respRevoke.StatusCode, bodyRevoke)
	}

	// 6th request from another forwarded IP (trusted loopback peer) must still fail with TOTP_SESSION_EXPIRED.
	req6, err := http.NewRequest(http.MethodPost, base+"/api/login", strings.NewReader(`{"preAuthToken":"`+preAuth2+`","totpCode":"000000"}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req6.Header.Set("Content-Type", "application/json")
	req6.Header.Set("Origin", base)
	req6.Header.Set("X-Forwarded-For", "203.0.113.9")
	resp6, err := client.Do(req6)
	if err != nil {
		t.Fatalf("POST /api/login from forwarded IP: %v", err)
	}
	var body6 map[string]any
	if err := json.NewDecoder(resp6.Body).Decode(&body6); err != nil {
		resp6.Body.Close()
		t.Fatalf("decode 6th attempt: %v", err)
	}
	resp6.Body.Close()
	if resp6.StatusCode != http.StatusUnauthorized || body6["code"] != "TOTP_SESSION_EXPIRED" {
		t.Fatalf("expected revoked preAuthToken rejected across IPs (401 TOTP_SESSION_EXPIRED), got %d %+v", resp6.StatusCode, body6)
	}
}

func TestGithubReleaseAllowlistEnforcement(t *testing.T) {
	inst := startBatch4App(t, "")
	mockTr := &releaseMockTransport{counts: make(map[string]int)}
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true, Transport: mockTr}})
	base := inst.BaseURL()

	// Disallowed private/arbitrary repo -> 403
	respBad, err := http.Get(base + "/api/github/release?repo=evil-org/private-repo")
	if err != nil {
		t.Fatalf("GET disallowed repo: %v", err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed repo, got %d", respBad.StatusCode)
	}
	if mockTr.count("evil-org/private-repo") != 0 {
		t.Fatalf("expected 0 upstream calls for disallowed repo")
	}

	// Traversal -> 400
	respTrav, err := http.Get(base + "/api/github/release?repo=SagerNet/..%2Fsecret")
	if err != nil {
		t.Fatalf("GET traversal repo: %v", err)
	}
	respTrav.Body.Close()
	if respTrav.StatusCode != http.StatusBadRequest && respTrav.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 400/403 for traversal repo, got %d", respTrav.StatusCode)
	}

	// Allowlisted public client repo -> 200
	respOK, err := http.Get(base + "/api/github/release?repo=SagerNet/sing-box")
	if err != nil {
		t.Fatalf("GET allowlisted repo: %v", err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for allowlisted repo, got %d", respOK.StatusCode)
	}
}

func TestSettingsResetPreservesTwoFactorAndLogoutRequiresPost(t *testing.T) {
	inst := app.New(app.Options{
		Mode:          app.AppModeDesktop,
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "desk-tok",
		AdminPassword: "pw-secret",
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		http.DefaultClient.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	}()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	base := inst.BaseURL()

	// 1. Logout rejects GET with 405 + Allow: POST and does not clear cookies.
	reqGetLogout, _ := http.NewRequest(http.MethodGet, base+"/api/logout", nil)
	respGetLogout, err := client.Do(reqGetLogout)
	if err != nil {
		t.Fatalf("GET /api/logout: %v", err)
	}
	respGetLogout.Body.Close()
	if respGetLogout.StatusCode != http.StatusMethodNotAllowed || respGetLogout.Header.Get("Allow") != http.MethodPost {
		t.Fatalf("expected 405 Allow: POST for GET /api/logout, got %d Allow=%q", respGetLogout.StatusCode, respGetLogout.Header.Get("Allow"))
	}
	if len(respGetLogout.Cookies()) != 0 {
		t.Fatalf("expected no Set-Cookie on rejected GET /api/logout, got %+v", respGetLogout.Cookies())
	}

	// POST /api/logout succeeds and clears session cookie.
	reqPostLogout, _ := http.NewRequest(http.MethodPost, base+"/api/logout", nil)
	reqPostLogout.Header.Set("Origin", base)
	respPostLogout, err := client.Do(reqPostLogout)
	if err != nil {
		t.Fatalf("POST /api/logout: %v", err)
	}
	respPostLogout.Body.Close()
	if respPostLogout.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on POST /api/logout, got %d", respPostLogout.StatusCode)
	}

	// 2. Setup and enable 2FA, then call /api/settings/reset -> 2FA must remain enabled.
	reqSetup, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/setup", nil)
	reqSetup.Header.Set("Authorization", "Bearer desk-tok")
	respSetup, err := client.Do(reqSetup)
	if err != nil {
		t.Fatalf("2fa setup: %v", err)
	}
	var setupPayload map[string]any
	_ = json.NewDecoder(respSetup.Body).Decode(&setupPayload)
	respSetup.Body.Close()
	secret, _ := setupPayload["secret"].(string)
	if secret == "" {
		t.Fatalf("missing secret in 2fa setup: %+v", setupPayload)
	}

	codeNow, err := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	if err != nil {
		t.Fatalf("GenerateTotpCodeAt: %v", err)
	}
	reqEnable, _ := http.NewRequest(http.MethodPost, base+"/api/auth/2fa/enable", strings.NewReader(`{"code":"`+codeNow+`"}`))
	reqEnable.Header.Set("Authorization", "Bearer desk-tok")
	reqEnable.Header.Set("Content-Type", "application/json")
	respEnable, err := client.Do(reqEnable)
	if err != nil {
		t.Fatalf("2fa enable: %v", err)
	}
	respEnable.Body.Close()
	if respEnable.StatusCode != http.StatusOK {
		t.Fatalf("2fa enable status = %d", respEnable.StatusCode)
	}

	// Mutate a non-2FA setting so we also verify reset still resets normal settings.
	reqSave, _ := http.NewRequest(http.MethodPost, base+"/api/settings", strings.NewReader(`{"fileName":"CustomTitle"}`))
	reqSave.Header.Set("Authorization", "Bearer desk-tok")
	reqSave.Header.Set("Content-Type", "application/json")
	respSave, err := client.Do(reqSave)
	if err != nil {
		t.Fatalf("save settings: %v", err)
	}
	respSave.Body.Close()
	if respSave.StatusCode != http.StatusOK {
		t.Fatalf("save settings status = %d", respSave.StatusCode)
	}

	reqReset, _ := http.NewRequest(http.MethodPost, base+"/api/settings/reset", nil)
	reqReset.Header.Set("Authorization", "Bearer desk-tok")
	respReset, err := client.Do(reqReset)
	if err != nil {
		t.Fatalf("reset settings: %v", err)
	}
	var resetBody map[string]any
	_ = json.NewDecoder(respReset.Body).Decode(&resetBody)
	respReset.Body.Close()
	if respReset.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/settings/reset, got %d", respReset.StatusCode)
	}
	resetData, _ := resetBody["data"].(map[string]any)
	if resetData["fileName"] != "MiHub" {
		t.Fatalf("expected fileName reset to MiHub, got %v", resetData["fileName"])
	}
	tfMap, _ := resetData["twoFactor"].(map[string]any)
	if enabled, _ := tfMap["enabled"].(bool); !enabled {
		t.Fatalf("expected twoFactor preserved as enabled after reset, got %+v", tfMap)
	}
	if _, leaked := tfMap["secret"]; leaked {
		t.Fatalf("expected twoFactor secret redacted from reset response, got %+v", tfMap)
	}

	// Login with password alone must still demand 2FA!
	respLogin, loginBody := postJSONWithClient(t, client, base, "/api/login", map[string]any{"password": "pw-secret"})
	if respLogin.StatusCode != http.StatusUnauthorized || loginBody["code"] != "TOTP_REQUIRED" {
		t.Fatalf("expected TOTP_REQUIRED after settings reset, got %d %+v", respLogin.StatusCode, loginBody)
	}
}

func TestInternal5xxResponsesSanitizedAndLogged(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "secret-internal-path.db")
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	guestbookRepo := repo.NewGuestbookRepo(database)
	analyticsRepo := repo.NewAnalyticsRepo(database)
	errorReportRepo := repo.NewErrorReportRepo(database)

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo: settingsRepo,
		CacheRepo:    cacheRepo,
		AuthMode:     "dual",
		DesktopToken: "desk-5xx-test",
	})
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)

	rt := api.NewRouter(api.RouterOptions{
		Auth:         authSvc,
		Settings:     settingsRepo,
		Cache:        cacheRepo,
		Data:         dataRepo,
		Guestbook:    guestbookRepo,
		Analytics:    analyticsRepo,
		ErrorReports: errorReportRepo,
		Logger:       logger,
	})

	// Close the DB so all SQL operations fail with internal database/sql errors.
	_ = database.Close()

	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/data", ""},
		{http.MethodPost, "/api/subscriptions", `{"name":"s1","url":"https://example.com/sub"}`},
		{http.MethodGet, "/api/sub-access/records", ""},
		{http.MethodGet, "/api/rule-templates", ""},
		{http.MethodPost, "/api/settings", `{"fileName":"x"}`},
		{http.MethodGet, "/api/auth/2fa/status", ""},
	}

	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, "http://127.0.0.1:18080"+ep.path, strings.NewReader(ep.body))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Authorization", "Bearer desk-5xx-test")
		if ep.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s: expected 500, got %d body=%s", ep.method, ep.path, rec.Code, rec.Body.String())
		}
		respBody := rec.Body.String()
		lower := strings.ToLower(respBody)
		for _, forbidden := range []string{"database is closed", "sql:", "sqlite", "secret-internal-path"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("%s %s: raw internal error %q leaked to client: %s", ep.method, ep.path, forbidden, respBody)
			}
		}
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "database is closed") {
		t.Fatalf("expected server log to capture full underlying error, got:\n%s", logged)
	}
}

func TestExtractBearerCases(t *testing.T) {
	if got := auth.ExtractBearer(nil); got != "" {
		t.Fatalf("expected empty for nil request, got %q", got)
	}
	cases := []struct {
		header string
		want   string
	}{
		{"", ""},
		{"Basic dXNlcjpwYXNz", ""},
		{"Bearer ", ""},
		{"Bearer   ", ""},
		{"Bearer tok-123", "tok-123"},
		{"bearer   tok-lower  ", "tok-lower"},
		{"BeArEr tok-mixed", "tok-mixed"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		if got := auth.ExtractBearer(req); got != tc.want {
			t.Fatalf("Authorization=%q: got %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestCSRFAndTrustedProxyInDockerBridge(t *testing.T) {
	t.Setenv("MIHUB_TRUSTED_PROXIES", "")
	noop := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := api.CSRFMiddlewareWithDev(nil, false, noop)

	// 1. Docker bridge proxy (172.17.0.1) with X-Forwarded-Proto: https -> allowed & secure.
	reqDocker := httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/login", nil)
	reqDocker.RemoteAddr = "172.17.0.1:54321"
	reqDocker.Host = "panel.example.com"
	reqDocker.Header.Set("X-Forwarded-Proto", "https")
	reqDocker.Header.Set("Origin", "https://panel.example.com")
	recDocker := httptest.NewRecorder()
	handler.ServeHTTP(recDocker, reqDocker)
	if recDocker.Code != http.StatusOK {
		t.Fatalf("expected 200 for Docker bridge HTTPS proxy, got %d (%s)", recDocker.Code, recDocker.Body.String())
	}
	if !auth.IsSecureRequest(reqDocker) {
		t.Fatalf("expected IsSecureRequest=true for Docker bridge HTTPS proxy")
	}

	// 2. HTTPS reverse proxy omitting X-Forwarded-Proto still passes same-host HTTPS CSRF check.
	reqNoProto := httptest.NewRequest(http.MethodPatch, "http://panel.example.com/api/settings", nil)
	reqNoProto.RemoteAddr = "203.0.113.10:12345"
	reqNoProto.Host = "panel.example.com"
	reqNoProto.Header.Set("Origin", "https://panel.example.com")
	recNoProto := httptest.NewRecorder()
	handler.ServeHTTP(recNoProto, reqNoProto)
	if recNoProto.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-host HTTPS origin over plain backend, got %d (%s)", recNoProto.Code, recNoProto.Body.String())
	}

	// 3. Cross-site attacker origin must still be rejected with 403.
	reqEvil := httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/settings", nil)
	reqEvil.RemoteAddr = "172.17.0.1:54321"
	reqEvil.Host = "panel.example.com"
	reqEvil.Header.Set("X-Forwarded-Proto", "https")
	reqEvil.Header.Set("Origin", "https://evil.example.com")
	recEvil := httptest.NewRecorder()
	handler.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site origin, got %d", recEvil.Code)
	}

	// 4. Direct public IP must NOT be trusted for X-Forwarded-For spoofing.
	reqPublic := httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/login", nil)
	reqPublic.RemoteAddr = "203.0.113.10:12345"
	reqPublic.Header.Set("X-Forwarded-For", "1.2.3.4")
	reqPublic.Header.Set("X-Forwarded-Proto", "https")
	if auth.IsTrustedProxyRequest(reqPublic) {
		t.Fatalf("expected public IP peer not to be trusted by default")
	}
	if got := auth.ClientIP(reqPublic); got != "203.0.113.10" {
		t.Fatalf("expected direct peer IP 203.0.113.10, got %q", got)
	}
}
