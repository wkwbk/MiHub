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

func TestSurgeAndQXExtendedProtocolExtraction(t *testing.T) {
	input := strings.Join([]string{
		`Surge-VMess = vmess, vmess.example.com, 443, username=11111111-1111-1111-1111-111111111111, ws=true, ws-path=/ws, ws-headers=Host:cdn.example.com, tls=true, sni=cdn.example.com`,
		`Surge-HTTP = http-proxy, http.example.com, 8080, alice, secret`,
		`vmess=qxvm.example.com:443, method=chacha20-poly1305, password=22222222-2222-2222-2222-222222222222, obfs=wss, obfs-host=qx.example.com, obfs-uri=/qws, tag=QX-VMess`,
		`vmess=QX-VMess-Legacy, qxvm2.example.com, 8443, aes-128-gcm, 33333333-3333-3333-3333-333333333333, 0, over-tls=true, obfs=ws, obfs-host=legacy.example.com, obfs-uri=/lws`,
		`tuic=tuic.example.com:9443, uuid=44444444-4444-4444-4444-444444444444, password=tuicpass, sni=tuic.example.com, congestion-controller=bbr, udp-relay=native, tag=QX-TUIC`,
		`tuic=QX-TUIC-Legacy, tuic2.example.com, 9444, 55555555-5555-5555-5555-555555555555, legacyPass, sni=tuic2.example.com, tls-verification=false`,
	}, "\n")

	urls := ExtractValidNodes(input)
	if len(urls) != 6 {
		t.Fatalf("expected 6 extracted URLs, got %d: %v", len(urls), urls)
	}

	irSurgeVMess := ParseURLToNodeIR(urls[0], ParseNodeIROptions{})
	if irSurgeVMess == nil || irSurgeVMess.Protocol != "vmess" || irSurgeVMess.Name != "Surge-VMess" {
		t.Fatalf("unexpected Surge VMess IR: %+v", irSurgeVMess)
	}
	if irSurgeVMess.Transport == nil || irSurgeVMess.Transport.Type != "ws" || irSurgeVMess.Transport.Path != "/ws" || irSurgeVMess.Transport.Host != "cdn.example.com" {
		t.Fatalf("unexpected Surge VMess transport: %+v", irSurgeVMess.Transport)
	}
	if irSurgeVMess.TLS == nil || !irSurgeVMess.TLS.Enabled || irSurgeVMess.TLS.SNI == nil || *irSurgeVMess.TLS.SNI != "cdn.example.com" {
		t.Fatalf("unexpected Surge VMess TLS: %+v", irSurgeVMess.TLS)
	}

	irSurgeHTTP := ParseURLToNodeIR(urls[1], ParseNodeIROptions{})
	if irSurgeHTTP == nil || irSurgeHTTP.Protocol != "http" || irSurgeHTTP.Port != 8080 || irSurgeHTTP.Name != "Surge-HTTP" {
		t.Fatalf("unexpected Surge http-proxy IR: %+v", irSurgeHTTP)
	}
	if irSurgeHTTP.Auth == nil || irSurgeHTTP.Auth.Username != "alice" || irSurgeHTTP.Auth.Password != "secret" {
		t.Fatalf("unexpected Surge http-proxy Auth: %+v", irSurgeHTTP.Auth)
	}

	irQXVMess := ParseURLToNodeIR(urls[2], ParseNodeIROptions{})
	if irQXVMess == nil || irQXVMess.Protocol != "vmess" || irQXVMess.Name != "QX-VMess" {
		t.Fatalf("unexpected QX VMess IR: %+v", irQXVMess)
	}
	if irQXVMess.Auth == nil || irQXVMess.Auth.Cipher != "chacha20-poly1305" {
		t.Fatalf("unexpected QX VMess cipher: %+v", irQXVMess.Auth)
	}
	if irQXVMess.TLS == nil || !irQXVMess.TLS.Enabled || irQXVMess.Transport == nil || irQXVMess.Transport.Type != "ws" || irQXVMess.Transport.Host != "qx.example.com" || irQXVMess.Transport.Path != "/qws" {
		t.Fatalf("unexpected QX VMess TLS/transport: tls=%+v tr=%+v", irQXVMess.TLS, irQXVMess.Transport)
	}

	irQXVMessLegacy := ParseURLToNodeIR(urls[3], ParseNodeIROptions{})
	if irQXVMessLegacy == nil || irQXVMessLegacy.Protocol != "vmess" || irQXVMessLegacy.Name != "QX-VMess-Legacy" || irQXVMessLegacy.TLS == nil || !irQXVMessLegacy.TLS.Enabled {
		t.Fatalf("unexpected QX legacy VMess IR: %+v", irQXVMessLegacy)
	}
	if irQXVMessLegacy.Auth == nil || irQXVMessLegacy.Auth.Cipher != "aes-128-gcm" {
		t.Fatalf("unexpected QX legacy VMess cipher: %+v", irQXVMessLegacy.Auth)
	}

	irQXTuic := ParseURLToNodeIR(urls[4], ParseNodeIROptions{})
	if irQXTuic == nil || irQXTuic.Protocol != "tuic" || irQXTuic.Name != "QX-TUIC" {
		t.Fatalf("unexpected QX TUIC IR: %+v", irQXTuic)
	}
	if irQXTuic.Auth == nil || irQXTuic.Auth.UUID != "44444444-4444-4444-4444-444444444444" || irQXTuic.Auth.Password != "tuicpass" {
		t.Fatalf("unexpected QX TUIC Auth: %+v", irQXTuic.Auth)
	}
	if irQXTuic.ProtocolParams["congestionController"] != "bbr" || irQXTuic.ProtocolParams["udpRelayMode"] != "native" {
		t.Fatalf("unexpected QX TUIC protocol params: %+v", irQXTuic.ProtocolParams)
	}

	irQXTuicLegacy := ParseURLToNodeIR(urls[5], ParseNodeIROptions{})
	if irQXTuicLegacy == nil || irQXTuicLegacy.Protocol != "tuic" || irQXTuicLegacy.Name != "QX-TUIC-Legacy" {
		t.Fatalf("unexpected QX legacy TUIC IR: %+v", irQXTuicLegacy)
	}
	if irQXTuicLegacy.TLS == nil || irQXTuicLegacy.TLS.SkipCertVerify == nil || !*irQXTuicLegacy.TLS.SkipCertVerify {
		t.Fatalf("expected SkipCertVerify=true on QX legacy TUIC, got %+v", irQXTuicLegacy.TLS)
	}

	edgeInput := strings.Join([]string{
		`vmess=qxtls.example.com:443, method=none, password=66666666-6666-6666-6666-666666666666, over-tls=true, tls-host=tls.example.com, tag=QX-TCP-TLS`,
		`tuic=[2001:db8::1]:9443, uuid=77777777-7777-7777-7777-777777777777, password=v6pass, sni=v6.example.com, tag=QX-TUIC-V6`,
		`tuic=tuicv4.example.com:9443, token=v4-secret-token, sni=v4.example.com, tag=QX-TUIC-V4`,
		`https-proxy-hk = http-proxy, 1.2.3.4, 8080`,
	}, "\n")
	edgeURLs := ExtractValidNodes(edgeInput)
	if len(edgeURLs) != 4 {
		t.Fatalf("expected 4 edge URLs, got %d: %v", len(edgeURLs), edgeURLs)
	}

	irQXTlsHost := ParseURLToNodeIR(edgeURLs[0], ParseNodeIROptions{})
	if irQXTlsHost == nil || irQXTlsHost.TLS == nil || !irQXTlsHost.TLS.Enabled || irQXTlsHost.TLS.SNI == nil || *irQXTlsHost.TLS.SNI != "tls.example.com" {
		t.Fatalf("expected QX VMess tls-host mapped to SNI, got %+v", irQXTlsHost)
	}
	if !strings.Contains(edgeURLs[1], "@[2001:db8::1]:9443") {
		t.Fatalf("expected bracketed IPv6 host:port in QX TUIC URI, got %q", edgeURLs[1])
	}
	irQXV6 := ParseURLToNodeIR(edgeURLs[1], ParseNodeIROptions{})
	if irQXV6 == nil || irQXV6.Server != "2001:db8::1" || irQXV6.Port != 9443 {
		t.Fatalf("expected parsed IPv6 TUIC server/port, got %+v", irQXV6)
	}
	if !strings.HasPrefix(edgeURLs[2], "tuic://v4-secret-token@tuicv4.example.com:9443") {
		t.Fatalf("expected QX TUIC v4 token-only URI, got %q", edgeURLs[2])
	}
	irQXV4 := ParseURLToNodeIR(edgeURLs[2], ParseNodeIROptions{})
	if irQXV4 == nil || irQXV4.Protocol != "tuic" || irQXV4.Auth == nil || irQXV4.Auth.UUID != "v4-secret-token" || irQXV4.Auth.Password != "" {
		t.Fatalf("expected QX TUIC v4 token-only parsed, got %+v", irQXV4)
	}
	if !strings.HasPrefix(edgeURLs[3], "http://1.2.3.4:8080#") {
		t.Fatalf("expected Surge http-proxy with https-proxy-* name to stay http://, got %q", edgeURLs[3])
	}
}
