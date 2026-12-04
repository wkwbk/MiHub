package probe

import (
	"encoding/json"
	"testing"
)

func TestBuildXrayProbeConfigXHTTPAndECH(t *testing.T) {
	rawURI := "vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?encryption=none&security=tls&sni=cdn.example.com&alpn=h3&fp=chrome&type=xhttp&host=cdn.example.com&path=%2Fxhttp&mode=auto&ech=cloudflare-ech.com%2Bhttps%3A%2F%2Fdns.alidns.com%2Fdns-query#ID-BZ2"
	parsed, err := ParseProxyURI(rawURI)
	if err != nil {
		t.Fatalf("ParseProxyURI failed: %v", err)
	}
	if parsed.Network != "xhttp" || parsed.Mode != "auto" {
		t.Fatalf("expected xhttp/auto, got %q/%q", parsed.Network, parsed.Mode)
	}
	if parsed.ECH != "cloudflare-ech.com+https://dns.alidns.com/dns-query" {
		t.Fatalf("unexpected ECH parsed value: %q", parsed.ECH)
	}

	cfgBytes, err := BuildXrayProbeConfig([]coreProbeItem{
		{Index: 0, Parsed: parsed, LocalPort: 31001},
	})
	if err != nil {
		t.Fatalf("BuildXrayProbeConfig failed: %v", err)
	}

	var cfg map[string]any
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		t.Fatalf("invalid xray JSON: %v", err)
	}
	outbounds := cfg["outbounds"].([]any)
	ob := outbounds[0].(map[string]any)
	if ob["protocol"] != "vless" {
		t.Fatalf("expected vless protocol, got %v", ob["protocol"])
	}
	stream := ob["streamSettings"].(map[string]any)
	if stream["network"] != "xhttp" {
		t.Fatalf("expected network=xhttp, got %v", stream["network"])
	}
	xs := stream["xhttpSettings"].(map[string]any)
	if xs["mode"] != "auto" || xs["path"] != "/xhttp" || xs["host"] != "cdn.example.com" {
		t.Fatalf("unexpected xhttpSettings: %+v", xs)
	}
	tls := stream["tlsSettings"].(map[string]any)
	if tls["echConfigList"] != "cloudflare-ech.com+https://dns.alidns.com/dns-query" {
		t.Fatalf("unexpected tlsSettings.echConfigList: %v", tls["echConfigList"])
	}
}

func TestSelectEngineForProxyRouting(t *testing.T) {
	cores := map[string]CoreInfo{
		EngineSingBox: {Engine: EngineSingBox, Path: "/bin/sing-box"},
		EngineXray:    {Engine: EngineXray, Path: "/bin/xray"},
	}

	// XHTTP + ECH routes to xray automatically
	xhttpProxy, err := ParseProxyURI("vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?type=xhttp&security=tls&ech=cloudflare-ech.com#XHTTP")
	if err != nil {
		t.Fatalf("ParseProxyURI xhttp: %v", err)
	}
	chosen, ok := selectEngineForProxy(xhttpProxy, "", cores)
	if !ok || chosen.Engine != EngineXray {
		t.Fatalf("expected xray for xhttp, got %+v (ok=%v)", chosen, ok)
	}

	// Hysteria2 routes to sing-box automatically
	hy2Proxy, err := ParseProxyURI("hysteria2://pw@us.example.com:443?sni=us.example.com#HY2")
	if err != nil {
		t.Fatalf("ParseProxyURI hy2: %v", err)
	}
	chosen, ok = selectEngineForProxy(hy2Proxy, "auto", cores)
	if !ok || chosen.Engine != EngineSingBox {
		t.Fatalf("expected sing-box for hy2, got %+v (ok=%v)", chosen, ok)
	}

	// Explicit override chooses xray even for regular vless
	vlessTCP, _ := ParseProxyURI("vless://11111111-1111-1111-1111-111111111111@jp.example.com:443?type=tcp&security=tls#TCP")
	chosen, ok = selectEngineForProxy(vlessTCP, "xray", cores)
	if !ok || chosen.Engine != EngineXray {
		t.Fatalf("expected explicit xray, got %+v (ok=%v)", chosen, ok)
	}

	// Missing xray for xhttp must not silently run with sing-box
	onlySB := map[string]CoreInfo{EngineSingBox: cores[EngineSingBox]}
	if _, ok := selectEngineForProxy(xhttpProxy, "", onlySB); ok {
		t.Fatalf("expected false when xhttp needs xray but only sing-box is installed")
	}
}
