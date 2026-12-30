package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestAnalyticsAPIEndpointsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "analytics-e2e.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	analyticsRepo := repo.NewAnalyticsRepo(database)

	master, err := agent.NewMasterServerWithDB(database, "analytics-worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	const desktopToken = "analytics-e2e-token"
	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo: settingsRepo,
		CacheRepo:    cacheRepo,
		AuthMode:     "dual",
		DesktopToken: desktopToken,
	})
	rt := NewRouter(RouterOptions{
		Auth:      authSvc,
		Settings:  settingsRepo,
		Cache:     cacheRepo,
		Data:      dataRepo,
		Master:    master,
		Analytics: analyticsRepo,
	})

	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"8.8.8.8","countryCode":"US","country":"United States","regionName":"California","city":"Mountain View","lat":37.386,"lon":-122.0838,"timezone":"America/Los_Angeles","as":"AS15169 Google LLC","org":"Google LLC","isp":"Google LLC"}]`))
	}))
	defer geoSrv.Close()

	rt.ConfigureTestNetwork(NetworkTestConfig{
		Outbound:      netutil.OutboundPolicy{AllowPrivate: true},
		IPAPIEndpoint: geoSrv.URL,
	})
	fetchCfg := geoip.FetchConfig{AllowPrivate: true}
	rt.probe.geo = geoip.NewClient(geoip.ClientOptions{
		Cache:           cacheRepo,
		BatchProvider:   &geoip.IPAPIBatchProvider{Endpoint: geoSrv.URL, Fetch: fetchCfg},
		SingleFallbacks: []geoip.SingleProvider{},
		CNProviders:     []geoip.CNLocationProvider{},
		Fetch:           fetchCfg,
	})

	srv := httptest.NewServer(rt)
	defer srv.Close()

	h := &accessLogTestHarness{srv: srv, rt: rt, data: dataRepo, analytics: analyticsRepo, desktopToken: desktopToken}

	code, _ := h.doAdminJSON(t, http.MethodPost, "/api/settings", map[string]any{
		"profileToken":             "sub",
		"enableAccessLog":          true,
		"accessLogPersistenceMode": "light",
		"recordBlockedSubAccess":   true,
		"blockCrawlerSubAccess":    true,
		"allowBrowserSubAccess":    true,
		"subPortalMode":            "portal",
	})
	if code != http.StatusOK {
		t.Fatalf("save settings failed: %d", code)
	}

	ctx := context.Background()
	if err := dataRepo.PutProfile(ctx, map[string]any{
		"id":      "prof-an-1",
		"name":    "AnalyticsProf",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	code, _ = h.doAdminJSON(t, http.MethodPost, "/api/members", map[string]any{
		"id":     "usr-an-1",
		"email":  "AnalyticsUser",
		"kind":   "standard",
		"enable": true,
		"token":  "anlink",
		"planId": "prof-an-1",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create analytics user failed: %d", code)
	}

	// 1. Proxy client pull (allowed)
	r1, _ := http.NewRequest(http.MethodGet, srv.URL+"/sub/anlink?target=clash", nil)
	r1.Header.Set("User-Agent", "clash-verge/v1.7.7 (Windows NT 10.0)")
	r1.Header.Set("X-Real-IP", "8.8.8.8")
	resp1, err := http.DefaultClient.Do(r1)
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("proxy pull failed: err=%v status=%v", err, resp1)
	}
	resp1.Body.Close()

	// 2. Portal browser visit with Referer, Accept-Language, and trusted CF headers
	r2, _ := http.NewRequest(http.MethodGet, srv.URL+"/sub/anlink", nil)
	r2.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/126.0.0.0 Safari/537.36")
	r2.Header.Set("Accept", "text/html")
	r2.Header.Set("Referer", "https://t.me/mychannel")
	r2.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	r2.Header.Set("X-Real-IP", "1.1.1.1")
	r2.Header.Set("CF-IPCountry", "JP")
	r2.Header.Set("CF-IPCity", "Tokyo")
	r2.Header.Set("CF-IPLatitude", "35.6762")
	r2.Header.Set("CF-IPLongitude", "139.6503")
	r2.Header.Set("CF-Timezone", "Asia/Tokyo")
	resp2, err := http.DefaultClient.Do(r2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("portal visit failed: err=%v status=%v", err, resp2)
	}
	resp2.Body.Close()

	// 3. Blocked crawler request (global guard -> recorded with profileId="", outcome="blocked")
	r3, _ := http.NewRequest(http.MethodGet, srv.URL+"/sub/anlink", nil)
	r3.Header.Set("User-Agent", "Baiduspider/2.0")
	r3.Header.Set("X-Real-IP", "8.8.8.8")
	resp3, err := http.DefaultClient.Do(r3)
	if err != nil || resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("blocked crawler failed: err=%v status=%v", err, resp3)
	}
	resp3.Body.Close()

	// Wait for async access log tasks + flush analytics batch channel
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rt.FlushAnalytics(ctx)
		c, res := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/summary?range=24h", nil)
		if c == http.StatusOK {
			dataMap, _ := res["data"].(map[string]any)
			ov, _ := dataMap["overview"].(map[string]any)
			if ov != nil && ov["totalVisits"].(float64) >= 3 {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Verify global /api/sub-access/summary (2 allowed for prof-an-1 + 1 global crawler_blocked)
	code, sumRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/summary?range=24h", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/summary failed: %d", code)
	}
	sumData, _ := sumRes["data"].(map[string]any)
	ov, _ := sumData["overview"].(map[string]any)
	if ov["totalVisits"].(float64) != 3 || ov["allowedVisits"].(float64) != 2 || ov["blockedVisits"].(float64) != 1 {
		t.Fatalf("unexpected overview metrics: %+v", ov)
	}

	// Verify profile-scoped /api/sub-access/summary?profileId=prof-an-1
	code, profSumRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/summary?profileId=prof-an-1&range=24h", nil)
	if code != http.StatusOK {
		t.Fatalf("GET profile summary failed: %d", code)
	}
	profOv := profSumRes["data"].(map[string]any)["overview"].(map[string]any)
	if profOv["totalVisits"].(float64) != 2 || profOv["allowedVisits"].(float64) != 2 {
		t.Fatalf("unexpected profile overview metrics: %+v", profOv)
	}

	// Verify /api/sub-access/geo contains both US (from ip-api) and JP (from CF headers)
	code, geoRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/geo?profileId=prof-an-1&range=24h", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/geo failed: %d", code)
	}
	geoRaw, _ := json.Marshal(geoRes["data"])
	if !bytes.Contains(geoRaw, []byte(`"US"`)) || !bytes.Contains(geoRaw, []byte(`"JP"`)) || !bytes.Contains(geoRaw, []byte(`"Tokyo"`)) {
		t.Fatalf("expected US, JP, Tokyo in geo response, got %s", string(geoRaw))
	}

	// Verify /api/sub-access/records?clientKind=browser returns portal Chrome event with referer & language
	code, recRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?profileId=prof-an-1&clientKind=browser", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records failed: %d", code)
	}
	recPage, _ := recRes["data"].(map[string]any)
	recList, _ := recPage["items"].([]any)
	if len(recList) != 1 {
		t.Fatalf("expected 1 browser event, got %d (%+v)", len(recList), recList)
	}
	ev := recList[0].(map[string]any)
	if ev["browser"] != "Chrome" || ev["refererHost"] != "t.me" || ev["language"] != "zh-CN" || ev["timezone"] != "Asia/Tokyo" {
		t.Fatalf("unexpected portal browser analytics event: %+v", ev)
	}

	// Verify /api/sub-access/records search, rejectReason, outcome, and pagination
	code, evSearchRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?q=clash&page=1&pageSize=1", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records?q=clash failed: %d", code)
	}
	evPage, _ := evSearchRes["data"].(map[string]any)
	evItems, _ := evPage["items"].([]any)
	if len(evItems) != 1 || evPage["total"].(float64) != 1 {
		t.Fatalf("expected 1 paged clash event, got %+v", evPage)
	}

	code, evBlkRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/records?outcome=blocked&rejectReason=crawler_blocked", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records?outcome=blocked failed: %d", code)
	}
	evBlkPage, _ := evBlkRes["data"].(map[string]any)
	evBlkItems, _ := evBlkPage["items"].([]any)
	if len(evBlkItems) != 1 {
		t.Fatalf("expected 1 blocked crawler event, got %+v", evBlkPage)
	}

	// Verify DELETE /api/sub-access?profileId=prof-an-1 clears data, and userId scoping works too
	code, _ = h.doAdminJSON(t, http.MethodDelete, "/api/sub-access?profileId=prof-an-1", nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE /api/sub-access failed: %d", code)
	}
	code, emptyRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/summary?profileId=prof-an-1&range=24h", nil)
	if code != http.StatusOK {
		t.Fatalf("GET summary after clear failed: %d", code)
	}
	emptyOv := emptyRes["data"].(map[string]any)["overview"].(map[string]any)
	if emptyOv["totalVisits"].(float64) != 0 {
		t.Fatalf("expected 0 visits after clear, got %+v", emptyOv)
	}
	code, _ = h.doAdminJSON(t, http.MethodDelete, "/api/sub-access?userId=usr-an-1", nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE /api/sub-access?userId failed: %d", code)
	}
	code, userEmptyRes := h.doAdminJSON(t, http.MethodGet, "/api/sub-access/summary?userId=usr-an-1&range=24h", nil)
	if code != http.StatusOK {
		t.Fatalf("GET user summary after clear failed: %d", code)
	}
	userEmptyOv := userEmptyRes["data"].(map[string]any)["overview"].(map[string]any)
	if userEmptyOv["totalVisits"].(float64) != 0 {
		t.Fatalf("expected 0 user visits after clear, got %+v", userEmptyOv)
	}
}
