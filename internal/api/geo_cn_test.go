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
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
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

func openTestCacheRepo(t *testing.T) (*db.DB, *repo.CacheRepo) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "geo-test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close()
	})
	return database, repo.NewCacheRepo(database)
}

func TestParsePconlineCNLocation(t *testing.T) {
	gbkTaian := encodeGBKForTest(t, `{"ip":"223.104.195.255","pro":"山东省","proCode":"370000","city":"泰安市","cityCode":"370900","region":"","regionCode":"0","addr":"山东省泰安市 移动","regionNames":"","err":""}`)
	loc, ok := parsePconlineCNLocation(gbkTaian, "text/html; charset=GBK", "223.104.195.255")
	if !ok || loc.Region != "山东省" || loc.City != "泰安市" {
		t.Fatalf("unexpected GBK taian parse result: ok=%v loc=%+v", ok, loc)
	}

	gbkBozhou := encodeGBKForTest(t, `{"ip":"116.178.25.238","pro":"新疆","proCode":"650000","city":"博尔塔拉州","cityCode":"652700","region":"","regionCode":"0","addr":"新疆博尔塔拉州 联通","regionNames":"","err":""}`)
	loc, ok = parsePconlineCNLocation(gbkBozhou, "", "116.178.25.238")
	if !ok || loc.Region != "新疆" || loc.City != "博尔塔拉州" {
		t.Fatalf("unexpected GBK bozhou parse result without Content-Type: ok=%v loc=%+v", ok, loc)
	}

	utf8Beijing := []byte(`{"ip":"220.181.38.148","pro":"北京市","proCode":"110000","city":"北京市","cityCode":"110000","region":"","err":""}`)
	loc, ok = parsePconlineCNLocation(utf8Beijing, "application/json; charset=utf-8", "220.181.38.148")
	if !ok || loc.Region != "北京市" || loc.City != "北京市" {
		t.Fatalf("unexpected UTF-8 municipality parse result: ok=%v loc=%+v", ok, loc)
	}

	districtFallback := []byte(`{"ip":"1.2.3.4","pro":"广东省","city":"","region":"南山区","err":""}`)
	loc, ok = parsePconlineCNLocation(districtFallback, "application/json", "1.2.3.4")
	if !ok || loc.Region != "广东省" || loc.City != "南山区" {
		t.Fatalf("unexpected district fallback parse result: ok=%v loc=%+v", ok, loc)
	}

	noProvince := encodeGBKForTest(t, `{"ip":"66.235.111.7","pro":"","proCode":"999999","city":"","region":"","addr":" 美国","err":"noprovince"}`)
	if loc, ok := parsePconlineCNLocation(noProvince, "text/html; charset=GBK", "66.235.111.7"); ok {
		t.Fatalf("expected noprovince error payload to be rejected, got %+v", loc)
	}

	mismatchedIP := encodeGBKForTest(t, `{"ip":"129.80.126.148","pro":"广东省","city":"深圳市","err":""}`)
	if loc, ok := parsePconlineCNLocation(mismatchedIP, "text/html; charset=GBK", "2400:3200::1"); ok {
		t.Fatalf("expected mismatched IP payload to be rejected, got %+v", loc)
	}
}

func TestParseIPCNLocation(t *testing.T) {
	cases := []struct {
		name     string
		html     string
		wantOK   bool
		wantProv string
		wantCity string
	}{
		{
			name:     "table cell province only",
			html:     `<html><head><meta name="description" content="223.104.195.255归属地为：中国 山东  移动，提供"></head><body><table><tr><th><span>所在地理位置</span></th><td><span style="display:inline-block">中国 山东 </span></td></tr></table></body></html>`,
			wantOK:   true,
			wantProv: "山东",
			wantCity: "",
		},
		{
			name:     "table cell province and city",
			html:     `<html><body><table><tr><th><span>所在地理位置</span></th><td><span>中国 新疆 博州</span></td></tr></table></body></html>`,
			wantOK:   true,
			wantProv: "新疆",
			wantCity: "博州",
		},
		{
			name:     "table cell municipality",
			html:     `<html><body><table><tr><th><span>所在地理位置</span></th><td><span>中国 北京 北京</span></td></tr></table></body></html>`,
			wantOK:   true,
			wantProv: "北京",
			wantCity: "北京",
		},
		{
			name:     "meta description fallback mobile carrier stripped",
			html:     `<html><head><meta name="description" content="ip.cn提供IP地址免费在线查询，223.104.195.255归属地为：中国 山东  移动，提供精准的IP地址归属地查询服务"></head></html>`,
			wantOK:   true,
			wantProv: "山东",
			wantCity: "",
		},
		{
			name:     "meta description fallback tencent cloud stripped",
			html:     `<html><head><meta name="description" content="118.126.124.7归属地为：中国 广东 深圳 腾讯云，提供"></head></html>`,
			wantOK:   true,
			wantProv: "广东",
			wantCity: "深圳",
		},
		{
			name:     "meta description fallback unicom stripped",
			html:     `<html><head><meta name="description" content="116.178.25.238归属地为：中国 新疆 博州 联通，提供"></head></html>`,
			wantOK:   true,
			wantProv: "新疆",
			wantCity: "博州",
		},
		{
			name:   "non-China rejected",
			html:   `<html><body><table><tr><th><span>所在地理位置</span></th><td><span>美国 加利福尼亚</span></td></tr></table></body></html>`,
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseIPCNLocation(tc.html)
			if ok != tc.wantOK {
				t.Fatalf("ok=%v, want %v (got=%+v)", ok, tc.wantOK, got)
			}
			if ok && (got.Region != tc.wantProv || got.City != tc.wantCity) {
				t.Fatalf("got %+v, want Region=%q City=%q", got, tc.wantProv, tc.wantCity)
			}
		})
	}
}

func TestFormatGeoCityDisplay(t *testing.T) {
	cases := []struct {
		name string
		geo  ipGeoInfo
		want string
	}{
		{
			name: "CN province and city",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", Region: "山东省", City: "泰安市"},
			want: "山东省 泰安市",
		},
		{
			name: "municipality dedup full",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", Region: "北京市", City: "北京市"},
			want: "北京市",
		},
		{
			name: "municipality dedup short",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", Region: "北京", City: "北京"},
			want: "北京",
		},
		{
			name: "CN province only",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", Region: "山东"},
			want: "山东",
		},
		{
			name: "CN English fallback",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", Region: "Shandong", City: "Shihuiyao"},
			want: "Shandong, Shihuiyao",
		},
		{
			name: "empty region preserves city",
			geo:  ipGeoInfo{CountryCode: "CN", Country: "China", City: "Kunming"},
			want: "Kunming",
		},
		{
			name: "Taiwan region equals country suppressed",
			geo:  ipGeoInfo{CountryCode: "TW", Country: "Taiwan", Region: "Taiwan", City: "Neihu District"},
			want: "Neihu District",
		},
		{
			name: "US state and city",
			geo:  ipGeoInfo{CountryCode: "US", Country: "United States", Region: "California", City: "San Jose"},
			want: "California, San Jose",
		},
		{
			name: "Tokyo dedup",
			geo:  ipGeoInfo{CountryCode: "JP", Country: "Japan", Region: "Tokyo", City: "Tokyo"},
			want: "Tokyo",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatGeoCityDisplay(tc.geo); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLookupClientIPGeo(t *testing.T) {
	t.Run("CN IPv4 refined by pconline and cached 24h while keeping node_inspect_ip untouched", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		var ipAPIHits atomic.Int32
		var pconlineHits atomic.Int32

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ipAPIHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"116.178.25.238","countryCode":"CN","country":"China","regionName":"Beijing","city":"Jinrongjie","as":"AS4837 CHINA UNICOM China169 Backbone","org":"China United Network Communications Corporation Limited","isp":"China Unicom CHINA169 Network"}]`))
		}))
		defer ipAPISrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pconlineHits.Add(1)
			w.Header().Set("Content-Type", "text/html; charset=GBK")
			_, _ = w.Write(encodeGBKForTest(t, `{"ip":"116.178.25.238","pro":"新疆","city":"博尔塔拉州","region":"","err":""}`))
		}))
		defer pconlineSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(pconlineSrv.URL, "")

		geo, ok := svc.lookupClientIPGeo(context.Background(), "116.178.25.238", "")
		if !ok {
			t.Fatalf("expected lookupClientIPGeo to succeed")
		}
		if geo.CountryCode != "CN" || geo.Region != "新疆" || geo.City != "博尔塔拉州" {
			t.Fatalf("unexpected refined location: %+v", geo)
		}
		if geo.ASN != "AS4837" || geo.ISP != "China Unicom CHINA169 Network" {
			t.Fatalf("expected ASN/ISP preserved, got %+v", geo)
		}
		if ipAPIHits.Load() != 1 || pconlineHits.Load() != 1 {
			t.Fatalf("expected 1 hit each, got ipAPI=%d pconline=%d", ipAPIHits.Load(), pconlineHits.Load())
		}

		// Second call should hit both caches without hitting HTTP servers again.
		geo2, ok2 := svc.lookupClientIPGeo(context.Background(), "116.178.25.238", "")
		if !ok2 || geo2.Region != "新疆" || geo2.City != "博尔塔拉州" {
			t.Fatalf("unexpected cached geo2: ok=%v %+v", ok2, geo2)
		}
		if ipAPIHits.Load() != 1 || pconlineHits.Load() != 1 {
			t.Fatalf("expected cache hit with no extra HTTP calls, got ipAPI=%d pconline=%d", ipAPIHits.Load(), pconlineHits.Load())
		}

		// node_inspect_ip cache must remain unmutated.
		var rawCached ipGeoInfo
		found, err := cacheRepo.GetJSON(context.Background(), "node_inspect_ip:116.178.25.238", &rawCached)
		if err != nil || !found || rawCached.City != "Jinrongjie" || rawCached.Region != "Beijing" {
			t.Fatalf("expected node_inspect_ip untouched, got found=%v err=%v cached=%+v", found, err, rawCached)
		}
	})

	t.Run("pconline failure falls back to ip.cn and clears bogus street city", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"223.104.195.255","countryCode":"CN","country":"China","regionName":"Shandong","city":"Shihuiyao","as":"AS24444 Shandong Mobile","org":"China Mobile","isp":"China Mobile communications corporation"}]`))
		}))
		defer ipAPISrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "upstream error", http.StatusInternalServerError)
		}))
		defer pconlineSrv.Close()

		ipcnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/223.104.195.255.html" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><table><tr><th><span>所在地理位置</span></th><td><span>中国 山东 </span></td></tr></table></body></html>`))
		}))
		defer ipcnSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(pconlineSrv.URL, ipcnSrv.URL)

		geo, ok := svc.lookupClientIPGeo(context.Background(), "223.104.195.255", "")
		if !ok {
			t.Fatalf("expected fallback to ip.cn to succeed")
		}
		if geo.Region != "山东" || geo.City != "" {
			t.Fatalf("expected province-only Shandong and cleared street city, got %+v", geo)
		}
		if disp := formatGeoCityDisplay(geo); disp != "山东" {
			t.Fatalf("expected display %q, got %q", "山东", disp)
		}
		if geo.ASN != "AS24444" {
			t.Fatalf("expected ASN preserved, got %+v", geo)
		}
	})

	t.Run("both CN providers fail falls back cleanly to ip-api region and city", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"223.104.195.255","countryCode":"CN","country":"China","regionName":"Shandong","city":"Shihuiyao","as":"AS24444 Shandong Mobile","org":"China Mobile","isp":"China Mobile"}]`))
		}))
		defer ipAPISrv.Close()

		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "down", http.StatusInternalServerError)
		}))
		defer failSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(failSrv.URL, failSrv.URL)

		geo, ok := svc.lookupClientIPGeo(context.Background(), "223.104.195.255", "")
		if !ok {
			t.Fatalf("expected ip-api fallback to succeed")
		}
		if geo.Region != "Shandong" || geo.City != "Shihuiyao" {
			t.Fatalf("expected ip-api region/city preserved on CN provider failure, got %+v", geo)
		}
		if disp := formatGeoCityDisplay(geo); disp != "Shandong, Shihuiyao" {
			t.Fatalf("expected %q, got %q", "Shandong, Shihuiyao", disp)
		}
	})

	t.Run("non-CN IP never calls CN providers", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		var cnHits atomic.Int32
		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"66.235.111.7","countryCode":"TW","country":"Taiwan","regionName":"Taiwan","city":"Neihu District","as":"AS201217 RADISHCLOUD","org":"Radishcloud","isp":"Radishcloud Technology LLC"}]`))
		}))
		defer ipAPISrv.Close()

		cnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cnHits.Add(1)
			http.Error(w, "should not be called", http.StatusInternalServerError)
		}))
		defer cnSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(cnSrv.URL, cnSrv.URL)

		geo, ok := svc.lookupClientIPGeo(context.Background(), "66.235.111.7", "")
		if !ok || cnHits.Load() != 0 {
			t.Fatalf("expected TW IP to skip CN providers: ok=%v cnHits=%d geo=%+v", ok, cnHits.Load(), geo)
		}
		if disp := formatGeoCityDisplay(geo); disp != "Neihu District" {
			t.Fatalf("expected %q, got %q", "Neihu District", disp)
		}
	})

	t.Run("CN IPv6 skips IPv4-only CN providers", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		var cnHits atomic.Int32
		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"2400:3200::1","countryCode":"CN","country":"China","regionName":"Zhejiang","city":"Hangzhou","as":"AS45102 Alibaba","org":"Alibaba","isp":"Alibaba"}]`))
		}))
		defer ipAPISrv.Close()

		cnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cnHits.Add(1)
		}))
		defer cnSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(cnSrv.URL, cnSrv.URL)

		geo, ok := svc.lookupClientIPGeo(context.Background(), "2400:3200::1", "")
		if !ok || cnHits.Load() != 0 {
			t.Fatalf("expected CN IPv6 to skip IPv4 CN providers: ok=%v cnHits=%d geo=%+v", ok, cnHits.Load(), geo)
		}
		if geo.Region != "Zhejiang" || geo.City != "Hangzhou" {
			t.Fatalf("unexpected IPv6 geo: %+v", geo)
		}
	})

	t.Run("ip-api fails with cfCountry CN still refines via pconline", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		}))
		defer ipAPISrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=GBK")
			_, _ = w.Write(encodeGBKForTest(t, `{"ip":"118.126.124.7","pro":"广东省","city":"深圳市","region":"","err":""}`))
		}))
		defer pconlineSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(pconlineSrv.URL, "")

		geo, ok := svc.lookupClientIPGeo(context.Background(), "118.126.124.7", "CN")
		if !ok {
			t.Fatalf("expected cfCountry=CN + pconline fallback to succeed")
		}
		if geo.CountryCode != "CN" || geo.Region != "广东省" || geo.City != "深圳市" {
			t.Fatalf("unexpected geo: %+v", geo)
		}
	})

	t.Run("IPv4-mapped IPv6 normalizes before lookup and CN refinement", func(t *testing.T) {
		_, cacheRepo := openTestCacheRepo(t)
		svc := newProbeService(cacheRepo)

		var gotIPAPIQuery string
		var gotPconlineIP string

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var ips []string
			_ = json.NewDecoder(r.Body).Decode(&ips)
			if len(ips) > 0 {
				gotIPAPIQuery = ips[0]
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"116.178.25.238","countryCode":"CN","country":"China","regionName":"Beijing","city":"Jinrongjie","as":"AS4837 CHINA UNICOM China169 Backbone","org":"China Unicom","isp":"China Unicom CHINA169 Network"}]`))
		}))
		defer ipAPISrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPconlineIP = r.URL.Query().Get("ip")
			w.Header().Set("Content-Type", "text/html; charset=GBK")
			_, _ = w.Write(encodeGBKForTest(t, `{"ip":"116.178.25.238","pro":"新疆","city":"博尔塔拉州","region":"","err":""}`))
		}))
		defer pconlineSrv.Close()

		svc.ConfigureTestHooks(true, false, nil, "", ipAPISrv.URL)
		svc.configureCNLocationTestHooks(pconlineSrv.URL, "")

		geo, ok := svc.lookupClientIPGeo(context.Background(), "::ffff:116.178.25.238", "")
		if !ok {
			t.Fatalf("expected IPv4-mapped IPv6 lookup to succeed")
		}
		if gotIPAPIQuery != "116.178.25.238" || gotPconlineIP != "116.178.25.238" {
			t.Fatalf("expected normalized IPv4 queries, got ipAPI=%q pconline=%q", gotIPAPIQuery, gotPconlineIP)
		}
		if geo.Region != "新疆" || geo.City != "博尔塔拉州" {
			t.Fatalf("unexpected refined location for IPv4-mapped IPv6: %+v", geo)
		}
	})
}

func TestSubscriptionNotificationCNGeoRefinement(t *testing.T) {
	database, cacheRepo := openTestCacheRepo(t)
	settingsRepo := repo.NewSettingsRepo(database)
	dataRepo := repo.NewDataRepo(database)
	guestbookRepo := repo.NewGuestbookRepo(database)
	accessLogRepo := repo.NewAccessLogRepo(database)
	errorReportRepo := repo.NewErrorReportRepo(database)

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
		Guestbook:    guestbookRepo,
		AccessLogs:   accessLogRepo,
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

	rt.ConfigureTelegramTestBaseURL(tgSrv.URL)
	rt.ConfigureNetworkTestHooks(true, false, nil, "", ipAPISrv.URL)
	rt.probe.configureCNLocationTestHooks(pconlineSrv.URL, "")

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
		"myToken":                   "cngeotok",
		"fileName":                  "GeoTestSub",
		"enableAccessLog":           true,
		"accessLogPersistenceMode":  "full",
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

	code, logsBody := doJSON(http.MethodGet, "/api/logs", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/logs failed: %d %s", code, string(logsBody))
	}
	var logsOut struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(logsBody, &logsOut); err != nil || !logsOut.Success || len(logsOut.Data) == 0 {
		t.Fatalf("unexpected /api/logs response: %s", string(logsBody))
	}
	entry := logsOut.Data[0]
	geoMap, _ := entry["geoInfo"].(map[string]any)
	if _, hasRegion := geoMap["region"]; hasRegion {
		t.Fatalf("expected no redundant region key in access log geoInfo: %+v", geoMap)
	}
	if geoMap["country"] != "CN" ||
		geoMap["city"] != "新疆 博尔塔拉州" ||
		geoMap["asn"] != "4837" ||
		geoMap["isp"] != "China Unicom CHINA169 Network" {
		t.Fatalf("unexpected access log geoInfo: %+v", geoMap)
	}
}
