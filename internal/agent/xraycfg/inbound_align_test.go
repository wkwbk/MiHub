package xraycfg

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

func TestRenderXrayConfigFullAlignedProtocolsAndFields(t *testing.T) {
	inbounds := []protocol.InboundSpec{
		{
			ID:         "ib-vless",
			WorkerID:   "wk-1",
			Tag:        "custom-vless",
			Protocol:   "vless",
			Listen:     "0.0.0.0",
			Port:       443,
			Enabled:    true,
			Decryption: "none",
			Encryption: "none",
			Testseed:   []int{900, 500, 900, 256},
			Fallbacks: []protocol.FallbackSpec{
				{Name: "fb.example", ALPN: "h2", Path: "/ws", Dest: "127.0.0.1:8080", Xver: 1},
			},
			StreamSettings: protocol.StreamSettings{
				Network:  "tcp",
				Security: "reality",
				TCPSettings: &protocol.TCPSettings{
					AcceptProxyProtocol: true,
				},
				RealitySettings: &protocol.RealitySettings{
					Show:          true,
					Dest:          "www.microsoft.com:443",
					Xver:          1,
					ServerNames:   []string{"www.microsoft.com"},
					PrivateKey:    "priv-key",
					PublicKey:     "pub-key",
					ShortIds:      []string{"abcd1234"},
					MaxTimeDiff:   60000,
					MinClientVer:  "1.8.0",
					MaxClientVer:  "25.1.0",
					MLDSA65Seed:   "seed-abc",
					MLDSA65Verify: "verify-xyz",
				},
				Sockopt: &protocol.SockoptSettings{
					Enabled:     true,
					Mark:        255,
					TCPFastOpen: true,
					TProxy:      "tproxy",
				},
			},
			Sniffing: protocol.SniffingSettings{
				Enabled:         true,
				DestOverride:    []string{"http", "tls"},
				MetadataOnly:    true,
				RouteOnly:       true,
				DomainsExcluded: []string{"courier.push.apple.com"},
			},
			Clients: []protocol.ClientSpec{
				{ID: "c1", Email: "alice", UUID: "11111111-1111-1111-1111-111111111111", Flow: "xtls-rprx-vision", Enable: true},
			},
		},
		{
			ID:       "ib-wg",
			WorkerID: "wk-1",
			Tag:      "wg-51820",
			Protocol: "wireguard",
			Listen:   "0.0.0.0",
			Port:     51820,
			Enabled:  true,
			WireguardSettings: &protocol.WireguardInboundSettings{
				SecretKey:   "srv-priv",
				PublicKey:   "srv-pub",
				MTU:         1420,
				NoKernelTun: true,
				Peers: []protocol.WireguardPeerSpec{
					{PublicKey: "peer-pub", AllowedIPs: []string{"10.0.0.2/32"}, KeepAlive: 25},
				},
			},
		},
		{
			ID:       "ib-mixed",
			WorkerID: "wk-1",
			Tag:      "mixed-1080",
			Protocol: "mixed",
			Listen:   "127.0.0.1",
			Port:     1080,
			Enabled:  true,
			MixedSettings: &protocol.MixedInboundSettings{
				Auth:     "password",
				UDP:      true,
				IP:       "127.0.0.1",
				Accounts: []protocol.ProxyAccount{{User: "u1", Pass: "p1"}},
			},
		},
		{
			ID:       "ib-http",
			WorkerID: "wk-1",
			Tag:      "http-8080",
			Protocol: "http",
			Listen:   "127.0.0.1",
			Port:     8080,
			Enabled:  true,
			HTTPSettings: &protocol.HTTPInboundSettings{
				AllowTransparent: true,
				Accounts:         []protocol.ProxyAccount{{User: "h1", Pass: "hp1"}},
			},
		},
		{
			ID:       "ib-tunnel",
			WorkerID: "wk-1",
			Tag:      "tunnel-1234",
			Protocol: "dokodemo-door",
			Listen:   "0.0.0.0",
			Port:     1234,
			Enabled:  true,
			TunnelSettings: &protocol.TunnelInboundSettings{
				Address:        "1.1.1.1",
				Port:           53,
				Network:        "tcp,udp",
				FollowRedirect: true,
			},
			StreamSettings: protocol.StreamSettings{
				Sockopt: &protocol.SockoptSettings{Enabled: true, TProxy: "redirect"},
			},
		},
	}

	raw, err := RenderXrayConfigFull(inbounds, nil, nil, nil, nil, 0)
	if err != nil {
		t.Fatalf("RenderXrayConfigFull: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid rendered json: %v", err)
	}
	inbList, _ := doc["inbounds"].([]any)
	// api + 5 inbounds = 6
	if len(inbList) != 6 {
		t.Fatalf("expected 6 inbounds (api + 5), got %d", len(inbList))
	}

	vlessEntry := inbList[1].(map[string]any)
	if vlessEntry["tag"] != "custom-vless" {
		t.Fatalf("expected custom tag, got %v", vlessEntry["tag"])
	}
	vlessSettings := vlessEntry["settings"].(map[string]any)
	if _, ok := vlessSettings["testseed"]; !ok {
		t.Fatalf("expected testseed in vless settings")
	}
	if fbs, ok := vlessSettings["fallbacks"].([]any); !ok || len(fbs) != 1 {
		t.Fatalf("expected 1 fallback in vless settings, got %v", vlessSettings["fallbacks"])
	}
	vlessStream := vlessEntry["streamSettings"].(map[string]any)
	if _, ok := vlessStream["sockopt"]; !ok {
		t.Fatalf("expected sockopt in vless streamSettings")
	}
	realCfg := vlessStream["realitySettings"].(map[string]any)
	if realCfg["mldsa65Seed"] != "seed-abc" || int(realCfg["xver"].(float64)) != 1 {
		t.Fatalf("unexpected realitySettings: %v", realCfg)
	}
	sniff := vlessEntry["sniffing"].(map[string]any)
	if sniff["routeOnly"] != true || sniff["metadataOnly"] != true {
		t.Fatalf("unexpected sniffing config: %v", sniff)
	}

	// Verify link includes pqv= when MLDSA65Verify is present
	link := BuildClientShareLink(inbounds[0], inbounds[0].Clients[0], "example.com")
	if !strings.Contains(link, "pqv=verify-xyz") {
		t.Fatalf("expected pqv=verify-xyz in share link, got %s", link)
	}

	tunnelEntry := inbList[5].(map[string]any)
	if _, ok := tunnelEntry["streamSettings"].(map[string]any)["sockopt"]; !ok {
		t.Fatalf("expected sockopt on dokodemo-door inbound")
	}
}
