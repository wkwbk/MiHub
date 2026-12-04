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

	// Hysteria2 routes to sing-box automatically when both are installed
	hy2Proxy, err := ParseProxyURI("hysteria2://pw@us.example.com:443?sni=us.example.com#HY2")
	if err != nil {
		t.Fatalf("ParseProxyURI hy2: %v", err)
	}
	chosen, ok = selectEngineForProxy(hy2Proxy, "auto", cores)
	if !ok || chosen.Engine != EngineSingBox {
		t.Fatalf("expected sing-box for hy2 when both installed, got %+v (ok=%v)", chosen, ok)
	}

	// Hysteria2 falls back to xray when only xray is installed
	onlyXray := map[string]CoreInfo{EngineXray: cores[EngineXray]}
	chosen, ok = selectEngineForProxy(hy2Proxy, "auto", onlyXray)
	if !ok || chosen.Engine != EngineXray {
		t.Fatalf("expected xray fallback for hy2 when only xray installed, got %+v (ok=%v)", chosen, ok)
	}

	// TUIC and AnyTLS are unsupported when only xray is installed
	tuicProxy, err := ParseProxyURI("tuic://22222222-2222-2222-2222-222222222222:pw@id.example.com:443?sni=id.example.com#TUIC")
	if err != nil {
		t.Fatalf("ParseProxyURI tuic: %v", err)
	}
	if _, ok := selectEngineForProxy(tuicProxy, "auto", onlyXray); ok {
		t.Fatalf("expected false for tuic when only xray is installed")
	}
	if _, ok := selectEngineForProxy(tuicProxy, "xray", cores); ok {
		t.Fatalf("expected false when xray is explicitly requested for tuic")
	}

	anytlsProxy, err := ParseProxyURI("anytls://pw@jp.example.com:443?sni=jp.example.com#AnyTLS")
	if err != nil {
		t.Fatalf("ParseProxyURI anytls: %v", err)
	}
	if _, ok := selectEngineForProxy(anytlsProxy, "auto", onlyXray); ok {
		t.Fatalf("expected false for anytls when only xray is installed")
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
	if _, ok := selectEngineForProxy(xhttpProxy, "sing-box", cores); ok {
		t.Fatalf("expected false when sing-box is explicitly requested for xhttp")
	}
}

func TestBuildXrayProbeConfigHysteria2(t *testing.T) {
	rawURI := "hysteria2://my-secret@hk.example.com:24451?sni=hk.example.com&insecure=1&obfs=salamander&obfs-password=obfs-pw#HK-HY2"
	parsed, err := ParseProxyURI(rawURI)
	if err != nil {
		t.Fatalf("ParseProxyURI hy2 failed: %v", err)
	}

	cfgBytes, err := BuildXrayProbeConfig([]coreProbeItem{
		{Index: 0, Parsed: parsed, LocalPort: 31002},
	})
	if err != nil {
		t.Fatalf("BuildXrayProbeConfig hy2 failed: %v", err)
	}

	var cfg map[string]any
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		t.Fatalf("invalid xray JSON: %v", err)
	}
	outbounds := cfg["outbounds"].([]any)
	ob := outbounds[0].(map[string]any)
	if ob["protocol"] != "hysteria" {
		t.Fatalf("expected protocol=hysteria, got %v", ob["protocol"])
	}
	settings := ob["settings"].(map[string]any)
	if int(settings["version"].(float64)) != 2 || settings["address"] != "hk.example.com" || int(settings["port"].(float64)) != 24451 {
		t.Fatalf("unexpected settings: %+v", settings)
	}

	stream := ob["streamSettings"].(map[string]any)
	if stream["network"] != "hysteria" || stream["security"] != "tls" {
		t.Fatalf("unexpected stream network/security: %+v", stream)
	}
	tls := stream["tlsSettings"].(map[string]any)
	if tls["serverName"] != "hk.example.com" || tls["allowInsecure"] != true {
		t.Fatalf("unexpected tlsSettings: %+v", tls)
	}
	alpn := tls["alpn"].([]any)
	if len(alpn) != 1 || alpn[0] != "h3" {
		t.Fatalf("unexpected alpn: %+v", alpn)
	}
	hySettings := stream["hysteriaSettings"].(map[string]any)
	if int(hySettings["version"].(float64)) != 2 || hySettings["auth"] != "my-secret" {
		t.Fatalf("unexpected hysteriaSettings: %+v", hySettings)
	}
	finalmask := stream["finalmask"].(map[string]any)
	udpMasks := finalmask["udp"].([]any)
	if len(udpMasks) != 1 {
		t.Fatalf("expected 1 udp finalmask, got %+v", udpMasks)
	}
	mask0 := udpMasks[0].(map[string]any)
	if mask0["type"] != "salamander" {
		t.Fatalf("expected salamander mask, got %+v", mask0)
	}
	maskSettings := mask0["settings"].(map[string]any)
	if maskSettings["password"] != "obfs-pw" {
		t.Fatalf("unexpected salamander password: %+v", maskSettings)
	}
}
