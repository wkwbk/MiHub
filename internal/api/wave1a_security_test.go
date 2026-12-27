package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func loginAndGetCookie(t *testing.T, baseURL, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"password": password})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/login: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			return c
		}
	}
	t.Fatalf("missing %s Set-Cookie on login response", auth.CookieName)
	return nil
}

func doWithCookie(t *testing.T, method, targetURL string, cookie *http.Cookie, payload any) (*http.Response, map[string]any) {
	t.Helper()
	var bodyReader *bytes.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		bodyReader = bytes.NewReader(b)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, targetURL, bodyReader)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		if u, err := url.Parse(targetURL); err == nil {
			req.Header.Set("Origin", u.Scheme+"://"+u.Host)
		}
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestWave1ARevocableAdminSessionsAndMaintenancePruning(t *testing.T) {
	dataDir := t.TempDir()
	instance := startTestApp(t, testAppOpts{
		dataDir:      dataDir,
		withStaticFS: true,
		closeIdle:    true,
		cronSecret:   "cron-wave1a-secret",
	})
	base := instance.BaseURL()

	// 1. Logout must revoke the session server-side so cookie replay returns 401.
	cookieA := loginAndGetCookie(t, base, "test-admin-password")
	resp, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", cookieA, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 before logout, got %d", resp.StatusCode)
	}
	resp, _ = doWithCookie(t, http.MethodPost, base+"/api/logout", cookieA, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", resp.StatusCode)
	}
	resp, _ = doWithCookie(t, http.MethodGet, base+"/api/settings", cookieA, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 replaying logged-out cookie, got %d", resp.StatusCode)
	}

	// 2. Password change revokes all other sessions while keeping the caller's newly issued cookie valid.
	cookieB1 := loginAndGetCookie(t, base, "test-admin-password")
	cookieB2 := loginAndGetCookie(t, base, "test-admin-password")
	resp, _ = doWithCookie(t, http.MethodGet, base+"/api/settings", cookieB2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for session B2 before password change, got %d", resp.StatusCode)
	}

	pwResp, pwOut := doWithCookie(t, http.MethodPost, base+"/api/auth/password", cookieB1, map[string]any{
		"currentPassword": "test-admin-password",
		"newPassword":     "NewStrongPass!2026",
	})
	if pwResp.StatusCode != http.StatusOK || pwOut["success"] != true {
		t.Fatalf("expected 200 on password change, got %d %+v", pwResp.StatusCode, pwOut)
	}
	var cookieB1New *http.Cookie
	for _, c := range pwResp.Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			cookieB1New = c
		}
	}
	if cookieB1New == nil {
		t.Fatalf("expected refreshed Set-Cookie on password change")
	}

	if rOldB1, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", cookieB1, nil); rOldB1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for pre-change cookieB1, got %d", rOldB1.StatusCode)
	}
	if rOldB2, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", cookieB2, nil); rOldB2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked sibling session cookieB2, got %d", rOldB2.StatusCode)
	}
	if rNewB1, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", cookieB1New, nil); rNewB1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for new cookieB1New, got %d", rNewB1.StatusCode)
	}

	// 3. Sliding session renewal rotates token_hash and immediately invalidates the pre-renewal cookie.
	ctx := context.Background()
	agedRaw, err := instance.AuthService().IssueSessionTokenAt(ctx, "127.0.0.1", "wave1a-test", time.Now().Add(-8*24*time.Hour))
	if err != nil {
		t.Fatalf("IssueSessionTokenAt: %v", err)
	}
	agedCookie := &http.Cookie{Name: auth.CookieName, Value: agedRaw}
	renewResp, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", agedCookie, nil)
	if renewResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for 8-day-old session triggering renewal, got %d", renewResp.StatusCode)
	}
	var renewedCookie *http.Cookie
	for _, c := range renewResp.Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			renewedCookie = c
		}
	}
	if renewedCookie == nil || renewedCookie.Value == agedRaw {
		t.Fatalf("expected rotated Set-Cookie on renewal, got %+v", renewResp.Cookies())
	}
	if replayResp, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", agedCookie, nil); replayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when replaying pre-renewal cookie, got %d", replayResp.StatusCode)
	}
	if okResp, _ := doWithCookie(t, http.MethodGet, base+"/api/settings", renewedCookie, nil); okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with rotated renewedCookie, got %d", okResp.StatusCode)
	}

	// 4. Cron maintenance prunes expired rows from auth_sessions.
	inspectDB, err := db.Open(ctx, filepath.Join(dataDir, db.DefaultFilename))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	sessionRepo := repo.NewAuthSessionRepo(inspectDB)
	pastMs := time.Now().Add(-1 * time.Hour).UnixMilli()
	if err := sessionRepo.Create(ctx, repo.AuthSessionRecord{
		ID:         "sess_expired_prune_test",
		TokenHash:  "deadbeef",
		CreatedAt:  pastMs - 10_000,
		LastSeenAt: pastMs - 10_000,
		ExpiresAt:  pastMs,
	}); err != nil {
		_ = inspectDB.Close()
		t.Fatalf("seed expired session: %v", err)
	}
	_ = inspectDB.Close()

	cronResp, cronBody := doReqWithHeaders(t, http.MethodPost, base+"/cron/maintenance?force=1", map[string]string{
		"Authorization": "Bearer cron-wave1a-secret",
	}, nil)
	if cronResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /cron/maintenance?force=1 failed: %d %s", cronResp.StatusCode, string(cronBody))
	}
	var cronOut map[string]any
	if err := json.Unmarshal(cronBody, &cronOut); err != nil {
		t.Fatalf("unmarshal cronOut: %v", err)
	}
	if pruned, _ := cronOut["expiredSessionsPurge"].(float64); pruned < 1 {
		t.Fatalf("expected expiredSessionsPurge >= 1, got %+v", cronOut)
	}

	verifyDB, err := db.Open(ctx, filepath.Join(dataDir, db.DefaultFilename))
	if err != nil {
		t.Fatalf("db.Open verify: %v", err)
	}
	defer verifyDB.Close()
	if _, found, _ := repo.NewAuthSessionRepo(verifyDB).GetByID(ctx, "sess_expired_prune_test"); found {
		t.Fatalf("expected expired session row pruned by maintenance")
	}
}

func TestWave1AExternalAPITokenIdentityExpiryAndAudit(t *testing.T) {
	instance := startBatch3App(t)
	base := instance.BaseURL()

	const (
		validToken     = "ext_valid_tok_wave1a"
		expRFCToken    = "ext_exp_rfc_wave1a"
		expUnixMsToken = "ext_exp_ms_wave1a"
		expUnixSecTok  = "ext_exp_sec_wave1a"
		futureUnixTok  = "ext_fut_unix_wave1a"
	)

	futureUnixMs := time.Now().Add(24 * time.Hour).UnixMilli()
	status, out := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []any{
				map[string]any{
					"id":        "tok_valid_1",
					"name":      "CI Pipeline",
					"token":     validToken,
					"expiresAt": "2099-01-01T00:00:00Z",
				},
				map[string]any{
					"id":        "tok_exp_rfc",
					"name":      "ExpiredRFC",
					"token":     expRFCToken,
					"expiresAt": "2020-01-01T00:00:00Z",
				},
				map[string]any{
					"id":        "tok_exp_ms",
					"name":      "ExpiredUnixMs",
					"token":     expUnixMsToken,
					"expiresAt": int64(1577836800000),
				},
				map[string]any{
					"id":        "tok_exp_sec",
					"name":      "ExpiredUnixSec",
					"token":     expUnixSecTok,
					"expiresAt": int64(1577836800),
				},
				map[string]any{
					"id":        "tok_fut_unix",
					"name":      "FutureUnixMs",
					"token":     futureUnixTok,
					"expiresAt": futureUnixMs,
				},
			},
		},
	})
	if status != http.StatusOK || out["success"] != true {
		t.Fatalf("save externalApi settings failed: %d %+v", status, out)
	}

	// Expired tokens (RFC3339, Unix ms, Unix sec) must all be rejected with 401.
	for _, expiredTok := range []string{expRFCToken, expUnixMsToken, expUnixSecTok} {
		req, _ := http.NewRequest(http.MethodGet, base+"/api/ext/v1/profiles", nil)
		req.Header.Set("Authorization", "Bearer "+expiredTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET with expired token: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for expired external token %q, got %d", expiredTok, resp.StatusCode)
		}
	}

	// Future Unix-ms token must succeed.
	futReq, _ := http.NewRequest(http.MethodGet, base+"/api/ext/v1/profiles", nil)
	futReq.Header.Set("Authorization", "Bearer "+futureUnixTok)
	futResp, err := http.DefaultClient.Do(futReq)
	if err != nil {
		t.Fatalf("GET with future token: %v", err)
	}
	_ = futResp.Body.Close()
	if futResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for future external token, got %d", futResp.StatusCode)
	}

	// Valid token mutation records per-token actor identity and detail in audit logs.
	mutBody, _ := json.Marshal(map[string]any{"name": "ExtCreatedProfile"})
	mutReq, _ := http.NewRequest(http.MethodPost, base+"/api/ext/v1/profiles", bytes.NewReader(mutBody))
	mutReq.Header.Set("Authorization", "Bearer "+validToken)
	mutReq.Header.Set("Content-Type", "application/json")
	mutResp, err := http.DefaultClient.Do(mutReq)
	if err != nil {
		t.Fatalf("POST /api/ext/v1/profiles: %v", err)
	}
	_ = mutResp.Body.Close()
	if mutResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on ext create profile, got %d", mutResp.StatusCode)
	}

	// Audit event bus writes asynchronously; poll briefly until persisted.
	var matchedEntry map[string]any
	for i := 0; i < 40; i++ {
		st, auditRes := doAdminJSON(t, base, http.MethodGet, "/api/system/audit-logs?category=external_api&limit=10", nil)
		if st == http.StatusOK {
			dataObj, _ := auditRes["data"].(map[string]any)
			entries, _ := dataObj["entries"].([]any)
			for _, raw := range entries {
				m, _ := raw.(map[string]any)
				if m["actor"] == "ext_api:tok_valid_1" {
					matchedEntry = m
					break
				}
			}
		}
		if matchedEntry != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if matchedEntry == nil {
		t.Fatalf("expected external_api audit entry with actor ext_api:tok_valid_1")
	}
	if matchedEntry["action"] != "post /api/ext/v1/profiles" || matchedEntry["status"] != "success" {
		t.Fatalf("unexpected external_api audit entry: %+v", matchedEntry)
	}
	detailMap, _ := matchedEntry["detail"].(map[string]any)
	if detailMap["principalId"] != "tok_valid_1" || detailMap["principalName"] != "CI Pipeline" {
		t.Fatalf("expected principalId/principalName in audit detail, got %+v", detailMap)
	}
}
