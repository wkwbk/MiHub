package subscription

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

func badgesToMap(items []NodeClientCompatItem) map[string]NodeClientCompatItem {
	out := make(map[string]NodeClientCompatItem, len(items))
	for _, it := range items {
		out[it.ID] = it
	}
	return out
}

func TestEvaluateNodeClientBadgesURLProtocols(t *testing.T) {
	if got := EvaluateNodeClientBadges(nil); got != nil {
		t.Fatalf("expected nil for nil NodeIR, got %+v", got)
	}
	if got := EvaluateNodeClientBadges(&core.NodeIR{Protocol: "unknown"}); got != nil {
		t.Fatalf("expected nil for unknown NodeIR, got %+v", got)
	}

	t.Run("VLESS XHTTP Reality", func(t *testing.T) {
		raw := "vless://11111111-1111-1111-1111-111111111111@example.com:443?type=xhttp&security=reality&pbk=abc&sni=example.com#XHTTP"
		ir := core.ParseURLToNodeIR(raw, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			t.Fatal("expected parsed NodeIR")
		}
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["xray"].Supported || !m["mihomo"].Supported || !m["surge"].Supported || !m["shadowrocket"].Supported {
			t.Fatalf("expected xray/mihomo/surge/shadowrocket supported for VLESS XHTTP Reality, got %+v", m)
		}
		if m["singbox"].Supported {
			t.Fatalf("expected singbox unsupported for VLESS XHTTP, got %+v", m["singbox"])
		}
		if m["singbox"].ReasonKey != "clientCompat.reasons.unsupportedTransport" || m["singbox"].ReasonParams["transport"] != "xhttp" {
			t.Fatalf("unexpected singbox reason: %+v", m["singbox"])
		}
	})

	t.Run("VLESS KCP rejected by Surge and Loon real exporters", func(t *testing.T) {
		raw := "vless://11111111-1111-1111-1111-111111111111@example.com:443?type=kcp&security=none#VKCP"
		ir := core.ParseURLToNodeIR(raw, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			t.Fatal("expected parsed NodeIR")
		}
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["xray"].Supported {
			t.Fatalf("expected xray supported for VLESS KCP, got xray=%+v", m["xray"])
		}
		if m["shadowrocket"].Supported || m["shadowrocket"].ReasonKey != "clientCompat.reasons.unsupportedTransport" {
			t.Fatalf("expected shadowrocket unsupportedTransport kcp, got %+v", m["shadowrocket"])
		}
		if m["surge"].Supported || m["surge"].ReasonKey != "clientCompat.reasons.unsupportedTransport" || m["surge"].ReasonParams["transport"] != "kcp" {
			t.Fatalf("expected surge unsupportedTransport kcp, got %+v", m["surge"])
		}
	})

	t.Run("SS shadow-tls", func(t *testing.T) {
		raw := "ss://YWVzLTEyOC1nY206cGFzcw@example.com:443?plugin=shadow-tls%3Bhost%3Dexample.com#SSTLS"
		ir := core.ParseURLToNodeIR(raw, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			t.Fatal("expected parsed NodeIR")
		}
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if m["xray"].Supported || m["xray"].ReasonKey != "clientCompat.reasons.unsupportedPlugin" || m["xray"].ReasonParams["plugin"] != "shadow-tls" {
			t.Fatalf("expected xray unsupported shadow-tls plugin, got %+v", m["xray"])
		}
		if !m["mihomo"].Supported || !m["surge"].Supported {
			t.Fatalf("expected mihomo and surge supported, got mihomo=%+v surge=%+v", m["mihomo"], m["surge"])
		}
	})

	t.Run("Hysteria2", func(t *testing.T) {
		raw := "hysteria2://pass@example.com:443?sni=example.com#Hy2"
		ir := core.ParseURLToNodeIR(raw, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["singbox"].Supported || !m["mihomo"].Supported || !m["surge"].Supported || !m["loon"].Supported || !m["shadowrocket"].Supported {
			t.Fatalf("expected singbox/mihomo/surge/loon/shadowrocket supported for Hy2, got %+v", m)
		}
		if m["xray"].Supported || m["quanx"].Supported {
			t.Fatalf("expected xray and quanx unsupported for Hy2, got xray=%+v quanx=%+v", m["xray"], m["quanx"])
		}
	})

	t.Run("Snell matches Sing-box 1.14+, Mihomo, Surge, Loon", func(t *testing.T) {
		raw := "snell://psk-secret@example.com:443?version=4#SnellNode"
		ir := core.ParseURLToNodeIR(raw, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["singbox"].Supported || !m["mihomo"].Supported || !m["surge"].Supported || !m["loon"].Supported {
			t.Fatalf("expected singbox/mihomo/surge/loon supported for Snell, got %+v", m)
		}
		if m["xray"].Supported || m["quanx"].Supported || m["shadowrocket"].Supported {
			t.Fatalf("expected xray/quanx/shadowrocket unsupported for Snell, got %+v", m)
		}
	})

	t.Run("TUIC / AnyTLS / WireGuard", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			url  string
		}{
			{"tuic", "tuic://11111111-1111-1111-1111-111111111111:pass@example.com:443?sni=example.com#TUIC"},
			{"anytls", "anytls://pass@example.com:443?sni=example.com#AnyTLS"},
			{"wireguard", "wireguard://privkey@1.2.3.4:51820?publickey=pubkey&address=10.0.0.2/32#WG"},
		} {
			ir := core.ParseURLToNodeIR(tc.url, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
			m := badgesToMap(EvaluateNodeClientBadges(ir))
			if !m["singbox"].Supported || !m["mihomo"].Supported || !m["surge"].Supported || !m["loon"].Supported || !m["shadowrocket"].Supported {
				t.Fatalf("%s: expected singbox/mihomo/surge/loon/shadowrocket supported, got %+v", tc.name, m)
			}
		}
	})
}

func TestEvaluateNodeClientBadgesRawConfigs(t *testing.T) {
	t.Run("Clash MASQUE is Mihomo-only", func(t *testing.T) {
		ir := core.ClashProxyToNodeIR(map[string]any{
			"name":        "MASQUE-1",
			"type":        "masque",
			"server":      "1.1.1.1",
			"port":        443,
			"private-key": "priv",
			"public-key":  "pub",
		}, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["mihomo"].Supported || m["xray"].Supported || m["singbox"].Supported || m["surge"].Supported || m["loon"].Supported || m["quanx"].Supported || m["shadowrocket"].Supported {
			t.Fatalf("expected Clash MASQUE to be Mihomo-only, got %+v", m)
		}
	})

	t.Run("Clash OpenVPN is Mihomo-only", func(t *testing.T) {
		ir := core.ClashProxyToNodeIR(map[string]any{
			"name":   "OVPN-1",
			"type":   "openvpn",
			"server": "1.2.3.4",
			"port":   1194,
		}, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["mihomo"].Supported || m["singbox"].Supported || m["xray"].Supported {
			t.Fatalf("expected Clash OpenVPN to be Mihomo-only, got %+v", m)
		}
	})

	t.Run("Clash AmneziaWG is Mihomo-only with AMNEZIA-WG label", func(t *testing.T) {
		ir := core.ClashProxyToNodeIR(map[string]any{
			"name":        "AWG-1",
			"type":        "wireguard",
			"private-key": "priv",
			"ip":          "172.16.0.2",
			"peers": []any{
				map[string]any{
					"server":       "8.6.112.145",
					"port":         2408,
					"public-key":   "pub",
					"allowed-ips":  []any{"0.0.0.0/0"},
				},
			},
			"amnezia-wg-option": map[string]any{"jc": 5},
		}, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["mihomo"].Supported {
			t.Fatalf("expected Clash AmneziaWG supported on Mihomo, got %+v", m["mihomo"])
		}
		if m["singbox"].Supported {
			t.Fatalf("expected Clash AmneziaWG unsupported on Sing-box, got %+v", m["singbox"])
		}
		if m["singbox"].ReasonParams["protocol"] != "AMNEZIA-WG" {
			t.Fatalf("expected AMNEZIA-WG reason protocol, got %+v", m["singbox"])
		}
	})

	t.Run("Sing-box endpoint Tailscale is Sing-box-only", func(t *testing.T) {
		ir := core.SingboxObjectToNodeIR(map[string]any{
			"type": "tailscale",
			"tag":  "TS-1",
		}, true)
		m := badgesToMap(EvaluateNodeClientBadges(ir))
		if !m["singbox"].Supported || m["mihomo"].Supported || m["xray"].Supported || m["surge"].Supported {
			t.Fatalf("expected Sing-box Tailscale to be Sing-box-only, got %+v", m)
		}
	})
}
