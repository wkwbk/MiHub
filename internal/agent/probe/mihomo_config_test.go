package probe

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestParseProbeTargetAndBuildMihomoProbeConfig(t *testing.T) {
	items := []coreProbeItem{
		{
			Index:     0,
			LocalPort: 31001,
			Target: protocol.ProbeTarget{
				ID:        "awg-1",
				Name:      "AmneziaWG-1",
				RawFormat: "clash",
				RawConfig: map[string]any{
					"name":        "AmneziaWG-1",
					"type":        "wireguard",
					"private-key": "priv-1",
					"ip":          "172.16.0.2",
					"peers": []any{
						map[string]any{
							"server":       "8.6.112.145",
							"port":         2408,
							"public-key":   "pub-1",
							"allowed-ips":  []any{"0.0.0.0/0"},
						},
					},
					"amnezia-wg-option": map[string]any{
						"jc": 5, "jmin": 11, "jmax": 77,
					},
				},
			},
		},
		{
			Index:     1,
			LocalPort: 31002,
			Target: protocol.ProbeTarget{
				ID:        "mq-1",
				Name:      "MASQUE-1",
				RawFormat: "clash",
				RawConfig: map[string]any{
					"name":        "MASQUE-1",
					"type":        "masque",
					"server":      "162.159.198.1",
					"port":        443,
					"network":     "h2",
					"private-key": "mp",
					"public-key":  "mpub",
					"ip":          "172.16.0.2/32",
				},
			},
		},
		{
			Index:     2,
			LocalPort: 31003,
			Target: protocol.ProbeTarget{
				ID:        "ovpn-1",
				Name:      "OpenVPN-1",
				RawFormat: "clash",
				RawConfig: map[string]any{
					"name":         "OpenVPN-1",
					"type":         "openvpn",
					"server":       "184.14.209.125",
					"port":         1538,
					"proto":        "tcp",
					"ca":           "-----BEGIN CERTIFICATE-----\nCA\n-----END CERTIFICATE-----",
					"dialer-proxy": "🚀 节点选择",
				},
			},
		},
	}

	for i := range items {
		parsed, err := ParseProbeTarget(items[i].Target)
		if err != nil {
			t.Fatalf("ParseProbeTarget(%d): %v", i, err)
		}
		items[i].Parsed = parsed
	}

	raw, err := BuildMihomoProbeConfig(items)
	if err != nil {
		t.Fatalf("BuildMihomoProbeConfig: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid mihomo JSON config: %v\n%s", err, string(raw))
	}
	if _, hasRules := doc["rules"]; hasRules {
		t.Error("mihomo probe config must omit rules to avoid downloading Country.mmdb")
	}

	listeners := doc["listeners"].([]any)
	proxies := doc["proxies"].([]any)
	if len(listeners) != 3 || len(proxies) != 3 {
		t.Fatalf("expected 3 listeners and 3 proxies, got %d/%d", len(listeners), len(proxies))
	}

	ovpn := proxies[2].(map[string]any)
	if _, hasDialer := ovpn["dialer-proxy"]; hasDialer {
		t.Errorf("expected dangling dialer-proxy stripped from isolated mihomo probe config: %+v", ovpn)
	}
	if ovpn["type"] != "openvpn" || ovpn["name"] != "out-2" {
		t.Errorf("unexpected openvpn proxy entry: %+v", ovpn)
	}
	listener2 := listeners[2].(map[string]any)
	if listener2["port"].(float64) != 31003 || listener2["proxy"] != "out-2" {
		t.Errorf("unexpected listener mapping: %+v", listener2)
	}

	// Verify Sing-Box raw endpoint parsing & BuildSingBoxProbeConfig endpoints emission
	sbEP, err := ParseProbeTarget(protocol.ProbeTarget{
		ID:        "sb-wg",
		Name:      "SB-WG",
		RawFormat: "singbox-endpoint",
		RawConfig: map[string]any{
			"type":        "wireguard",
			"tag":         "SB-WG",
			"address":     []any{"172.16.0.2/32"},
			"private_key": "pk",
			"detour":      "MISSING",
		},
	})
	if err != nil {
		t.Fatalf("ParseProbeTarget(singbox-endpoint): %v", err)
	}
	sbJSON, err := BuildSingBoxProbeConfig([]coreProbeItem{{Index: 0, LocalPort: 32001, Parsed: sbEP}})
	if err != nil {
		t.Fatalf("BuildSingBoxProbeConfig(endpoint): %v", err)
	}
	var sbDoc map[string]any
	if err := json.Unmarshal(sbJSON, &sbDoc); err != nil {
		t.Fatalf("invalid singbox JSON: %v", err)
	}
	eps, ok := sbDoc["endpoints"].([]any)
	if !ok || len(eps) != 1 {
		t.Fatalf("expected 1 endpoint in singbox probe config, got %+v", sbDoc["endpoints"])
	}
	if _, hasDetour := eps[0].(map[string]any)["detour"]; hasDetour {
		t.Errorf("expected dangling detour stripped from singbox endpoint")
	}
}

func TestSelectEngineForProxyThreeCoreMatrix(t *testing.T) {
	allCores := map[string]CoreInfo{
		EngineSingBox: {Engine: EngineSingBox, Path: "/bin/sing-box"},
		EngineXray:    {Engine: EngineXray, Path: "/bin/xray"},
		EngineMihomo:  {Engine: EngineMihomo, Path: "/bin/mihomo"},
	}

	clashMasque := &ParsedProxy{Scheme: "masque", RawFormat: "clash", RawConfig: map[string]any{"type": "masque"}}
	clashOpenVPN := &ParsedProxy{Scheme: "openvpn", RawFormat: "clash", RawConfig: map[string]any{"type": "openvpn"}}
	clashAWG := &ParsedProxy{Scheme: "wireguard", RawFormat: "clash", RawConfig: map[string]any{"type": "wireguard", "amnezia-wg-option": map[string]any{"jc": 5}}}
	sbEndpoint := &ParsedProxy{Scheme: "wireguard", RawFormat: "singbox-endpoint", RawConfig: map[string]any{"type": "wireguard"}}
	vlessXHTTP := &ParsedProxy{Scheme: "vless", Network: "xhttp"}
	tuic := &ParsedProxy{Scheme: "tuic", Network: "tcp"}
	ss := &ParsedProxy{Scheme: "ss", Network: "tcp"}

	cases := []struct {
		name      string
		proxy     *ParsedProxy
		requested string
		want      string
		wantOK    bool
	}{
		{"clash masque auto -> mihomo", clashMasque, "auto", EngineMihomo, true},
		{"clash openvpn auto -> mihomo", clashOpenVPN, "auto", EngineMihomo, true},
		{"clash amneziawg auto -> mihomo", clashAWG, "auto", EngineMihomo, true},
		{"singbox endpoint auto -> sing-box", sbEndpoint, "auto", EngineSingBox, true},
		{"vless xhttp auto -> xray", vlessXHTTP, "auto", EngineXray, true},
		{"tuic auto -> sing-box", tuic, "auto", EngineSingBox, true},
		{"ss auto -> sing-box", ss, "auto", EngineSingBox, true},
		{"ss explicit mihomo -> mihomo", ss, "mihomo", EngineMihomo, true},
		{"clash openvpn explicit xray -> unsupported", clashOpenVPN, "xray", "", false},
		{"vless xhttp explicit mihomo -> unsupported", vlessXHTTP, "mihomo", "", false},
		{"clash masque explicit sing-box -> unsupported", clashMasque, "sing-box", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := selectEngineForProxy(tc.proxy, tc.requested, allCores)
			if ok != tc.wantOK {
				t.Fatalf("selectEngineForProxy got (%q, %v), want ok=%v", got.Engine, ok, tc.wantOK)
			}
			if tc.wantOK && got.Engine != tc.want {
				t.Fatalf("selectEngineForProxy got engine %q, want %q", got.Engine, tc.want)
			}
		})
	}
}

func TestParseMihomoVersionOutput(t *testing.T) {
	if got := parseBinaryVersionOutput("Mihomo Meta v1.19.10 linux amd64 with go1.24.0", EngineMihomo); got != "v1.19.10" {
		t.Fatalf("unexpected mihomo version: %q", got)
	}
	if got := parseBinaryVersionOutput("Mihomo Meta alpha-12345 windows amd64", EngineMihomo); got != "alpha-12345" {
		t.Fatalf("unexpected mihomo alpha version: %q", got)
	}
}

func TestCoreManagerMihomoStatusAndLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewCoreManager(dataDir, "", "")

	// Mock GitHub release server for MetaCubeX/mihomo
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/MetaCubeX/mihomo/tags", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"name": "v1.19.10"},
		})
	})
	mux.HandleFunc("/repos/MetaCubeX/mihomo/releases/tags/v1.19.10", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v1.19.10", "assets": []any{}})
	})
	mux.HandleFunc("/MetaCubeX/mihomo/releases/download/v1.19.10/", func(w http.ResponseWriter, r *http.Request) {
		if runtime.GOOS == "windows" {
			var zBuf bytes.Buffer
			zw := zip.NewWriter(&zBuf)
			f, _ := zw.Create("mihomo.exe")
			// Fake PE/placeholder won't execute on Windows during smoke check, so verify status/activate/uninstall below
			_, _ = f.Write([]byte("fake"))
			_ = zw.Close()
			_, _ = w.Write(zBuf.Bytes())
			return
		}
		var gzBuf bytes.Buffer
		gw := gzip.NewWriter(&gzBuf)
		_, _ = gw.Write([]byte("#!/bin/sh\necho 'Mihomo Meta v1.19.10 linux amd64'\n"))
		_ = gw.Close()
		_, _ = w.Write(gzBuf.Bytes())
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	mgr.apiBaseURL = srv.URL
	mgr.githubWebURL = srv.URL

	rels, err := mgr.ListRemoteReleases(context.Background(), EngineMihomo, false, true)
	if err != nil || len(rels) != 1 || rels[0].Tag != "v1.19.10" {
		t.Fatalf("ListRemoteReleases(mihomo) failed: rels=%+v err=%v", rels, err)
	}

	// Simulate an installed managed binary on disk to verify Status / Activate / Uninstall on all OSes
	binName := engineBinaryName(EngineMihomo, runtime.GOOS)
	installedPath := filepath.Join(dataDir, "bin", EngineMihomo, "v1.19.10", binName)
	if err := os.MkdirAll(filepath.Dir(installedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "#!/bin/sh\necho 'Mihomo Meta v1.19.10'\n"
	if err := os.WriteFile(installedPath, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := mgr.ActivateVersion(EngineMihomo, "v1.19.10"); err != nil {
		t.Fatalf("ActivateVersion(mihomo): %v", err)
	}
	st := mgr.Status()
	mh, ok := st.Engines[EngineMihomo]
	if !ok {
		t.Fatalf("Status missing mihomo engine: %+v", st.Engines)
	}
	if mh.ActiveVersion != "v1.19.10" || mh.Detected.Source != "managed" || !strings.Contains(mh.Repo, "mihomo") {
		t.Fatalf("unexpected mihomo status: %+v", mh)
	}
	if err := mgr.UninstallVersion(EngineMihomo, "v1.19.10"); err != nil {
		t.Fatalf("UninstallVersion(mihomo): %v", err)
	}
	stAfter := mgr.Status()
	if stAfter.Engines[EngineMihomo].ActiveVersion != "" {
		t.Fatalf("expected activeVersion cleared after uninstall, got %q", stAfter.Engines[EngineMihomo].ActiveVersion)
	}
}
