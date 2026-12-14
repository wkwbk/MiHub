package probe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
		"socks5://user:pass@104.164.49.38:7693#Webshare-9",
		"http://u1:p1@1.2.3.4:8080#HTTP-Proxy",
		"https://u2:p2@proxy.example.com:8443?sni=proxy.example.com#HTTPS-Proxy",
	}

	items := make([]coreProbeItem, 0, len(uris))
	for i, raw := range uris {
		p, err := ParseProxyURI(raw)
		if err != nil {
			t.Fatalf("ParseProxyURI failed for %s: %v", raw, err)
		}
		items = append(items, coreProbeItem{Index: i, Parsed: p, LocalPort: 30000 + i})
	}

	// Plain web URLs must NOT be treated as HTTP proxy nodes
	if _, err := ParseProxyURI("https://example.com/path"); err == nil {
		t.Fatalf("expected plain HTTPS web URL not to parse as proxy URI")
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

	// Verify Xray config also supports socks5 + http/https proxy items
	var xrItems []coreProbeItem
	for _, it := range items {
		if it.Parsed.Scheme != "tuic" && it.Parsed.Scheme != "anytls" {
			xrItems = append(xrItems, it)
		}
	}
	if _, err := BuildXrayProbeConfig(xrItems); err != nil {
		t.Fatalf("BuildXrayProbeConfig failed: %v", err)
	}
}

func TestDetectCoreWithOptionsPrecedence(t *testing.T) {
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

	explicitBin := createFakeBin(t, filepath.Join(root, "explicit", "sing-box"))
	exePath := filepath.Join(root, "app", "mihub-desktop")
	bundledBin := createFakeBin(t, filepath.Join(root, "app", "bin", "sing-box"))
	dataDir := filepath.Join(root, "data")
	dataDirBin := createFakeBin(t, filepath.Join(dataDir, "bin", "sing-box"))
	pathBin := createFakeBin(t, filepath.Join(root, "sys", "sing-box"))

	linuxEnv := DetectOptions{
		DataDir:        dataDir,
		TargetGOOS:     "linux",
		ExecutablePath: func() (string, error) { return exePath, nil },
		LookPath: func(file string) (string, error) {
			if file == "sing-box" {
				return pathBin, nil
			}
			return "", errors.New("not found")
		},
	}

	// 1. Explicit override wins over bundled, data_dir, and PATH
	opts := linuxEnv
	opts.ExplicitBin = explicitBin
	got := DetectEngineWithOptions(EngineSingBox, opts)
	if got.Engine != "sing-box" || got.Path != explicitBin || got.Source != "explicit" {
		t.Fatalf("expected explicit bin, got %+v", got)
	}

	// Invalid explicit override must not fall through to bundled/PATH
	optsInvalid := linuxEnv
	optsInvalid.ExplicitBin = filepath.Join(root, "missing-bin")
	gotInvalid := DetectEngineWithOptions(EngineSingBox, optsInvalid)
	if gotInvalid.Engine != "" || gotInvalid.Path != "" || gotInvalid.Source != "" {
		t.Fatalf("expected empty CoreInfo for invalid explicit bin, got %+v", gotInvalid)
	}

	// 2. Bundled <exeDir>/bin/sing-box wins over data_dir and PATH
	got = DetectEngineWithOptions(EngineSingBox, linuxEnv)
	if got.Engine != "sing-box" || got.Path != bundledBin || got.Source != "bundled" {
		t.Fatalf("expected bundled bin, got %+v", got)
	}

	// 3. DataDir <dataDir>/bin/sing-box wins over PATH when bundled absent
	if err := os.Remove(bundledBin); err != nil {
		t.Fatalf("remove bundled bin: %v", err)
	}
	got = DetectEngineWithOptions(EngineSingBox, linuxEnv)
	if got.Engine != "sing-box" || got.Path != dataDirBin || got.Source != "data_dir" {
		t.Fatalf("expected data_dir bin, got %+v", got)
	}

	// 4. System PATH fallback when bundled and data_dir absent
	if err := os.Remove(dataDirBin); err != nil {
		t.Fatalf("remove data_dir bin: %v", err)
	}
	got = DetectEngineWithOptions(EngineSingBox, linuxEnv)
	if got.Engine != "sing-box" || got.Path != pathBin || got.Source != "path" {
		t.Fatalf("expected path bin, got %+v", got)
	}

	// 5. Fallback when nothing found
	optsNotFound := linuxEnv
	optsNotFound.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	got = DetectEngineWithOptions(EngineSingBox, optsNotFound)
	if got.Engine != "" || got.Path != "" || got.Source != "" {
		t.Fatalf("expected empty CoreInfo, got %+v", got)
	}

	// 6. Windows target appends .exe automatically
	winExe := filepath.Join(root, "winapp", "mihub-desktop.exe")
	winBundled := createFakeBin(t, filepath.Join(root, "winapp", "bin", "sing-box.exe"))
	got = DetectEngineWithOptions(EngineSingBox, DetectOptions{
		TargetGOOS:     "windows",
		ExecutablePath: func() (string, error) { return winExe, nil },
		LookPath:       func(string) (string, error) { return "", errors.New("not found") },
	})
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
		AllowPrivate: true,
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

	var ipApiRes protocol.ProbeResult
	ipApiBody := []byte(`{"status":"success","query":"35.212.143.49","countryCode":"US","as":"AS43515 Google LLC","org":"Google Cloud (us-west1)","isp":"Google Cloud"}`)
	if !parseExitGeoPayload(ipApiBody, &ipApiRes) {
		t.Fatalf("expected ip-api payload to parse successfully")
	}
	if ipApiRes.ExitIP != "35.212.143.49" || ipApiRes.Country != "US" || ipApiRes.ASN != "AS43515" || ipApiRes.Org != "Google Cloud (us-west1)" {
		t.Fatalf("unexpected ip-api parsed result: %+v", ipApiRes)
	}

	var failRes protocol.ProbeResult
	if parseExitGeoPayload([]byte(`{"status":"fail","message":"reserved range"}`), &failRes) {
		t.Fatalf("expected status=fail payload to return false")
	}
}

func TestRunWithOptionsDoesNotTcpFallbackUDPProtocols(t *testing.T) {
	isolatedDetect := &DetectOptions{
		ExecutablePath: func() (string, error) { return "", errors.New("isolated") },
		LookPath:       func(string) (string, error) { return "", errors.New("not found") },
	}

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
		AllowPrivate: true,
		DetectOverrides:     isolatedDetect,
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
		AllowPrivate: true,
		DetectOverrides:     isolatedDetect,
	})
	if len(xrayOnlyResults) != 1 || xrayOnlyResults[0].OK || xrayOnlyResults[0].ProbeMode != "unsupported" {
		t.Fatalf("expected unsupported for tuic with xray-only, got %+v", xrayOnlyResults)
	}

	// 3. When sing-box IS present and supports TUIC, a runtime launch failure must report ProbeMode=core (NOT unsupported / 缺内核)
	fakeSingbox := filepath.Join(dataDir, "sing-box")
	if err := os.WriteFile(fakeSingbox, []byte("not-a-valid-binary"), 0o755); err != nil {
		t.Fatalf("write fake sing-box: %v", err)
	}
	runtimeFailResults := RunWithOptions(context.Background(), []protocol.ProbeTarget{
		{ID: "tu3", Name: "TUIC-RuntimeFail", URL: "tuic://11111111-1111-1111-1111-111111111111:pw@" + addr + "?sni=example.com#TUIC"},
	}, Options{
		CoreBin:             fakeSingbox,
		XrayBin:             filepath.Join(dataDir, "missing-xray"),
		DataDir:             dataDir,
		Mode:                "latency",
		Timeout:             2 * time.Second,
		AllowPrivate: true,
		DetectOverrides:     isolatedDetect,
	})
	if len(runtimeFailResults) != 1 || runtimeFailResults[0].OK {
		t.Fatalf("expected failed probe result, got %+v", runtimeFailResults)
	}
	if runtimeFailResults[0].ProbeMode != "core" || runtimeFailResults[0].CoreEngine != EngineSingBox {
		t.Fatalf("expected ProbeMode=core & CoreEngine=sing-box on runtime failure (never unsupported), got %+v", runtimeFailResults[0])
	}
}

func TestParseProxyURISocks5Base64Credentials(t *testing.T) {
	// 1. Base64 user:pass in userinfo
	p1, err := ParseProxyURI("socks5://dXNlcjpwYXNz@104.164.49.38:7693#Webshare-B64")
	if err != nil {
		t.Fatalf("ParseProxyURI base64 userinfo failed: %v", err)
	}
	if p1.Username != "user" || p1.Password != "pass" || p1.Server != "104.164.49.38" || p1.Port != 7693 {
		t.Fatalf("unexpected decoded credentials: %+v", p1)
	}

	// 2. Password containing colon (12 bytes -> no '=' padding): base64("myuser:p:ass") = bXl1c2VyOnA6YXNz
	p2, err := ParseProxyURI("socks5://bXl1c2VyOnA6YXNz@104.164.49.38:7693#ColonPass")
	if err != nil {
		t.Fatalf("ParseProxyURI colon-in-password failed: %v", err)
	}
	if p2.Username != "myuser" || p2.Password != "p:ass" {
		t.Fatalf("expected myuser / p:ass, got %q / %q", p2.Username, p2.Password)
	}

	// 3. Real padded base64 with URL-encoded '=': base64("u:p:a") = "dTpwOmE="
	p3, err := ParseProxyURI("socks5://dTpwOmE%3D@104.164.49.38:7693#Padded")
	if err != nil {
		t.Fatalf("ParseProxyURI padded base64 failed: %v", err)
	}
	if p3.Username != "u" || p3.Password != "p:a" {
		t.Fatalf("expected u / p:a, got %q / %q", p3.Username, p3.Password)
	}

	// 4. Legacy full-base64 socks://BASE64(user:pass@host:port)#remark
	p4, err := ParseProxyURI("socks://dXNlcjpwYXNzQDEwNC4xNjQuNDkuMzg6NzY5Mw==#LegacySocks")
	if err != nil {
		t.Fatalf("ParseProxyURI legacy full base64 failed: %v", err)
	}
	if p4.Scheme != "socks5" || p4.Username != "user" || p4.Password != "pass" || p4.Server != "104.164.49.38" || p4.Port != 7693 || p4.Name != "LegacySocks" {
		t.Fatalf("unexpected legacy socks parsed: %+v", p4)
	}

	// 5. Verify sing-box config emits decoded username & password
	sbBytes, err := BuildSingBoxProbeConfig([]coreProbeItem{
		{Index: 0, Parsed: p1, LocalPort: 32001},
	})
	if err != nil {
		t.Fatalf("BuildSingBoxProbeConfig socks5 failed: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(sbBytes, &cfg); err != nil {
		t.Fatalf("invalid sing-box JSON: %v", err)
	}
	outbounds := cfg["outbounds"].([]any)
	ob := outbounds[0].(map[string]any)
	if ob["type"] != "socks" || ob["username"] != "user" || ob["password"] != "pass" {
		t.Fatalf("expected decoded socks outbound credentials, got %+v", ob)
	}
}

func TestParseProxyURIAdapterParityAndBugfixes(t *testing.T) {
	// 1. TUIC allow_insecure=1 bugfix (previously missed by probe/core.go)
	tuicURI := "tuic://22222222-2222-2222-2222-222222222222:tuicpw@hk.example.com:443?sni=hk.example.com&alpn=h3&congestion_control=bbr&allow_insecure=1#HK-TUIC"
	pTUIC, err := ParseProxyURI(tuicURI)
	if err != nil {
		t.Fatalf("ParseProxyURI tuic allow_insecure=1 failed: %v", err)
	}
	if !pTUIC.Insecure || pTUIC.SNI != "hk.example.com" || len(pTUIC.ALPN) != 1 || pTUIC.ALPN[0] != "h3" {
		t.Fatalf("unexpected TUIC parsed fields: %+v", pTUIC)
	}
	sbBytes, err := BuildSingBoxProbeConfig([]coreProbeItem{{Index: 0, Parsed: pTUIC, LocalPort: 32010}})
	if err != nil {
		t.Fatalf("BuildSingBoxProbeConfig tuic failed: %v", err)
	}
	var sbCfg map[string]any
	if err := json.Unmarshal(sbBytes, &sbCfg); err != nil {
		t.Fatalf("invalid sing-box JSON: %v", err)
	}
	ob := sbCfg["outbounds"].([]any)[0].(map[string]any)
	tlsObj := ob["tls"].(map[string]any)
	if tlsObj["insecure"] != true {
		t.Fatalf("expected sing-box tuic tls.insecure=true, got %+v", tlsObj)
	}

	// 2. VMess base64 JSON with numeric port, ws, tls, sni, alpn
	vmessURI := "vmess://eyJ2IjoiMiIsInBzIjoiU0ctVk1lc3MiLCJhZGQiOiJzZy5leGFtcGxlLmNvbSIsInBvcnQiOjQ0MywiaWQiOiIzMzMzMzMzMy0zMzMzLTMzMzMtMzMzMy0zMzMzMzMzMzMzMzMiLCJuZXQiOiJ3cyIsImhvc3QiOiJjZG4uc2cuY29tIiwicGF0aCI6Ii92bWVzcyIsInRscyI6InRscyIsInNuaSI6InNuaS5zZy5jb20iLCJhbHBuIjoiaDIsaHR0cC8xLjEiLCJmcCI6ImNocm9tZSJ9"
	pVMess, err := ParseProxyURI(vmessURI)
	if err != nil {
		t.Fatalf("ParseProxyURI vmess failed: %v", err)
	}
	if pVMess.Scheme != "vmess" || pVMess.Name != "SG-VMess" || pVMess.Port != 443 || pVMess.Network != "ws" || pVMess.Security != "tls" || pVMess.SNI != "sni.sg.com" || pVMess.Host != "cdn.sg.com" || pVMess.Path != "/vmess" || len(pVMess.ALPN) != 2 {
		t.Fatalf("unexpected vmess parsed fields: %+v", pVMess)
	}

	// 3. Legacy full-base64 SS URI: ss://base64("aes-256-gcm:secret@ss.example.com:8388")#LegacySS
	pSSLegacy, err := ParseProxyURI("ss://YWVzLTI1Ni1nY206c2VjcmV0QHNzLmV4YW1wbGUuY29tOjgzODg=#LegacySS")
	if err != nil {
		t.Fatalf("ParseProxyURI legacy ss failed: %v", err)
	}
	if pSSLegacy.Scheme != "ss" || pSSLegacy.Method != "aes-256-gcm" || pSSLegacy.Password != "secret" || pSSLegacy.Server != "ss.example.com" || pSSLegacy.Port != 8388 || pSSLegacy.Name != "LegacySS" {
		t.Fatalf("unexpected legacy ss parsed fields: %+v", pSSLegacy)
	}

	// 4. Trojan with alpn and allowInsecure=true
	pTrojan, err := ParseProxyURI("trojan://trpw@jp.example.com:443?sni=jp.example.com&alpn=h2,http/1.1&allowInsecure=true#JP-Trojan")
	if err != nil {
		t.Fatalf("ParseProxyURI trojan failed: %v", err)
	}
	if !pTrojan.Insecure || len(pTrojan.ALPN) != 2 || pTrojan.ALPN[0] != "h2" {
		t.Fatalf("unexpected trojan parsed fields: %+v", pTrojan)
	}

	// 5. VLESS XHTTP with extra & KCP headerType + seed
	pXHTTP, err := ParseProxyURI(`vless://11111111-1111-1111-1111-111111111111@x.example.com:443?type=xhttp&security=tls&extra=%7B%22scMaxEachPostBytes%22%3A1000000%7D#XHTTP-Extra`)
	if err != nil || pXHTTP.Extra == "" {
		t.Fatalf("expected VLESS XHTTP extra preserved, err=%v, got=%+v", err, pXHTTP)
	}
	pKCP, err := ParseProxyURI("vless://11111111-1111-1111-1111-111111111111@k.example.com:443?type=kcp&headerType=wechat-video&seed=myseed#KCP")
	if err != nil || pKCP.HeaderType != "wechat-video" || pKCP.Seed != "myseed" {
		t.Fatalf("expected VLESS KCP headerType/seed preserved, err=%v, got=%+v", err, pKCP)
	}

	// 6. Plain web URLs must continue to be rejected
	for _, webURL := range []string{"http://example.com", "https://example.com/path", "http://example.com/sub?token=abc"} {
		if _, err := ParseProxyURI(webURL); err == nil {
			t.Fatalf("expected plain web URL %q to be rejected", webURL)
		}
	}

	// 7. VMess TCP + TLS + host fallback for SNI, uppercase "TLS", and httpupgrade transport fields
	vmessTCPHost := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"TCP-Host-SNI","add":"tcp.example.com","port":443,"id":"33333333-3333-3333-3333-333333333333","net":"tcp","host":"cdn.example.com","tls":"TLS","fp":"chrome","alpn":"h2"}`))
	pTCP, err := ParseProxyURI(vmessTCPHost)
	if err != nil {
		t.Fatalf("ParseProxyURI vmess tcp+host+TLS failed: %v", err)
	}
	if pTCP.Security != "tls" || pTCP.SNI != "cdn.example.com" || pTCP.Host != "cdn.example.com" || pTCP.Fingerprint != "chrome" || len(pTCP.ALPN) != 1 || pTCP.ALPN[0] != "h2" {
		t.Fatalf("unexpected vmess tcp+host+TLS fields: %+v", pTCP)
	}

	vmessHU := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"HU-VMess","add":"hu.example.com","port":443,"id":"33333333-3333-3333-3333-333333333333","net":"httpupgrade","host":"ws.example.com","path":"/up","tls":"tls"}`))
	pHU, err := ParseProxyURI(vmessHU)
	if err != nil {
		t.Fatalf("ParseProxyURI vmess httpupgrade failed: %v", err)
	}
	if pHU.Network != "httpupgrade" || pHU.Host != "ws.example.com" || pHU.Path != "/up" || pHU.SNI != "ws.example.com" {
		t.Fatalf("unexpected vmess httpupgrade fields: %+v", pHU)
	}
}

func TestWaitForCoreReadyAndRunCoreBatchEarlyExitNoDeadlock(t *testing.T) {
	// 1. Direct regression check on waitForCoreReady + repeated <-procDone wait (defer pattern).
	procDone := make(chan struct{})
	close(procDone)

	ready, exited, err := waitForCoreReady(context.Background(), []string{"127.0.0.1:1"}, procDone, time.Second)
	if ready || !exited || err != nil {
		t.Fatalf("unexpected waitForCoreReady result: ready=%v exited=%v err=%v", ready, exited, err)
	}
	select {
	case <-procDone:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected <-procDone to remain non-blocking after waitForCoreReady returned exited=true")
	}

	// 2. End-to-end runCoreBatch with an immediately exiting dummy core binary.
	goBin, lookErr := exec.LookPath("go")
	if lookErr != nil {
		t.Skip("go toolchain not in PATH; skipping subprocess early-exit test")
	}
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "main.go")
	binName := "dummy-core"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(srcDir, binName)
	src := "package main\nimport \"os\"\nfunc main() { os.Stderr.WriteString(\"early exit boom\\n\"); os.Exit(2) }\n"
	if err := os.WriteFile(srcFile, []byte(src), 0o600); err != nil {
		t.Fatalf("write dummy core src: %v", err)
	}
	buildCmd := exec.Command(goBin, "build", "-o", binPath, srcFile)
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build dummy core: %v (%s)", err, string(out))
	}

	parsed, err := ParseProxyURI("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?type=tcp&security=none#Dummy")
	if err != nil {
		t.Fatalf("ParseProxyURI: %v", err)
	}
	items := []coreProbeItem{{Index: 0, Parsed: parsed, LocalPort: 39876}}
	results := make([]protocol.ProbeResult, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- runCoreBatch(ctx, CoreInfo{Engine: EngineXray, Path: binPath}, items, coreBatchConfig{mode: "latency", timeout: time.Second, concurrency: 1}, results)
	}()

	select {
	case batchErr := <-done:
		if batchErr == nil {
			t.Fatal("expected runCoreBatch to return early-exit error")
		}
		if !strings.Contains(batchErr.Error(), "exited early") && !strings.Contains(batchErr.Error(), "early exit boom") {
			t.Fatalf("unexpected runCoreBatch error: %v", batchErr)
		}
	case <-time.After(2500 * time.Millisecond):
		t.Fatal("runCoreBatch deadlocked when child core exited early")
	}
}
