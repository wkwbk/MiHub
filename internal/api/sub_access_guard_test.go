package api_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
)

func TestSubscriptionClientWhitelistAndCnCloudBlock(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Mock ip-api batch endpoint for deterministic IP/ASN classification.
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ips []string
		_ = json.NewDecoder(r.Body).Decode(&ips)
		rows := make([]map[string]any, 0, len(ips))
		for _, ip := range ips {
			switch ip {
			case "118.126.124.7":
				rows = append(rows, map[string]any{
					"status":      "success",
					"query":       ip,
					"countryCode": "CN",
					"country":     "China",
					"city":        "Shenzhen",
					"as":          "AS45090 Shenzhen Tencent Computer Systems Company Limited",
					"org":         "Tencent Cloud Computing",
					"isp":         "Shenzhen Tencent Computer Systems Company Limited",
				})
			case "106.61.241.138":
				rows = append(rows, map[string]any{
					"status":      "success",
					"query":       ip,
					"countryCode": "CN",
					"country":     "China",
					"city":        "Kunming",
					"as":          "AS4134 CHINANET-BACKBONE",
					"org":         "CHINANET YunNan",
					"isp":         "China Telecom",
				})
			case "43.132.10.20":
				rows = append(rows, map[string]any{
					"status":      "success",
					"query":       ip,
					"countryCode": "HK",
					"country":     "Hong Kong",
					"city":        "Hong Kong",
					"as":          "AS132203 Tencent Building, Kejizhongyi Avenue",
					"org":         "Tencent Cloud",
					"isp":         "Tencent Cloud",
				})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rows)
	}))
	defer geoSrv.Close()
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}, AllowPrivateTcping: true, IPAPIEndpoint: geoSrv.URL})

	// Seed a manual node and enable whitelist + browser access + CN cloud IP block.
	code, res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "TestNode",
		"url":  "vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443?security=tls#TestNode",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d %+v", code, res)
	}

	nodeID := res["data"].(map[string]any)["id"].(string)

	code, res = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"allowBrowserSubAccess":  true,
		"blockCrawlerSubAccess":  true,
		"subClientWhitelistOnly": true,
		"blockCnCloudSubAccess":  true,
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d %+v", code, res)
	}
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "GuardPlan",
		"enabled":     true,
		"manualNodes": []string{nodeID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)
	code, guardUserRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "guard@example.com",
		"token":  "guardtok",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, guardUserRes)
	}

	fetch := func(ua, ip, accept string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/sub/guardtok", nil)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if ip != "" {
			req.Header.Set("X-Real-IP", ip)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		_, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}

	// 1. python-requests from China Telecom residential IP -> blocked by whitelist
	if sc := fetch("python-requests/2.27.1", "106.61.241.138", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for python-requests under whitelist mode, got %d", sc)
	}

	// 2. curl and empty UA -> blocked by whitelist
	if sc := fetch("curl/8.5.0", "106.61.241.138", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for curl under whitelist mode, got %d", sc)
	}
	if sc := fetch("", "106.61.241.138", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for empty UA under whitelist mode, got %d", sc)
	}

	// 3. Known proxy client from China Telecom residential IP -> allowed
	if sc := fetch("clash-verge/v2.0.0", "106.61.241.138", ""); sc != http.StatusOK {
		t.Fatalf("expected 200 for clash-verge from residential IP, got %d", sc)
	}

	// 4. Normal browser from China Telecom residential IP -> allowed (portal)
	if sc := fetch("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36", "106.61.241.138", "text/html"); sc != http.StatusOK {
		t.Fatalf("expected 200 for normal browser from residential IP, got %d", sc)
	}

	// 5. WeChat in-app browser from residential IP -> still blocked by crawler guard
	if sc := fetch("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 MicroMessenger/8.0.47", "106.61.241.138", "text/html"); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for WeChat UA, got %d", sc)
	}

	// 6. Spoofed Clash UA from Tencent Cloud CN IP -> blocked by CN cloud guard
	if sc := fetch("clash-verge/v2.0.0", "118.126.124.7", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for Tencent Cloud CN IP even with Clash UA, got %d", sc)
	}

	// 7. Normal browser UA from Tencent Cloud CN IP -> blocked by CN cloud guard
	if sc := fetch("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36", "118.126.124.7", "text/html"); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for Tencent Cloud CN IP even with browser UA, got %d", sc)
	}

	// 8. Known proxy client from overseas Tencent Cloud HK IP -> allowed
	if sc := fetch("clash-verge/v2.0.0", "43.132.10.20", ""); sc != http.StatusOK {
		t.Fatalf("expected 200 for overseas HK cloud proxy IP, got %d", sc)
	}

	// 9. Exclave and v2rayNG (including v2rayNG with text/html Accept) under whitelist + allowBrowser=false -> 200 valid Base64
	if code, res = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"allowBrowserSubAccess": false,
	}); code != http.StatusOK {
		t.Fatalf("patch allowBrowserSubAccess failed: %d %+v", code, res)
	}

	for _, tc := range []struct {
		ua     string
		accept string
	}{
		{ua: "Exclave/0.17.80", accept: ""},
		{ua: "v2rayNG/2.4.5", accept: ""},
		{ua: "v2rayNG/1.10.32", accept: "text/html, */*"},
	} {
		req, _ := http.NewRequest(http.MethodGet, base+"/sub/guardtok", nil)
		req.Header.Set("User-Agent", tc.ua)
		req.Header.Set("X-Real-IP", "106.61.241.138")
		if tc.accept != "" {
			req.Header.Set("Accept", tc.accept)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s request failed: %v", tc.ua, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", tc.ua, resp.StatusCode)
		}
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || !strings.Contains(string(decoded), "vless://") {
			t.Fatalf("expected valid base64 vless node for %s, err=%v decoded=%q", tc.ua, decErr, string(decoded))
		}
	}

	// 10. Rejected requests record structured reason and ua in HTTP logs without leaking headers
	if sc := fetch("python-requests/2.27.1", "106.61.241.138", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for python-requests, got %d", sc)
	}
	if sc := fetch("clash-verge/v2.0.0", "118.126.124.7", ""); sc != http.StatusNotFound {
		t.Fatalf("expected 404 for CN cloud IP, got %d", sc)
	}
	reqMissing, _ := http.NewRequest(http.MethodGet, base+"/sub/p_missing_token_123", nil)
	reqMissing.Header.Set("User-Agent", "v2rayNG/2.4.5")
	reqMissing.Header.Set("X-Real-IP", "106.61.241.138")
	respMissing, err := http.DefaultClient.Do(reqMissing)
	if err != nil {
		t.Fatalf("missing profile request failed: %v", err)
	}
	_, _ = io.ReadAll(respMissing.Body)
	respMissing.Body.Close()
	if respMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing profile, got %d", respMissing.StatusCode)
	}

	logsRes := inst.LogManager().Query(logging.QueryOptions{Module: "http", Limit: 50})
	findRejectLog := func(path, wantReason, wantUA string) bool {
		for _, ent := range logsRes.Entries {
			if ent.Attrs["path"] == path && ent.Attrs["reason"] == wantReason && ent.Attrs["ua"] == wantUA {
				return true
			}
		}
		return false
	}
	if !findRejectLog("/sub/guardtok", "client_whitelist_blocked", "python-requests/2.27.1") {
		t.Fatalf("expected client_whitelist_blocked log with ua, entries=%+v", logsRes.Entries)
	}
	if !findRejectLog("/sub/guardtok", "cn_cloud_ip_blocked", "clash-verge/v2.0.0") {
		t.Fatalf("expected cn_cloud_ip_blocked log with ua, entries=%+v", logsRes.Entries)
	}
	if !findRejectLog("/sub/p_missing_token_123", "user_not_found", "v2rayNG/2.4.5") {
		t.Fatalf("expected user_not_found log with ua, entries=%+v", logsRes.Entries)
	}
}
