package core_test

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

const warpLikeClashYAML = `# ============================================
# mihomo 订阅模板
# ============================================
mixed-port: 7890
proxies:
  - name: "AmneziaWG-1"
    type: wireguard
    private-key: "priv-key-wg-1"
    ip: 172.16.0.2
    peers:
      - server: 8.6.112.145
        port: 2408
        public-key: "pub-key-wg-1"
        allowed-ips: ['0.0.0.0/0']
        persistent-keepalive: 25
    amnezia-wg-option:
      jc: 5
      jmin: 11
      jmax: 77
      s1: 0
      s2: 0
      h1: 1
      h2: 2
      h3: 3
      h4: 4
      i1: "<r 2><b 0x8180>"
    mtu: 1280
    udp: true
    remote-dns-resolve: true
    dns: [1.1.1.1, 8.8.8.8]

  - name: "MASQUE_H2-1"
    type: masque
    server: 162.159.198.1
    port: 443
    network: h2
    uri: https://cloudflareaccess.com
    sni: gw.example.com
    private-key: "priv-key-masque"
    public-key: "pub-key-masque"
    ip: 172.16.0.2/32
    congestion-controller: bbr
    ip-stack:
      mode: gvisor
    mtu: 1280
    udp: true

  - name: "US住宅-1"
    type: openvpn
    server: "184.14.209.125"
    port: 1538
    proto: tcp
    dev: tun
    cipher: "AES-128-CBC"
    ca: "-----BEGIN CERTIFICATE-----\nSYNTHETICCA\n-----END CERTIFICATE-----"
    cert: "-----BEGIN CERTIFICATE-----\nSYNTHETICCERT\n-----END CERTIFICATE-----"
    key: "-----BEGIN RSA PRIVATE KEY-----\nSYNTHETICKEY\n-----END RSA PRIVATE KEY-----"
    udp: true
    dialer-proxy: "🚀 节点选择"

  - name: "FutureProto-1"
    type: trusttunnel
    server: 203.0.113.9
    port: 8443
    password: "secret"
    custom-flag: true
`

func TestExtractClashYAMLWarpAndUnknownTypesLossless(t *testing.T) {
	irs, format := core.ExtractNodesWithFormat(warpLikeClashYAML)
	if format != "clash-yaml" {
		t.Fatalf("expected format clash-yaml, got %q", format)
	}
	if len(irs) != 4 {
		t.Fatalf("expected 4 extracted nodes, got %d", len(irs))
	}

	byName := make(map[string]*core.NodeIR, len(irs))
	for _, ir := range irs {
		byName[ir.Name] = ir
		if ir.RawFormat != "clash" {
			t.Errorf("node %q: expected RawFormat=clash, got %q", ir.Name, ir.RawFormat)
		}
		if len(ir.RawConfig) == 0 {
			t.Errorf("node %q: expected non-empty RawConfig", ir.Name)
		}
	}

	// WireGuard with peers[] + amnezia-wg-option
	wg := byName["AmneziaWG-1"]
	if wg == nil {
		t.Fatal("missing AmneziaWG-1")
	}
	if wg.Protocol != "wireguard" || wg.Server != "8.6.112.145" || wg.Port != 2408 {
		t.Fatalf("unexpected WG metadata: proto=%q server=%q port=%d", wg.Protocol, wg.Server, wg.Port)
	}
	wgProxy := core.NodeIRToClashProxy(wg, core.ClashProxyOptions{})
	if wgProxy == nil {
		t.Fatal("NodeIRToClashProxy(wg) returned nil")
	}
	if _, ok := wgProxy["peers"]; !ok {
		t.Errorf("WG round-trip dropped peers: %+v", wgProxy)
	}
	if awg, ok := wgProxy["amnezia-wg-option"].(map[string]any); !ok || awg["i1"] != "<r 2><b 0x8180>" {
		t.Errorf("WG round-trip dropped amnezia-wg-option: %+v", wgProxy["amnezia-wg-option"])
	}
	// Mutating returned proxy must not mutate source IR RawConfig
	wgProxy["name"] = "MUTATED"
	if awgMut, ok := wgProxy["amnezia-wg-option"].(map[string]any); ok {
		awgMut["jc"] = 999
	}
	if wg.RawConfig["name"] == "MUTATED" {
		t.Error("mutating clash proxy leaked into NodeIR.RawConfig[name]")
	}
	if awgOrig, ok := wg.RawConfig["amnezia-wg-option"].(map[string]any); ok && awgOrig["jc"] == 999 {
		t.Error("mutating clash proxy nested map leaked into NodeIR.RawConfig")
	}

	// MASQUE
	mq := byName["MASQUE_H2-1"]
	if mq == nil {
		t.Fatal("missing MASQUE_H2-1")
	}
	if mq.Protocol != "masque" || mq.Server != "162.159.198.1" || mq.Port != 443 {
		t.Fatalf("unexpected MASQUE metadata: %+v", mq)
	}
	mqProxy := core.NodeIRToClashProxy(mq, core.ClashProxyOptions{})
	if mqProxy["network"] != "h2" || mqProxy["uri"] != "https://cloudflareaccess.com" || mqProxy["congestion-controller"] != "bbr" {
		t.Errorf("MASQUE round-trip lost fields: %+v", mqProxy)
	}
	if stack, ok := mqProxy["ip-stack"].(map[string]any); !ok || stack["mode"] != "gvisor" {
		t.Errorf("MASQUE round-trip lost ip-stack: %+v", mqProxy["ip-stack"])
	}

	// OpenVPN with multiline PEM + dialer-proxy
	ovpn := byName["US住宅-1"]
	if ovpn == nil {
		t.Fatal("missing US住宅-1")
	}
	if ovpn.Protocol != "openvpn" || ovpn.Server != "184.14.209.125" || ovpn.Port != 1538 {
		t.Fatalf("unexpected OpenVPN metadata: %+v", ovpn)
	}
	ovpnProxy := core.NodeIRToClashProxy(ovpn, core.ClashProxyOptions{})
	if ovpnProxy["dialer-proxy"] != "🚀 节点选择" {
		t.Errorf("OpenVPN dropped dialer-proxy: %+v", ovpnProxy["dialer-proxy"])
	}
	for _, pemKey := range []string{"ca", "cert", "key"} {
		val, _ := ovpnProxy[pemKey].(string)
		if !strings.Contains(val, "BEGIN ") || !strings.Contains(val, "\n") {
			t.Errorf("OpenVPN dropped multiline PEM field %q: %q", pemKey, val)
		}
	}

	// Unknown future Clash proxy type
	ft := byName["FutureProto-1"]
	if ft == nil {
		t.Fatal("missing FutureProto-1")
	}
	if ft.Protocol != "trusttunnel" || ft.Server != "203.0.113.9" || ft.Port != 8443 {
		t.Fatalf("unexpected unknown proto metadata: %+v", ft)
	}
	ftProxy := core.NodeIRToClashProxy(ft, core.ClashProxyOptions{})
	if ftProxy["custom-flag"] != true {
		t.Errorf("unknown proto dropped custom-flag: %+v", ftProxy)
	}
}

func TestExtractSingboxJSONOutboundsEndpointsAndBase64(t *testing.T) {
	sbJSON := `{
  "outbounds": [
    {
      "type": "vmess",
      "tag": "SB-VMess",
      "server": "vmess.example.com",
      "server_port": 443,
      "uuid": "11111111-1111-1111-1111-111111111111",
      "security": "auto",
      "tls": { "enabled": true, "server_name": "cdn.example.com" },
      "transport": { "type": "ws", "path": "/ws", "headers": { "Host": "cdn.example.com" } }
    },
    {
      "type": "shadowsocks",
      "tag": "SB-SS",
      "server": "ss.example.com",
      "server_port": 8388,
      "method": "aes-256-gcm",
      "password": "pass",
      "plugin": "v2ray-plugin",
      "plugin_opts": "mode=websocket;host=ss.example.com"
    },
    { "type": "direct", "tag": "direct" }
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
    },
    {
      "type": "tailscale",
      "tag": "SB-TS-EP",
      "auth_key": "tskey-example"
    }
  ]
}`

	irs, format := core.ExtractNodesWithFormat(sbJSON)
	if !strings.HasPrefix(format, "singbox") {
		t.Fatalf("expected singbox format, got %q", format)
	}
	if len(irs) != 4 {
		t.Fatalf("expected 4 singbox nodes (direct excluded), got %d", len(irs))
	}

	byName := make(map[string]*core.NodeIR, len(irs))
	for _, ir := range irs {
		byName[ir.Name] = ir
	}

	if vm := byName["SB-VMess"]; vm == nil || vm.Protocol != "vmess" || vm.RawFormat != "singbox-outbound" {
		t.Fatalf("unexpected SB-VMess: %+v", vm)
	}
	if ss := byName["SB-SS"]; ss == nil || ss.Protocol != "ss" || ss.RawConfig["plugin"] != "v2ray-plugin" {
		t.Fatalf("unexpected SB-SS: %+v", ss)
	}
	if wg := byName["SB-WG-EP"]; wg == nil || wg.Protocol != "wireguard" || wg.RawFormat != "singbox-endpoint" || wg.Server != "162.159.192.1" || wg.Port != 2408 {
		t.Fatalf("unexpected SB-WG-EP: %+v", wg)
	}
	if ts := byName["SB-TS-EP"]; ts == nil || ts.Protocol != "tailscale" || ts.RawFormat != "singbox-endpoint" {
		t.Fatalf("unexpected SB-TS-EP: %+v", ts)
	}

	// Single standalone Sing-Box outbound object
	singleObj := `{"type":"trojan","tag":"Solo-Trojan","server":"t.example.com","server_port":443,"password":"pw"}`
	singleIRs, singleFmt := core.ExtractNodesWithFormat(singleObj)
	if len(singleIRs) != 1 || singleIRs[0].Name != "Solo-Trojan" || !strings.HasPrefix(singleFmt, "singbox") {
		t.Fatalf("single singbox object failed: fmt=%q count=%d", singleFmt, len(singleIRs))
	}

	// Base64-wrapped Clash YAML
	b64YAML := base64.StdEncoding.EncodeToString([]byte(warpLikeClashYAML))
	b64IRs, _ := core.ExtractNodesWithFormat(b64YAML)
	if len(b64IRs) != 4 {
		t.Fatalf("base64-wrapped Clash YAML expected 4 nodes, got %d", len(b64IRs))
	}

	// Base64-wrapped Sing-Box JSON
	b64JSON := base64.StdEncoding.EncodeToString([]byte(sbJSON))
	b64SBIRs, _ := core.ExtractNodesWithFormat(b64JSON)
	if len(b64SBIRs) != 4 {
		t.Fatalf("base64-wrapped Sing-Box JSON expected 4 nodes, got %d", len(b64SBIRs))
	}

	// Valid JSON check for raw config round-trip
	rawBytes, err := json.Marshal(byName["SB-WG-EP"].RawConfig)
	if err != nil || !strings.Contains(string(rawBytes), "162.159.192.1") {
		t.Fatalf("failed to marshal SB-WG-EP RawConfig: err=%v body=%s", err, string(rawBytes))
	}
}

func TestRunOperatorChainIRFiltersRenameDedupSort(t *testing.T) {
	irs, _ := core.ExtractNodesWithFormat(warpLikeClashYAML)
	origName := irs[0].Name
	origRawName := irs[0].RawConfig["name"]

	// Filter proto:masque
	masqueOnly := core.RunOperatorChainIR(irs, []core.OperatorRule{
		{Type: "filter", Params: map[string]any{"protocols": map[string]any{"enabled": true, "values": []string{"masque"}}}},
	}, nil)
	if len(masqueOnly) != 1 || masqueOnly[0].Name != "MASQUE_H2-1" {
		t.Fatalf("proto:masque filter failed: got %d", len(masqueOnly))
	}

	// Filter proto:openvpn
	ovpnOnly := core.RunOperatorChainIR(irs, []core.OperatorRule{
		{Type: "filter", Params: map[string]any{"protocols": map[string]any{"enabled": true, "values": []string{"openvpn"}}}},
	}, nil)
	if len(ovpnOnly) != 1 || ovpnOnly[0].Name != "US住宅-1" {
		t.Fatalf("proto:openvpn filter failed: got %d", len(ovpnOnly))
	}

	// Filter proto:wg matches wireguard
	wgOnly := core.RunOperatorChainIR(irs, []core.OperatorRule{
		{Type: "filter", Params: map[string]any{"protocols": map[string]any{"enabled": true, "values": []string{"wg"}}}},
	}, nil)
	if len(wgOnly) != 1 || wgOnly[0].Name != "AmneziaWG-1" {
		t.Fatalf("proto:wg filter failed: got %d", len(wgOnly))
	}

	// Rename keeps RawConfig["name"] synced and does NOT mutate original IR
	renamed := core.RunOperatorChainIR(irs, []core.OperatorRule{
		{Type: "rename", Params: map[string]any{
			"template": map[string]any{
				"enabled":     true,
				"template":    "[TEST] {{name}}",
				"enableEmoji": false,
			},
		}},
	}, nil)
	if len(renamed) != len(irs) {
		t.Fatalf("rename changed count: %d vs %d", len(renamed), len(irs))
	}
	if !strings.HasPrefix(renamed[0].Name, "[TEST] ") {
		t.Errorf("renamed[0].Name missing prefix: %q", renamed[0].Name)
	}
	if renamed[0].RawConfig["name"] != renamed[0].Name {
		t.Errorf("RawConfig[name] out of sync: %v vs %q", renamed[0].RawConfig["name"], renamed[0].Name)
	}
	if irs[0].Name != origName || irs[0].RawConfig["name"] != origRawName {
		t.Errorf("rename mutated original IR: name=%q raw=%v", irs[0].Name, irs[0].RawConfig["name"])
	}

	// Dedup removes duplicate wireguard with same server:port
	dup := core.CloneNodeIR(irs[0])
	dup.Name = "AmneziaWG-1-dup"
	dup.RawConfig["name"] = "AmneziaWG-1-dup"
	deduped := core.RunOperatorChainIR([]*core.NodeIR{irs[0], dup}, []core.OperatorRule{
		{Type: "dedup", Params: map[string]any{"mode": "serverPort", "includeProtocol": true}},
	}, nil)
	if len(deduped) != 1 {
		t.Fatalf("expected dedup to collapse duplicate WG peer, got %d", len(deduped))
	}

	// Sort ascending by name
	sorted := core.RunOperatorChainIR(irs, []core.OperatorRule{
		{Type: "sort", Params: map[string]any{"keys": []any{map[string]any{"key": "name", "order": "asc"}}}},
	}, nil)
	gotNames := make([]string, len(sorted))
	for i, ir := range sorted {
		gotNames[i] = ir.Name
	}
	wantNames := []string{"AmneziaWG-1", "FutureProto-1", "MASQUE_H2-1", "US住宅-1"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("sort mismatch: got %v want %v", gotNames, wantNames)
	}
}
