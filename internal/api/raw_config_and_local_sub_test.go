package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"gopkg.in/yaml.v3"
)

const apiTestWarpYAML = `proxies:
  - name: "AmneziaWG-1"
    type: wireguard
    private-key: "priv-wg-api"
    ip: 172.16.0.2
    peers:
      - server: 8.6.112.145
        port: 2408
        public-key: "pub-wg-api"
        allowed-ips: ['0.0.0.0/0']
    amnezia-wg-option:
      jc: 4
      jmin: 10
      jmax: 50
    udp: true

  - name: "MASQUE-1"
    type: masque
    server: 162.159.198.1
    port: 443
    network: h2
    private-key: "priv-mq-api"
    public-key: "pub-mq-api"
    ip: 172.16.0.2/32
    udp: true

  - name: "OpenVPN-1"
    type: openvpn
    server: "184.14.209.125"
    port: 1538
    proto: tcp
    ca: "-----BEGIN CERTIFICATE-----\nSYNTHCA\n-----END CERTIFICATE-----"
    dialer-proxy: "🚀 节点选择"
`

func TestRawConfigParseRemoteLocalSubAndManualNodeAPI(t *testing.T) {
	inst := startBatch3App(t)
	base := inst.BaseURL()
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	// Set profile token for /sub/{token} rendering tests
	resp, body := doReqWithHeaders(t, http.MethodPatch, base+"/api/settings", adminH, map[string]any{
		"profileToken": "warptok",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch settings failed: %d %s", resp.StatusCode, string(body))
	}

	// 1. POST /api/parse-subscription with Clash YAML (WG + MASQUE + OpenVPN)
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/parse-subscription", adminH, map[string]any{
		"content": apiTestWarpYAML,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse-subscription clash failed: %d %s", resp.StatusCode, string(body))
	}
	var parseClashResp map[string]any
	if err := json.Unmarshal(body, &parseClashResp); err != nil {
		t.Fatalf("unmarshal parse-subscription: %v", err)
	}
	parseData := parseClashResp["data"].(map[string]any)
	if parseData["detectedFormat"] != "clash-yaml" {
		t.Errorf("expected detectedFormat=clash-yaml, got %v", parseData["detectedFormat"])
	}
	nodesArr := parseData["nodes"].([]any)
	if len(nodesArr) != 3 {
		t.Fatalf("expected 3 parsed clash nodes, got %d", len(nodesArr))
	}
	firstNode := nodesArr[0].(map[string]any)
	if firstNode["rawFormat"] != "clash" || firstNode["rawConfig"] == nil {
		t.Errorf("expected rawFormat=clash and rawConfig on parsed node: %+v", firstNode)
	}

	// 1b. POST /api/parse-subscription with Sing-Box JSON (outbounds + endpoints)
	sbJSON := `{"outbounds":[{"type":"vmess","tag":"SB-VM","server":"v.example.com","server_port":443,"uuid":"11111111-1111-1111-1111-111111111111"}],"endpoints":[{"type":"wireguard","tag":"SB-WG","address":["172.16.0.2/32"],"private_key":"pk","peers":[{"address":"162.159.192.1","port":2408,"public_key":"pub"}]}]}`
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/parse-subscription", adminH, map[string]any{
		"content": sbJSON,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse-subscription singbox failed: %d %s", resp.StatusCode, string(body))
	}
	var parseSBResp map[string]any
	_ = json.Unmarshal(body, &parseSBResp)
	sbNodes := parseSBResp["data"].(map[string]any)["nodes"].([]any)
	if len(sbNodes) != 2 {
		t.Fatalf("expected 2 parsed singbox nodes, got %d", len(sbNodes))
	}

	// 2. Remote mock HTTP server returning Warp-like Clash YAML
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		_, _ = w.Write([]byte(apiTestWarpYAML))
	}))
	defer upstream.Close()

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name": "RemoteWarp",
		"url":  upstream.URL + "/sub",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote sub failed: %d %s", resp.StatusCode, string(body))
	}
	var remoteSubResp map[string]any
	_ = json.Unmarshal(body, &remoteSubResp)
	remoteSubID := remoteSubResp["data"].(map[string]any)["id"].(string)

	// /api/node-count on remote Warp sub
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/node-count", adminH, map[string]any{
		"url":            upstream.URL + "/sub",
		"subscriptionId": remoteSubID,
		"persist":        true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("node-count remote failed: %d %s", resp.StatusCode, string(body))
	}
	var ncResp map[string]any
	_ = json.Unmarshal(body, &ncResp)
	if nc := ncResp["data"].(map[string]any)["nodeCount"].(float64); nc != 3 {
		t.Fatalf("expected remote nodeCount=3, got %v", nc)
	}

	// /api/subscription-nodes on remote Warp sub
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscription-nodes", adminH, map[string]any{
		"subscriptionId": remoteSubID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subscription-nodes remote failed: %d %s", resp.StatusCode, string(body))
	}
	var snResp map[string]any
	_ = json.Unmarshal(body, &snResp)
	snNodes := snResp["nodes"].([]any)
	if len(snNodes) != 3 {
		t.Fatalf("expected 3 preview nodes from remote Warp sub, got %d body=%s", len(snNodes), string(body))
	}

	// Create route plan + public user referencing the remote Warp sub and fetch /warptok/remote-warp?target=clash
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":          "RemoteWarpProfile",
		"enabled":       true,
		"subscriptions": []string{remoteSubID},
		"manualNodes":   []string{},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote warp profile failed: %d %s", resp.StatusCode, string(body))
	}
	var rwProf map[string]any
	_ = json.Unmarshal(body, &rwProf)
	rwProfID := rwProf["data"].(map[string]any)["id"].(string)
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/sub-users", adminH, map[string]any{
		"name":   "RemoteWarpPublic",
		"kind":   "public",
		"token":  "remote-warp",
		"planId": rwProfID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote warp public user failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/warptok/remote-warp?target=clash", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/warptok/remote-warp?target=clash failed: %d %s", resp.StatusCode, string(body))
	}
	rendered := string(body)
	for _, want := range []string{"AmneziaWG-1", "amnezia-wg-option", "MASQUE-1", "OpenVPN-1", "SYNTHCA"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered clash missing %q:\n%s", want, rendered)
		}
	}

	// 3. Raw-config manual node CRUD + batch rename + parse-node + export-clash
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/nodes", adminH, map[string]any{
		"name":      "RawMASQUE",
		"url":       "",
		"rawFormat": "clash",
		"rawConfig": map[string]any{
			"name":        "RawMASQUE",
			"type":        "masque",
			"server":      "162.159.198.2",
			"port":        443,
			"network":     "h2",
			"private-key": "mp",
			"public-key":  "mpub",
			"ip":          "172.16.0.2/32",
		},
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create raw manual node failed: %d %s", resp.StatusCode, string(body))
	}
	var mnResp map[string]any
	_ = json.Unmarshal(body, &mnResp)
	mnID := mnResp["data"].(map[string]any)["id"].(string)

	// Batch rename must sync rawConfig.name
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/nodes/batch-rename", adminH, map[string]any{
		"updates": []map[string]any{
			{"id": mnID, "name": "RawMASQUE-Renamed"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("batch-rename raw node failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/api/data", adminH, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list data failed: %d %s", resp.StatusCode, string(body))
	}
	var listNodesResp map[string]any
	_ = json.Unmarshal(body, &listNodesResp)
	foundRenamed := false
	for _, item := range listNodesResp["resources"].([]any) {
		m := item.(map[string]any)
		if m["id"] == mnID {
			rawCfg := m["rawConfig"].(map[string]any)
			if rawCfg["name"] != "RawMASQUE-Renamed" {
				t.Errorf("expected rawConfig.name synced to RawMASQUE-Renamed, got %v", rawCfg["name"])
			}
			foundRenamed = true
		}
	}
	if !foundRenamed {
		t.Fatalf("renamed manual node %s not found", mnID)
	}

	// /api/tools/parse-node accepts url="" + rawFormat + rawConfig
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/parse-node", adminH, map[string]any{
		"url":       "",
		"name":      "RawMASQUE-Renamed",
		"rawFormat": "clash",
		"rawConfig": map[string]any{
			"name":    "RawMASQUE-Renamed",
			"type":    "masque",
			"server":  "162.159.198.2",
			"port":    443,
			"network": "h2",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/parse-node failed: %d %s", resp.StatusCode, string(body))
	}
	if !strings.Contains(string(body), "masque") {
		t.Errorf("tools/parse-node response missing masque: %s", string(body))
	}

	// /api/tools/export-clash accepts url="" + rawFormat + rawConfig
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/export-clash", adminH, map[string]any{
		"syncNodeName": true,
		"nodes": []map[string]any{
			{
				"name":      "RawMASQUE-Renamed",
				"rawFormat": "clash",
				"rawConfig": map[string]any{
					"name":    "OldName",
					"type":    "masque",
					"server":  "162.159.198.2",
					"port":    443,
					"network": "h2",
				},
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/export-clash failed: %d %s", resp.StatusCode, string(body))
	}
	if !strings.Contains(string(body), "RawMASQUE-Renamed") {
		t.Errorf("tools/export-clash missing synced name: %s", string(body))
	}

	// 4. Local subscription CRUD + preview + profile render + cron remote filter exclusion
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions", adminH, map[string]any{
		"name":       "LocalWarpSub",
		"sourceType": "local",
		"content":    apiTestWarpYAML,
		"enabled":    true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create local sub failed: %d %s", resp.StatusCode, string(body))
	}
	var localSubResp map[string]any
	_ = json.Unmarshal(body, &localSubResp)
	localSubData := localSubResp["data"].(map[string]any)
	localSubID := localSubData["id"].(string)
	if nc, _ := localSubData["nodeCount"].(float64); nc != 3 {
		t.Errorf("expected local sub auto-populated nodeCount=3, got %v", localSubData["nodeCount"])
	}

	// Verify cron remote filter excludes local subscription and accepts remote subscription
	if repo.IsRemoteSubscriptionRecord(localSubData) {
		t.Fatalf("local subscription %s must be excluded from IsRemoteSubscriptionRecord (cron skip)", localSubID)
	}
	if !repo.IsLocalSubscriptionRecord(localSubData) {
		t.Fatalf("local subscription %s must satisfy IsLocalSubscriptionRecord", localSubID)
	}
	if !repo.IsRemoteSubscriptionRecord(remoteSubResp["data"].(map[string]any)) {
		t.Fatalf("remote subscription %s must satisfy IsRemoteSubscriptionRecord", remoteSubID)
	}

	// /api/node-count & /api/subscription-nodes on local sub
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/node-count", adminH, map[string]any{
		"subscriptionId": localSubID,
		"persist":        true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("node-count local failed: %d %s", resp.StatusCode, string(body))
	}
	var localNCResp map[string]any
	_ = json.Unmarshal(body, &localNCResp)
	if nc := localNCResp["data"].(map[string]any)["nodeCount"].(float64); nc != 3 {
		t.Errorf("expected local node-count=3, got %v", nc)
	}

	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscription-nodes", adminH, map[string]any{
		"subscriptionId": localSubID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subscription-nodes local failed: %d %s", resp.StatusCode, string(body))
	}
	var localSNResp map[string]any
	_ = json.Unmarshal(body, &localSNResp)
	if len(localSNResp["nodes"].([]any)) != 3 {
		t.Fatalf("expected 3 preview nodes for local sub, got %s", string(body))
	}

	// Create route plan + public user referencing ONLY the local sub and render /warptok/{token}?target=clash
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":          "LocalOnlyProfile",
		"enabled":       true,
		"subscriptions": []string{localSubID},
		"manualNodes":   []string{},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile with local sub failed: %d %s", resp.StatusCode, string(body))
	}
	var loProf map[string]any
	_ = json.Unmarshal(body, &loProf)
	loProfID := loProf["data"].(map[string]any)["id"].(string)
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/sub-users", adminH, map[string]any{
		"name":   "LocalOnlyPublic",
		"kind":   "public",
		"token":  "local-warp",
		"planId": loProfID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create local only public user failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/warptok/local-warp?target=clash", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("render profile with local sub failed: %d %s", resp.StatusCode, string(body))
	}
	profRendered := string(body)
	for _, want := range []string{"AmneziaWG-1", "MASQUE-1", "OpenVPN-1"} {
		if !strings.Contains(profRendered, want) {
			t.Errorf("profile clash output missing %q:\n%s", want, profRendered)
		}
	}
}

func TestClashProxyProviderPassthroughEndToEnd(t *testing.T) {
	upstreamFetched := false
	providerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamFetched = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer providerSrv.Close()

	inst := startBatch3App(t)
	base := inst.BaseURL()
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	adminH := map[string]string{
		"Authorization": "Bearer test-desktop-token",
	}

	// Enable /warptok profile prefix for subscription pulling
	resp, body := doReqWithHeaders(t, http.MethodPatch, base+"/api/settings", adminH, map[string]any{
		"profileToken": "warptok",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch settings failed: %d %s", resp.StatusCode, string(body))
	}

	// Create a remote subscription with clashProxyProvider=true and skipInitialFetch=true
	providerURL := providerSrv.URL + "/sub?token=warp"
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/subscriptions?skipInitialFetch=true", adminH, map[string]any{
		"name":               "warp-direct",
		"url":                providerURL,
		"sourceType":         "remote",
		"enabled":            true,
		"clashProxyProvider": true,
		"customUserAgent":    "mihomo.party/v1.5.10",
		"customHeaders":      map[string]string{"X-Provider": "warp"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create clashProxyProvider sub failed: %d %s", resp.StatusCode, string(body))
	}
	var subResp map[string]any
	_ = json.Unmarshal(body, &subResp)
	subData := subResp["data"].(map[string]any)
	subID := subData["id"].(string)
	if subData["clashProxyProvider"] != true {
		t.Fatalf("expected clashProxyProvider=true on saved subscription, got %+v", subData)
	}

	// Create a regular VLESS manual node
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/nodes", adminH, map[string]any{
		"name":    "edgetunnel-1",
		"url":     "vless://11111111-1111-1111-1111-111111111111@172.64.229.204:443?encryption=none&security=tls&type=ws&host=example.com&path=%2Fws#edgetunnel-1",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %s", resp.StatusCode, string(body))
	}
	var nodeResp map[string]any
	_ = json.Unmarshal(body, &nodeResp)
	nodeID := nodeResp["data"].(map[string]any)["id"].(string)

	// Create profile + public user merging both
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/profiles", adminH, map[string]any{
		"name":          "MergedWarp",
		"enabled":       true,
		"subscriptions": []string{subID},
		"manualNodes":   []string{nodeID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile failed: %d %s", resp.StatusCode, string(body))
	}
	var profResp map[string]any
	_ = json.Unmarshal(body, &profResp)
	profID := profResp["data"].(map[string]any)["id"].(string)
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/sub-users", adminH, map[string]any{
		"name":   "MergedWarpPublic",
		"kind":   "public",
		"token":  "merged-warp",
		"planId": profID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create merged warp public user failed: %d %s", resp.StatusCode, string(body))
	}

	// 1. Pull Clash output: must NOT fetch provider URL, and must emit valid proxy-providers YAML
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/warptok/merged-warp", map[string]string{
		"User-Agent": "mihomo.party/v1.5.10",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pull clash sub failed: %d %s", resp.StatusCode, string(body))
	}
	if upstreamFetched {
		t.Fatalf("clashProxyProvider subscription must NOT be fetched by MiHub pipeline")
	}
	var clashDoc map[string]any
	if err := yaml.Unmarshal(body, &clashDoc); err != nil {
		t.Fatalf("clash output YAML invalid: %v\n%s", err, string(body))
	}
	ppMap, ok := clashDoc["proxy-providers"].(map[string]any)
	if !ok {
		t.Fatalf("missing proxy-providers in clash output: %+v", clashDoc)
	}
	entry, ok := ppMap["warp-direct"].(map[string]any)
	if !ok || entry["url"] != providerURL {
		t.Fatalf("expected warp-direct proxy-provider URL=%q, got %+v", providerURL, ppMap)
	}
	if proxies, _ := clashDoc["proxies"].([]any); len(proxies) != 1 {
		t.Fatalf("expected 1 regular manual proxy alongside proxy-providers, got %d", len(proxies))
	}

	// 2. Pull Xray/Base64 output: must NOT fetch provider URL, emits only the regular VLESS node
	resp, body = doReqWithHeaders(t, http.MethodGet, base+"/warptok/merged-warp?target=base64", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pull base64 sub failed: %d %s", resp.StatusCode, string(body))
	}
	if upstreamFetched {
		t.Fatalf("clashProxyProvider subscription must NOT be fetched on base64 target either")
	}
	if strings.Contains(string(body), "warp-direct") || strings.TrimSpace(string(body)) == "" {
		t.Fatalf("unexpected base64 body: %q", string(body))
	}

	// 3. Simulate API reports proxyProviderCount=1 and Compatibility.ProxyProviders
	resp, body = doReqWithHeaders(t, http.MethodPost, base+"/api/tools/subscription-simulate", adminH, map[string]any{
		"planId":    profID,
		"userAgent": "mihomo.party/v1.5.10",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("simulate failed: %d %s", resp.StatusCode, string(body))
	}
	var simResp map[string]any
	_ = json.Unmarshal(body, &simResp)
	if ppc, _ := simResp["proxyProviderCount"].(float64); ppc != 1 {
		t.Errorf("expected proxyProviderCount=1, got %v", simResp["proxyProviderCount"])
	}
	compat := simResp["compatibility"].(map[string]any)
	if pps, _ := compat["proxyProviders"].([]any); len(pps) != 1 || pps[0] != "warp-direct" {
		t.Errorf("expected compatibility.proxyProviders=[warp-direct], got %+v", compat)
	}
	if upstreamFetched {
		t.Fatalf("simulate must NOT fetch clashProxyProvider URL")
	}
}
