package probe

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestParseMultiProtocolURIsAndGenerateCoreConfigs(t *testing.T) {
	uris := []string{
		"vless://11111111-1111-1111-1111-111111111111@jp.example.com:443?type=tcp&security=reality&pbk=PUBKEY&sid=abcd1234&sni=www.microsoft.com&fp=chrome&flow=xtls-rprx-vision#JP-VLESS",
		"trojan://mypass@sg.example.com:443?type=ws&security=tls&sni=sg.example.com&path=%2Fws#SG-Trojan",
		"hysteria2://hy2pass@us.example.com:8443?sni=us.example.com&obfs=salamander&obfs-password=obfspw#US-HY2",
		"tuic://22222222-2222-2222-2222-222222222222:tuicpass@hk.example.com:443?sni=hk.example.com&congestion_control=bbr#HK-TUIC",
		"anytls://anypass@de.example.com:443?sni=de.example.com#DE-AnyTLS",
		"ss://MjAyMi1ibGFrZTMtYWVzLTEyOC1nY206cGFzc3dvcmQ@uk.example.com:8388#UK-SS",
	}

	items := make([]coreProbeItem, 0, len(uris))
	for i, raw := range uris {
		p, err := ParseProxyURI(raw)
		if err != nil {
			t.Fatalf("ParseProxyURI failed for %s: %v", raw, err)
		}
		items = append(items, coreProbeItem{Index: i, Parsed: p, LocalPort: 30000 + i})
	}

	sbBytes, err := BuildSingBoxProbeConfig(items)
	if err != nil {
		t.Fatalf("BuildSingBoxProbeConfig failed: %v", err)
	}
	var sbCfg map[string]any
	if err := json.Unmarshal(sbBytes, &sbCfg); err != nil {
		t.Fatalf("sing-box config invalid JSON: %v", err)
	}
	if len(sbCfg["inbounds"].([]any)) != len(uris) {
		t.Fatalf("expected %d sing-box inbounds, got %d", len(uris), len(sbCfg["inbounds"].([]any)))
	}

	mhBytes, err := BuildMihomoProbeConfig(items)
	if err != nil {
		t.Fatalf("BuildMihomoProbeConfig failed: %v", err)
	}
	var mhCfg map[string]any
	if err := json.Unmarshal(mhBytes, &mhCfg); err != nil {
		t.Fatalf("mihomo config invalid JSON: %v", err)
	}
	if len(mhCfg["listeners"].([]any)) != len(uris) || len(mhCfg["proxies"].([]any)) != len(uris) {
		t.Fatalf("unexpected mihomo listeners/proxies counts")
	}
}

func TestRunWithOptionsFallbackProbeMode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	results := RunWithOptions(context.Background(), []protocol.ProbeTarget{
		{ID: "t1", Name: "local-tcp", URL: ln.Addr().String()},
	}, Options{
		CoreBin:             "non-existent-core-binary-xyz",
		Mode:                "latency",
		Timeout:             2 * time.Second,
		AllowPrivateForTest: true,
	})

	if len(results) != 1 || !results[0].OK {
		t.Fatalf("expected successful tcp-fallback probe, got %+v", results)
	}
	if results[0].ProbeMode != "tcp-fallback" {
		t.Fatalf("expected probeMode=tcp-fallback, got %q", results[0].ProbeMode)
	}
}
