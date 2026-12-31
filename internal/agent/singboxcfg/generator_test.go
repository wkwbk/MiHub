package singboxcfg

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
)

func TestRenderSingboxConfigSkipsXrayAndRendersHY2AndTUIC(t *testing.T) {
	inbounds := []protocol.InboundSpec{
		{
			ID:       "ib-vless",
			Tag:      "vless-443",
			Protocol: "vless",
			Port:     443,
			Enabled:  true,
			Clients:  []protocol.ClientSpec{{ID: "c0", Email: "u0", UUID: "11111111-1111-1111-1111-111111111111", Enable: true}},
		},
		{
			ID:       "ib-hy2",
			Tag:      "hysteria2-8443",
			Remark:   "JP-HY2",
			Protocol: "hysteria2",
			Port:     8443,
			Enabled:  true,
			StreamSettings: protocol.StreamSettings{
				Network:  "udp",
				Security: "tls",
				TLSSettings: &protocol.TLSSettings{
					ServerName:    "bing.com",
					ALPN:          []string{"h3"},
					AllowInsecure: true,
				},
			},
			Hysteria2Settings: &protocol.Hysteria2Settings{
				UpMbps:       100,
				DownMbps:     200,
				ObfsType:     "salamander",
				ObfsPassword: "obfs-secret",
			},
			Clients: []protocol.ClientSpec{{ID: "c1", Email: "alice", Password: "hy2-password", Enable: true}},
		},
		{
			ID:       "ib-tuic",
			Tag:      "tuic-9443",
			Remark:   "JP-TUIC",
			Protocol: "tuic",
			Port:     9443,
			Enabled:  true,
			StreamSettings: protocol.StreamSettings{
				Network:  "udp",
				Security: "tls",
				TLSSettings: &protocol.TLSSettings{
					ServerName:    "example.com",
					ALPN:          []string{"h3"},
					AllowInsecure: false,
				},
			},
			TuicSettings: &protocol.TuicSettings{
				CongestionControl: "bbr",
				ZeroRttHandshake:  true,
			},
			Clients: []protocol.ClientSpec{{ID: "c2", Email: "bob", UUID: "22222222-2222-2222-2222-222222222222", Password: "tuic-password", Enable: true}},
		},
	}

	rendered, err := RenderSingboxConfigFullAt(inbounds, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderSingboxConfig failed: %v", err)
	}
	if rendered == "" {
		t.Fatal("expected non-empty sing-box JSON config")
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(rendered), &parsed); err != nil {
		t.Fatalf("invalid sing-box JSON: %v", err)
	}
	ibList, _ := parsed["inbounds"].([]any)
	if len(ibList) != 2 {
		t.Fatalf("expected 2 sing-box inbounds (skipping vless), got %d", len(ibList))
	}

	hy2Link := BuildClientShareLink(inbounds[1], inbounds[1].Clients[0], "jp.example.com")
	if !strings.HasPrefix(hy2Link, "hysteria2://hy2-password@jp.example.com:8443?") ||
		!strings.Contains(hy2Link, "insecure=1") ||
		!strings.Contains(hy2Link, "obfs=salamander") ||
		!strings.Contains(hy2Link, "obfs-password=obfs-secret") {
		t.Fatalf("unexpected hysteria2 share link: %s", hy2Link)
	}

	tuicLink := BuildClientShareLink(inbounds[2], inbounds[2].Clients[0], "jp.example.com")
	if !strings.HasPrefix(tuicLink, "tuic://22222222-2222-2222-2222-222222222222:tuic-password@jp.example.com:9443?") ||
		!strings.Contains(tuicLink, "congestion_control=bbr") ||
		!strings.Contains(tuicLink, "alpn=h3") {
		t.Fatalf("unexpected tuic share link: %s", tuicLink)
	}

	// Only VLESS inbound should yield empty string
	emptyCfg, err := RenderSingboxConfigFullAt(inbounds[:1], nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderSingboxConfig xray-only failed: %v", err)
	}
	if emptyCfg != "" {
		t.Fatalf("expected empty sing-box config when no active HY2/TUIC inbound exists, got %q", emptyCfg)
	}
}

func TestEnsureAndResolveSelfSignedCert(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, err := selfsigned.EnsureCert(dir, "bing.com")
	if err != nil {
		t.Fatalf("selfsigned.EnsureCert failed: %v", err)
	}
	raw, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read selfsigned cert: %v", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatal("failed to decode PEM cert")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse x509 cert: %v", err)
	}
	if cert.Subject.CommonName != "bing.com" {
		t.Fatalf("expected CN=bing.com, got %q", cert.Subject.CommonName)
	}
	if _, err := os.Stat(keyFile); err != nil {
		t.Fatalf("expected key file to exist: %v", err)
	}

	// Verify structured self-signed placeholder binding replaces placeholders cleanly
	rawCfg, err := RenderSingboxConfigFullAt([]protocol.InboundSpec{{
		ID:       "ib-hy2",
		Tag:      "hy2-8443",
		Protocol: "hysteria2",
		Port:     8443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:     "udp",
			Security:    "tls",
			TLSSettings: &protocol.TLSSettings{ServerName: "bing.com", AllowInsecure: true},
		},
		Clients: []protocol.ClientSpec{{ID: "c1", Email: "u1", Password: "pw", Enable: true}},
	}}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("render failed: %v", err)
	}
	if !strings.Contains(rawCfg, selfsigned.CertPlaceholder("bing.com")) || !strings.Contains(rawCfg, selfsigned.KeyPlaceholder("bing.com")) {
		t.Fatalf("expected structured self-signed placeholders in raw sing-box config, got:\n%s", rawCfg)
	}
	resolved, err := selfsigned.ProvisionAndBind(rawCfg, dir, []string{"bing.com"})
	if err != nil {
		t.Fatalf("selfsigned.ProvisionAndBind failed: %v", err)
	}
	if strings.Contains(resolved, selfsigned.CertPlaceholder("bing.com")) || strings.Contains(resolved, selfsigned.KeyPlaceholder("bing.com")) {
		t.Fatalf("expected self-signed placeholders to be resolved to concrete dir paths, got:\n%s", resolved)
	}
	if !strings.Contains(resolved, "bing.com") {
		t.Fatalf("expected resolved cert path for bing.com, got:\n%s", resolved)
	}
}

func TestSingboxBuildClientShareLinkUsesShareHostAndPortOverrides(t *testing.T) {
	ib := protocol.InboundSpec{
		Tag:       "hy2-10443",
		Remark:    "NAT-HY2",
		Protocol:  "hysteria2",
		Port:      10443,
		ShareHost: "edge.example.com",
		SharePort: 443,
		StreamSettings: protocol.StreamSettings{
			Network:  "udp",
			Security: "tls",
			TLSSettings: &protocol.TLSSettings{
				ServerName:    "edge.example.com",
				AllowInsecure: false,
			},
		},
	}
	link := BuildClientShareLink(ib, protocol.ClientSpec{Email: "alice", Password: "secret"}, "203.0.113.1")
	if !strings.HasPrefix(link, "hysteria2://secret@edge.example.com:443?") {
		t.Fatalf("expected shareHost/sharePort override in hysteria2 link, got %s", link)
	}
}

func TestRenderSingboxConfigWithRoutingOutboundsAndClashAPI(t *testing.T) {
	inbounds := []protocol.InboundSpec{
		{
			ID:       "ib-hy2",
			Tag:      "hysteria2-8443",
			Protocol: "hysteria2",
			Port:     8443,
			Enabled:  true,
			Clients:  []protocol.ClientSpec{{ID: "c1", Email: "alice", Password: "pw", Enable: true}},
		},
	}
	outbounds := []protocol.OutboundSpec{
		{ID: "ob-direct", Tag: "direct", Protocol: "freedom", DomainStrategy: "prefer_ipv4"},
		{ID: "ob-blocked", Tag: "blocked", Protocol: "blackhole"},
		{
			ID:        "ob-relay",
			Tag:       "relay-to-jp",
			Protocol:  "vless",
			IsDefault: true,
			Settings: map[string]any{
				"vnext": []map[string]any{
					{
						"address": "198.51.100.20",
						"port":    443,
						"users":   []map[string]any{{"id": "11111111-1111-1111-1111-111111111111", "flow": "xtls-rprx-vision"}},
					},
				},
			},
			StreamSettings: &protocol.StreamSettings{
				Network:  "tcp",
				Security: "reality",
				RealitySettings: &protocol.RealitySettings{
					ServerNames: []string{"www.microsoft.com"},
					PublicKey:   "PUBKEY",
					ShortIds:    []string{"abcd"},
					Fingerprint: "chrome",
				},
			},
		},
		{
			ID:       "ob-wg",
			Tag:      "warp",
			Protocol: "wireguard",
			Settings: map[string]any{
				"secretKey": "privkey",
				"address":   []string{"172.16.0.2/32"},
				"mtu":       1280,
				"reserved":  []int{1, 2, 3},
				"peers": []map[string]any{
					{"publicKey": "peerpub", "endpoint": "engage.cloudflareclient.com:2408"},
				},
			},
		},
	}
	rules := []protocol.RoutingRuleSpec{
		{ID: "r-bt", Enabled: true, Protocol: []string{"bittorrent"}, OutboundTag: "blocked"},
		{ID: "r-priv", Enabled: true, IP: []string{"geoip:private", "10.0.0.0/8"}, OutboundTag: "blocked"},
		{ID: "r-xray-only", Enabled: true, InboundTag: []string{"vless-443"}, OutboundTag: "warp"},
		{ID: "r-geosite-only", Enabled: true, Domain: []string{"geosite:openai"}, OutboundTag: "warp"},
		{ID: "r-relay", Enabled: true, InboundTag: []string{"hysteria2-8443"}, OutboundTag: "relay-to-jp"},
	}

	rendered, err := RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderSingboxConfigWithRouting failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(rendered), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	exp := parsed["experimental"].(map[string]any)
	clash := exp["clash_api"].(map[string]any)
	if clash["external_controller"] != DefaultClashAPIAddr {
		t.Fatalf("expected clash_api external_controller=%s, got %#v", DefaultClashAPIAddr, clash)
	}

	if _, ok := parsed["dns"]; !ok {
		t.Fatal("expected local dns server when direct outbound uses domain_strategy")
	}

	eps := parsed["endpoints"].([]any)
	if len(eps) != 1 || eps[0].(map[string]any)["type"] != "wireguard" {
		t.Fatalf("expected wireguard endpoint in top-level endpoints, got %#v", eps)
	}

	outs := parsed["outbounds"].([]any)
	if len(outs) != 2 {
		t.Fatalf("expected 2 outbounds (direct + vless relay, skipping deprecated block and wg endpoint), got %d: %#v", len(outs), outs)
	}

	route := parsed["route"].(map[string]any)
	if route["final"] != "relay-to-jp" {
		t.Fatalf("expected route.final=relay-to-jp, got %v", route["final"])
	}
	rList := route["rules"].([]any)
	// sniff + r-bt + r-priv + r-geosite-only + r-relay = 5 (only r-xray-only skipped)
	if len(rList) != 5 {
		t.Fatalf("expected 5 sing-box rules, got %d: %s", len(rList), rendered)
	}
	if rList[0].(map[string]any)["action"] != "sniff" {
		t.Fatalf("expected leading sniff rule, got %#v", rList[0])
	}
	if rList[1].(map[string]any)["action"] != "reject" {
		t.Fatalf("expected BT rule mapped to action=reject, got %#v", rList[1])
	}
	if rList[2].(map[string]any)["ip_is_private"] != true || rList[2].(map[string]any)["action"] != "reject" {
		t.Fatalf("expected geoip:private mapped to ip_is_private+reject, got %#v", rList[2])
	}
	if rsTags, _ := rList[3].(map[string]any)["rule_set"].([]any); len(rsTags) != 1 || rsTags[0] != "geosite-openai" || rList[3].(map[string]any)["outbound"] != "warp" {
		t.Fatalf("expected r-geosite-only compiled to rule_set geosite-openai -> warp, got %#v", rList[3])
	}
}

func TestAnyTLSRenderingAndHysteria2PortHopping(t *testing.T) {
	hop, err := protocol.ValidatePortHopping(" 20000 - 30000 , 40000-41000 ")
	if err != nil || hop != "20000-30000,40000-41000" {
		t.Fatalf("ValidatePortHopping got (%q, %v)", hop, err)
	}
	if _, err := protocol.ValidatePortHopping("30000-20000"); err == nil {
		t.Fatal("expected error for inverted port range")
	}

	hy2 := protocol.InboundSpec{
		ID:       "ib-hy2-hop",
		Tag:      "hysteria2-8443",
		Remark:   "HY2-Hop",
		Protocol: "hysteria2",
		Port:     8443,
		Enabled:  true,
		Hysteria2Settings: &protocol.Hysteria2Settings{
			PortHopping: hop,
		},
		Clients: []protocol.ClientSpec{{ID: "c1", Email: "u1", Password: "pw1", Enable: true}},
	}
	hy2Link := BuildClientShareLink(hy2, hy2.Clients[0], "edge.example.com")
	if !strings.Contains(hy2Link, "mport=20000-30000%2C40000-41000") {
		t.Fatalf("expected mport parameter in hy2 link, got %s", hy2Link)
	}

	anytlsIb := protocol.InboundSpec{
		ID:       "ib-anytls",
		Tag:      "anytls-443",
		Remark:   "AnyTLS-Edge",
		Protocol: "anytls",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "tls",
			TLSSettings: &protocol.TLSSettings{
				ServerName:    "any.example.com",
				AllowInsecure: true,
			},
		},
		Clients: []protocol.ClientSpec{{ID: "c2", Email: "u2", Password: "any-secret", Enable: true}},
	}
	anyLink := BuildClientShareLink(anytlsIb, anytlsIb.Clients[0], "edge.example.com")
	if !strings.HasPrefix(anyLink, "anytls://any-secret@edge.example.com:443?") || !strings.Contains(anyLink, "sni=any.example.com") {
		t.Fatalf("unexpected anytls link: %s", anyLink)
	}

	rendered, err := RenderSingboxConfigFullAt([]protocol.InboundSpec{anytlsIb}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("RenderSingboxConfig anytls failed: %v", err)
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(rendered), &parsed)
	ibs := parsed["inbounds"].([]any)
	first := ibs[0].(map[string]any)
	if first["type"] != "anytls" {
		t.Fatalf("expected anytls inbound type, got %#v", first)
	}
	tlsObj := first["tls"].(map[string]any)
	if !strings.Contains(rendered, `"http/1.1"`) || tlsObj["server_name"] != "any.example.com" {
		t.Fatalf("unexpected anytls TLS defaults: %#v", tlsObj)
	}
}

func TestResolveSelfSignedInConfigResolvesEndpoints(t *testing.T) {
	certsDir := t.TempDir()
	rawCfg := `{
  "inbounds": [],
  "endpoints": [
    {
      "type": "masque",
      "tag": "masque-ep",
      "listen": "::",
      "listen_port": 443,
      "tls": {
        "enabled": true,
        "server_name": "masque.local",
        "certificate_path": "` + selfsigned.CertPlaceholder("masque.local") + `",
        "key_path": "` + selfsigned.KeyPlaceholder("masque.local") + `"
      }
    }
  ]
}`
	resolved, err := selfsigned.ProvisionAndBind(rawCfg, certsDir, []string{"masque.local"})
	if err != nil {
		t.Fatalf("selfsigned.ProvisionAndBind failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(resolved), &doc); err != nil {
		t.Fatalf("unmarshal resolved config: %v", err)
	}
	eps := doc["endpoints"].([]any)
	ep0 := eps[0].(map[string]any)
	tlsMap := ep0["tls"].(map[string]any)
	certPath, _ := tlsMap["certificate_path"].(string)
	keyPath, _ := tlsMap["key_path"].(string)
	if strings.Contains(certPath, "{{MIHUB_SELFSIGNED_") || strings.Contains(keyPath, "{{MIHUB_SELFSIGNED_") {
		t.Fatalf("expected self-signed placeholders resolved on endpoint, got cert=%q key=%q", certPath, keyPath)
	}
	if _, err := os.Stat(certPath); err != nil {
		t.Fatalf("expected resolved endpoint cert file to exist at %q: %v", certPath, err)
	}
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("expected resolved endpoint key file to exist at %q: %v", keyPath, err)
	}
}

func TestGenerateConfigCompilesGeositeGeoipAndRegexpRuleSets(t *testing.T) {
	inbounds := []protocol.InboundSpec{
		{
			ID:       "ib-hy2",
			Core:     "sing-box",
			Protocol: "hysteria2",
			Tag:      "hy2-in",
			Port:     8443,
			Enabled:  true,
			Clients:  []protocol.ClientSpec{{ID: "c1", Email: "u1", Password: "secret", Enable: true}},
		},
	}
	outbounds := []protocol.OutboundSpec{
		{Tag: "direct", Protocol: "freedom", IsDefault: true},
		{Tag: "blocked", Protocol: "blackhole"},
	}
	rules := []protocol.RoutingRuleSpec{
		{
			ID:          "r-ai",
			Enabled:     true,
			Domain:      []string{"geosite:openai", "geosite:geolocation-!cn@cn", "regexp:^ads\\."},
			IP:          []string{"geoip:cn", "geoip:private"},
			OutboundTag: "direct",
		},
		{
			ID:          "r-dup",
			Enabled:     true,
			Domain:      []string{"geosite:openai"},
			OutboundTag: "blocked",
		},
	}
	rendered, err := RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("GenerateConfig failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rendered), &doc); err != nil {
		t.Fatalf("unmarshal generated config: %v", err)
	}
	route := doc["route"].(map[string]any)
	ruleSets, ok := route["rule_set"].([]any)
	if !ok || len(ruleSets) != 3 {
		t.Fatalf("expected 3 deduplicated remote rule_sets, got %#v", route["rule_set"])
	}
	rs0 := ruleSets[0].(map[string]any)
	if rs0["tag"] != "geosite-openai" || rs0["format"] != "binary" || rs0["download_detour"] != "direct" ||
		!strings.Contains(rs0["url"].(string), "/geosite-openai.srs") {
		t.Fatalf("unexpected first rule_set entry: %#v", rs0)
	}
	routeRules := route["rules"].([]any)
	// rules[0] is sniff, rules[1] is r-ai
	aiRule := routeRules[1].(map[string]any)
	if aiRule["ip_is_private"] != true {
		t.Fatalf("expected ip_is_private=true, got %#v", aiRule)
	}
	if regexes, _ := aiRule["domain_regex"].([]any); len(regexes) != 1 || regexes[0] != `^ads\.` {
		t.Fatalf("expected domain_regex [^ads\\.], got %#v", aiRule["domain_regex"])
	}
	if rsTags, _ := aiRule["rule_set"].([]any); len(rsTags) != 3 {
		t.Fatalf("expected 3 rule_set tags on aiRule, got %#v", aiRule["rule_set"])
	}
}

func TestNaiveShareLinkMatchesServerTelemetryKeyUsername(t *testing.T) {
	ib := protocol.InboundSpec{
		ID:       "ib-naive-1",
		Core:     "sing-box",
		Protocol: "naive",
		Tag:      "naive-in",
		Remark:   "JP-Naive",
		Port:     443,
		Enabled:  true,
		Clients: []protocol.ClientSpec{
			{
				ID:           "usr-abc",
				Email:        "alice@example.com",
				TelemetryKey: "usr-abc",
				Password:     "s3cr3t",
				Enable:       true,
			},
		},
	}
	rendered, err := RenderSingboxConfigFullAt([]protocol.InboundSpec{ib}, nil, nil, nil, nil, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("render naive config: %v", err)
	}
	if !strings.Contains(rendered, `"username": "usr-abc"`) {
		t.Fatalf("expected server config username=usr-abc, got:\n%s", rendered)
	}
	link := BuildClientShareLink(ib, ib.Clients[0], "jp.example.com")
	if !strings.HasPrefix(link, "naive+https://usr-abc:s3cr3t@jp.example.com:443#") {
		t.Fatalf("expected naive share link to authenticate with TelemetryKey usr-abc, got: %s", link)
	}
	if !strings.HasSuffix(link, "#JP-Naive-alice@example.com") {
		t.Fatalf("expected human-readable remark fragment, got: %s", link)
	}
}
