package geoip

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type memCacheEntry struct {
	raw []byte
	exp *int64
}

type memCache struct {
	mu    sync.Mutex
	items map[string]memCacheEntry
}

func newMemCache() *memCache {
	return &memCache{items: make(map[string]memCacheEntry)}
}

func (m *memCache) GetJSON(_ context.Context, key string, dst any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ent, ok := m.items[key]
	if !ok {
		return false, nil
	}
	if ent.exp != nil && *ent.exp > 0 && time.Now().UnixMilli() >= *ent.exp {
		return false, nil
	}
	if dst != nil {
		if err := json.Unmarshal(ent.raw, dst); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (m *memCache) PutJSON(_ context.Context, key string, val any, expiresAtMs *int64) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	var expCopy *int64
	if expiresAtMs != nil {
		v := *expiresAtMs
		expCopy = &v
	}
	m.mu.Lock()
	m.items[key] = memCacheEntry{raw: raw, exp: expCopy}
	m.mu.Unlock()
	return nil
}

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

func TestNormalizeASNAndPublicIP(t *testing.T) {
	asnCases := map[string]string{
		"":                "",
		"   ":             "",
		"4837":            "AS4837",
		"as45090":         "AS45090",
		"AS 13335":        "AS13335",
		"AS4134 CHINANET": "AS4134",
		"Cloudflare":      "",
	}
	for in, want := range asnCases {
		if got := NormalizeASN(in); got != want {
			t.Fatalf("NormalizeASN(%q) = %q, want %q", in, got, want)
		}
	}

	type ipCase struct {
		in     string
		wantIP string
		wantV4 bool
		wantOK bool
	}
	ipCases := []ipCase{
		{"", "", false, false},
		{"N/A", "", false, false},
		{"127.0.0.1", "", false, false},
		{"10.0.0.1", "", false, false},
		{"116.178.25.238", "116.178.25.238", true, true},
		{"::ffff:116.178.25.238", "116.178.25.238", true, true},
		{" [2400:3200::1] ", "2400:3200::1", false, true},
	}
	for _, tc := range ipCases {
		ip, v4, ok := NormalizePublicIP(tc.in)
		if ip != tc.wantIP || v4 != tc.wantV4 || ok != tc.wantOK {
			t.Fatalf("NormalizePublicIP(%q) = (%q, %v, %v), want (%q, %v, %v)", tc.in, ip, v4, ok, tc.wantIP, tc.wantV4, tc.wantOK)
		}
	}
}

func TestParseGeoJSON(t *testing.T) {
	ipSb, ok := ParseGeoJSON([]byte(`{"ip":" 139.190.108.69 ","country_code":"id","asn":17451,"asn_organization":"  PT Biznet Gio Nusantara  "}`))
	if !ok || ipSb.IP != "139.190.108.69" || ipSb.CountryCode != "ID" || ipSb.ASN != "AS17451" || ipSb.Org != "PT Biznet Gio Nusantara" {
		t.Fatalf("unexpected ip.sb parse: ok=%v %+v", ok, ipSb)
	}

	ipInfo, ok := ParseGeoJSON([]byte(`{"ip":"18.162.97.202","country":"hk","region":"Hong Kong","city":"Hong Kong","org":"as16509 Amazon.com, Inc."}`))
	if !ok || ipInfo.IP != "18.162.97.202" || ipInfo.CountryCode != "HK" || ipInfo.Country != "" || ipInfo.ASN != "AS16509" || ipInfo.Org != "Amazon.com, Inc." {
		t.Fatalf("unexpected ipinfo parse: ok=%v %+v", ok, ipInfo)
	}

	ipAPI, ok := ParseGeoJSON([]byte(`{"status":"success","query":"35.212.143.49","countryCode":"US","country":"United States","regionName":"Oregon","city":"The Dalles","as":"AS43515 Google LLC","org":"Google Cloud (us-west1)","isp":"Google Cloud"}`))
	if !ok || ipAPI.IP != "35.212.143.49" || ipAPI.CountryCode != "US" || ipAPI.Country != "United States" || ipAPI.Region != "Oregon" || ipAPI.City != "The Dalles" || ipAPI.ASN != "AS43515" || ipAPI.Org != "Google Cloud (us-west1)" {
		t.Fatalf("unexpected ip-api parse: ok=%v %+v", ok, ipAPI)
	}

	if _, ok := ParseGeoJSON([]byte(`{"status":"fail","message":"reserved range"}`)); ok {
		t.Fatalf("expected status=fail payload rejected")
	}
	if _, ok := ParseGeoJSON([]byte(`{"ip":"127.0.0.1","bogon":true}`)); ok {
		t.Fatalf("expected bogon payload rejected")
	}
	if _, ok := ParseGeoJSON([]byte(`{"error":{"title":"Wrong ip"}}`)); ok {
		t.Fatalf("expected error object payload rejected")
	}

	// Lat/Lon/Timezone parsing from ip-api and ipinfo loc
	ipAPIWithCoords, ok := ParseGeoJSON([]byte(`{"status":"success","query":"8.8.8.8","countryCode":"US","country":"United States","regionName":"California","city":"Mountain View","lat":37.386,"lon":-122.0838,"timezone":"America/Los_Angeles"}`))
	if !ok || ipAPIWithCoords.Lat != 37.386 || ipAPIWithCoords.Lon != -122.0838 || ipAPIWithCoords.Timezone != "America/Los_Angeles" {
		t.Fatalf("unexpected ip-api coords/timezone parse: ok=%v %+v", ok, ipAPIWithCoords)
	}
	ipInfoLoc, ok := ParseGeoJSON([]byte(`{"ip":"1.1.1.1","country":"AU","city":"Sydney","loc":"-33.8688,151.2093","timezone":"Australia/Sydney"}`))
	if !ok || ipInfoLoc.Lat != -33.8688 || ipInfoLoc.Lon != 151.2093 || ipInfoLoc.Timezone != "Australia/Sydney" {
		t.Fatalf("unexpected ipinfo loc/timezone parse: ok=%v %+v", ok, ipInfoLoc)
	}
}

func TestParsePconlineLocation(t *testing.T) {
	gbkTaian := encodeGBKForTest(t, `{"ip":"223.104.195.255","pro":"山东省","proCode":"370000","city":"泰安市","cityCode":"370900","region":"","err":""}`)
	loc, ok := ParsePconlineLocation(gbkTaian, "text/html; charset=GBK", "223.104.195.255")
	if !ok || loc.Region != "山东省" || loc.City != "泰安市" {
		t.Fatalf("unexpected GBK taian parse: ok=%v %+v", ok, loc)
	}

	gbkBozhou := encodeGBKForTest(t, `{"ip":"116.178.25.238","pro":"新疆","city":"博尔塔拉州","region":"","err":""}`)
	loc, ok = ParsePconlineLocation(gbkBozhou, "", "116.178.25.238")
	if !ok || loc.Region != "新疆" || loc.City != "博尔塔拉州" {
		t.Fatalf("unexpected GBK bozhou parse without Content-Type: ok=%v %+v", ok, loc)
	}

	utf8Beijing := []byte(`{"ip":"220.181.38.148","pro":"北京市","city":"北京市","err":""}`)
	loc, ok = ParsePconlineLocation(utf8Beijing, "application/json; charset=utf-8", "220.181.38.148")
	if !ok || loc.Region != "北京市" || loc.City != "北京市" {
		t.Fatalf("unexpected UTF-8 municipality parse: ok=%v %+v", ok, loc)
	}

	districtFallback := []byte(`{"ip":"1.2.3.4","pro":"广东省","city":"","region":"南山区","err":""}`)
	loc, ok = ParsePconlineLocation(districtFallback, "application/json", "1.2.3.4")
	if !ok || loc.Region != "广东省" || loc.City != "南山区" {
		t.Fatalf("unexpected district fallback parse: ok=%v %+v", ok, loc)
	}

	noProvince := encodeGBKForTest(t, `{"ip":"66.235.111.7","pro":"","city":"","region":"","addr":" 美国","err":"noprovince"}`)
	if _, ok := ParsePconlineLocation(noProvince, "text/html; charset=GBK", "66.235.111.7"); ok {
		t.Fatalf("expected noprovince payload rejected")
	}

	mismatchedIP := encodeGBKForTest(t, `{"ip":"129.80.126.148","pro":"广东省","city":"深圳市","err":""}`)
	if _, ok := ParsePconlineLocation(mismatchedIP, "text/html; charset=GBK", "2400:3200::1"); ok {
		t.Fatalf("expected mismatched IP payload rejected")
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
			html:     `<html><body><table><tr><th><span>所在地理位置</span></th><td><span>中国 山东 </span></td></tr></table></body></html>`,
			wantOK:   true,
			wantProv: "山东",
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
			html:     `<html><head><meta name="description" content="223.104.195.255归属地为：中国 山东  移动，提供"></head></html>`,
			wantOK:   true,
			wantProv: "山东",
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
			got, ok := ParseIPCNLocation(tc.html)
			if ok != tc.wantOK {
				t.Fatalf("ok=%v, want %v (got=%+v)", ok, tc.wantOK, got)
			}
			if ok && (got.Region != tc.wantProv || got.City != tc.wantCity) {
				t.Fatalf("got %+v, want Region=%q City=%q", got, tc.wantProv, tc.wantCity)
			}
		})
	}
}

func TestFormatCityDisplay(t *testing.T) {
	cases := []struct {
		name string
		info Info
		want string
	}{
		{"CN province and city", Info{CountryCode: "CN", Country: "China", Region: "山东省", City: "泰安市"}, "山东省 泰安市"},
		{"municipality dedup full", Info{CountryCode: "CN", Country: "China", Region: "北京市", City: "北京市"}, "北京市"},
		{"municipality dedup short", Info{CountryCode: "CN", Country: "China", Region: "北京", City: "北京"}, "北京"},
		{"CN province only", Info{CountryCode: "CN", Country: "China", Region: "山东"}, "山东"},
		{"CN English fallback", Info{CountryCode: "CN", Country: "China", Region: "Shandong", City: "Shihuiyao"}, "Shandong, Shihuiyao"},
		{"empty region preserves city", Info{CountryCode: "CN", Country: "China", City: "Kunming"}, "Kunming"},
		{"Taiwan region equals country suppressed", Info{CountryCode: "TW", Country: "Taiwan", Region: "Taiwan", City: "Neihu District"}, "Neihu District"},
		{"US state and city", Info{CountryCode: "US", Country: "United States", Region: "California", City: "San Jose"}, "California, San Jose"},
		{"Tokyo dedup", Info{CountryCode: "JP", Country: "Japan", Region: "Tokyo", City: "Tokyo"}, "Tokyo"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatCityDisplay(tc.info); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClientLookupClient(t *testing.T) {
	fetchCfg := FetchConfig{AllowPrivate: true}

	t.Run("CN IPv4 refined by pconline and cached 24h while keeping node_inspect_ip untouched", func(t *testing.T) {
		cache := newMemCache()
		var ipAPIHits, pconlineHits atomic.Int32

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

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{},
			CNProviders:     []CNLocationProvider{&PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg}},
		})

		geo, ok := client.LookupClient(context.Background(), "116.178.25.238", "")
		if !ok || geo.CountryCode != "CN" || geo.Region != "新疆" || geo.City != "博尔塔拉州" {
			t.Fatalf("unexpected refined geo: ok=%v %+v", ok, geo)
		}
		if geo.ASN != "AS4837" || geo.ISP != "China Unicom CHINA169 Network" {
			t.Fatalf("expected ASN/ISP preserved: %+v", geo)
		}
		if ipAPIHits.Load() != 1 || pconlineHits.Load() != 1 {
			t.Fatalf("expected 1 hit each, got ipAPI=%d pconline=%d", ipAPIHits.Load(), pconlineHits.Load())
		}

		geo2, ok2 := client.LookupClient(context.Background(), "116.178.25.238", "")
		if !ok2 || geo2.Region != "新疆" || geo2.City != "博尔塔拉州" {
			t.Fatalf("unexpected cached geo2: ok=%v %+v", ok2, geo2)
		}
		if ipAPIHits.Load() != 1 || pconlineHits.Load() != 1 {
			t.Fatalf("expected cache hit with no extra HTTP calls, got ipAPI=%d pconline=%d", ipAPIHits.Load(), pconlineHits.Load())
		}

		var rawCached Info
		found, err := cache.GetJSON(context.Background(), batchCachePrefix+"116.178.25.238", &rawCached)
		if err != nil || !found || rawCached.City != "Jinrongjie" || rawCached.Region != "Beijing" {
			t.Fatalf("expected node_inspect_ip untouched, got found=%v err=%v cached=%+v", found, err, rawCached)
		}
	})

	t.Run("pconline failure falls back to ip.cn and clears bogus street city", func(t *testing.T) {
		cache := newMemCache()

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
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><table><tr><th><span>所在地理位置</span></th><td><span>中国 山东 </span></td></tr></table></body></html>`))
		}))
		defer ipcnSrv.Close()

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{},
			CNProviders: []CNLocationProvider{
				&PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg},
				&IPCNProvider{BaseURL: ipcnSrv.URL, Fetch: fetchCfg},
			},
		})

		geo, ok := client.LookupClient(context.Background(), "223.104.195.255", "")
		if !ok || geo.Region != "山东" || geo.City != "" || FormatCityDisplay(geo) != "山东" {
			t.Fatalf("unexpected ip.cn fallback geo: ok=%v %+v", ok, geo)
		}
	})

	t.Run("ip-api rate limit falls back to IPInfo then IPSB and still refines CN", func(t *testing.T) {
		cache := newMemCache()

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		}))
		defer ipAPISrv.Close()

		ipInfoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "quota exceeded", http.StatusTooManyRequests)
		}))
		defer ipInfoSrv.Close()

		ipSBSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ip":"223.104.195.255","country_code":"CN","asn":24444,"asn_organization":"China Mobile"}`))
		}))
		defer ipSBSrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=GBK")
			_, _ = w.Write(encodeGBKForTest(t, `{"ip":"223.104.195.255","pro":"山东省","city":"泰安市","err":""}`))
		}))
		defer pconlineSrv.Close()

		client := NewClient(ClientOptions{
			Cache:         cache,
			BatchProvider: &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{
				&IPInfoProvider{BaseURL: ipInfoSrv.URL, Fetch: fetchCfg},
				&IPSBProvider{BaseURL: ipSBSrv.URL, Fetch: fetchCfg},
			},
			CNProviders: []CNLocationProvider{
				&PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg},
			},
		})

		geo, ok := client.LookupClient(context.Background(), "223.104.195.255", "")
		if !ok || geo.CountryCode != "CN" || geo.ASN != "AS24444" || geo.Region != "山东省" || geo.City != "泰安市" {
			t.Fatalf("unexpected fallback+CN refined geo: ok=%v %+v", ok, geo)
		}
	})

	t.Run("both CN providers fail falls back cleanly to ip-api region and city", func(t *testing.T) {
		cache := newMemCache()

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"status":"success","query":"223.104.195.255","countryCode":"CN","country":"China","regionName":"Shandong","city":"Shihuiyao","as":"AS24444 Shandong Mobile","org":"China Mobile","isp":"China Mobile"}]`))
		}))
		defer ipAPISrv.Close()

		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "down", http.StatusInternalServerError)
		}))
		defer failSrv.Close()

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{},
			CNProviders: []CNLocationProvider{
				&PconlineProvider{Endpoint: failSrv.URL, Fetch: fetchCfg},
				&IPCNProvider{BaseURL: failSrv.URL, Fetch: fetchCfg},
			},
		})

		geo, ok := client.LookupClient(context.Background(), "223.104.195.255", "")
		if !ok || geo.Region != "Shandong" || geo.City != "Shihuiyao" || FormatCityDisplay(geo) != "Shandong, Shihuiyao" {
			t.Fatalf("unexpected ip-api fallback geo: ok=%v %+v", ok, geo)
		}
	})

	t.Run("non-CN IP and CN IPv6 skip CN providers", func(t *testing.T) {
		cache := newMemCache()
		var cnHits atomic.Int32

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"status":"success","query":"66.235.111.7","countryCode":"TW","country":"Taiwan","regionName":"Taiwan","city":"Neihu District","as":"AS201217 RADISHCLOUD","org":"Radishcloud","isp":"Radishcloud Technology LLC"},
				{"status":"success","query":"2400:3200::1","countryCode":"CN","country":"China","regionName":"Zhejiang","city":"Hangzhou","as":"AS45102 Alibaba","org":"Alibaba","isp":"Alibaba"}
			]`))
		}))
		defer ipAPISrv.Close()

		cnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cnHits.Add(1)
		}))
		defer cnSrv.Close()

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{},
			CNProviders:     []CNLocationProvider{&PconlineProvider{Endpoint: cnSrv.URL, Fetch: fetchCfg}},
		})

		twGeo, twOK := client.LookupClient(context.Background(), "66.235.111.7", "")
		v6Geo, v6OK := client.LookupClient(context.Background(), "2400:3200::1", "")
		if !twOK || !v6OK || cnHits.Load() != 0 {
			t.Fatalf("expected TW and IPv6 to skip CN providers: twOK=%v v6OK=%v cnHits=%d", twOK, v6OK, cnHits.Load())
		}
		if FormatCityDisplay(twGeo) != "Neihu District" || v6Geo.Region != "Zhejiang" || v6Geo.City != "Hangzhou" {
			t.Fatalf("unexpected geo: tw=%+v v6=%+v", twGeo, v6Geo)
		}
	})

	t.Run("all base providers fail with cfCountry CN still refines via pconline", func(t *testing.T) {
		cache := newMemCache()

		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		}))
		defer failSrv.Close()

		pconlineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=GBK")
			_, _ = w.Write(encodeGBKForTest(t, `{"ip":"118.126.124.7","pro":"广东省","city":"深圳市","region":"","err":""}`))
		}))
		defer pconlineSrv.Close()

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: failSrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{&IPInfoProvider{BaseURL: failSrv.URL, Fetch: fetchCfg}},
			CNProviders:     []CNLocationProvider{&PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg}},
		})

		geo, ok := client.LookupClient(context.Background(), "118.126.124.7", "CN")
		if !ok || geo.CountryCode != "CN" || geo.Region != "广东省" || geo.City != "深圳市" {
			t.Fatalf("unexpected cfCountry CN fallback geo: ok=%v %+v", ok, geo)
		}
	})

	t.Run("IPv4-mapped IPv6 normalizes before lookup and CN refinement", func(t *testing.T) {
		cache := newMemCache()
		var gotBatchIP, gotPconlineIP string

		ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var ips []string
			_ = json.NewDecoder(r.Body).Decode(&ips)
			if len(ips) > 0 {
				gotBatchIP = ips[0]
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

		client := NewClient(ClientOptions{
			Cache:           cache,
			BatchProvider:   &IPAPIBatchProvider{Endpoint: ipAPISrv.URL, Fetch: fetchCfg},
			SingleFallbacks: []SingleProvider{},
			CNProviders:     []CNLocationProvider{&PconlineProvider{Endpoint: pconlineSrv.URL, Fetch: fetchCfg}},
		})

		geo, ok := client.LookupClient(context.Background(), "::ffff:116.178.25.238", "")
		if !ok || gotBatchIP != "116.178.25.238" || gotPconlineIP != "116.178.25.238" || geo.Region != "新疆" || geo.City != "博尔塔拉州" {
			t.Fatalf("unexpected IPv4-mapped IPv6 lookup: ok=%v batch=%q pconline=%q geo=%+v", ok, gotBatchIP, gotPconlineIP, geo)
		}
	})
}

func TestDetectExitGeoFromEndpoints(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	badPayloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"fail","message":"invalid"}`))
	}))
	defer badPayloadSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"18.162.97.202","country":"hk","org":"AS16509 Amazon.com, Inc."}`))
	}))
	defer okSrv.Close()

	info, ok := detectExitGeoFromEndpoints(context.Background(), http.DefaultClient, []string{
		failSrv.URL,
		badPayloadSrv.URL,
		okSrv.URL,
	})
	if !ok || info.IP != "18.162.97.202" || info.CountryCode != "HK" || info.ASN != "AS16509" || info.Org != "Amazon.com, Inc." {
		t.Fatalf("unexpected DetectExitGeo result: ok=%v %+v", ok, info)
	}
}

func TestLookupCachedClientDoesNotCallProviders(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cache := newMemCache()
	fetch := FetchConfig{AllowPrivate: true}
	client := NewClient(ClientOptions{
		Cache:           cache,
		BatchProvider:   &IPAPIBatchProvider{Endpoint: srv.URL, Fetch: fetch},
		SingleFallbacks: []SingleProvider{&IPInfoProvider{BaseURL: srv.URL, Fetch: fetch}},
		CNProviders:     []CNLocationProvider{&PconlineProvider{Endpoint: srv.URL, Fetch: fetch}},
		Fetch:           fetch,
	})

	ctx := context.Background()
	// Cache miss with CF-IPCountry fallback -> no HTTP calls, returns CF country
	info, ok := client.LookupCachedClient(ctx, "1.2.3.4", "US")
	if !ok || info.CountryCode != "US" {
		t.Fatalf("expected CF country fallback, got ok=%v %+v", ok, info)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 provider HTTP calls on cache miss, got %d", calls.Load())
	}

	// Pre-populate batch cache and CN cache -> returns enriched data without HTTP calls
	_ = cache.PutJSON(ctx, batchCachePrefix+"106.61.241.138", Info{
		IP:          "106.61.241.138",
		CountryCode: "CN",
		Country:     "China",
		ASN:         "AS4134",
		ISP:         "Chinanet",
	}, nil)
	_ = cache.PutJSON(ctx, cnLocationCachePrefix+"106.61.241.138", Location{
		Region: "云南省",
		City:   "昆明市",
	}, nil)

	cachedInfo, ok := client.LookupCachedClient(ctx, "106.61.241.138", "")
	if !ok || cachedInfo.CountryCode != "CN" || cachedInfo.Region != "云南省" || cachedInfo.City != "昆明市" || cachedInfo.ASN != "AS4134" {
		t.Fatalf("unexpected cached LookupCachedClient result: ok=%v %+v", ok, cachedInfo)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 provider HTTP calls on cache hit, got %d", calls.Load())
	}
}

func TestLookupClientSingleflightCoalescesConcurrentQueries(t *testing.T) {
	var hits atomic.Int32
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-gate
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"8.8.8.8","countryCode":"US","country":"United States","as":"AS15169 Google LLC","isp":"Google LLC","org":"Google LLC"}]`))
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		Cache:           newMemCache(),
		BatchProvider:   &IPAPIBatchProvider{Endpoint: srv.URL, Fetch: FetchConfig{AllowPrivate: true}},
		SingleFallbacks: []SingleProvider{},
		CNProviders:     []CNLocationProvider{},
	})

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]Info, workers)
	oks := make([]bool, workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			results[idx], oks[idx] = client.LookupClient(context.Background(), "8.8.8.8", "")
		}(i)
	}

	time.Sleep(40 * time.Millisecond)
	close(gate)
	wg.Wait()

	if hits.Load() != 1 {
		t.Fatalf("expected concurrent LookupClient calls for same IP to coalesce into 1 upstream call, got %d", hits.Load())
	}
	for i := 0; i < workers; i++ {
		if !oks[i] || results[i].CountryCode != "US" || results[i].ASN != "AS15169" {
			t.Fatalf("worker %d unexpected result: ok=%v %+v", i, oks[i], results[i])
		}
	}
}

type countingMemCache struct {
	*memCache
	getCalls atomic.Int32
}

func (c *countingMemCache) GetJSON(ctx context.Context, key string, dst any) (bool, error) {
	c.getCalls.Add(1)
	return c.memCache.GetJSON(ctx, key, dst)
}

func TestGeoIPL1AndNegativeCache(t *testing.T) {
	ctx := context.Background()
	cache := &countingMemCache{memCache: newMemCache()}

	var failCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if failCalls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`[{"status":"success","query":"9.9.9.9","countryCode":"CH","country":"Switzerland","as":"AS19281 Quad9"}]`))
	}))
	defer srv.Close()

	_ = cache.PutJSON(ctx, batchCachePrefix+"1.1.1.1", Info{
		IP:          "1.1.1.1",
		CountryCode: "AU",
		ASN:         "AS13335",
	}, nil)

	client := NewClient(ClientOptions{
		Cache:            cache,
		BatchProvider:    &IPAPIBatchProvider{Endpoint: srv.URL, Fetch: FetchConfig{AllowPrivate: true}},
		SingleFallbacks:  []SingleProvider{},
		CNProviders:      []CNLocationProvider{},
		NegativeCacheTTL: 1 * time.Minute,
	})

	// 1. Positive L1 cache warms from SQLite once and serves repeated calls in-memory.
	info1, ok := client.LookupClient(ctx, "1.1.1.1", "")
	if !ok || info1.CountryCode != "AU" {
		t.Fatalf("expected AU on first lookup, got ok=%v %+v", ok, info1)
	}
	if got := cache.getCalls.Load(); got != 1 {
		t.Fatalf("expected 1 SQLite GetJSON on cold L1 lookup, got %d", got)
	}
	info2, ok := client.LookupClient(ctx, "1.1.1.1", "")
	if !ok || info2.CountryCode != "AU" {
		t.Fatalf("expected AU on L1 hit, got ok=%v %+v", ok, info2)
	}
	if res := client.LookupBatch(ctx, map[string]struct{}{"1.1.1.1": {}}, false); res["1.1.1.1"].CountryCode != "AU" {
		t.Fatalf("expected LookupBatch L1 hit, got %+v", res)
	}
	if got := cache.getCalls.Load(); got != 1 {
		t.Fatalf("expected repeated lookups to hit L1 without extra GetJSON calls, got %d", got)
	}

	// 2. Failed provider lookup populates negative L1 cache; repeated lookups skip provider until forceRefresh.
	if res, ok := client.LookupClient(ctx, "9.9.9.9", "US"); !ok || res.CountryCode != "US" {
		t.Fatalf("expected CF-IPCountry fallback on miss, got ok=%v %+v", ok, res)
	}
	if _, ok := client.LookupClient(ctx, "9.9.9.9", ""); ok {
		t.Fatalf("expected repeated LookupClient to hit negative cache without external call")
	}
	if got := failCalls.Load(); got != 1 {
		t.Fatalf("expected 1 upstream call across repeated missed lookups, got %d", got)
	}

	// forceRefresh bypasses negative L1 cache and populates positive result.
	refreshed := client.LookupBatch(ctx, map[string]struct{}{"9.9.9.9": {}}, true)
	if refreshed["9.9.9.9"].CountryCode != "CH" || refreshed["9.9.9.9"].ASN != "AS19281" {
		t.Fatalf("expected forceRefresh batch lookup to populate CH/AS19281, got %+v", refreshed)
	}
	if res, ok := client.LookupClient(ctx, "9.9.9.9", ""); !ok || res.CountryCode != "CH" {
		t.Fatalf("expected subsequent LookupClient to serve CH from positive L1, got ok=%v %+v", ok, res)
	}
}
