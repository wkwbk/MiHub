package subscription_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func TestGenerateBuiltinClashConfigWithWarpRawIRsAndDialerSanitize(t *testing.T) {
	yamlInput := `proxies:
  - name: "AmneziaWG-1"
    type: wireguard
    private-key: "priv-1"
    ip: 172.16.0.2
    peers:
      - server: 8.6.112.145
        port: 2408
        public-key: "pub-1"
        allowed-ips: ['0.0.0.0/0']
    amnezia-wg-option:
      jc: 5
      jmin: 11
      jmax: 77
      i1: "<r 2>"
    udp: true
  - name: "MASQUE-1"
    type: masque
    server: 162.159.198.1
    port: 443
    network: h2
    private-key: "mp"
    public-key: "mpub"
    ip: 172.16.0.2/32
  - name: "OpenVPN-Valid"
    type: openvpn
    server: 184.14.209.125
    port: 1538
    proto: tcp
    dialer-proxy: "🚀 节点选择"
  - name: "OpenVPN-Dangling"
    type: openvpn
    server: 184.14.209.126
    port: 1538
    proto: tcp
    dialer-proxy: "NON_EXISTENT_GROUP"
  - name: "OpenVPN-Self"
    type: openvpn
    server: 184.14.209.127
    port: 1538
    proto: tcp
    dialer-proxy: "OpenVPN-Self"
`
	irs, _ := core.ExtractNodesWithFormat(yamlInput)
	if len(irs) != 5 {
		t.Fatalf("expected 5 IRs, got %d", len(irs))
	}

	out := subscription.GenerateBuiltinClashConfig("", subscription.BuiltinGeneratorOptions{
		NodeIRs: irs,
	})

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid generated clash YAML: %v\n%s", err, out)
	}
	proxiesRaw, ok := doc["proxies"].([]any)
	if !ok || len(proxiesRaw) != 5 {
		t.Fatalf("expected 5 clash proxies, got %T (%v)", doc["proxies"], len(proxiesRaw))
	}

	byName := make(map[string]map[string]any)
	for _, p := range proxiesRaw {
		pm := p.(map[string]any)
		byName[pm["name"].(string)] = pm
	}

	if _, ok := byName["AmneziaWG-1"]["amnezia-wg-option"]; !ok {
		t.Errorf("AmneziaWG-1 lost amnezia-wg-option: %+v", byName["AmneziaWG-1"])
	}
	if byName["MASQUE-1"]["type"] != "masque" {
		t.Errorf("MASQUE-1 lost type: %+v", byName["MASQUE-1"])
	}
	if byName["OpenVPN-Valid"]["dialer-proxy"] != "🚀 节点选择" {
		t.Errorf("OpenVPN-Valid lost valid dialer-proxy: %+v", byName["OpenVPN-Valid"]["dialer-proxy"])
	}
	if _, exists := byName["OpenVPN-Dangling"]["dialer-proxy"]; exists {
		t.Errorf("OpenVPN-Dangling should have dangling dialer-proxy stripped: %+v", byName["OpenVPN-Dangling"])
	}
	if _, exists := byName["OpenVPN-Self"]["dialer-proxy"]; exists {
		t.Errorf("OpenVPN-Self should have self-referencing dialer-proxy stripped: %+v", byName["OpenVPN-Self"])
	}
}

func TestGenerateBuiltinSingboxConfigEndpointsAndSkippingClashOnly(t *testing.T) {
	sbInput := `{
  "outbounds": [
    {
      "type": "vless",
      "tag": "SB-VLESS",
      "server": "v.example.com",
      "server_port": 443,
      "uuid": "11111111-1111-1111-1111-111111111111",
      "detour": "MISSING_DETOUR"
    }
  ],
  "endpoints": [
    {
      "type": "wireguard",
      "tag": "SB-WG-EP",
      "address": ["172.16.0.2/32"],
      "private_key": "priv-ep",
      "peers": [
        { "address": "162.159.192.1", "port": 2408, "public_key": "pub-ep", "allowed_ips": ["0.0.0.0/0"] }
      ]
    }
  ]
}`
	clashInput := `proxies:
  - name: "Clash-WG-Peers"
    type: wireguard
    private-key: "priv-cw"
    ip: 172.16.0.3
    peers:
      - server: 8.6.112.145
        port: 2408
        public-key: "pub-cw"
        allowed-ips: ['0.0.0.0/0']
  - name: "Clash-OpenVPN"
    type: openvpn
    server: 184.14.209.125
    port: 1538
`
	sbIRs, _ := core.ExtractNodesWithFormat(sbInput)
	clashIRs, _ := core.ExtractNodesWithFormat(clashInput)
	combined := append(sbIRs, clashIRs...)

	out := subscription.GenerateBuiltinSingboxConfig("", subscription.BuiltinGeneratorOptions{
		NodeIRs: combined,
	})

	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid generated sing-box JSON: %v\n%s", err, out)
	}

	// OpenVPN must be skipped cleanly
	if strings.Contains(out, "Clash-OpenVPN") {
		t.Errorf("Clash-OpenVPN should not be emitted into sing-box config")
	}

	// Dangling detour must be stripped on SB-VLESS
	outbounds := doc["outbounds"].([]any)
	foundVLESS := false
	for _, ob := range outbounds {
		m := ob.(map[string]any)
		tag, _ := m["tag"].(string)
		if strings.Contains(tag, "SB-VLESS") {
			foundVLESS = true
			if _, hasDetour := m["detour"]; hasDetour {
				t.Errorf("SB-VLESS dangling detour should be stripped: %+v", m)
			}
		}
	}
	if !foundVLESS {
		t.Errorf("SB-VLESS missing from sing-box outbounds")
	}

	// Endpoints must include SB-WG-EP and mapped Clash-WG-Peers
	endpoints, _ := doc["endpoints"].([]any)
	foundSBWG, foundClashWG := false, false
	for _, ep := range endpoints {
		m := ep.(map[string]any)
		tag, _ := m["tag"].(string)
		if strings.Contains(tag, "SB-WG-EP") {
			foundSBWG = true
		}
		if strings.Contains(tag, "Clash-WG-Peers") {
			foundClashWG = true
		}
	}
	if !foundSBWG {
		t.Errorf("expected SB-WG-EP in sing-box endpoints, got %+v", endpoints)
	}
	if !foundClashWG {
		t.Errorf("expected Clash-WG-Peers mapped into sing-box endpoints, got %+v", endpoints)
	}
}

func TestRenderOutputBase64AndNodesDoNotLeakFakeURIs(t *testing.T) {
	input := `proxies:
  - name: "Standard-Trojan"
    type: trojan
    server: 1.1.1.1
    port: 443
    password: secret
  - name: "MASQUE-Only"
    type: masque
    server: 162.159.198.1
    port: 443
    private-key: "mp"
    public-key: "mpub"
    ip: 172.16.0.2/32
  - name: "OpenVPN-Only"
    type: openvpn
    server: 184.14.209.125
    port: 1538
`
	irs, _ := core.ExtractNodesWithFormat(input)
	if len(irs) != 3 {
		t.Fatalf("expected 3 IRs, got %d", len(irs))
	}

	nodesRes := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat: "nodes",
		BuiltinOptions: subscription.BuiltinGeneratorOptions{
			NodeIRs: irs,
		},
	})
	if strings.Contains(nodesRes.Content, "MASQUE-Only") || strings.Contains(nodesRes.Content, "OpenVPN-Only") {
		t.Errorf("nodes target leaked raw-only node: %q", nodesRes.Content)
	}
	if !strings.Contains(nodesRes.Content, "trojan://") {
		t.Errorf("nodes target missing standard trojan URI: %q", nodesRes.Content)
	}

	b64Res := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat: "base64",
		BuiltinOptions: subscription.BuiltinGeneratorOptions{
			NodeIRs: irs,
		},
	})
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64Res.Content))
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	decodedStr := string(decoded)
	if strings.Contains(decodedStr, "masque://") || strings.Contains(decodedStr, "openvpn://") {
		t.Errorf("base64 target leaked fake URI: %q", decodedStr)
	}
	if !strings.Contains(decodedStr, "trojan://") {
		t.Errorf("base64 target missing standard trojan URI: %q", decodedStr)
	}

	// EvaluateTargetCompatibilityIR reports skipped raw-only nodes on base64
	report := subscription.EvaluateTargetCompatibilityIR(irs, nil, "base64", "", nil)
	if report.TotalNodes != 3 {
		t.Fatalf("expected compatibility report TotalNodes=3, got %d", report.TotalNodes)
	}
	if report.DroppedNodes == 0 {
		t.Errorf("expected compatibility report to flag dropped raw-only nodes for base64: %+v", report)
	}

	clashReport := subscription.EvaluateTargetCompatibilityIR(irs, nil, "clash", "clash-verge/v2.0", nil)
	if clashReport.DroppedNodes != 0 {
		t.Errorf("expected clash target to keep all 3 nodes, got report=%+v", clashReport)
	}
}

func TestGenerateBuiltinClashConfigOpenVPNMultilinePEMRoundTrip(t *testing.T) {
	caPEM := "-----BEGIN CERTIFICATE-----\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAw\n-----END CERTIFICATE-----"
	certPEM := "-----BEGIN CERTIFICATE-----\nMIICxjCCAa4CAQAwDQYJKoZIhvcNAQEFBQAw\n-----END CERTIFICATE-----"
	keyPEM := "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA5h2lgQQY\nline2\n-----END RSA PRIVATE KEY-----"

	yamlInput := `proxies:
  - name: "JP住宅-1"
    type: openvpn
    server: 60.138.10.206
    port: 1239
    proto: tcp
    dev: tun
    udp: true
    dialer-proxy: "🚀 节点选择"
    cipher: AES-128-CBC
    data-ciphers: ["AES-128-CBC"]
    auth: SHA1
    ca: "-----BEGIN CERTIFICATE-----\nMIIFazCCA1OgAwIBAgIRAIIQz7DSQONZRGPgu2OCiwAw\n-----END CERTIFICATE-----"
    cert: |-
      -----BEGIN CERTIFICATE-----
      MIICxjCCAa4CAQAwDQYJKoZIhvcNAQEFBQAw
      -----END CERTIFICATE-----
    key: "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA5h2lgQQY\nline2\n-----END RSA PRIVATE KEY-----"
`
	irs, _ := core.ExtractNodesWithFormat(yamlInput)
	if len(irs) != 1 {
		t.Fatalf("expected 1 IR, got %d", len(irs))
	}

	out := subscription.GenerateBuiltinClashConfig("", subscription.BuiltinGeneratorOptions{
		NodeIRs: irs,
	})

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("generated clash YAML failed yaml.Unmarshal: %v\n%s", err, out)
	}
	proxiesRaw, ok := doc["proxies"].([]any)
	if !ok || len(proxiesRaw) != 1 {
		t.Fatalf("expected 1 clash proxy, got %T (%d)", doc["proxies"], len(proxiesRaw))
	}
	pm := proxiesRaw[0].(map[string]any)
	if got := pm["ca"]; got != caPEM {
		t.Errorf("ca mismatch:\ngot:  %q\nwant: %q", got, caPEM)
	}
	if got := pm["cert"]; got != certPEM {
		t.Errorf("cert mismatch:\ngot:  %q\nwant: %q", got, certPEM)
	}
	if got := pm["key"]; got != keyPEM {
		t.Errorf("key mismatch:\ngot:  %q\nwant: %q", got, keyPEM)
	}
	if got := pm["dialer-proxy"]; got != "🚀 节点选择" {
		t.Errorf("dialer-proxy mismatch: got %q", got)
	}
}

func TestMarshalYAMLControlCharsAndMultilineRoundTrip(t *testing.T) {
	testCases := []struct {
		name  string
		input string
	}{
		{name: "newline", input: "line1\nline2\nline3"},
		{name: "crlf", input: "line1\r\nline2"},
		{name: "tab_quotes_backslash", input: "a\tb\t\"double\"\t'single'\\end"},
		{name: "nul_and_c0_c1", input: "null:\x00 bell:\a esc:\x1b del:\x7f c1:\u0085"},
		{name: "unicode_line_separators", input: "before\u2028middle\u2029after"},
		{name: "multiline_cjk_emoji", input: "🚀 第一行\n第二行: 测试"},
	}

	for _, opts := range []subscription.YAMLMarshalOpts{
		{ForceQuotes: false},
		{ForceQuotes: true},
	} {
		for _, tc := range testCases {
			payload := subscription.NewOrderedMap(
				subscription.OrderedKV{Key: "val", Value: tc.input},
				subscription.OrderedKV{Key: "nested", Value: subscription.NewOrderedMap(
					subscription.OrderedKV{Key: tc.input, Value: tc.input},
				)},
			)
			rendered, err := subscription.MarshalYAML(payload, opts)
			if err != nil {
				t.Fatalf("%s (forceQuotes=%v) MarshalYAML error: %v", tc.name, opts.ForceQuotes, err)
			}
			var decoded map[string]any
			if err := yaml.Unmarshal([]byte(rendered), &decoded); err != nil {
				t.Fatalf("%s (forceQuotes=%v) yaml.Unmarshal failed: %v\n%s", tc.name, opts.ForceQuotes, err, rendered)
			}
			if decoded["val"] != tc.input {
				t.Errorf("%s (forceQuotes=%v) val mismatch:\ngot:  %q\nwant: %q", tc.name, opts.ForceQuotes, decoded["val"], tc.input)
			}
			nestedMap, ok := decoded["nested"].(map[string]any)
			if !ok {
				t.Fatalf("%s (forceQuotes=%v) nested map missing: %T", tc.name, opts.ForceQuotes, decoded["nested"])
			}
			if nestedMap[tc.input] != tc.input {
				t.Errorf("%s (forceQuotes=%v) nested key/val mismatch:\ngot:  %q\nwant: %q", tc.name, opts.ForceQuotes, nestedMap[tc.input], tc.input)
			}
		}
	}
}

func TestGenerateBuiltinClashConfigWithClashProxyProviders(t *testing.T) {
	vlessNode := "vless://11111111-1111-1111-1111-111111111111@172.64.229.204:443?encryption=none&security=tls&type=ws&host=example.com&path=%2Fws#edgetunnel-JP-1"
	providerSpec := subscription.ClashProxyProviderSpec{
		ID:        "sub-warp-01",
		Name:      "warp",
		URL:       "https://warp.example.com/sub?token=abc",
		Interval:  1800,
		UserAgent: "mihomo.party/v1.5.10",
		CustomHeaders: map[string]string{
			"X-Custom": "demo-val",
		},
		Prefix: "warp | ",
	}

	// 1. Mixed: regular VLESS node + Clash proxy-provider
	mixedOut := subscription.GenerateBuiltinClashConfig(vlessNode, subscription.BuiltinGeneratorOptions{
		UserAgent:      "mihomo.party/v1.5.10",
		ProxyProviders: []subscription.ClashProxyProviderSpec{providerSpec},
	})
	var mixedDoc map[string]any
	if err := yaml.Unmarshal([]byte(mixedOut), &mixedDoc); err != nil {
		t.Fatalf("mixed clash YAML unmarshal failed: %v\n%s", err, mixedOut)
	}
	ppMap, ok := mixedDoc["proxy-providers"].(map[string]any)
	if !ok {
		t.Fatalf("missing proxy-providers map: %T", mixedDoc["proxy-providers"])
	}
	warpEntry, ok := ppMap["warp"].(map[string]any)
	if !ok {
		t.Fatalf("missing warp provider entry: %+v", ppMap)
	}
	if warpEntry["type"] != "http" || warpEntry["url"] != providerSpec.URL || warpEntry["path"] != "./proxy_providers/sub-warp-01.yaml" {
		t.Errorf("unexpected warp provider entry: %+v", warpEntry)
	}
	if warpEntry["interval"] != 1800 {
		t.Errorf("expected interval=1800, got %v", warpEntry["interval"])
	}
	if hdrs, ok := warpEntry["header"].(map[string]any); !ok || len(hdrs) != 2 {
		t.Errorf("expected 2 header entries (User-Agent + X-Custom), got %+v", warpEntry["header"])
	}
	if ov, ok := warpEntry["override"].(map[string]any); !ok || ov["additional-prefix"] != "warp | " {
		t.Errorf("expected override.additional-prefix='warp | ', got %+v", warpEntry["override"])
	}

	groupsRaw, _ := mixedDoc["proxy-groups"].([]any)
	groupByName := make(map[string]map[string]any, len(groupsRaw))
	for _, g := range groupsRaw {
		gm := g.(map[string]any)
		groupByName[gm["name"].(string)] = gm
	}
	providerSelect, ok := groupByName["📦 warp"]
	if !ok {
		t.Fatalf("expected 📦 warp select group in proxy-groups")
	}
	if useList, _ := providerSelect["use"].([]any); len(useList) != 1 || useList[0] != "warp" {
		t.Errorf("📦 warp missing use=[warp]: %+v", providerSelect)
	}
	for _, gn := range []string{"🌐 DNS 出口", "♻️ 自动选择", "🔯 故障转移", "👋 手动切换"} {
		gm := groupByName[gn]
		if useList, _ := gm["use"].([]any); len(useList) != 1 || useList[0] != "warp" {
			t.Errorf("group %q missing use=[warp]: %+v", gn, gm)
		}
	}
	mainSelect := groupByName["🚀 节点选择"]
	foundPkgWarp := false
	for _, m := range mainSelect["proxies"].([]any) {
		if m == "📦 warp" {
			foundPkgWarp = true
			break
		}
	}
	if !foundPkgWarp {
		t.Errorf("🚀 节点选择 missing 📦 warp member: %+v", mainSelect["proxies"])
	}

	extractedSection := subscription.ExtractProxySectionFromBuiltin(mixedOut, "clash")
	if !strings.Contains(extractedSection, "edgetunnel-JP-1") || strings.Contains(extractedSection, "proxy-providers") {
		t.Errorf("ExtractProxySectionFromBuiltin should extract only proxies before proxy-providers:\n%s", extractedSection)
	}

	// 2. Provider-ONLY profile (0 regular nodes, 1 proxy-provider)
	providerOnlyOut := subscription.GenerateBuiltinClashConfig("", subscription.BuiltinGeneratorOptions{
		UserAgent:      "mihomo.party/v1.5.10",
		ProxyProviders: []subscription.ClashProxyProviderSpec{providerSpec},
	})
	if strings.Contains(providerOnlyOut, "# No valid proxies found") {
		t.Fatalf("provider-only clash config returned empty sentinel:\n%s", providerOnlyOut)
	}
	var poDoc map[string]any
	if err := yaml.Unmarshal([]byte(providerOnlyOut), &poDoc); err != nil {
		t.Fatalf("provider-only clash YAML unmarshal failed: %v\n%s", err, providerOnlyOut)
	}
	for _, g := range poDoc["proxy-groups"].([]any) {
		gm := g.(map[string]any)
		nm := gm["name"].(string)
		if nm == "♻️ 自动选择" || nm == "🔯 故障转移" || nm == "🌐 DNS 出口" || nm == "👋 手动切换" {
			if _, hasProxies := gm["proxies"]; hasProxies {
				t.Errorf("provider-only group %q should rely on use without synthetic proxies fallback: %+v", nm, gm)
			}
			if useList, _ := gm["use"].([]any); len(useList) != 1 || useList[0] != "warp" {
				t.Errorf("provider-only group %q missing use=[warp]: %+v", nm, gm)
			}
		}
	}

	// 3. EvaluateTargetCompatibilityIR on clash vs non-clash targets
	irs := core.ExtractNodeIRs(vlessNode)
	clashReport := subscription.EvaluateTargetCompatibilityIR(irs, []subscription.ClashProxyProviderSpec{providerSpec}, "clash", "mihomo.party/v1.5.10", nil)
	if len(clashReport.ProxyProviders) != 1 || clashReport.ProxyProviders[0] != "warp" {
		t.Errorf("clash compat report missing ProxyProviders: %+v", clashReport)
	}
	b64Report := subscription.EvaluateTargetCompatibilityIR(irs, []subscription.ClashProxyProviderSpec{providerSpec}, "base64", "", nil)
	if len(b64Report.Warnings) == 0 || !strings.Contains(b64Report.Warnings[0], "Proxy-Provider") {
		t.Errorf("base64 compat report should warn about skipped Clash Proxy-Provider: %+v", b64Report)
	}
}
