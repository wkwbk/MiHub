package xraycfg

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
)

func TestGenerateVLESSEncryptionKeyPair(t *testing.T) {
	dec, enc, auth, err := GenerateVLESSEncryptionKeyPair("")
	if err != nil {
		t.Fatalf("GenerateVLESSEncryptionKeyPair default failed: %v", err)
	}
	if auth != "x25519" {
		t.Fatalf("expected default auth x25519, got %q", auth)
	}
	if !strings.HasPrefix(dec, "mlkem768x25519plus.native.600s.") {
		t.Fatalf("unexpected decryption prefix: %s", dec)
	}
	if !strings.HasPrefix(enc, "mlkem768x25519plus.native.0rtt.") {
		t.Fatalf("unexpected encryption prefix: %s", enc)
	}
	decKey, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(dec, "mlkem768x25519plus.native.600s."))
	if err != nil || len(decKey) != 32 {
		t.Fatalf("expected 32-byte x25519 private key, got len=%d err=%v", len(decKey), err)
	}
	encKey, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(enc, "mlkem768x25519plus.native.0rtt."))
	if err != nil || len(encKey) != 32 {
		t.Fatalf("expected 32-byte x25519 public key, got len=%d err=%v", len(encKey), err)
	}

	decPQ, encPQ, authPQ, err := GenerateVLESSEncryptionKeyPair("mlkem768")
	if err != nil {
		t.Fatalf("GenerateVLESSEncryptionKeyPair mlkem768 failed: %v", err)
	}
	if authPQ != "mlkem768" {
		t.Fatalf("expected auth mlkem768, got %q", authPQ)
	}
	seedBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(decPQ, "mlkem768x25519plus.native.600s."))
	if err != nil || len(seedBytes) != 64 {
		t.Fatalf("expected 64-byte mlkem768 seed, got len=%d err=%v", len(seedBytes), err)
	}
	ekBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(encPQ, "mlkem768x25519plus.native.0rtt."))
	if err != nil || len(ekBytes) != 1184 {
		t.Fatalf("expected 1184-byte mlkem768 encapsulation key, got len=%d err=%v", len(ekBytes), err)
	}

	if _, _, _, err := GenerateVLESSEncryptionKeyPair("invalid"); err == nil {
		t.Fatalf("expected error for unsupported auth mode")
	}
}

func TestRenderXHTTPRealityAndClientFiltering(t *testing.T) {
	uuidActive, _ := GenerateUUIDv4()
	uuidDisabled, _ := GenerateUUIDv4()
	uuidExpired, _ := GenerateUUIDv4()
	priv, pub, err := GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("GenerateRealityKeyPair failed: %v", err)
	}
	sid, _ := GenerateShortID()

	nowMs := int64(1_700_000_000_000)

	ib := protocol.InboundSpec{
		ID:       "ib-xhttp",
		WorkerID: "wk-1",
		Tag:      "vless-xhttp-443",
		Remark:   "JP-XHTTP",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "xhttp",
			Security: "reality",
			XHTTPSettings: &protocol.XHTTPSettings{
				Path: "/xhttp-path",
				Host: "cdn.example.com",
				Mode: "packet-up",
			},
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  priv,
				PublicKey:   pub,
				ShortIds:    []string{sid},
				Fingerprint: "chrome",
				SpiderX:     "/",
			},
		},
		Sniffing: protocol.SniffingSettings{
			Enabled:      true,
			DestOverride: DefaultSniffingDestOverride,
		},
		Clients: []protocol.ClientSpec{
			{ID: "c1", TelemetryKey: "alice", Email: "alice", UUID: uuidActive, Enable: true, ExpiryTime: nowMs + 60_000},
			{ID: "c2", Email: "bob-off", UUID: uuidDisabled, Enable: false, ExpiryTime: 0},
			{ID: "c3", Email: "carol-exp", UUID: uuidExpired, Enable: true, ExpiryTime: nowMs - 1},
		},
	}

	link := BuildClientShareLink(ib, ib.Clients[0], "jp.example.com")
	for _, mustContain := range []string{
		"vless://" + uuidActive + "@jp.example.com:443?",
		"type=xhttp",
		"security=reality",
		"pbk=" + pub,
		"sid=" + sid,
		"sni=www.microsoft.com",
		"fp=chrome",
		"mode=packet-up",
		"path=%2Fxhttp-path",
		"host=cdn.example.com",
		"#alice",
	} {
		if !strings.Contains(link, mustContain) {
			t.Fatalf("share link missing %q: %s", mustContain, link)
		}
	}

	cfgStr, err := RenderXrayConfigFull([]protocol.InboundSpec{ib}, nil, nil, nil, nil, nowMs)
	if err != nil {
		t.Fatalf("RenderXrayConfigFull failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	// Verify stats, policy, and api injection
	if _, ok := parsed["stats"]; !ok {
		t.Fatal("missing stats block")
	}
	if _, ok := parsed["policy"]; !ok {
		t.Fatal("missing policy block")
	}
	if _, ok := parsed["api"]; !ok {
		t.Fatal("missing api block")
	}

	inbounds := parsed["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("expected 2 inbounds (api + vless), got %d", len(inbounds))
	}
	apiIb := inbounds[0].(map[string]any)
	if apiIb["tag"] != "api" || apiIb["protocol"] != "dokodemo-door" {
		t.Fatalf("unexpected api inbound: %#v", apiIb)
	}

	vlessIb := inbounds[1].(map[string]any)
	settings := vlessIb["settings"].(map[string]any)
	clients := settings["clients"].([]any)
	if len(clients) != 1 {
		t.Fatalf("expected 1 active client (disabled & expired filtered), got %d", len(clients))
	}
	if clients[0].(map[string]any)["email"] != "alice" {
		t.Fatalf("expected active client alice, got %#v", clients[0])
	}

	stream := vlessIb["streamSettings"].(map[string]any)
	if stream["network"] != "xhttp" || stream["security"] != "reality" {
		t.Fatalf("unexpected streamSettings: %#v", stream)
	}
	xhttp := stream["xhttpSettings"].(map[string]any)
	if xhttp["mode"] != "packet-up" || xhttp["path"] != "/xhttp-path" {
		t.Fatalf("unexpected xhttpSettings: %#v", xhttp)
	}
}

func TestRenderWSTLSAndShadowsocks2022(t *testing.T) {
	wsIb := protocol.InboundSpec{
		ID:       "ib-ws",
		WorkerID: "wk-1",
		Tag:      "trojan-ws-443",
		Remark:   "SG-WS",
		Protocol: "trojan",
		Listen:   "0.0.0.0",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws-trojan",
				Host: "sg.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName: "sg.example.com",
				ALPN:       []string{"h2", "http/1.1"},
				CertFile:   "/etc/ssl/cert.pem",
				KeyFile:    "/etc/ssl/key.pem",
			},
		},
		Sniffing: protocol.SniffingSettings{Enabled: true},
		Clients: []protocol.ClientSpec{
			{ID: "tc1", Email: "sg-user", Password: "secret-pass", Enable: true},
		},
	}

	wsLink := BuildClientShareLink(wsIb, wsIb.Clients[0], "sg.example.com")
	for _, part := range []string{"trojan://secret-pass@sg.example.com:443?", "type=ws", "security=tls", "sni=sg.example.com", "path=%2Fws-trojan"} {
		if !strings.Contains(wsLink, part) {
			t.Fatalf("trojan ws+tls link missing %q: %s", part, wsLink)
		}
	}

	serverPwd, _ := GenerateSSPassword("2022-blake3-aes-128-gcm")
	clientPwd, _ := GenerateSSPassword("2022-blake3-aes-128-gcm")
	ssIb := protocol.InboundSpec{
		ID:       "ib-ss",
		WorkerID: "wk-1",
		Tag:      "ss-2022-8388",
		Remark:   "US-SS2022",
		Protocol: "shadowsocks",
		Listen:   "0.0.0.0",
		Port:     8388,
		Enabled:  true,
		Method:   "2022-blake3-aes-128-gcm",
		Password: serverPwd,
		Sniffing: protocol.SniffingSettings{Enabled: true},
		Clients: []protocol.ClientSpec{
			{ID: "sc1", Email: "us-user", Password: clientPwd, Enable: true},
		},
	}

	ssLink := BuildClientShareLink(ssIb, ssIb.Clients[0], "us.example.com")
	expectedUserInfo := base64.RawURLEncoding.EncodeToString([]byte("2022-blake3-aes-128-gcm:" + serverPwd + ":" + clientPwd))
	if !strings.HasPrefix(ssLink, "ss://"+expectedUserInfo+"@us.example.com:8388#us-user") {
		t.Fatalf("unexpected ss2022 share link: %s", ssLink)
	}

	cfgStr, err := RenderXrayConfigFull([]protocol.InboundSpec{wsIb, ssIb}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderXrayConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	inbounds := parsed["inbounds"].([]any)
	if len(inbounds) != 3 {
		t.Fatalf("expected 3 inbounds (api + trojan + ss), got %d", len(inbounds))
	}
}

func TestImportOutboundAndRoutingMerge(t *testing.T) {
	uri := "vless://11111111-1111-1111-1111-111111111111@exit.example.com:443?type=tcp&security=reality&pbk=PUBKEY123&sid=abcd&sni=www.apple.com&fp=chrome&flow=xtls-rprx-vision#US-Exit"
	ob, err := ImportOutboundFromURI(uri, "us-exit", "US Exit")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI failed: %v", err)
	}
	ob.IsDefault = true

	warpOb := BuildWireGuardOutbound("warp-out", "WARP", "privkey", "172.16.0.2/32", "peerpub", "engage.cloudflareclient.com:2408", []int{1, 2, 3}, 1280)

	rules := []protocol.RoutingRuleSpec{
		{
			ID:          "r1",
			Remark:      "Block BT",
			Enabled:     true,
			Type:        "field",
			Protocol:    []string{"bittorrent"},
			OutboundTag: "blocked",
		},
		{
			ID:          "r2",
			Remark:      "OpenAI via WARP",
			Enabled:     true,
			Type:        "field",
			Domain:      []string{"geosite:openai"},
			OutboundTag: "warp-out",
		},
		{
			ID:          "r3",
			Remark:      "Disabled rule",
			Enabled:     false,
			Type:        "field",
			Domain:      []string{"example.com"},
			OutboundTag: "blocked",
		},
	}

	cfgStr, err := RenderXrayConfigFull(nil, []protocol.OutboundSpec{*ob, warpOb}, rules, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderXrayConfig failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	outs := parsed["outbounds"].([]any)
	if len(outs) != 4 {
		t.Fatalf("expected 4 outbounds (us-exit, warp-out, direct, blocked), got %d", len(outs))
	}
	firstOut := outs[0].(map[string]any)
	if firstOut["tag"] != "us-exit" {
		t.Fatalf("expected default outbound us-exit to be first, got %v", firstOut["tag"])
	}
	stream := firstOut["streamSettings"].(map[string]any)
	reality := stream["realitySettings"].(map[string]any)
	if reality["serverName"] != "www.apple.com" || reality["publicKey"] != "PUBKEY123" || reality["shortId"] != "abcd" {
		t.Fatalf("unexpected client-side outbound realitySettings: %#v", reality)
	}

	routing := parsed["routing"].(map[string]any)
	rList := routing["rules"].([]any)
	// api + r1 + r2 (r3 disabled)
	if len(rList) != 3 {
		t.Fatalf("expected 3 active routing rules (api + r1 + r2), got %d", len(rList))
	}
}

func TestBuildClientShareLinkUsesShareHostAndPortOverrides(t *testing.T) {
	vlessIb := protocol.InboundSpec{
		Tag:       "vless-ws-10080",
		Remark:    "CDN-Node",
		Protocol:  "vless",
		Listen:    "127.0.0.1",
		Port:      10080,
		ShareHost: "cdn.example.com",
		SharePort: 443,
		StreamSettings: protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
		},
	}
	link := BuildClientShareLink(vlessIb, protocol.ClientSpec{
		Email: "user-1",
		UUID:  "11111111-1111-1111-1111-111111111111",
	}, "198.51.100.10")
	if !strings.HasPrefix(link, "vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?") {
		t.Fatalf("expected shareHost/sharePort override in vless link, got %s", link)
	}

	ipv6TrojanIb := protocol.InboundSpec{
		Tag:       "trojan-443",
		Remark:    "NAT-V6",
		Protocol:  "trojan",
		Port:      10000,
		SharePort: 25432,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "tls",
		},
	}
	v6Link := BuildClientShareLink(ipv6TrojanIb, protocol.ClientSpec{
		Email:    "v6-user",
		Password: "pw",
	}, "2001:db8::1")
	if !strings.HasPrefix(v6Link, "trojan://pw@[2001:db8::1]:25432?") {
		t.Fatalf("expected bracketed IPv6 host with sharePort override, got %s", v6Link)
	}
}

func TestHTTPUpgradeTransportAndOutboundRoundtrip(t *testing.T) {
	uuid := "33333333-3333-3333-3333-333333333333"
	ib := protocol.InboundSpec{
		ID:       "ib-hu",
		WorkerID: "wk-1",
		Tag:      "vless-hu-443",
		Remark:   "CF-HU",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "httpupgrade",
			Security: "tls",
			HTTPUpgradeSettings: &protocol.HTTPUpgradeSettings{
				Path: "/hu-edge",
				Host: "cf.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName: "cf.example.com",
				ALPN:       []string{"http/1.1"},
			},
		},
		Clients: []protocol.ClientSpec{{ID: "c1", Email: "hu-user", UUID: uuid, Enable: true}},
	}

	link := BuildClientShareLink(ib, ib.Clients[0], "cf.example.com")
	if !strings.Contains(link, "type=httpupgrade") || !strings.Contains(link, "path=%2Fhu-edge") || !strings.Contains(link, "host=cf.example.com") {
		t.Fatalf("unexpected httpupgrade share link: %s", link)
	}

	cfgStr, err := RenderXrayConfigFull([]protocol.InboundSpec{ib}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderXrayConfig httpupgrade failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	inbounds := parsed["inbounds"].([]any)
	vlessIb := inbounds[1].(map[string]any)
	stream := vlessIb["streamSettings"].(map[string]any)
	hu := stream["httpupgradeSettings"].(map[string]any)
	if stream["network"] != "httpupgrade" || hu["path"] != "/hu-edge" || hu["host"] != "cf.example.com" {
		t.Fatalf("unexpected httpupgrade streamSettings: %#v", stream)
	}

	ob, err := ImportOutboundFromURI(link, "hu-out", "HU Out")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI httpupgrade failed: %v", err)
	}
	if ob.StreamSettings == nil || ob.StreamSettings.Network != "httpupgrade" || ob.StreamSettings.HTTPUpgradeSettings == nil || ob.StreamSettings.HTTPUpgradeSettings.Path != "/hu-edge" {
		t.Fatalf("unexpected imported httpupgrade outbound: %+v", ob)
	}
	renderedOb := BuildOutboundStreamSettings(ob.StreamSettings)
	if renderedOb["network"] != "httpupgrade" {
		t.Fatalf("expected outbound network=httpupgrade, got %#v", renderedOb)
	}
}

func TestFreedomDomainStrategyAndStatsUserOnline(t *testing.T) {
	directOb := protocol.OutboundSpec{
		ID:             "ob-direct",
		Tag:            "direct",
		Protocol:       "freedom",
		IsDefault:      true,
		DomainStrategy: "prefer_ipv4",
	}
	cfgStr, err := RenderXrayConfigFull(nil, []protocol.OutboundSpec{directOb}, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderXrayConfig failed: %v", err)
	}
	if directOb.Settings != nil {
		t.Fatalf("expected RenderXrayConfig not to mutate OutboundSpec.Settings, got %#v", directOb.Settings)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	outs := parsed["outbounds"].([]any)
	first := outs[0].(map[string]any)
	settings := first["settings"].(map[string]any)
	if settings["domainStrategy"] != "UseIPv4v6" {
		t.Fatalf("expected freedom domainStrategy=UseIPv4v6, got %#v", settings["domainStrategy"])
	}
	levels := parsed["policy"].(map[string]any)["levels"].(map[string]any)
	lvl0 := levels["0"].(map[string]any)
	if lvl0["statsUserOnline"] != true {
		t.Fatalf("expected statsUserOnline=true in policy level 0, got %#v", lvl0)
	}
}

func TestImportOutboundFromURIAllProtocols(t *testing.T) {
	// 1. VMess ws + TLS (uppercase) + alpn + fp
	vmessJSON := `{"v":"2","ps":"VMess-WS","add":"vm.example.com","port":443,"id":"11111111-1111-1111-1111-111111111111","net":"ws","host":"cdn.vm.com","path":"/vws","tls":"TLS","sni":"sni.vm.com","fp":"chrome","alpn":"h2,http/1.1"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	vmOb, err := ImportOutboundFromURI(vmessURI, "vm-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI vmess ws failed: %v", err)
	}
	if vmOb.Protocol != "vmess" || vmOb.Remark != "VMess-WS" || vmOb.StreamSettings == nil ||
		vmOb.StreamSettings.Network != "ws" || vmOb.StreamSettings.Security != "tls" ||
		vmOb.StreamSettings.WSSettings == nil || vmOb.StreamSettings.WSSettings.Host != "cdn.vm.com" ||
		vmOb.StreamSettings.WSSettings.Path != "/vws" || vmOb.StreamSettings.TLSSettings == nil ||
		vmOb.StreamSettings.TLSSettings.ServerName != "sni.vm.com" || vmOb.StreamSettings.TLSSettings.Fingerprint != "chrome" ||
		len(vmOb.StreamSettings.TLSSettings.ALPN) != 2 {
		t.Fatalf("unexpected vmess ws outbound: %+v", vmOb)
	}

	// 2. VMess httpupgrade + TLS host SNI fallback
	vmessHUJSON := `{"v":"2","ps":"VMess-HU","add":"hu.vm.com","port":8443,"id":"22222222-2222-2222-2222-222222222222","net":"httpupgrade","host":"edge.vm.com","path":"/hu","tls":"tls"}`
	vmHU, err := ImportOutboundFromURI("vmess://"+base64.StdEncoding.EncodeToString([]byte(vmessHUJSON)), "", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI vmess httpupgrade failed: %v", err)
	}
	if vmHU.StreamSettings == nil || vmHU.StreamSettings.Network != "httpupgrade" ||
		vmHU.StreamSettings.HTTPUpgradeSettings == nil || vmHU.StreamSettings.HTTPUpgradeSettings.Path != "/hu" ||
		vmHU.StreamSettings.TLSSettings == nil || vmHU.StreamSettings.TLSSettings.ServerName != "edge.vm.com" {
		t.Fatalf("unexpected vmess httpupgrade outbound: %+v", vmHU)
	}

	// 3. Trojan grpc + tls + alpn
	trOb, err := ImportOutboundFromURI("trojan://secret@tr.example.com:443?type=grpc&serviceName=trsvc&mode=multi&security=tls&sni=tr.example.com&alpn=h2,http/1.1#TR-gRPC", "tr-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI trojan failed: %v", err)
	}
	if trOb.Protocol != "trojan" || trOb.Remark != "TR-gRPC" || trOb.StreamSettings == nil ||
		trOb.StreamSettings.GRPCSettings == nil || trOb.StreamSettings.GRPCSettings.ServiceName != "trsvc" ||
		!trOb.StreamSettings.GRPCSettings.MultiMode || trOb.StreamSettings.TLSSettings == nil ||
		len(trOb.StreamSettings.TLSSettings.ALPN) != 2 {
		t.Fatalf("unexpected trojan grpc outbound: %+v", trOb)
	}

	// 4. VLESS TLS with fp, allowInsecure, ech
	vlOb, err := ImportOutboundFromURI("vless://33333333-3333-3333-3333-333333333333@vl.example.com:443?type=ws&path=%2Fws&security=tls&sni=vl.example.com&fp=safari&allowInsecure=true&ech=dns.alidns.com#VL-TLS", "vl-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI vless tls failed: %v", err)
	}
	renderedVL := BuildOutboundStreamSettings(vlOb.StreamSettings)
	tlsRendered := renderedVL["tlsSettings"].(map[string]any)
	if tlsRendered["fingerprint"] != "safari" || tlsRendered["allowInsecure"] != true || tlsRendered["echConfigList"] != "dns.alidns.com" {
		t.Fatalf("unexpected rendered vless tls settings: %#v", tlsRendered)
	}

	// 5. SOCKS5 with base64 userinfo
	skOb, err := ImportOutboundFromURI("socks5://dXNlcjpwYXNz@10.0.0.1:1080#Socks-B64", "sk-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI socks5 base64 failed: %v", err)
	}
	skSrv := skOb.Settings["servers"].([]map[string]any)[0]
	skUsr := skSrv["users"].([]map[string]any)[0]
	if skOb.Protocol != "socks" || skOb.StreamSettings != nil || skUsr["user"] != "user" || skUsr["pass"] != "pass" {
		t.Fatalf("unexpected socks5 outbound: %+v", skOb)
	}

	// 6. Shadowsocks
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:sspass"))
	ssOb, err := ImportOutboundFromURI("ss://"+ssUser+"@ss.example.com:8388#SS-Node", "ss-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI ss failed: %v", err)
	}
	ssSrv := ssOb.Settings["servers"].([]map[string]any)[0]
	if ssOb.Protocol != "shadowsocks" || ssSrv["method"] != "aes-256-gcm" || ssSrv["password"] != "sspass" {
		t.Fatalf("unexpected ss outbound: %+v", ssOb)
	}

	// 7. HTTP & HTTPS proxies
	httpOb, err := ImportOutboundFromURI("http://u1:p1@1.2.3.4:8080#HTTP-Node", "http-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI http failed: %v", err)
	}
	if httpOb.Protocol != "http" || httpOb.StreamSettings != nil {
		t.Fatalf("expected plain http outbound without streamSettings, got %+v", httpOb)
	}
	httpsOb, err := ImportOutboundFromURI("https://u2:p2@proxy.example.com:8443?sni=proxy.example.com#HTTPS-Node", "https-tag", "")
	if err != nil {
		t.Fatalf("ImportOutboundFromURI https failed: %v", err)
	}
	if httpsOb.Protocol != "http" || httpsOb.StreamSettings == nil || httpsOb.StreamSettings.Security != "tls" ||
		httpsOb.StreamSettings.TLSSettings == nil || httpsOb.StreamSettings.TLSSettings.ServerName != "proxy.example.com" {
		t.Fatalf("unexpected https outbound: %+v", httpsOb)
	}

	// 8. Unsupported scheme error
	if _, err := ImportOutboundFromURI("hysteria2://pw@hy.example.com:443#HY2", "", ""); err == nil || !strings.Contains(err.Error(), "unsupported outbound URI scheme") {
		t.Fatalf("expected unsupported outbound URI scheme error, got %v", err)
	}
}

func TestRenderXraySelfSignedTLSPlaceholdersAndAllowInsecureShareLink(t *testing.T) {
	ib := protocol.InboundSpec{
		ID:       "ib-vless-tls",
		WorkerID: "wk-1",
		Tag:      "vless-tls-443",
		Remark:   "SelfSigned-VLESS",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "tls",
			TLSSettings: &protocol.TLSSettings{
				ServerName:    "edge.test",
				AllowInsecure: true,
			},
		},
		Clients: []protocol.ClientSpec{
			{ID: "c1", Email: "alice", UUID: "11111111-1111-1111-1111-111111111111", Enable: true},
		},
	}

	rawCfg, err := RenderXrayConfigFull([]protocol.InboundSpec{ib}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderXrayConfigFull failed: %v", err)
	}
	if !strings.Contains(rawCfg, selfsigned.CertPlaceholder("edge.test")) || !strings.Contains(rawCfg, selfsigned.KeyPlaceholder("edge.test")) {
		t.Fatalf("expected self-signed placeholders in Xray tlsSettings, got:\n%s", rawCfg)
	}

	certsDir := t.TempDir()
	bound, err := selfsigned.ProvisionAndBind(rawCfg, certsDir, []string{"edge.test"})
	if err != nil {
		t.Fatalf("ProvisionAndBind failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(bound), &parsed); err != nil {
		t.Fatalf("bound Xray config invalid JSON: %v\n%s", err, bound)
	}
	inbs := parsed["inbounds"].([]any)
	stream := inbs[1].(map[string]any)["streamSettings"].(map[string]any)
	certs := stream["tlsSettings"].(map[string]any)["certificates"].([]any)
	certEntry := certs[0].(map[string]any)
	certPath, _ := certEntry["certificateFile"].(string)
	keyPath, _ := certEntry["keyFile"].(string)
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		t.Fatalf("bound Xray self-signed key pair invalid (%q, %q): %v", certPath, keyPath, err)
	}

	link := BuildClientShareLink(ib, ib.Clients[0], "edge.test")
	if !strings.Contains(link, "allowInsecure=1") {
		t.Fatalf("expected allowInsecure=1 in self-signed VLESS share link, got %s", link)
	}
}
