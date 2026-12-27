package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func newTestAuthService(t *testing.T, opts auth.ServiceOptions) (*auth.Service, *repo.SettingsRepo, *db.DB) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	opts.SettingsRepo = settingsRepo
	opts.CacheRepo = cacheRepo
	return auth.NewService(opts), settingsRepo, database
}

func TestArgon2idAndEnvPasswordFallback(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestAuthService(t, auth.ServiceOptions{
		EnvAdminPassword: ` "env-secret-123" `,
	})

	// Env fallback works with BOM/whitespace/quotes normalization.
	ok, err := svc.VerifyAdminPassword(ctx, "\uFEFFenv-secret-123 ")
	if err != nil || !ok {
		t.Fatalf("expected env fallback match, ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyAdminPassword(ctx, "wrong")
	if err != nil || ok {
		t.Fatalf("expected mismatch, ok=%v err=%v", ok, err)
	}

	// Persisting Argon2id hash overrides env fallback.
	if err := svc.SetAdminPasswordHash(ctx, "new-argon2-pass!"); err != nil {
		t.Fatalf("SetAdminPasswordHash: %v", err)
	}
	ok, err = svc.VerifyAdminPassword(ctx, "new-argon2-pass!")
	if err != nil || !ok {
		t.Fatalf("expected argon2id match, ok=%v err=%v", ok, err)
	}
	ok, err = svc.VerifyAdminPassword(ctx, "env-secret-123")
	if err != nil || ok {
		t.Fatalf("expected old env password rejected once argon2id hash set")
	}

	// Missing both returns ErrAdminPasswordMissing.
	emptySvc, _, _ := newTestAuthService(t, auth.ServiceOptions{})
	if _, err := emptySvc.VerifyAdminPassword(ctx, "anything"); !errors.Is(err, auth.ErrAdminPasswordMissing) {
		t.Fatalf("expected ErrAdminPasswordMissing, got %v", err)
	}
}

func TestCookieSecretPersistenceSessionRenewalAndBearer(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestAuthService(t, auth.ServiceOptions{
		EnvAdminPassword: "pw",
		AuthMode:         "dual",
		DesktopToken:     "desk-secret",
	})

	sec1, err := svc.EnsureCookieSecret(ctx)
	if err != nil || len(sec1) != 64 {
		t.Fatalf("EnsureCookieSecret 1 failed: %q err=%v", sec1, err)
	}
	sec2, err := svc.EnsureCookieSecret(ctx)
	if err != nil || sec2 != sec1 {
		t.Fatalf("expected persisted cookie secret to remain stable: %q != %q", sec1, sec2)
	}

	key, err := svc.SessionSigningKey(ctx)
	if err != nil {
		t.Fatalf("SessionSigningKey: %v", err)
	}

	now := time.Unix(1760000000, 0)
	oldToken, _ := auth.CreateSignedToken(key, strconv.FormatInt(now.Add(-8*24*time.Hour).UnixMilli(), 10))
	reqCookie := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqCookie.AddCookie(&http.Cookie{Name: auth.CookieName, Value: oldToken})
	res := svc.AuthenticateRequestAt(ctx, reqCookie, now)
	if !res.Authenticated || res.Method != "cookie" || !res.ShouldRenew {
		t.Fatalf("expected cookie authenticated with ShouldRenew=true, got %+v", res)
	}

	expiredToken, _ := auth.CreateSignedToken(key, strconv.FormatInt(now.Add(-31*24*time.Hour).UnixMilli(), 10))
	reqExp := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqExp.AddCookie(&http.Cookie{Name: auth.CookieName, Value: expiredToken})
	if resExp := svc.AuthenticateRequestAt(ctx, reqExp, now); resExp.Authenticated {
		t.Fatalf("expected 31-day cookie to be expired")
	}

	reqBearer := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqBearer.RemoteAddr = "127.0.0.1:12345"
	reqBearer.Header.Set("Authorization", "Bearer desk-secret")
	if resB := svc.AuthenticateRequestAt(ctx, reqBearer, now); !resB.Authenticated || resB.Method != "bearer" {
		t.Fatalf("expected bearer auth from loopback in dual mode, got %+v", resB)
	}

	// Non-loopback RemoteAddr must reject DesktopToken bearer even when token matches.
	reqRemoteBearer := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqRemoteBearer.RemoteAddr = "198.51.100.10:12345"
	reqRemoteBearer.Header.Set("Authorization", "Bearer desk-secret")
	if resRB := svc.AuthenticateRequestAt(ctx, reqRemoteBearer, now); resRB.Authenticated {
		t.Fatalf("expected non-loopback bearer auth rejected, got %+v", resRB)
	}

	// Empty RemoteAddr must also reject DesktopToken bearer.
	reqEmptyBearer := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqEmptyBearer.RemoteAddr = ""
	reqEmptyBearer.Header.Set("Authorization", "Bearer desk-secret")
	if resEB := svc.AuthenticateRequestAt(ctx, reqEmptyBearer, now); resEB.Authenticated {
		t.Fatalf("expected empty RemoteAddr bearer auth rejected, got %+v", resEB)
	}

	// Bootstrap nonce: one-time use, 30s TTL, and never accepts long-lived DesktopToken.
	nonce, err := svc.IssueDesktopBootstrapNonceAt(now)
	if err != nil || len(nonce) != 64 {
		t.Fatalf("IssueDesktopBootstrapNonceAt: %q err=%v", nonce, err)
	}
	if svc.ConsumeDesktopBootstrapNonceAt("desk-secret", now) {
		t.Fatalf("expected long-lived desktopToken rejected as bootstrap nonce")
	}
	if !svc.ConsumeDesktopBootstrapNonceAt(nonce, now.Add(29*time.Second)) {
		t.Fatalf("expected fresh bootstrap nonce accepted before 30s expiry")
	}
	if svc.ConsumeDesktopBootstrapNonceAt(nonce, now.Add(29*time.Second)) {
		t.Fatalf("expected bootstrap nonce replay rejected after single consumption")
	}

	expiredNonce, err := svc.IssueDesktopBootstrapNonceAt(now)
	if err != nil {
		t.Fatalf("IssueDesktopBootstrapNonceAt 2: %v", err)
	}
	if svc.ConsumeDesktopBootstrapNonceAt(expiredNonce, now.Add(31*time.Second)) {
		t.Fatalf("expected bootstrap nonce expired after 30s")
	}
}

func TestTotpAndRecoveryCodes(t *testing.T) {
	secret, err := auth.GenerateTotpSecret(20)
	if err != nil || len(secret) != 32 {
		t.Fatalf("GenerateTotpSecret: %q err=%v", secret, err)
	}
	tsMs := int64(1760000010000)
	codeNow, err := auth.GenerateTotpCodeAt(secret, tsMs, 30, 6)
	if err != nil || len(codeNow) != 6 {
		t.Fatalf("GenerateTotpCodeAt: %q err=%v", codeNow, err)
	}
	if !auth.VerifyTotpCodeAt(secret, codeNow, tsMs+30*1000, 1, 30, 6) {
		t.Fatalf("expected +1 step window verification to succeed")
	}
	if auth.VerifyTotpCodeAt(secret, codeNow, tsMs+90*1000, 1, 30, 6) {
		t.Fatalf("expected +3 step verification to fail")
	}

	uri := auth.BuildOtpAuthURI(secret, "MiHub", "admin")
	if !strings.HasPrefix(uri, "otpauth://totp/MiHub:admin?") || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	codes, err := auth.GenerateRecoveryCodes(8)
	if err != nil || len(codes) != 8 {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	hashes := make([]string, len(codes))
	for i, c := range codes {
		hashes[i] = auth.HashRecoveryCode(c)
	}
	matched, rem := auth.VerifyAndConsumeRecoveryCode(hashes, strings.ToLower(strings.ReplaceAll(codes[0], "-", "")))
	if !matched || len(rem) != 7 {
		t.Fatalf("expected recovery code consumed, matched=%v rem=%d", matched, len(rem))
	}
}

func TestTurnstileAndRateLimit(t *testing.T) {
	tsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		tok := r.FormValue("response")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": tok == "valid-token",
		})
	}))
	defer tsServer.Close()

	ctx := context.Background()
	svc, _, _ := newTestAuthService(t, auth.ServiceOptions{
		EnvAdminPassword:   "pw",
		TurnstileVerifyURL: tsServer.URL,
	})

	okRes := svc.VerifyTurnstileToken(ctx, "valid-token", "1.2.3.4", "sec")
	if !okRes.Success {
		t.Fatalf("expected turnstile valid, got %+v", okRes)
	}
	badRes := svc.VerifyTurnstileToken(ctx, "bad-token", "1.2.3.4", "sec")
	if badRes.Success || badRes.Code != "turnstile_invalid" {
		t.Fatalf("expected turnstile_invalid, got %+v", badRes)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "203.0.113.10:1234"
	now := time.Now()
	for i := 0; i < 5; i++ {
		svc.RecordLoginFailure(ctx, req, now)
	}
	locked, retryAfter := svc.CheckLoginRateLimit(ctx, req, now.Add(1*time.Minute))
	if !locked || retryAfter <= 0 {
		t.Fatalf("expected locked after 5 failures, locked=%v retry=%d", locked, retryAfter)
	}
	svc.ClearLoginRateLimit(ctx, req)
	locked, _ = svc.CheckLoginRateLimit(ctx, req, now.Add(1*time.Minute))
	if locked {
		t.Fatalf("expected rate limit cleared")
	}

	// Spoofed CF-Connecting-IP / X-Forwarded-For from untrusted public peer must be ignored.
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	spoofReq.RemoteAddr = "198.51.100.42:54321"
	spoofReq.Header.Set("CF-Connecting-IP", "1.1.1.1")
	spoofReq.Header.Set("X-Real-IP", "2.2.2.2")
	spoofReq.Header.Set("X-Forwarded-For", "3.3.3.3")
	if got := auth.ClientIP(spoofReq); got != "198.51.100.42" {
		t.Fatalf("expected untrusted peer IP 198.51.100.42, got %q", got)
	}

	// Loopback reverse-proxy peer is trusted by default.
	proxyReq := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	proxyReq.RemoteAddr = "127.0.0.1:43210"
	proxyReq.Header.Set("X-Real-IP", "203.0.113.99")
	if got := auth.ClientIP(proxyReq); got != "203.0.113.99" {
		t.Fatalf("expected trusted loopback proxy header IP 203.0.113.99, got %q", got)
	}

	// Spoofed multi-hop X-Forwarded-For must be parsed right-to-left stopping at the first untrusted hop.
	xffReq := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	xffReq.RemoteAddr = "127.0.0.1:43210"
	xffReq.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.5, 172.17.0.2")
	if got := auth.ClientIP(xffReq); got != "203.0.113.5" {
		t.Fatalf("expected rightmost untrusted XFF hop 203.0.113.5, got %q", got)
	}
}

func TestRequestOriginHelpers(t *testing.T) {
	// Untrusted peer cannot spoof X-Forwarded-Host / X-Forwarded-Proto.
	untrusted := httptest.NewRequest(http.MethodGet, "http://panel.local/test", nil)
	untrusted.RemoteAddr = "198.51.100.10:1234"
	untrusted.Host = "panel.local:8080"
	untrusted.Header.Set("X-Forwarded-Host", "evil.example.com")
	untrusted.Header.Set("X-Forwarded-Proto", "https")
	if got := auth.RequestOrigin(untrusted); got != "http://panel.local:8080" {
		t.Fatalf("expected untrusted origin http://panel.local:8080, got %q", got)
	}

	// Trusted loopback proxy honors X-Forwarded-Host / X-Forwarded-Proto.
	trusted := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18080/test", nil)
	trusted.RemoteAddr = "127.0.0.1:55555"
	trusted.Host = "127.0.0.1:18080"
	trusted.Header.Set("X-Forwarded-Host", "sub.example.com, proxy.internal")
	trusted.Header.Set("X-Forwarded-Proto", "https")
	if got := auth.RequestOrigin(trusted); got != "https://sub.example.com" {
		t.Fatalf("expected trusted origin https://sub.example.com, got %q", got)
	}

	// Empty host in HostPort (":8080") is rejected cleanly.
	portOnly := httptest.NewRequest(http.MethodGet, "http://localhost/test", nil)
	portOnly.RemoteAddr = "198.51.100.10:1234"
	portOnly.Host = ":8080"
	if got := auth.RequestOrigin(portOnly); got != "" {
		t.Fatalf("expected empty origin for host ':8080', got %q", got)
	}

	// ResolvePublicOrRequestOrigin prefers configured publicURL.
	if got := auth.ResolvePublicOrRequestOrigin(trusted, "https://public.mihub.test/"); got != "https://public.mihub.test" {
		t.Fatalf("expected publicURL override, got %q", got)
	}
	if got := auth.ResolvePublicOrRequestOrigin(nil, ""); got != "" {
		t.Fatalf("expected empty origin for nil request and empty publicURL, got %q", got)
	}
}

func TestAuthConfigAndSigningKeyCaching(t *testing.T) {
	ctx := context.Background()
	svc, settingsRepo, _ := newTestAuthService(t, auth.ServiceOptions{
		EnvAdminPassword: "initial-password-123",
	})

	key1, err := svc.SessionSigningKey(ctx)
	if err != nil || key1 == "" {
		t.Fatalf("SessionSigningKey 1 failed: %v", err)
	}
	key2, err := svc.SessionSigningKey(ctx)
	if err != nil || key2 != key1 {
		t.Fatalf("expected identical cached SessionSigningKey, got %q != %q", key1, key2)
	}

	// Mutating settings['auth'] directly behind Service is invisible until InvalidateAuthCache(),
	// proving loadStoredAuth & SessionSigningKey hit the in-memory cache.
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyAuth, auth.StoredAuthConfig{
		PasswordHash: "external-hash-change",
		CookieSecret: "external-cookie-secret",
	}); err != nil {
		t.Fatalf("PutJSON external: %v", err)
	}
	keyCached, err := svc.SessionSigningKey(ctx)
	if err != nil || keyCached != key1 {
		t.Fatalf("expected cached signing key before invalidation, got %q vs %q", keyCached, key1)
	}

	svc.InvalidateAuthCache()
	keyAfterInvalidate, err := svc.SessionSigningKey(ctx)
	if err != nil || keyAfterInvalidate == key1 {
		t.Fatalf("expected rotated key after InvalidateAuthCache, got %q (err=%v)", keyAfterInvalidate, err)
	}

	// UpdatePasswordAndRotateCookieSecret must invalidate & refresh signing key automatically.
	if err := svc.UpdatePasswordAndRotateCookieSecret(ctx, "brand-new-pass-456"); err != nil {
		t.Fatalf("UpdatePasswordAndRotateCookieSecret: %v", err)
	}
	keyRotated, err := svc.SessionSigningKey(ctx)
	if err != nil || keyRotated == keyAfterInvalidate {
		t.Fatalf("expected rotated signing key after password update, got %q (err=%v)", keyRotated, err)
	}
}

func TestAtomicAuthUpdatesAndTrustedProxyCache(t *testing.T) {
	svc, settingsRepo, _ := newTestAuthService(t, auth.ServiceOptions{
		AuthMode: "panel",
	})
	ctx := context.Background()

	wt, err := svc.EnsureWorkerToken(ctx)
	if err != nil || wt == "" {
		t.Fatalf("EnsureWorkerToken: %v", err)
	}

	// Simulate an out-of-band update to settings['auth'] (e.g., adding workerToken or cookieSecret)
	// and verify SetAdminPasswordHash + UpdatePasswordAndRotateCookieSecret preserve it atomically.
	if err := svc.SetAdminPasswordHash(ctx, "initial-pass-123"); err != nil {
		t.Fatalf("SetAdminPasswordHash: %v", err)
	}
	if err := svc.UpdatePasswordAndRotateCookieSecret(ctx, "updated-pass-456"); err != nil {
		t.Fatalf("UpdatePasswordAndRotateCookieSecret: %v", err)
	}
	stored, err := svc.GetStoredAuth(ctx)
	if err != nil {
		t.Fatalf("GetStoredAuth: %v", err)
	}
	if stored.WorkerToken != wt {
		t.Fatalf("expected WorkerToken %q to be preserved across atomic password updates, got %q", wt, stored.WorkerToken)
	}

	// EnsureCookieSecret preserves existing secret and generates when absent without clobbering WorkerToken.
	_ = settingsRepo.UpdateMapAtomic(ctx, repo.SettingsKeyAuth, func(cur map[string]any) (bool, error) {
		delete(cur, "cookieSecret")
		return true, nil
	})
	svc.InvalidateAuthCache()
	sec, err := svc.EnsureCookieSecret(ctx)
	if err != nil || sec == "" {
		t.Fatalf("EnsureCookieSecret: %v", err)
	}
	storedAfterSec, _ := svc.GetStoredAuth(ctx)
	if storedAfterSec.WorkerToken != wt || storedAfterSec.CookieSecret != sec {
		t.Fatalf("unexpected stored auth after EnsureCookieSecret: %+v", storedAfterSec)
	}

	// Verify cached trusted proxy CIDR parsing reacts to env changes.
	t.Setenv("MIHUB_TRUSTED_PROXIES", "203.0.113.0/24")
	req1 := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	req1.RemoteAddr = "203.0.113.42:9000"
	if !auth.IsTrustedProxyRequest(req1) {
		t.Fatal("expected 203.0.113.42 to match cached trusted proxy CIDR")
	}
	req2 := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	req2.RemoteAddr = "127.0.0.1:9000"
	if auth.IsTrustedProxyRequest(req2) {
		t.Fatal("expected 127.0.0.1 not to match custom trusted proxy CIDR 203.0.113.0/24")
	}

	t.Setenv("MIHUB_TRUSTED_PROXIES", "none")
	if auth.IsTrustedProxyRequest(req1) {
		t.Fatal("expected MIHUB_TRUSTED_PROXIES=none to reject all proxy peers")
	}
}
