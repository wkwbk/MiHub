package core

import (
	"strings"
	"testing"
)

func TestPhase3ParsersIRAndCleanupParity(t *testing.T) {
	// 1. AnyTLS default port 443 when omitted (IPv4/domain & IPv6)
	irAny := ParseAnyTLSURLToNodeIR("anytls://pass123@example.com?sni=sni.example.com#AnyDefault")
	if irAny == nil || irAny.Port != 443 || irAny.Server != "example.com" {
		t.Fatalf("expected anytls to default port 443, got %+v", irAny)
	}
	irAnyV6 := ParseAnyTLSURLToNodeIR("anytls://pass123@[2001:db8::1]?sni=v6.example#AnyV6")
	if irAnyV6 == nil || irAnyV6.Port != 443 || irAnyV6.Server != "2001:db8::1" {
		t.Fatalf("expected anytls ipv6 to default port 443, got %+v", irAnyV6)
	}

	// 2. SSR remarks with '+' preserved in ParseNodeInfo
	// "A?A" in base64 or a string producing '+' in std base64: ">>?" encodes to "Pj4/" and "?>?" encodes to "Pz4/"; "???" -> "Pz8/", "<<?" -> "PDw/", "~?" -> "fj8/", "HK+US" -> "SEsrVVM=" -> wait: "HK>US" -> "SEs+VVM="
	remB64 := UTF8ToBase64("HK>US")
	if !strings.Contains(remB64, "+") {
		t.Fatalf("expected '+' in test base64, got %q", remB64)
	}
	ssrPayload := UTF8ToBase64("1.2.3.4:8388:origin:aes-256-cfb:plain:cGFzcw/?remarks=" + remB64)
	infoSSR := ParseNodeInfo("ssr://" + ssrPayload)
	if infoSSR.Name != "HK>US" {
		t.Fatalf("expected ssr remarks with '+' decoded cleanly as HK>US, got %q", infoSSR.Name)
	}

	// 3. SetNodeName on vmess:// with #fragment & newline stripping
	vmessJSON := `{"v":"2","ps":"OldName","add":"1.1.1.1","port":"443","id":"11111111-1111-1111-1111-111111111111","net":"tcp","tls":"tls"}`
	vmessWithFrag := "vmess://" + UTF8ToBase64(vmessJSON) + "#staleFrag"
	renamedVMess := SetNodeName(vmessWithFrag, "New\r\nName")
	if strings.Contains(renamedVMess, "#staleFrag") {
		t.Fatalf("expected stale fragment stripped from vmess link: %s", renamedVMess)
	}
	if ParseNodeInfo(renamedVMess).Name != "NewName" {
		t.Fatalf("expected vmess ps renamed to NewName, got %q", ParseNodeInfo(renamedVMess).Name)
	}

	// 4. CleanNodeURL + FixNodeUrlEncoding double-encoded userinfo
	fixedURL := CleanNodeURL("trojan://user%253Apass@1.2.3.4:443#Demo")
	if !strings.Contains(fixedURL, "trojan://user:pass@1.2.3.4:443") {
		t.Fatalf("expected CleanNodeURL to fix double-encoded colon, got %q", fixedURL)
	}

	// 5. Sing-box extractor: rejects server_port: 0, accepts single outbound object
	if res := ExtractSingboxNodes(map[string]any{
		"outbounds": map[string]any{
			"type":        "trojan",
			"tag":         "ZeroPort",
			"server":      "1.1.1.1",
			"server_port": 0,
			"password":    "p",
		},
	}); len(res) != 0 {
		t.Fatalf("expected server_port: 0 to be rejected, got %v", res)
	}
	if res := ExtractSingboxNodes(map[string]any{
		"outbounds": map[string]any{
			"type":        "trojan",
			"tag":         "SingleObj",
			"server":      "1.1.1.1",
			"server_port": 443,
			"password":    "p",
		},
	}); len(res) != 1 {
		t.Fatalf("expected single outbound object extracted, got %v", res)
	}
}

func TestPhase3ClashIRAndOperatorsParity(t *testing.T) {
	// 1. ClashProxyToNodeIR: h2 path array, non-Hy2 fingerprint -> clientFingerprint, ShadowTLS, aliases, metadata
	ir := ClashProxyToNodeIR(map[string]any{
		"name":                "ShadowNode",
		"type":                "vless",
		"server":              "1.2.3.4",
		"port":                443,
		"uuid":                "11111111-1111-1111-1111-111111111111",
		"network":             "http",
		"tls":                 true,
		"fingerprint":         "chrome",
		"shadow-tls-password": "stpwd",
		"shadow-tls-sni":      "st.example.com",
		"shadow-tls-version":  3,
		"httpOpts": map[string]any{
			"path":    []any{"/api"},
			"headers": map[string]any{"Host": "cdn.example.com"},
		},
		"metadata": map[string]any{
			"region":     "HK",
			"multiplier": 1.5,
		},
	}, ParseNodeIROptions{})
	if ir == nil {
		t.Fatalf("expected ClashProxyToNodeIR to succeed")
	}
	if ir.Transport == nil || ir.Transport.Path != "/api" || ir.Transport.Host != "cdn.example.com" {
		t.Fatalf("unexpected h2/http transport: %+v", ir.Transport)
	}
	if ir.TLS == nil || ir.TLS.ClientFingerprint != "chrome" {
		t.Fatalf("expected non-hy2 fingerprint mapped to clientFingerprint=chrome, got %+v", ir.TLS)
	}
	if ir.ProtocolParams["shadowTlsPassword"] != "stpwd" || ir.ProtocolParams["shadowTlsSni"] != "st.example.com" {
		t.Fatalf("expected ShadowTLS params preserved, got %+v", ir.ProtocolParams)
	}
	if ir.Metadata == nil || ir.Metadata.Multiplier != 1.5 {
		t.Fatalf("expected metadata copied, got %+v", ir.Metadata)
	}

	// Empty auth fields should not emit password:"" for socks5
	socksMap := NodeIRToClashProxy(&NodeIR{
		Name:     "S5",
		Protocol: "socks5",
		Server:   "1.1.1.1",
		Port:     1080,
		Auth:     &NodeIRAuth{},
	}, ClashProxyOptions{})
	if _, hasPwd := socksMap["password"]; hasPwd {
		t.Fatalf("did not expect empty password key on unauthenticated socks5 proxy")
	}

	// 2. RunOperatorChain: default target="base64", url in DSL context, []string slice in params
	urls := []string{
		"vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443?security=reality&pbk=abc#NodeA",
		"trojan://pass@2.2.2.2:443#NodeB",
	}
	ops := []OperatorRule{
		{
			Type: "filter",
			Params: map[string]any{
				"protocols": map[string]any{
					"enabled": true,
					"values":  []string{"vless"},
				},
			},
		},
		{
			Type: "script",
			Params: map[string]any{
				"dsl": []any{
					map[string]any{
						"action":     "filter",
						"expression": `contains(url, "reality")`,
					},
					map[string]any{
						"action":   "rename",
						"template": `{name}-{target}`,
					},
				},
			},
		},
	}
	out := RunOperatorChain(urls, ops, nil)
	if len(out) != 1 || !strings.Contains(out[0], "NodeA-base64") {
		t.Fatalf("expected default target & url DSL match in RunOperatorChain, got %v", out)
	}

	// 3. IsSafeUserRegexPattern counts runes rather than UTF-8 bytes
	cjkPattern := strings.Repeat("港", 120) // 120 runes (< 256), 360 UTF-8 bytes (> 256)
	if !IsSafeUserRegexPattern(cjkPattern, 256) {
		t.Fatalf("expected 120-rune CJK pattern within 256-rune limit to be accepted")
	}
}

func TestParseSOCKS5URLToNodeIRBase64Credentials(t *testing.T) {
	ir := ParseSOCKS5URLToNodeIR("socks5://dXNlcjpwYXNz@104.164.49.38:7693#Webshare-B64")
	if ir == nil || ir.Auth == nil {
		t.Fatalf("expected parsed SOCKS5 NodeIR, got %+v", ir)
	}
	if ir.Auth.Username != "user" || ir.Auth.Password != "pass" {
		t.Fatalf("expected decoded user/pass, got %q / %q", ir.Auth.Username, ir.Auth.Password)
	}

	plain := ParseSOCKS5URLToNodeIR("socks5://plainuser:plainpass@104.164.49.38:7693#Plain")
	if plain == nil || plain.Auth == nil || plain.Auth.Username != "plainuser" || plain.Auth.Password != "plainpass" {
		t.Fatalf("expected plain credentials preserved, got %+v", plain)
	}
}
