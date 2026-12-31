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
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func encodeGBKForTest(t *testing.T, s string) []byte {
	t.Helper()
	b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encode GBK %q: %v", s, err)
	}
	if utf8.Valid(b) {
		t.Fatalf("expected GBK bytes for %q to be non-UTF8", s)
	}
	return b
}

func TestSubscriptionNotificationCNGeoRefinement(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "geo-test.db"))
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

	master, err := agent.NewMasterServerWithDB(database, "geo-worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })

	const desktopToken = "geo-e2e-desktop-token"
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

	var mu sync.Mutex
	var tgTexts []string
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		if txt, ok := body["text"].(string); ok {
			tgTexts = append(tgTexts, txt)
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":99}}`))
	}))
	defer tgSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"116.178.25.238","countryCode":"CN","country":"China","regionName":"Beijing","city":"Jinrongjie","as":"AS4837 CHINA UNICOM China169 Backbone","org":"China United Network Communications Corporation Limited","isp":"China Unicom CHINA169 Network"}]`))
	}))
	defer ipAPISrv.Close()

	pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=GBK")
		_, _ = w.Write(encodeGBKForTest(t, `{"ip":"116.178.25.238","pro":"新疆","city":"博尔塔拉州","region":"","err":""}`))
	}))
	defer pconlineSrv.Close()

	rt.ConfigureTestNetwork(NetworkTestConfig{
		Outbound:        netutil.OutboundPolicy{AllowPrivate: true},
		IPAPIEndpoint:   ipAPISrv.URL,
		TelegramBaseURL: tgSrv.URL,
	})
	fetchCfg := geoip.FetchConfig{AllowPrivate: true}
	rt.probe.geo = geoip.NewClient(geoip.ClientOptions{
		Cache:           cacheRepo,
		BatchProvider:   &geoip.IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
		SingleFallbacks: []geoip.SingleProvider{},
		CNProviders:     []geoip.CNLocationProvider{&geoip.PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg}},
	})

	appSrv := httptest.NewServer(rt)
	defer appSrv.Close()

	doJSON := func(method, path string, payload any) (int, []byte) {
		t.Helper()
		var bodyReader io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			bodyReader = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, appSrv.URL+path, bodyReader)
		if err != nil {
			t.Fatalf("new request %s %s: %v", method, path, err)
		}
		req.Header.Set("Authorization", "Bearer "+desktopToken)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do request %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}

	code, body := doJSON(http.MethodPost, "/api/settings", map[string]any{
		"fileName":                 "GeoTestSub",
		"enableAccessLog":          true,
		"accessLogPersistenceMode": "full",
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "123456:CN-GEO-TOKEN",
				"chatId":   "882158482",
			},
			"panelEvents": map[string]any{
				"enabled":            true,
				"subscriptionAccess": true,
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save settings failed: %d %s", code, string(body))
	}
	code, mBody := doJSON(http.MethodPost, "/api/sub-users", map[string]any{
		"name":  "cngeo@example.com",
		"token": "cngeotok",
	})
	if code != http.StatusCreated {
		t.Fatalf("create member failed: %d %s", code, string(mBody))
	}

	subReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/sub/cngeotok?target=clash", appSrv.URL), nil)
	subReq.Header.Set("User-Agent", "ClashMeta/1.18.0")
	subReq.Header.Set("X-Real-IP", "116.178.25.238")
	subResp, err := http.DefaultClient.Do(subReq)
	if err != nil {
		t.Fatalf("fetch subscription failed: %v", err)
	}
	_, _ = io.ReadAll(subResp.Body)
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on subscription fetch, got %d", subResp.StatusCode)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(tgTexts) >= 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	mu.Lock()
	if len(tgTexts) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 TG notification, got %d", len(tgTexts))
	}
	msg := tgTexts[0]
	mu.Unlock()

	if !strings.Contains(msg, "新疆 博尔塔拉州") {
		t.Fatalf("expected TG notification to contain refined CN city, got: %s", msg)
	}
	if strings.Contains(msg, "Jinrongjie") {
		t.Fatalf("expected bogus Jinrongjie to be replaced, got: %s", msg)
	}
	if !strings.Contains(msg, "AS4837") || !strings.Contains(msg, "China Unicom CHINA169 Network") {
		t.Fatalf("expected ASN and ISP preserved in TG notification, got: %s", msg)
	}

	code, logsBody := doJSON(http.MethodGet, "/api/sub-access/records?range=all", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/sub-access/records failed: %d %s", code, string(logsBody))
	}
	var logsOut struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(logsBody, &logsOut); err != nil || !logsOut.Success || len(logsOut.Data.Items) == 0 {
		t.Fatalf("unexpected /api/sub-access/records response: %s", string(logsBody))
	}
	entry := logsOut.Data.Items[0]
	if entry["countryCode"] != "CN" ||
		entry["city"] != "新疆 博尔塔拉州" ||
		entry["asn"] != "4837" ||
		entry["isp"] != "China Unicom CHINA169 Network" {
		t.Fatalf("unexpected analytics event geo: %+v", entry)
	}
}
