package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

type accessLogTestHarness struct {
	srv          *httptest.Server
	rt           *Router
	data         *repo.DataRepo
	analytics    *repo.AnalyticsRepo
	desktopToken string
}

func newAccessLogTestHarness(t *testing.T) *accessLogTestHarness {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "access-log-test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close()
	})

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	guestbookRepo := repo.NewGuestbookRepo(database)
	analyticsRepo := repo.NewAnalyticsRepo(database)
	errorReportRepo := repo.NewErrorReportRepo(database)

	master, err := agent.NewMasterServerWithDB(database, "access-log-worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	const desktopToken = "access-log-test-desktop-token"
	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo: settingsRepo,
		CacheRepo:    cacheRepo,
		AuthMode:     "dual",
		DesktopToken: desktopToken,
	})

	rt := NewRouter(RouterOptions{
		Auth:         authSvc,
		Settings:     settingsRepo,
		Cache:        cacheRepo,
		Data:         dataRepo,
		Master:       master,
		Guestbook:    guestbookRepo,
		Analytics:    analyticsRepo,
		ErrorReports: errorReportRepo,
	})

	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	return &accessLogTestHarness{
		srv:          srv,
		rt:           rt,
		data:         dataRepo,
		analytics:    analyticsRepo,
		desktopToken: desktopToken,
	}
}

func (h *accessLogTestHarness) doAdminJSON(t *testing.T, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	var bodyReader io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, bodyReader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+h.desktopToken)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := make(map[string]any)
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (h *accessLogTestHarness) pollEventsUntil(t *testing.T, query string, pred func(items []map[string]any, total int) bool) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var latest []map[string]any
	var latestTotal int
	for time.Now().Before(deadline) {
		code, res := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records"+query, nil)
		if code == http.StatusOK && res["success"] == true {
			pageMap, _ := res["data"].(map[string]any)
			rawList, _ := pageMap["items"].([]any)
			if tot, ok := pageMap["total"].(float64); ok {
				latestTotal = int(tot)
			} else {
				latestTotal = len(rawList)
			}
			latest = make([]map[string]any, 0, len(rawList))
			for _, item := range rawList {
				if m, ok := item.(map[string]any); ok {
					latest = append(latest, m)
				}
			}
			if pred(latest, latestTotal) {
				return latest
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for /api/sub-access/records%s condition; total=%d last=%+v", query, latestTotal, latest)
	return nil
}

func TestAccessLogRetentionSettingsValidationAndPrune(t *testing.T) {
	h := newAccessLogTestHarness(t)

	// Invalid retention days rejected with 400
	code, _ := h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"accessLogRetentionDays": 400,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for accessLogRetentionDays > 365, got %d", code)
	}

	// Deprecated accessLogMaxEntries and accessLogPersistenceMode are gracefully ignored
	code, res := h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"enableAccessLog":          true,
		"accessLogPersistenceMode": "light",
		"accessLogMaxEntries":      10,
		"accessLogRetentionDays":   14,
	})
	if code != http.StatusOK || res["success"] != true {
		t.Fatalf("save valid retention settings (with deprecated keys) failed: %d %+v", code, res)
	}

	// Seed 240 recent + 10 old (10 days ago) entries via analytics repo and verify /api/logs returns all 250 (> legacy 200 cap)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	oldTs := now - int64(10*24*time.Hour/time.Millisecond)
	seedEvents := make([]repo.AnalyticsEvent, 0, 250)
	for i := 0; i < 10; i++ {
		seedEvents = append(seedEvents, repo.AnalyticsEvent{
			ID:          fmt.Sprintf("old_log_%d", i),
			TsMs:        oldTs + int64(i),
			ProfileID:   "prof-ret",
			ProfileName: "RetentionTest",
			AccessType:  "profile",
			Outcome:     "allowed",
			HTTPStatus:  200,
			ClientIP:    "1.1.1.1",
			ClientKind:  "proxy",
			ClientName:  "Clash",
		})
	}
	for i := 0; i < 240; i++ {
		seedEvents = append(seedEvents, repo.AnalyticsEvent{
			ID:          fmt.Sprintf("ret_log_%d", i),
			TsMs:        now - int64(240-i),
			ProfileID:   "prof-ret",
			ProfileName: "RetentionTest",
			AccessType:  "profile",
			Outcome:     "allowed",
			HTTPStatus:  200,
			ClientIP:    "1.1.1.1",
			ClientKind:  "proxy",
			ClientName:  "Clash",
		})
	}
	if err := h.analytics.InsertBatch(ctx, seedEvents); err != nil {
		t.Fatalf("seed analytics events: %v", err)
	}

	code, logsRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?range=all&pageSize=25", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records?range=all&pageSize=25 failed: %d", code)
	}
	pageMap, _ := logsRes["data"].(map[string]any)
	list, _ := pageMap["items"].([]any)
	if total, _ := pageMap["total"].(float64); int(total) != 250 {
		t.Fatalf("expected 250 total events without 200 cap, got %v", pageMap["total"])
	}
	if len(list) != 25 {
		t.Fatalf("expected 25 items with pageSize=25, got %d", len(list))
	}

	// Shrink accessLogRetentionDays to 7 and verify async prune trims 10-day-old entries
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"accessLogRetentionDays": 7,
	})
	if code != http.StatusOK {
		t.Fatalf("shrink accessLogRetentionDays failed: %d", code)
	}
	h.pollEventsUntil(t, "?range=all&pageSize=10", func(_ []map[string]any, total int) bool {
		return total == 240
	})
}

func TestBlockedSubscriptionRequestsRecordedWithoutExternalGeoIPCalls(t *testing.T) {
	h := newAccessLogTestHarness(t)

	var geoCalls atomic.Int32
	var blockedIPQueried atomic.Int32
	blockedTestIPs := map[string]bool{
		"8.8.8.8": true,
		"8.8.4.4": true,
		"1.1.1.1": true,
		"1.1.1.2": true,
		"1.1.1.3": true,
	}
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geoCalls.Add(1)
		rawBody, _ := io.ReadAll(r.Body)
		bodyStr := string(rawBody) + " " + r.URL.Path
		for bip := range blockedTestIPs {
			if bytes.Contains([]byte(bodyStr), []byte(bip)) {
				blockedIPQueried.Add(1)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"9.9.9.9","countryCode":"US","country":"United States","regionName":"CA","city":"Berkeley","as":"AS1","org":"Org","isp":"ISP"}]`))
	}))
	defer geoSrv.Close()

	h.rt.ConfigureTestNetwork(NetworkTestConfig{
		Outbound:      netutil.OutboundPolicy{AllowPrivate: true},
		IPAPIEndpoint: geoSrv.URL,
	})
	fetchCfg := geoip.FetchConfig{AllowPrivate: true}
	h.rt.probe.geo = geoip.NewClient(geoip.ClientOptions{
		Cache:           h.rt.cache,
		BatchProvider:   &geoip.IPAPIBatchProvider{Endpoint: geoSrv.URL, Fetch: fetchCfg},
		SingleFallbacks: []geoip.SingleProvider{&geoip.IPInfoProvider{BaseURL: geoSrv.URL, Fetch: fetchCfg}},
		CNProviders:     []geoip.CNLocationProvider{&geoip.PconlineProvider{Endpoint: geoSrv.URL, Fetch: fetchCfg}},
		Fetch:           fetchCfg,
	})

	// Configure settings with access log + blocked recording enabled
	code, _ := h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"profileToken":             "sub",
		"enableAccessLog":          true,
		"accessLogPersistenceMode": "full",
		"recordBlockedSubAccess":   true,
		"blockCrawlerSubAccess":    true,
		"allowBrowserSubAccess":    false,
		"subFetchMinInterval":      10,
		"subFetchLimitMode":        "strict",
	})
	if code != http.StatusOK {
		t.Fatalf("configure settings failed: %d", code)
	}

	ctx := context.Background()
	if err := h.data.PutProfile(ctx, map[string]any{
		"id":      "prof-active",
		"name":    "ActiveProf",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile active: %v", err)
	}
	pastMs := time.Now().Add(-1 * time.Hour).UnixMilli()
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/members", map[string]any{
		"id":               "usr-active",
		"email":            "ActiveUser",
		"kind":             "standard",
		"enable":           true,
		"token":            "activelink",
		"fetchMinInterval": 10,
		"fetchLimitMode":   "strict",
		"planId":           "prof-active",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create active user failed: %d", code)
	}
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/members", map[string]any{
		"id":         "usr-disabled",
		"email":      "DisabledUser",
		"kind":       "standard",
		"enable":     false,
		"token":      "disabledlink",
		"failAction": "disguise",
		"planId":     "prof-active",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create disabled user failed: %d", code)
	}
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/members", map[string]any{
		"id":         "usr-expired",
		"email":      "ExpiredShare",
		"kind":       "temporary",
		"enable":     true,
		"token":      "expiredsharetok",
		"failAction": "disguise",
		"expiresAt":  pastMs,
		"planId":     "prof-active",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create expired user failed: %d", code)
	}

	sendSubReq := func(path, ua, ip, cfCountry string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if ip != "" {
			req.Header.Set("X-Real-IP", ip)
		}
		if cfCountry != "" {
			req.Header.Set("CF-IPCountry", cfCountry)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// 1. Crawler blocked (Baiduspider + CF-IPCountry header -> populates geoInfo without HTTP GeoIP call)
	if st := sendSubReq("/sub/activelink", "Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)", "8.8.8.8", "US"); st != http.StatusNotFound {
		t.Fatalf("expected 404 for crawler_blocked, got %d", st)
	}
	// 2. Browser blocked
	if st := sendSubReq("/sub/activelink", "Mozilla/5.0 (Windows NT 10.0) Chrome/120.0.0.0 Safari/537.36", "8.8.4.4", ""); st != http.StatusNotFound {
		t.Fatalf("expected 404 for browser_blocked, got %d", st)
	}
	// 3. Profile disabled
	if st := sendSubReq("/sub/disabledlink", "ClashMeta/1.18.0", "1.1.1.1", ""); st != http.StatusNotFound {
		t.Fatalf("expected 404 for profile_disabled, got %d", st)
	}
	// 4. Profile not found
	if st := sendSubReq("/sub/nonexistent-secret-slug", "ClashMeta/1.18.0", "1.1.1.2", ""); st != http.StatusNotFound {
		t.Fatalf("expected 404 for profile_not_found, got %d", st)
	}
	// 5. Expired share
	if st := sendSubReq("/sub/expiredsharetok", "ClashMeta/1.18.0", "1.1.1.3", ""); st != http.StatusNotFound {
		t.Fatalf("expected 404 for share_denied:expired, got %d", st)
	}
	// 6. Strict rate limit: first request passes (200), second request returns 429
	if st := sendSubReq("/sub/activelink?target=clash", "ClashMeta/1.18.0", "9.9.9.9", ""); st != http.StatusOK {
		t.Fatalf("expected 200 on first active request, got %d", st)
	}
	if st := sendSubReq("/sub/activelink?target=clash", "ClashMeta/1.18.0", "9.9.9.9", ""); st != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on second strict rate-limited request, got %d", st)
	}

	blockedLogs := h.pollEventsUntil(t, "?range=all&outcome=blocked", func(items []map[string]any, _ int) bool {
		return len(items) >= 6
	})

	seenReasons := make(map[string]map[string]any)
	for _, item := range blockedLogs {
		if item["outcome"] != "blocked" {
			t.Fatalf("expected outcome=blocked from ?outcome=blocked filter, got %+v", item)
		}
		reason, _ := item["rejectReason"].(string)
		seenReasons[reason] = item
	}

	expectedReasons := []string{
		"crawler_blocked",
		"browser_blocked",
		"share_denied:disabled",
		"user_not_found",
		"share_denied:expired",
		"rate_limited",
	}
	for _, want := range expectedReasons {
		if _, ok := seenReasons[want]; !ok {
			t.Fatalf("missing blocked log for reason %q; seen=%+v", want, seenReasons)
		}
	}

	// Verify crawler_blocked captured CF-IPCountry without hitting external GeoIP
	if seenReasons["crawler_blocked"]["countryCode"] != "US" {
		t.Fatalf("expected CF-IPCountry=US on crawler_blocked event, got %+v", seenReasons["crawler_blocked"])
	}
	// Verify user_not_found did NOT leak the raw guessed slug into profileName
	if pn, _ := seenReasons["user_not_found"]["profileName"].(string); pn != "" {
		t.Fatalf("expected empty profileName on user_not_found, got %q", pn)
	}

	// Verify the 6 blocked requests never invoked external GeoIP (0 blocked IPs queried, at most 1 call from allowed req)
	if blockedIPQueried.Load() != 0 {
		t.Fatalf("expected 0 blocked IPs queried against external GeoIP, got %d", blockedIPQueried.Load())
	}
	if calls := geoCalls.Load(); calls > 1 {
		t.Fatalf("expected at most 1 external GeoIP call from allowed req, got %d", calls)
	}

	// 7. Verify repeated identical blocked request within cooldown is throttled (no duplicate log)
	prevCount := len(blockedLogs)
	_ = sendSubReq("/sub/disabledlink", "ClashMeta/1.18.0", "1.1.1.1", "")
	time.Sleep(150 * time.Millisecond)
	code, afterRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?range=all&outcome=blocked", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records?outcome=blocked failed: %d", code)
	}
	afterPage, _ := afterRes["data"].(map[string]any)
	afterList, _ := afterPage["items"].([]any)
	if len(afterList) != prevCount {
		t.Fatalf("expected duplicate blocked event to be throttled (%d), got %d", prevCount, len(afterList))
	}

	// 8. Verify recordBlockedSubAccess=false suppresses new blocked logs
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"recordBlockedSubAccess": false,
	})
	if code != http.StatusOK {
		t.Fatalf("disable recordBlockedSubAccess failed: %d", code)
	}
	_ = sendSubReq("/sub/another-missing-path", "ClashMeta/1.18.0", "2.2.2.2", "")
	time.Sleep(150 * time.Millisecond)
	code, finalRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?range=all&outcome=blocked", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records?outcome=blocked failed: %d", code)
	}
	finalPage, _ := finalRes["data"].(map[string]any)
	finalList, _ := finalPage["items"].([]any)
	rawFinal, _ := json.Marshal(finalList)
	if len(finalList) != prevCount {
		t.Fatalf("expected no new blocked events when recordBlockedSubAccess=false, got %s", string(rawFinal))
	}
}
