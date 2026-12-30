package api_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func extractPortalPayload(t *testing.T, htmlBody string) map[string]any {
	t.Helper()
	const marker = `<script id="__MIHUB_PORTAL_DATA__" type="application/json">`
	start := strings.Index(htmlBody, marker)
	if start < 0 {
		t.Fatalf("portal payload marker not found in HTML")
	}
	rest := htmlBody[start+len(marker):]
	end := strings.Index(rest, `</script>`)
	if end < 0 {
		t.Fatalf("portal payload closing script tag not found")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(rest[:end]), &payload); err != nil {
		t.Fatalf("unmarshal portal payload: %v", err)
	}
	return payload
}

func TestProfileExpiresAtTrafficNodeAndPortal(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Create a manual node (no remote airport traffic header)
	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "US-Manual-1",
		"url":  "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#US-Manual-1",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d %+v", code, nodeRes)
	}
	nodeID := nodeRes["data"].(map[string]any)["id"].(string)

	// Enable virtual traffic/expiry info nodes
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"enableTrafficNode":   true,
		"subFetchMinInterval": 0,
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	// Create route plan + user expiring in 3 days (<=7 days => "即将到期")
	cst := time.FixedZone("UTC+8", 8*3600)
	expSoon := time.Now().In(cst).AddDate(0, 0, 3)
	expSoonDate := expSoon.Format("2006-01-02")
	expSoonMs := time.Date(expSoon.Year(), expSoon.Month(), expSoon.Day(), 23, 59, 59, 0, cst).UnixMilli()

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "EUSA",
		"manualNodes": []string{nodeID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	code, userRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":           "EUSA User",
		"kind":            "standard",
		"token":           "eusa",
		"hideTrafficInfo": false,
		"expiresAt":       expSoonMs,
		"planId":          profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, userRes)
	}
	userID := userRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// 1. Fetch nodes: virtual expiry node should appear, and Subscription-Userinfo header should contain expire
	reqNodes, _ := http.NewRequest(http.MethodGet, base+"/sub/eusa?target=nodes", nil)
	reqNodes.Header.Set("User-Agent", "v2rayN/7.23")
	respNodes, err := http.DefaultClient.Do(reqNodes)
	if err != nil {
		t.Fatalf("GET nodes: %v", err)
	}
	nodesBodyBytes, _ := io.ReadAll(respNodes.Body)
	respNodes.Body.Close()
	nodesBody := string(nodesBodyBytes)

	expectedNodeName := "到期时间 " + expSoonDate
	if !strings.Contains(nodesBody, url.PathEscape(expectedNodeName)) {
		t.Fatalf("expected virtual expiry node %q in nodes output, got:\n%s", expectedNodeName, nodesBody)
	}
	userInfoHdr := respNodes.Header.Get("Subscription-Userinfo")
	if !strings.Contains(userInfoHdr, "expire=") || strings.Contains(userInfoHdr, "expire=0") {
		t.Fatalf("expected non-zero expire in Subscription-Userinfo header, got %q", userInfoHdr)
	}

	// 2. Fetch Clash YAML: virtual expiry node should appear in proxies
	reqClash, _ := http.NewRequest(http.MethodGet, base+"/sub/eusa?target=clash", nil)
	reqClash.Header.Set("User-Agent", "clash-verge/v2.4.3")
	respClash, err := http.DefaultClient.Do(reqClash)
	if err != nil {
		t.Fatalf("GET clash: %v", err)
	}
	clashBodyBytes, _ := io.ReadAll(respClash.Body)
	respClash.Body.Close()
	if !strings.Contains(string(clashBodyBytes), expectedNodeName) {
		t.Fatalf("expected virtual expiry node %q in Clash output, got:\n%s", expectedNodeName, string(clashBodyBytes))
	}

	// 3. Browser portal: expireText should show date, expireStatus should be "即将到期", nodeCount should stay 1 (excluding virtual node)
	reqPortal, _ := http.NewRequest(http.MethodGet, base+"/sub/eusa", nil)
	reqPortal.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36")
	respPortal, err := http.DefaultClient.Do(reqPortal)
	if err != nil {
		t.Fatalf("GET portal: %v", err)
	}
	portalBodyBytes, _ := io.ReadAll(respPortal.Body)
	respPortal.Body.Close()
	portal := extractPortalPayload(t, string(portalBodyBytes))
	if portal["expireText"] != expSoonDate {
		t.Fatalf("expected portal expireText=%q, got %#v", expSoonDate, portal["expireText"])
	}
	if portal["expireStatus"] != "即将到期" {
		t.Fatalf("expected portal expireStatus=%q, got %#v", "即将到期", portal["expireStatus"])
	}
	if portal["nodeCount"].(float64) != 1 {
		t.Fatalf("expected portal nodeCount=1 (excluding virtual node), got %#v", portal["nodeCount"])
	}

	// 4. Update expiresAt to 30 days later => expireStatus should be "" (normal)
	expFar := time.Now().In(cst).AddDate(0, 0, 30)
	expFarDate := expFar.Format("2006-01-02")
	expFarMs := time.Date(expFar.Year(), expFar.Month(), expFar.Day(), 23, 59, 59, 0, cst).UnixMilli()
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+userID, map[string]any{
		"expiresAt": expFarMs,
	})
	if code != http.StatusOK {
		t.Fatalf("patch expiresAt far failed: %d", code)
	}
	respPortal2, err := http.DefaultClient.Do(reqPortal)
	if err != nil {
		t.Fatalf("GET portal far: %v", err)
	}
	portalBody2, _ := io.ReadAll(respPortal2.Body)
	respPortal2.Body.Close()
	portal2 := extractPortalPayload(t, string(portalBody2))
	if portal2["expireText"] != expFarDate || portal2["expireStatus"] != "" {
		t.Fatalf("expected far portal expireText=%q expireStatus=\"\", got %#v / %#v", expFarDate, portal2["expireText"], portal2["expireStatus"])
	}
}

func TestServerMinFetchIntervalCacheStrictAndNotificationSuppression(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	var upstreamCalls atomic.Int32
	rawNodes := "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#HK-Node1"
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Subscription-Userinfo", "upload=1073741824; download=2147483648; total=10737418240; expire=4102444800")
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(rawNodes))))
	}))
	defer upstreamSrv.Close()

	// Configure global 15-minute cooldown in cache mode + enableAccessLog + enableTrafficNode
	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"subFetchMinInterval": 15,
		"subFetchLimitMode":   "cache",
		"enableAccessLog":     true,
		"enableTrafficNode":   true,
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "TestSub",
		"url":  upstreamSrv.URL + "/sub",
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, subRes)
	}
	subID := subRes["data"].(map[string]any)["id"].(string)

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "CooldownProf",
		"subscriptions": []string{subID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	code, cdUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":           "CooldownUser",
		"kind":            "public",
		"token":           "cdprof",
		"hideTrafficInfo": false,
		"planId":          profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create public user failed: %d %+v", code, cdUserRes)
	}
	cdUserID := cdUserRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	fetchSub := func(query string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/sub/cdprof"+query, nil)
		req.Header.Set("User-Agent", "v2rayN/7.23")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET sub: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(b)
	}

	// 1. First pull: fetches upstream, generates traffic + expire nodes, increments usedCount to 1
	resp1, body1 := fetchSub("?target=nodes")
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("first pull status=%d body=%s", resp1.StatusCode, body1)
	}
	if resp1.Header.Get("X-MiHub-Rate-Limit") != "" {
		t.Fatalf("unexpected rate limit header on first pull: %q", resp1.Header.Get("X-MiHub-Rate-Limit"))
	}
	if !strings.Contains(body1, url.PathEscape("流量剩余 7.00 GB")) {
		t.Fatalf("expected virtual remaining traffic node in output, got:\n%s", body1)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", upstreamCalls.Load())
	}

	// Wait briefly for async access log goroutine
	time.Sleep(150 * time.Millisecond)

	getDownloadCount := func() int {
		_, membersRes := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
		for _, raw := range membersRes["data"].([]any) {
			m := raw.(map[string]any)
			mem := m["member"].(map[string]any)
			if mem["id"] == cdUserID {
				if subMap, ok := m["subscription"].(map[string]any); ok {
					if v, ok := subMap["usedCount"].(float64); ok {
						return int(v)
					}
				}
			}
		}
		return 0
	}
	getAccessLogCount := func() int {
		_, logsRes := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all", nil)
		if pageMap, ok := logsRes["data"].(map[string]any); ok {
			if tot, ok := pageMap["total"].(float64); ok {
				return int(tot)
			}
		}
		return 0
	}

	if dc := getDownloadCount(); dc != 1 {
		t.Fatalf("expected downloadCount=1 after first pull, got %d", dc)
	}
	if lc := getAccessLogCount(); lc != 1 {
		t.Fatalf("expected 1 access log after first pull, got %d", lc)
	}

	// 2. Repeat pulls inside 15-minute cooldown in cache mode:
	//    - returns 200 OK with X-Cache-Status: HIT and X-MiHub-Rate-Limit: cache
	//    - does NOT hit upstream
	//    - does NOT increment downloadCount or append access logs
	for i := 0; i < 3; i++ {
		respHit, _ := fetchSub("?target=nodes")
		if respHit.StatusCode != http.StatusOK {
			t.Fatalf("cooldown pull #%d status=%d", i, respHit.StatusCode)
		}
		if respHit.Header.Get("X-Cache-Status") != "HIT" || respHit.Header.Get("X-MiHub-Rate-Limit") != "cache" {
			t.Fatalf("expected HIT + cache rate-limit headers, got cache=%q rl=%q",
				respHit.Header.Get("X-Cache-Status"), respHit.Header.Get("X-MiHub-Rate-Limit"))
		}
	}
	time.Sleep(150 * time.Millisecond)
	if upstreamCalls.Load() != 1 {
		t.Fatalf("expected upstream calls to stay 1 during cooldown, got %d", upstreamCalls.Load())
	}
	if dc := getDownloadCount(); dc != 1 {
		t.Fatalf("expected downloadCount to stay 1 during cooldown, got %d", dc)
	}
	if lc := getAccessLogCount(); lc != 1 {
		t.Fatalf("expected access log count to stay 1 during cooldown, got %d", lc)
	}

	// 2b. Different client format (?target=clash) from the same IP has its own cooldown bucket:
	//     first clash pull records a log & downloadCount, second clash pull hits cache cooldown.
	respClash1, _ := fetchSub("?target=clash")
	if respClash1.StatusCode != http.StatusOK || respClash1.Header.Get("X-MiHub-Rate-Limit") != "" {
		t.Fatalf("expected first clash pull to bypass nodes cooldown, got status=%d rl=%q",
			respClash1.StatusCode, respClash1.Header.Get("X-MiHub-Rate-Limit"))
	}
	respClash2, _ := fetchSub("?target=clash")
	if respClash2.StatusCode != http.StatusOK || respClash2.Header.Get("X-MiHub-Rate-Limit") != "cache" {
		t.Fatalf("expected second clash pull to hit cache cooldown, got status=%d rl=%q",
			respClash2.StatusCode, respClash2.Header.Get("X-MiHub-Rate-Limit"))
	}
	time.Sleep(150 * time.Millisecond)
	if upstreamCalls.Load() != 1 {
		t.Fatalf("expected upstream calls to stay 1 across formats, got %d", upstreamCalls.Load())
	}
	if dc := getDownloadCount(); dc != 2 {
		t.Fatalf("expected downloadCount=2 (1 nodes + 1 clash), got %d", dc)
	}
	if lc := getAccessLogCount(); lc != 2 {
		t.Fatalf("expected 2 access logs (1 nodes + 1 clash), got %d", lc)
	}

	// 3. Switch to strict mode (PATCH /api/settings clears sub_fetch_guard: and node caches):
	//    - first pull succeeds and starts strict cooldown for nodes
	//    - second nodes pull returns 429 with Retry-After in seconds (~900s for 15 minutes)
	//    - a different client format (?target=clash) on the same IP is NOT blocked by nodes' 429
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"subFetchLimitMode": "strict",
	})
	if code != http.StatusOK {
		t.Fatalf("patch strict mode failed: %d", code)
	}
	respStrictFirst, _ := fetchSub("?target=nodes")
	if respStrictFirst.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on first pull after settings change cleared guard, got %d", respStrictFirst.StatusCode)
	}
	respStrict, _ := fetchSub("?target=nodes")
	if respStrict.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 in strict mode during cooldown, got %d", respStrict.StatusCode)
	}
	if respStrict.Header.Get("X-MiHub-Rate-Limit") != "strict" {
		t.Fatalf("expected X-MiHub-Rate-Limit: strict, got %q", respStrict.Header.Get("X-MiHub-Rate-Limit"))
	}
	respStrictForce, _ := fetchSub("?target=nodes&refresh=1")
	if respStrictForce.StatusCode != http.StatusTooManyRequests || respStrictForce.Header.Get("X-MiHub-Rate-Limit") != "strict" {
		t.Fatalf("expected 429 strict for ?refresh=1 during cooldown, got %d rate=%q", respStrictForce.StatusCode, respStrictForce.Header.Get("X-MiHub-Rate-Limit"))
	}
	retryAfter, err := strconv.Atoi(respStrict.Header.Get("Retry-After"))
	if err != nil || retryAfter < 800 || retryAfter > 900 {
		t.Fatalf("expected Retry-After near 900 seconds (15 minutes), got %q (err=%v)", respStrict.Header.Get("Retry-After"), err)
	}
	respStrictClash, _ := fetchSub("?target=clash")
	if respStrictClash.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for clash on same IP while nodes is in strict 429, got %d", respStrictClash.StatusCode)
	}

	// 4. User fetchMinInterval=0 explicitly disables cooldown even when global is 15
	//    (PATCH /api/members invalidates node caches & guards, so this pull fetches upstream -> count=3)
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+cdUserID, map[string]any{
		"fetchMinInterval": 0,
	})
	if code != http.StatusOK {
		t.Fatalf("patch user fetchMinInterval=0 failed: %d", code)
	}
	respDisabled, _ := fetchSub("?target=nodes")
	if respDisabled.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when user fetchMinInterval=0 disables strict cooldown, got %d", respDisabled.StatusCode)
	}
	if respDisabled.Header.Get("X-MiHub-Rate-Limit") != "" {
		t.Fatalf("expected no rate-limit header when disabled, got %q", respDisabled.Header.Get("X-MiHub-Rate-Limit"))
	}
	if upstreamCalls.Load() != 3 {
		t.Fatalf("expected upstream calls=3 after user patch + pull, got %d", upstreamCalls.Load())
	}

	// 5. Force refresh (?refresh=1) re-fetches upstream -> count=4
	respForce, _ := fetchSub("?target=nodes&refresh=1")
	if respForce.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on force refresh, got %d", respForce.StatusCode)
	}
	if upstreamCalls.Load() != 4 {
		t.Fatalf("expected upstream calls=4 after force refresh, got %d (fmt=%s)", upstreamCalls.Load(), fmt.Sprint(respForce.Header))
	}
}
