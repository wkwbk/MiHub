package api_test

import (
	"encoding/base64"
	"encoding/json"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestPhase2SubscriptionPipelineAndPortalParity(t *testing.T) {
	inst := startBatch2App(t)
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	base := inst.BaseURL()

	// Upstream mock server providing subscription nodes + userinfo and a remote Clash template
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub1":
			w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1900000000")
			raw := strings.Join([]string{
				"ss://YWVzLTI1Ni1nY206cGFzcw@1.1.1.1:8388#Sub1-Keep",
				"ss://YWVzLTI1Ni1nY206cGFzcw@2.2.2.2:8388#Sub1-Drop",
				"ss://YWVzLTI1Ni1nY206cGFzcw@3.3.3.3:8388#Sub1-ChildDrop",
			}, "\n")
			_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
		case "/tpl.yaml":
			_, _ = w.Write([]byte("mixed-port: 7890\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies: []\nrules:\n  - MATCH,PROXY\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upSrv.Close()

	// Create manual node & remote subscription
	code, nRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "OldManual",
		"url":  "trojan://pass@9.9.9.9:443?sni=manual.example.com#OldManual",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d %+v", code, nRes)
	}
	manualID := nRes["data"].(map[string]any)["id"].(string)

	code, sRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name":           "UpSub",
		"url":            upSrv.URL + "/sub1",
		"excludeTraffic": true,
		"disabledNodes":  []string{"Sub1-Drop"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, sRes)
	}
	subID := sRes["data"].(map[string]any)["id"].(string)

	// Child active profile (applies its own exclude) and expired child profile (must be skipped)
	code, cRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "ChildProf",
		"linkId":        "childprof",
		"subscriptions": []any{map[string]any{"id": subID, "exclude": "ChildDrop"}},
		"operators":     []any{map[string]any{"type": "rename", "params": map[string]any{"regex": map[string]any{"enabled": true, "rules": []any{map[string]any{"pattern": "Sub1-", "replacement": "R1-", "flags": "g"}}}}}},
	})
	if code != http.StatusCreated {
		t.Fatalf("create child profile failed: %d %+v", code, cRes)
	}
	childID := cRes["data"].(map[string]any)["id"].(string)

	code, expRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":      "ExpiredChild",
		"linkId":    "expchild",
		"expiresAt": "2020-01-01T00:00:00Z",
	})
	if code != http.StatusCreated {
		t.Fatalf("create expired child failed: %d %+v", code, expRes)
	}
	expChildID := expRes["data"].(map[string]any)["id"].(string)

	// Parent profile referencing manual node + child + expired child + interval: 0
	code, pRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":                "MainProf",
		"linkId":              "mainprof",
		"manualNodes":         []string{manualID},
		"subProfiles":         []string{childID, expChildID},
		"interval":            0,
		"multiSocksEnabled":   true,
		"multiSocksStartPort": 42100,
		"multiSocksListen":    "0.0.0.0",
	})
	if code != http.StatusCreated {
		t.Fatalf("create main profile failed: %d %+v", code, pRes)
	}

	// Update settings with myToken, profileToken, portalCustomPage
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"myToken":        "tok2",
		"profileToken":   "sub2",
		"subPortalTitle": "CustomPortalTitle",
		"portalCustomPage": map[string]any{
			"hideBranding": true,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("update settings failed: %d", code)
	}

	clientNoRedir := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1) Base64 + node-order=manual-region + ?rename=OldManual@Manual-Renamed + check excludeTraffic expire preserved + interval=0 omits header
	req, _ := http.NewRequest(http.MethodGet, base+"/sub2/mainprof?target=base64&node-order=manual-region&rename=OldManual@Manual-Renamed", nil)
	req.Header.Set("User-Agent", "Shadowrocket/2100")
	resp, err := clientNoRedir.Do(req)
	if err != nil {
		t.Fatalf("base64 request error: %v", err)
	}
	body1Bytes := make([]byte, 0)
	{
		buf := make([]byte, 16384)
		n, _ := resp.Body.Read(buf)
		_ = resp.Body.Close()
		body1Bytes = buf[:n]
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on base64, got %d", resp.StatusCode)
	}
	if resp.Header.Get("Profile-Update-Interval") != "" {
		t.Fatalf("expected Profile-Update-Interval omitted when interval=0, got %q", resp.Header.Get("Profile-Update-Interval"))
	}
	if !strings.Contains(resp.Header.Get("Subscription-Userinfo"), "expire=1900000000") ||
		strings.Contains(resp.Header.Get("Subscription-Userinfo"), "total=1000") {
		t.Fatalf("expected excludeTraffic to preserve expire while excluding traffic totals, got %q", resp.Header.Get("Subscription-Userinfo"))
	}
	decoded1, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(body1Bytes)))
	if err != nil {
		t.Fatalf("decode base64 failed: %v (%s)", err, string(body1Bytes))
	}
	decStr := string(decoded1)
	if !strings.Contains(decStr, "Manual-Renamed") || !strings.Contains(decStr, "R1-Keep") ||
		strings.Contains(decStr, "Sub1-Drop") || strings.Contains(decStr, "ChildDrop") || strings.Contains(decStr, "到期") {
		t.Fatalf("unexpected decoded node list:\n%s", decStr)
	}
	lines1 := strings.Split(strings.TrimSpace(decStr), "\n")
	if len(lines1) < 2 || !strings.Contains(lines1[0], "Manual-Renamed") {
		t.Fatalf("expected manual node ordered first for node-order=manual-region, got: %v", lines1)
	}

	// 2) Portal HTML checks: real multiSocks bindings, refresh stripped from subscriptionUrl, custom title
	portalReq, _ := http.NewRequest(http.MethodGet, base+"/sub2/mainprof?refresh=1&nocache=1", nil)
	portalReq.Header.Set("User-Agent", "Mozilla/5.0 Chrome/120.0.0.0")
	portalReq.Header.Set("Accept", "text/html")
	portalResp, err := clientNoRedir.Do(portalReq)
	if err != nil {
		t.Fatalf("portal request error: %v", err)
	}
	portalBuf := make([]byte, 65536)
	pn, _ := portalResp.Body.Read(portalBuf)
	_ = portalResp.Body.Close()
	portalHTML := string(portalBuf[:pn])
	if !strings.Contains(portalHTML, "<title>CustomPortalTitle</title>") {
		t.Fatalf("expected portal <title> rewritten when hideBranding=true")
	}
	re := regexp.MustCompile(`<script id="__MIHUB_PORTAL_DATA__" type="application/json">(.*?)</script>`)
	m := re.FindStringSubmatch(portalHTML)
	if len(m) < 2 {
		t.Fatalf("expected portal JSON payload injected")
	}
	var pData map[string]any
	if err := json.Unmarshal([]byte(m[1]), &pData); err != nil {
		t.Fatalf("unmarshal portal payload failed: %v", err)
	}
	if strings.Contains(pData["subscriptionUrl"].(string), "refresh=") || strings.Contains(pData["subscriptionUrl"].(string), "nocache=") {
		t.Fatalf("expected refresh/nocache stripped from portal subscriptionUrl: %v", pData["subscriptionUrl"])
	}
	msMap := pData["multiSocks"].(map[string]any)
	if msMap["enabled"] != true || len(msMap["bindings"].([]any)) < 1 {
		t.Fatalf("expected populated multiSocks bindings in portal payload, got %+v", msMap)
	}

	// 3) Multi-socks lite + ?list=true proxy section extraction
	listReq, _ := http.NewRequest(http.MethodGet, base+"/sub2/mainprof?mode=multi-socks-lite&list=true", nil)
	listReq.Header.Set("User-Agent", "clash-verge/v1.7.7")
	listResp, err := clientNoRedir.Do(listReq)
	if err != nil {
		t.Fatalf("list request error: %v", err)
	}
	listBuf := make([]byte, 16384)
	ln, _ := listResp.Body.Read(listBuf)
	_ = listResp.Body.Close()
	listBody := string(listBuf[:ln])
	if strings.Contains(listBody, "proxy-groups:") || !strings.Contains(listBody, "Manual") {
		t.Fatalf("expected ?list=true to extract only proxy entries, got:\n%s", listBody)
	}

	// 4) Remote template caching headers (MISS -> HIT) + external 302 redirect & callback bypass
	code, tplProfRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":           "RemoteTplProf",
		"linkId":         "rtpl",
		"manualNodes":    []string{manualID},
		"transformMode":  "template",
		"templateConfig": upSrv.URL + "/tpl.yaml",
	})
	if code != http.StatusCreated {
		t.Fatalf("create remote tpl profile failed: %d %+v", code, tplProfRes)
	}
	for i, wantCache := range []string{"MISS", "HIT"} {
		tReq, _ := http.NewRequest(http.MethodGet, base+"/sub2/rtpl?target=clash", nil)
		tReq.Header.Set("User-Agent", "clash-verge/v1.7.7")
		tResp, err := clientNoRedir.Do(tReq)
		if err != nil {
			t.Fatalf("remote tpl req %d failed: %v", i, err)
		}
		_ = tResp.Body.Close()
		if tResp.Header.Get("X-MiHub-Template-Cache") != wantCache {
			t.Fatalf("call %d expected X-MiHub-Template-Cache=%s, got %q", i, wantCache, tResp.Header.Get("X-MiHub-Template-Cache"))
		}
	}

	// External redirect + callback_token=external bypass
	code, extProfRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "ExtProf",
		"linkId":        "extprof",
		"manualNodes":   []string{manualID},
		"transformMode": "external",
		"externalBackend": map[string]any{
			"url": "https://subconverter.example.com",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create ext profile failed: %d %+v", code, extProfRes)
	}
	extReq, _ := http.NewRequest(http.MethodGet, base+"/sub2/extprof?target=clash", nil)
	extReq.Header.Set("User-Agent", "clash-verge/v1.7.7")
	extResp, err := clientNoRedir.Do(extReq)
	if err != nil {
		t.Fatalf("external redirect req failed: %v", err)
	}
	_ = extResp.Body.Close()
	if extResp.StatusCode != http.StatusFound || extResp.Header.Get("X-MiHub-Mode") != "external-redirect" {
		t.Fatalf("expected 302 external-redirect, got status=%d mode=%q", extResp.StatusCode, extResp.Header.Get("X-MiHub-Mode"))
	}
	loc, err := url.Parse(extResp.Header.Get("Location"))
	if err != nil || loc.Host != "subconverter.example.com" || !strings.Contains(loc.Query().Get("url"), "callback_token=external") {
		t.Fatalf("unexpected external redirect Location: %q", extResp.Header.Get("Location"))
	}
}

func TestPhase2DefaultMultiSocksSettings(t *testing.T) {
	inst := startBatch2App(t)
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	base := inst.BaseURL()

	code, manualRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name":    "DefaultMSNode",
		"url":     "ss://YWVzLTI1Ni1nY206cGFzcw@9.9.9.9:8388#DefaultMSNode",
		"enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %+v", code, manualRes)
	}

	code, saveRes := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"myToken":                    "ms-main",
		"defaultMultiSocksEnabled":   true,
		"defaultMultiSocksLite":      false,
		"defaultMultiSocksStartPort": 43001,
		"defaultMultiSocksListen":    "0.0.0.0",
	})
	if code != http.StatusOK || saveRes["success"] != true {
		t.Fatalf("save default multi-socks settings failed: %d %+v", code, saveRes)
	}

	req, _ := http.NewRequest(http.MethodGet, base+"/sub/ms-main?target=clash", nil)
	req.Header.Set("User-Agent", "clash-verge/v1.7.7")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", resp.StatusCode, string(bodyBytes))
	}
	bodyStr := string(bodyBytes)
	if !strings.Contains(bodyStr, "socks-43001") || !strings.Contains(bodyStr, "listen: 0.0.0.0") || !strings.Contains(bodyStr, "port: 43001") {
		t.Fatalf("expected defaultMultiSocks* settings to enable Multi-SOCKS output on 0.0.0.0:43001, got:\n%s", bodyStr)
	}
}
