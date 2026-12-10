package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/netutil"
)

func startBatch2App(t *testing.T) *app.MasterApp {
	t.Helper()
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte(`<!DOCTYPE html><html><head><title>MiHub</title></head><body><div id="app">SPA</div></body></html>`)},
	}
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
		StaticFS:      staticFS,
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	})
	return instance
}

func TestBatch2SubscriptionPipelinePortalToolsAndPreview(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Upstream mock server returning 2 real VLESS/Trojan nodes + Subscription-Userinfo
	var failUpstream atomic.Bool
	rawNodes := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#HK-Node1",
		"trojan://pass123@1.1.1.1:443#US-Node2",
	}, "\n")
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			http.Error(w, "upstream maintenance", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=10000; expire=4102444800")
		w.Header().Set("Content-Disposition", `attachment; filename="MyAirport"`)
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(rawNodes))))
	}))
	defer upstreamSrv.Close()

	// 1. Verify SSRF rejects non-GitHub URL on /api/fetch-external-url with default security
	code, ssrfRes := doAdminJSON(t, base, http.MethodPost, "/api/fetch-external-url", map[string]any{
		"url": "https://evil.example.com/rules.ini",
	})
	if code != http.StatusBadRequest || ssrfRes["success"] != false {
		t.Fatalf("expected 400 SSRF allowlist rejection on /api/fetch-external-url, got %d %+v", code, ssrfRes)
	}

	// Enable local test upstream hook for simulated upstream server fetches
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	// 2. Configure custom sub path & create remote subscription (with protective cache) + public profile
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken": "mysub",
	})
	if code != http.StatusOK {
		t.Fatalf("settings patch failed: %d", code)
	}

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name":            "MockAirport",
		"url":             upstreamSrv.URL + "/sub",
		"enableNodeCache": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, subRes)
	}
	subID := subRes["data"].(map[string]any)["id"].(string)

	// Test /api/node-count & /api/batch-update-nodes (runtime-only, does NOT bump configVersion)
	code, ncRes := doAdminJSON(t, base, http.MethodPost, "/api/node-count", map[string]any{
		"url":            upstreamSrv.URL + "/sub",
		"subscriptionId": subID,
	})
	if code != http.StatusOK || ncRes["data"].(map[string]any)["nodeCount"].(float64) != 2 {
		t.Fatalf("node_count failed: %d %+v", code, ncRes)
	}

	code, batchRes := doAdminJSON(t, base, http.MethodPost, "/api/batch-update-nodes", map[string]any{
		"subscriptionIds": []string{subID},
	})
	if code != http.StatusOK || batchRes["summary"].(map[string]any)["successfulUpdates"].(float64) != 1 {
		t.Fatalf("batch_update_nodes failed: %d %+v", code, batchRes)
	}

	// Confirm configVersion remained 1 after runtime node_count & batch_update_nodes
	_, dataAfterBatch := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	for _, raw := range dataAfterBatch["resources"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == subID && m["configVersion"].(float64) != 1 {
			t.Fatalf("runtime update bumped configVersion: %+v", m)
		}
	}

	// Create public profile linking the subscription
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "MainVIP",
		"linkId":        "vip",
		"isPublic":      true,
		"subscriptions": []string{subID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	// 3. Dynamic subscription Clash YAML output + headers
	reqClash, _ := http.NewRequest(http.MethodGet, base+"/mysub/vip?target=clash", nil)
	reqClash.Header.Set("User-Agent", "clash-verge/v2.4.3")
	respClash, err := http.DefaultClient.Do(reqClash)
	if err != nil {
		t.Fatalf("GET /mysub/vip?target=clash: %v", err)
	}
	clashBody, _ := io.ReadAll(respClash.Body)
	respClash.Body.Close()
	if respClash.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 Clash YAML, got %d: %s", respClash.StatusCode, clashBody)
	}
	if !strings.Contains(string(clashBody), "proxies:") || !strings.Contains(string(clashBody), "HK-Node1") {
		t.Fatalf("unexpected Clash YAML output: %s", clashBody)
	}
	if respClash.Header.Get("Subscription-Userinfo") == "" ||
		respClash.Header.Get("Profile-Update-Interval") == "" ||
		!strings.Contains(respClash.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("missing expected subscription headers: %+v", respClash.Header)
	}

	// 4. Protective cache fallback: break upstream -> force refresh still serves cached nodes cleanly!
	failUpstream.Store(true)
	reqFallback, _ := http.NewRequest(http.MethodGet, base+"/mysub/vip?target=nodes&refresh=1", nil)
	reqFallback.Header.Set("User-Agent", "v2rayN/7.23")
	respFallback, err := http.DefaultClient.Do(reqFallback)
	if err != nil {
		t.Fatalf("GET fallback nodes: %v", err)
	}
	fbBody, _ := io.ReadAll(respFallback.Body)
	respFallback.Body.Close()
	if respFallback.StatusCode != http.StatusOK || !strings.Contains(string(fbBody), "HK-Node1") {
		t.Fatalf("expected protective cache fallback nodes, got %d: %s", respFallback.StatusCode, fbBody)
	}
	if respFallback.Header.Get("X-Cache-Status") != "HIT" {
		t.Fatalf("expected X-Cache-Status: HIT on protective cache fallback, got %q", respFallback.Header.Get("X-Cache-Status"))
	}

	// 5. Browser UA serves Portal HTML injecting __MIHUB_PORTAL_DATA__ and no-referrer
	reqPortal, _ := http.NewRequest(http.MethodGet, base+"/mysub/vip", nil)
	reqPortal.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36")
	respPortal, err := http.DefaultClient.Do(reqPortal)
	if err != nil {
		t.Fatalf("GET portal: %v", err)
	}
	portalBody, _ := io.ReadAll(respPortal.Body)
	respPortal.Body.Close()
	if respPortal.StatusCode != http.StatusOK ||
		!strings.Contains(string(portalBody), `<script id="__MIHUB_PORTAL_DATA__"`) ||
		!strings.Contains(string(portalBody), `<meta name="referrer" content="no-referrer" />`) {
		t.Fatalf("expected injected portal HTML, got %d: %s", respPortal.StatusCode, portalBody)
	}

	// 6. Expired profile returns fake expired Trojan node
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"expiresAt": "2020-01-01",
	})
	if code != http.StatusOK {
		t.Fatalf("patch expiresAt failed: %d", code)
	}
	reqExp, _ := http.NewRequest(http.MethodGet, base+"/mysub/vip?target=nodes", nil)
	reqExp.Header.Set("User-Agent", "v2rayN/7.23")
	respExp, _ := http.DefaultClient.Do(reqExp)
	expBody, _ := io.ReadAll(respExp.Body)
	respExp.Body.Close()
	if !strings.Contains(string(expBody), "00000000-0000-0000-0000-000000000000@127.0.0.1:443") {
		t.Fatalf("expected expired dummy trojan node, got: %s", expBody)
	}

	// 7. Auxiliary tools: /api/parse-subscription & /api/subconverter-config
	code, parseRes := doAdminJSON(t, base, http.MethodPost, "/api/parse-subscription", map[string]any{
		"content": rawNodes,
	})
	if code != http.StatusOK || parseRes["data"].(map[string]any)["totalCount"].(float64) != 2 {
		t.Fatalf("parse_subscription failed: %d %+v", code, parseRes)
	}
	respIni, err := http.Get(base + "/api/subconverter-config?selectedRules=minimal")
	if err != nil || respIni.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/subconverter-config failed: %v", err)
	}
	iniBytes, _ := io.ReadAll(respIni.Body)
	respIni.Body.Close()
	if !strings.Contains(string(iniBytes), "[custom]") || !strings.Contains(string(iniBytes), "custom_proxy_group=") {
		t.Fatalf("unexpected subconverter ini: %s", iniBytes)
	}

	// 8. Public preview + 20 req/min rate limit
	for i := 1; i <= 21; i++ {
		r, err := http.Post(base+"/api/public/preview", "application/json", bytes.NewBufferString(`{"profileId":"vip"}`))
		if err != nil {
			t.Fatalf("public preview #%d failed: %v", i, err)
		}
		if i == 1 {
			var previewBody map[string]any
			if err := json.NewDecoder(r.Body).Decode(&previewBody); err != nil {
				r.Body.Close()
				t.Fatalf("decode public preview #1 failed: %v", err)
			}
			stats, ok := previewBody["stats"].(map[string]any)
			if !ok || stats["protocols"] == nil || stats["regions"] == nil {
				r.Body.Close()
				t.Fatalf("expected stats.protocols and stats.regions in public preview response, got %+v", previewBody)
			}
		}
		r.Body.Close()
		if i <= 20 && r.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on preview #%d, got %d", i, r.StatusCode)
		}
		if i == 21 {
			if r.StatusCode != http.StatusTooManyRequests ||
				r.Header.Get("X-MiHub-Rate-Limit") != "public-preview" ||
				r.Header.Get("Retry-After") == "" {
				t.Fatalf("expected 429 rate limit headers on preview #21, got %d %+v", r.StatusCode, r.Header)
			}
		}
	}
}

func TestBatch2NativeTcpingInspectAndPageAccessControl(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Create a manual node to test runtime latency persistence without configVersion bump
	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "LocalTest",
		"url":  "trojan://pw@8.8.8.8:443#LocalTest",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d", code)
	}
	nodeID := nodeRes["data"].(map[string]any)["id"].(string)

	// 1. Default SSRF policy blocks private/loopback targets in tcping
	code, ssrfTcping := doAdminJSON(t, base, http.MethodPost, "/api/nodes/tcping", map[string]any{
		"targets": []map[string]any{
			{"id": "loop", "host": "127.0.0.1", "port": 80},
			{"id": "priv", "host": "10.0.0.1", "port": 443},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("tcping SSRF call failed: %d", code)
	}
	resMap := ssrfTcping["results"].(map[string]any)
	if resMap["loop"].(map[string]any)["message"] != "Private or restricted address" ||
		resMap["priv"].(map[string]any)["message"] != "Private or restricted address" {
		t.Fatalf("expected private/loopback addresses blocked in tcping, got %+v", resMap)
	}

	// 2. Native TCPing against real local net.Listen TCP listener + runtime persist
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	// Mock DoH + IP-API servers for /api/nodes/inspect
	dohSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "104.16.1.1"}},
		})
	}))
	defer dohSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"status": "success", "query": "104.16.1.1", "countryCode": "US", "country": "United States", "as": "AS13335 Cloudflare, Inc.", "org": "Cloudflare", "isp": "Cloudflare"},
			{"status": "success", "query": "223.5.5.5", "countryCode": "CN", "country": "China", "as": "AS37963 Alibaba", "org": "Alibaba", "isp": "Alibaba"},
		})
	}))
	defer ipAPISrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}, AllowPrivateTcping: true, DoHEndpoint: dohSrv.URL, IPAPIEndpoint: ipAPISrv.URL})

	code, liveTcping := doAdminJSON(t, base, http.MethodPost, "/api/nodes/tcping", map[string]any{
		"persist": true,
		"targets": []map[string]any{
			{"id": nodeID, "host": "127.0.0.1", "port": tcpPort},
		},
	})
	if code != http.StatusOK || liveTcping["persistedCount"].(float64) != 1 {
		t.Fatalf("expected live tcping persisted=1, got %d %+v", code, liveTcping)
	}
	entry := liveTcping["results"].(map[string]any)[nodeID].(map[string]any)
	if entry["status"] != "ok" || entry["latency"].(float64) < 1 || entry["mode"] != "tcping" {
		t.Fatalf("unexpected live tcping result: %+v", entry)
	}
	// Confirm persisted probe did NOT bump configVersion and stored under m["probe"]
	_, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	for _, raw := range dataRes["resources"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == nodeID {
			probeObj, _ := m["probe"].(map[string]any)
			if m["configVersion"].(float64) != 1 || probeObj["status"] != "ok" || probeObj["mode"] != "tcping" {
				t.Fatalf("expected configVersion=1 & probe.status=ok after tcping persist, got %+v", m)
			}
		}
	}

	// 3. /api/nodes/inspect CDN & Relay classification + persistence to node.network
	code, inspectRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes/inspect", map[string]any{
		"nodes": []map[string]any{
			{"id": nodeID, "url": "trojan://pw@8.8.8.8:443#LocalTest"},
			{"id": "n-cdn", "url": "vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?type=ws#CDN"},
			{"id": "n-relay", "url": "trojan://pass@223.5.5.5:443#Relay"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("nodes/inspect failed: %d %+v", code, inspectRes)
	}
	insp := inspectRes["results"].(map[string]any)
	if insp["n-cdn"].(map[string]any)["networkType"] != "cdn" || insp["n-cdn"].(map[string]any)["cdnProvider"] != "Cloudflare" {
		t.Fatalf("expected CDN classification, got %+v", insp["n-cdn"])
	}
	if insp["n-cdn"].(map[string]any)["flag"] != "🇺🇸" || insp["n-cdn"].(map[string]any)["country"] != "美国" {
		t.Fatalf("expected localized country and flag for US node, got %+v", insp["n-cdn"])
	}
	if insp["n-relay"].(map[string]any)["networkType"] != "relay" || insp["n-relay"].(map[string]any)["isRelay"] != true {
		t.Fatalf("expected CN relay classification, got %+v", insp["n-relay"])
	}

	// Verify nodeID persisted network without bumping configVersion, and URL change clears probe & network
	_, dataResAfterInspect := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	for _, raw := range dataResAfterInspect["resources"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == nodeID {
			if m["configVersion"].(float64) != 1 || m["network"] == nil || m["probe"] == nil {
				t.Fatalf("expected configVersion=1 and persisted probe+network, got %+v", m)
			}
		}
	}
	code, patchRes := doAdminJSON(t, base, http.MethodPatch, "/api/nodes/"+nodeID, map[string]any{
		"name":          "LocalTest",
		"url":           "trojan://pw@1.1.1.1:443#LocalTest",
		"configVersion": 1,
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH node failed: %d %+v", code, patchRes)
	}
	patchedData := patchRes["data"].(map[string]any)
	if patchedData["probe"] != nil || patchedData["network"] != nil {
		t.Fatalf("expected URL change to clear probe & network, got probe=%v network=%v", patchedData["probe"], patchedData["network"])
	}

	// 4. L7 EvaluatePageAccess: custom panel base path + disguise 302 redirect
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"panelBasePath": "/secret-gate",
		"disguise": map[string]any{
			"pageType":    "redirect",
			"redirectUrl": "https://example.org/",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("patch disguise settings failed: %d", code)
	}

	noRedirClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// Unlisted, legacy /login, and default /panel/* paths should now trigger 302 disguise redirect
	for _, blocked := range []string{"/panel", "/panel/login", "/secret-gate/login", "/unknown"} {
		rBlocked, _ := noRedirClient.Get(base + blocked)
		rBlocked.Body.Close()
		if rBlocked.StatusCode != http.StatusFound || rBlocked.Header.Get("Location") != "https://example.org/" {
			t.Fatalf("expected %s blocked with 302 redirect once custom panelBasePath active, got %d (%q)", blocked, rBlocked.StatusCode, rBlocked.Header.Get("Location"))
		}
	}
	// /secret-gate and /secret-gate/ must return 200 SPA so admin is never locked out
	for _, allowed := range []string{"/secret-gate", "/secret-gate/"} {
		rAllowed, _ := noRedirClient.Get(base + allowed)
		rAllowed.Body.Close()
		if rAllowed.StatusCode != http.StatusOK {
			t.Fatalf("expected active custom panel path %s to return 200, got %d", allowed, rAllowed.StatusCode)
		}
	}
}
