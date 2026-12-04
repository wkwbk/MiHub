package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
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
}

func TestDetectCoreWithOptionsPrecedence(t *testing.T) {
	origExe := executablePathFunc
	origLookPath := lookPathFunc
	origGOOS := targetGOOS
	t.Cleanup(func() {
		executablePathFunc = origExe
		lookPathFunc = origLookPath
		targetGOOS = origGOOS
	})

	createFakeBin := func(t *testing.T, path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
		if err := os.WriteFile(path, []byte("fake"), 0o755); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return path
	}

	root := t.TempDir()
	targetGOOS = "linux"

	explicitBin := createFakeBin(t, filepath.Join(root, "explicit", "sing-box"))
	exePath := filepath.Join(root, "app", "mihub-desktop")
	bundledBin := createFakeBin(t, filepath.Join(root, "app", "bin", "sing-box"))
	dataDir := filepath.Join(root, "data")
	dataDirBin := createFakeBin(t, filepath.Join(dataDir, "bin", "sing-box"))
	pathBin := createFakeBin(t, filepath.Join(root, "sys", "sing-box"))

	executablePathFunc = func() (string, error) { return exePath, nil }
	lookPathFunc = func(file string) (string, error) {
		if file == "sing-box" {
			return pathBin, nil
		}
		return "", errors.New("not found")
	}

	// 1. Explicit override wins over bundled, data_dir, and PATH
	got := DetectCoreWithOptions(DetectOptions{ExplicitBin: explicitBin, DataDir: dataDir})
	if got.Engine != "sing-box" || got.Path != explicitBin || got.Source != "explicit" {
		t.Fatalf("expected explicit bin, got %+v", got)
	}

	// Invalid explicit override must not fall through to bundled/PATH
	gotInvalid := DetectCoreWithOptions(DetectOptions{ExplicitBin: filepath.Join(root, "missing-bin"), DataDir: dataDir})
	if gotInvalid.Engine != "" || gotInvalid.Path != "" || gotInvalid.Source != "" {
		t.Fatalf("expected empty CoreInfo for invalid explicit bin, got %+v", gotInvalid)
	}

	// 2. Bundled <exeDir>/bin/sing-box wins over data_dir and PATH
	got = DetectCoreWithOptions(DetectOptions{DataDir: dataDir})
	if got.Engine != "sing-box" || got.Path != bundledBin || got.Source != "bundled" {
		t.Fatalf("expected bundled bin, got %+v", got)
	}

	// 3. DataDir <dataDir>/bin/sing-box wins over PATH when bundled absent
	if err := os.Remove(bundledBin); err != nil {
		t.Fatalf("remove bundled bin: %v", err)
	}
	got = DetectCoreWithOptions(DetectOptions{DataDir: dataDir})
	if got.Engine != "sing-box" || got.Path != dataDirBin || got.Source != "data_dir" {
		t.Fatalf("expected data_dir bin, got %+v", got)
	}

	// 4. System PATH fallback when bundled and data_dir absent
	if err := os.Remove(dataDirBin); err != nil {
		t.Fatalf("remove data_dir bin: %v", err)
	}
	got = DetectCoreWithOptions(DetectOptions{DataDir: dataDir})
	if got.Engine != "sing-box" || got.Path != pathBin || got.Source != "path" {
		t.Fatalf("expected path bin, got %+v", got)
	}

	// 5. Fallback when nothing found
	lookPathFunc = func(string) (string, error) { return "", errors.New("not found") }
	got = DetectCoreWithOptions(DetectOptions{DataDir: dataDir})
	if got.Engine != "" || got.Path != "" || got.Source != "" {
		t.Fatalf("expected empty CoreInfo, got %+v", got)
	}

	// 6. Windows target appends .exe automatically
	targetGOOS = "windows"
	winExe := filepath.Join(root, "winapp", "mihub-desktop.exe")
	winBundled := createFakeBin(t, filepath.Join(root, "winapp", "bin", "sing-box.exe"))
	executablePathFunc = func() (string, error) { return winExe, nil }
	got = DetectCoreWithOptions(DetectOptions{})
	if got.Engine != "sing-box" || got.Path != winBundled || got.Source != "bundled" {
		t.Fatalf("expected windows bundled .exe bin, got %+v", got)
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

func TestParseExitGeoPayloadNormalization(t *testing.T) {
	var ipSbRes protocol.ProbeResult
	ipSbBody := []byte(`{"ip":" 139.190.108.69 ","country_code":"id","asn":17451,"asn_organization":"  PT Biznet Gio Nusantara  "}`)
	if !parseExitGeoPayload(ipSbBody, &ipSbRes) {
		t.Fatalf("expected ip.sb payload to parse successfully")
	}
	if ipSbRes.ExitIP != "139.190.108.69" || ipSbRes.Country != "ID" || ipSbRes.ASN != "AS17451" || ipSbRes.Org != "PT Biznet Gio Nusantara" {
		t.Fatalf("unexpected ip.sb parsed result: %+v", ipSbRes)
	}

	var ipInfoRes protocol.ProbeResult
	ipInfoBody := []byte(`{"ip":"18.162.97.202","country":"hk","org":"as16509 Amazon.com, Inc."}`)
	if !parseExitGeoPayload(ipInfoBody, &ipInfoRes) {
		t.Fatalf("expected ipinfo payload to parse successfully")
	}
	if ipInfoRes.ExitIP != "18.162.97.202" || ipInfoRes.Country != "HK" || ipInfoRes.ASN != "AS16509" || ipInfoRes.Org != "Amazon.com, Inc." {
		t.Fatalf("unexpected ipinfo parsed result: %+v", ipInfoRes)
	}
}

func TestRunWithOptionsDoesNotTcpFallbackUDPProtocols(t *testing.T) {
	origExe := executablePathFunc
	origLookPath := lookPathFunc
	t.Cleanup(func() {
		executablePathFunc = origExe
		lookPathFunc = origLookPath
	})
	executablePathFunc = func() (string, error) { return "", errors.New("isolated") }
	lookPathFunc = func(string) (string, error) { return "", errors.New("not found") }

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

	addr := ln.Addr().String()
	dataDir := t.TempDir()

	// 1. Without any cores, UDP protocols must return unsupported (never TCP-fallback OK)
	results := RunWithOptions(context.Background(), []protocol.ProbeTarget{
		{ID: "tu1", Name: "TUIC-Relay", URL: "tuic://11111111-1111-1111-1111-111111111111:pw@" + addr + "?sni=example.com#TUIC"},
		{ID: "hy1", Name: "HY2-Relay", URL: "hysteria2://pw@" + addr + "?sni=example.com#HY2"},
		{ID: "wg1", Name: "WG-Relay", URL: "wireguard://priv@" + addr + "?publickey=pub#WG"},
	}, Options{
		CoreBin:             filepath.Join(dataDir, "missing-sing-box"),
		XrayBin:             filepath.Join(dataDir, "missing-xray"),
		DataDir:             dataDir,
		Mode:                "latency",
		Timeout:             2 * time.Second,
		AllowPrivateForTest: true,
	})

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	for _, r := range results {
		if r.OK || r.ProbeMode != "unsupported" {
			t.Fatalf("expected OK=false & ProbeMode=unsupported for %s, got %+v", r.ID, r)
		}
	}

	// 2. With only xray installed, tuic:// must still return unsupported with missing sing-box message
	fakeXray := filepath.Join(dataDir, "xray")
	if err := os.WriteFile(fakeXray, []byte("fake"), 0o755); err != nil {
		t.Fatalf("write fake xray: %v", err)
	}
	xrayOnlyResults := RunWithOptions(context.Background(), []protocol.ProbeTarget{
		{ID: "tu2", Name: "TUIC-Relay", URL: "tuic://11111111-1111-1111-1111-111111111111:pw@" + addr + "?sni=example.com#TUIC"},
	}, Options{
		CoreBin:             filepath.Join(dataDir, "missing-sing-box"),
		XrayBin:             fakeXray,
		DataDir:             dataDir,
		Mode:                "latency",
		Timeout:             2 * time.Second,
		AllowPrivateForTest: true,
	})
	if len(xrayOnlyResults) != 1 || xrayOnlyResults[0].OK || xrayOnlyResults[0].ProbeMode != "unsupported" {
		t.Fatalf("expected unsupported for tuic with xray-only, got %+v", xrayOnlyResults)
	}
}
