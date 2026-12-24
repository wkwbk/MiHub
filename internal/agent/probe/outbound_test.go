package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestBuildOutboundProbeURI(t *testing.T) {
	socksURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "hk-socks",
		Protocol: "socks",
		Settings: map[string]any{
			"servers": []map[string]any{
				{
					"address": "1.2.3.4",
					"port":    1080,
					"users":   []map[string]any{{"user": "u1", "pass": "p1"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildOutboundProbeURI socks failed: %v", err)
	}
	if !strings.HasPrefix(socksURI, "socks5://u1:p1@1.2.3.4:1080#hk-socks") {
		t.Fatalf("unexpected socks URI: %s", socksURI)
	}

	trojanURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "jp-trojan",
		Protocol: "trojan",
		Settings: map[string]any{
			"servers": []map[string]any{
				{"address": "jp.example.com", "port": 443, "password": "secret"},
			},
		},
		StreamSettings: &protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws",
				Host: "jp.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName: "jp.example.com",
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildOutboundProbeURI trojan failed: %v", err)
	}
	if !strings.Contains(trojanURI, "trojan://secret@jp.example.com:443") || !strings.Contains(trojanURI, "sni=jp.example.com") {
		t.Fatalf("unexpected trojan URI: %s", trojanURI)
	}

	vlessURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "us-vless",
		Protocol: "vless",
		Settings: map[string]any{
			"vnext": []map[string]any{{
				"address": "us.example.com",
				"port":    443,
				"users":   []map[string]any{{"id": "11111111-1111-1111-1111-111111111111", "flow": "xtls-rprx-vision"}},
			}},
		},
		StreamSettings: &protocol.StreamSettings{
			Network:  "tcp",
			Security: "reality",
			RealitySettings: &protocol.RealitySettings{
				ServerNames: []string{"www.apple.com"},
				PublicKey:   "PUBKEY",
				ShortIds:    []string{"abcd"},
				Fingerprint: "chrome",
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildOutboundProbeURI vless failed: %v", err)
	}
	if !strings.HasPrefix(vlessURI, "vless://11111111-1111-1111-1111-111111111111@us.example.com:443?") || !strings.Contains(vlessURI, "security=reality") {
		t.Fatalf("unexpected vless URI: %s", vlessURI)
	}

	vmessURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "sg-vmess",
		Protocol: "vmess",
		Settings: map[string]any{
			"vnext": []map[string]any{{
				"address": "sg.example.com",
				"port":    443,
				"users":   []map[string]any{{"id": "22222222-2222-2222-2222-222222222222"}},
			}},
		},
		StreamSettings: &protocol.StreamSettings{Network: "ws", Security: "tls"},
	})
	if err != nil || !strings.HasPrefix(vmessURI, "vmess://") {
		t.Fatalf("BuildOutboundProbeURI vmess failed: err=%v uri=%s", err, vmessURI)
	}

	ssURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "hk-ss",
		Protocol: "shadowsocks",
		Settings: map[string]any{
			"servers": []map[string]any{{
				"address":  "hk.example.com",
				"port":     8388,
				"method":   "aes-256-gcm",
				"password": "sspw",
			}},
		},
	})
	if err != nil || !strings.HasPrefix(ssURI, "ss://") || !strings.Contains(ssURI, "@hk.example.com:8388#hk-ss") {
		t.Fatalf("BuildOutboundProbeURI shadowsocks failed: err=%v uri=%s", err, ssURI)
	}

	httpURI, err := BuildOutboundProbeURI(protocol.OutboundSpec{
		Tag:      "us-http",
		Protocol: "http",
		Settings: map[string]any{
			"servers": []map[string]any{{
				"address": "proxy.example.com",
				"port":    8443,
				"users":   []map[string]any{{"user": "u1", "pass": "p1"}},
			}},
		},
		StreamSettings: &protocol.StreamSettings{
			Network:  "tcp",
			Security: "tls",
			TLSSettings: &protocol.TLSSettings{
				ServerName:    "proxy.example.com",
				AllowInsecure: true,
			},
		},
	})
	if err != nil || !strings.HasPrefix(httpURI, "https://u1:p1@proxy.example.com:8443?") || !strings.Contains(httpURI, "allowInsecure=1") {
		t.Fatalf("BuildOutboundProbeURI https failed: err=%v uri=%s", err, httpURI)
	}
}

func TestTestOutboundsBlackholeAndFreedom(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	results := TestOutbounds(context.Background(), "", []protocol.OutboundSpec{
		{ID: "ob-blk", Tag: "blocked", Protocol: "blackhole"},
		{ID: "ob-dir", Tag: "direct", Protocol: "freedom"},
		{ID: "ob-wg-bad", Tag: "wg", Protocol: "wireguard", Settings: map[string]any{}},
	}, Options{
		TestURL:      srv.URL,
		Timeout:      2 * time.Second,
		AllowPrivate: true,
	})

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if !results[0].OK || results[0].ProbeMode != "skipped" {
		t.Fatalf("expected blackhole skipped OK, got %+v", results[0])
	}
	if !results[1].OK || results[1].ProbeMode != "direct" {
		t.Fatalf("expected freedom direct OK, got %+v", results[1])
	}
	if results[2].OK || results[2].Error == "" {
		t.Fatalf("expected incomplete wireguard failure, got %+v", results[2])
	}
}

func TestBuildWireGuardProbeConfigReservedVariants(t *testing.T) {
	want := []int{12, 34, 56}
	for name, raw := range map[string]any{
		"[]int":     []int{12, 34, 56},
		"[]any-int": []any{12, int64(34), 56},
		"[]any-f64": []any{float64(12), float64(34), float64(56)},
	} {
		cfg := buildWireGuardProbeConfig(
			protocol.OutboundSpec{Settings: map[string]any{"reserved": raw, "mtu": 1280}},
			"privkey",
			[]string{"10.0.0.2/32"},
			"pubkey",
			"1.2.3.4",
			51820,
			31000,
		)
		eps := cfg["endpoints"].([]map[string]any)
		peers := eps[0]["peers"].([]map[string]any)
		got, _ := peers[0]["reserved"].([]int)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: expected reserved %v, got %v", name, want, peers[0]["reserved"])
		}
		if eps[0]["mtu"] != 1280 {
			t.Fatalf("%s: expected mtu=1280, got %v", name, eps[0]["mtu"])
		}
	}
}
