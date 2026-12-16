package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestCoreCapabilitiesEndpointAndMultiCoreInboundValidation(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "SG-01",
		PublicHost: "198.51.100.30",
		Cores: map[string]protocol.CoreRuntimeStatus{
			cores.CoreXray:    {Installed: true, Running: true},
			cores.CoreSingbox: {Installed: true, Running: true},
		},
	}

	// 1. GET /api/v1/cores/capabilities returns cores + presets catalog.
	capRec := httptest.NewRecorder()
	srv.handleCoreCapabilities(capRec, httptest.NewRequest(http.MethodGet, "/api/v1/cores/capabilities", nil))
	if capRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for capabilities, got %d: %s", capRec.Code, capRec.Body.String())
	}
	var cat cores.CoreCatalogResponse
	if err := json.Unmarshal(capRec.Body.Bytes(), &cat); err != nil {
		t.Fatalf("unmarshal catalog: %v", err)
	}
	if !cat.Success || len(cat.Cores) < 2 || len(cat.Presets) < 5 {
		t.Fatalf("unexpected capabilities catalog: %+v", cat)
	}

	// 2. Reject unsupported (core, protocol) pair: xray + hysteria2.
	badCoreRec := httptest.NewRecorder()
	srv.handleInbounds(badCoreRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "xray",
		"protocol": "hysteria2",
		"port": 8443,
		"remark": "Bad HY2"
	}`)))
	if badCoreRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for xray + hysteria2, got %d: %s", badCoreRec.Code, badCoreRec.Body.String())
	}

	// 3. Reject unsupported transport for sing-box vless (xhttp is Xray-only).
	badNetRec := httptest.NewRecorder()
	srv.handleInbounds(badNetRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "sing-box",
		"protocol": "vless",
		"port": 24453,
		"remark": "Bad SB XHTTP",
		"streamSettings": { "network": "xhttp", "security": "reality" }
	}`)))
	if badNetRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for sing-box vless xhttp, got %d: %s", badNetRec.Code, badNetRec.Body.String())
	}

	// 4. Create a sing-box VLESS + REALITY inbound and verify core isolation in config preview.
	okRec := httptest.NewRecorder()
	srv.handleInbounds(okRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "sing-box",
		"protocol": "vless",
		"port": 24453,
		"remark": "SB VLESS",
		"streamSettings": { "network": "tcp", "security": "reality" }
	}`)))
	if okRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for sing-box vless, got %d: %s", okRec.Code, okRec.Body.String())
	}
	var created struct {
		Success bool                 `json:"success"`
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created inbound: %v", err)
	}
	if created.Inbound.Core != cores.CoreSingbox || created.Inbound.Protocol != "vless" {
		t.Fatalf("expected core=sing-box protocol=vless, got %+v", created.Inbound)
	}
}

func TestXDriveTransportValidationRenderingAndShareLink(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "US-01",
		PublicHost: "198.51.100.40",
		Cores: map[string]protocol.CoreRuntimeStatus{
			cores.CoreXray: {Installed: true, Running: true},
		},
	}

	// 1. Capabilities catalog includes declarative xdrive TransportDescriptor.
	cat := cores.Catalog()
	xd, ok := cat.Transports["xdrive"]
	if !ok || len(xd.Fields) < 5 || len(xd.ClientsSupported) == 0 {
		t.Fatalf("expected xdrive transport descriptor with schema fields, got %+v", xd)
	}

	// 2. Reject xdrive + reality (Xray-core forbids REALITY on xdrive).
	badSecRec := httptest.NewRecorder()
	srv.handleInbounds(badSecRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "xray",
		"protocol": "vless",
		"port": 24448,
		"remark": "Bad XDrive Reality",
		"streamSettings": {
			"network": "xdrive",
			"security": "reality",
			"xdriveSettings": { "service": "local", "remoteFolder": "/tmp/xd" }
		}
	}`)))
	if badSecRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for xdrive + reality, got %d: %s", badSecRec.Code, badSecRec.Body.String())
	}

	// 3. Reject xdrive google-drive with wrong number of secrets.
	badSecretRec := httptest.NewRecorder()
	srv.handleInbounds(badSecretRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "xray",
		"protocol": "vless",
		"port": 24448,
		"remark": "Bad XDrive Secrets",
		"streamSettings": {
			"network": "xdrive",
			"security": "none",
			"xdriveSettings": { "service": "google-drive", "remoteFolder": "folder1", "secrets": ["only-one"] }
		}
	}`)))
	if badSecretRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid google-drive secrets, got %d: %s", badSecretRec.Code, badSecretRec.Body.String())
	}

	// 3b. Reject xdrive without VLESS decryption/encryption (Xray-core requires non-"none").
	badEncRec := httptest.NewRecorder()
	srv.handleInbounds(badEncRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "xray",
		"protocol": "vless",
		"port": 24447,
		"decryption": "none",
		"encryption": "none",
		"streamSettings": {
			"network": "xdrive",
			"security": "none",
			"xdriveSettings": { "service": "local", "remoteFolder": "/tmp/xd" }
		}
	}`)))
	if badEncRec.Code != http.StatusBadRequest || !strings.Contains(badEncRec.Body.String(), "VLESS decryption") {
		t.Fatalf("expected 400 for xdrive with decryption=none, got %d: %s", badEncRec.Code, badEncRec.Body.String())
	}

	// 3c. Built-in VLESS encryption keypair generator endpoint returns valid decryption/encryption pair.
	vlessEncRec := httptest.NewRecorder()
	srv.handleVLESSEncryptionKeyPair(vlessEncRec, httptest.NewRequest(http.MethodPost, "/api/v1/xray/vless-encryption-keypair", nil))
	if vlessEncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for vless-encryption-keypair, got %d: %s", vlessEncRec.Code, vlessEncRec.Body.String())
	}
	var vlessEncResp struct {
		Success    bool   `json:"success"`
		Auth       string `json:"auth"`
		Decryption string `json:"decryption"`
		Encryption string `json:"encryption"`
	}
	if err := json.Unmarshal(vlessEncRec.Body.Bytes(), &vlessEncResp); err != nil {
		t.Fatalf("unmarshal vless-encryption-keypair: %v", err)
	}
	if !vlessEncResp.Success || !strings.HasPrefix(vlessEncResp.Decryption, "mlkem768x25519plus.native.600s.") || !strings.HasPrefix(vlessEncResp.Encryption, "mlkem768x25519plus.native.0rtt.") {
		t.Fatalf("unexpected vless-encryption-keypair payload: %+v", vlessEncResp)
	}

	// 4. Create valid Xray VLESS + XDrive (S3) inbound with rawStreamPatch (finalmask).
	okRec := httptest.NewRecorder()
	srv.handleInbounds(okRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId": "wk-1",
		"core": "xray",
		"protocol": "vless",
		"port": 24448,
		"remark": "XDrive-S3",
		"decryption": "mlkem768x25519plus.native.0rtt.server-key",
		"encryption": "mlkem768x25519plus.native.0rtt.client-key",
		"streamSettings": {
			"network": "xdrive",
			"security": "none",
			"xdriveSettings": {
				"service": "s3",
				"remoteFolder": "xdrive/",
				"secrets": ["ak-123", "sk-456"],
				"s3": {
					"endpoint": "https://demo.r2.cloudflarestorage.com",
					"region": "auto",
					"bucket": "my-bucket",
					"pathStyle": true
				},
				"extra": "{\"pollIntervalMs\":500}"
			},
			"rawStreamPatch": {
				"finalmask": { "udp": [{ "type": "noise" }] }
			}
		}
	}`)))
	if okRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid xdrive s3 inbound, got %d: %s", okRec.Code, okRec.Body.String())
	}

	var created struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	created.Inbound.Clients = []protocol.ClientSpec{
		{ID: "cl-1", Email: "alice@example.com", UUID: "11111111-1111-4111-8111-111111111111", Flow: "xtls-rprx-vision", Enable: true},
	}

	drv, _ := cores.Get(cores.CoreXray)
	rendered, err := drv.RenderConfig(cores.RenderContext{
		Inbounds: []protocol.InboundSpec{created.Inbound},
		NowMs:    1000,
	})
	if err != nil {
		t.Fatalf("render xray xdrive config: %v", err)
	}
	for _, want := range []string{
		`"network": "xdrive"`,
		`"xdriveSettings"`,
		`"service": "s3"`,
		`"remoteFolder": "xdrive/"`,
		`"endpoint": "https://demo.r2.cloudflarestorage.com"`,
		`"bucket": "my-bucket"`,
		`"pollIntervalMs": 500`,
		`"finalmask"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered xray config missing %s:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, `"flow":`) {
		t.Fatalf("xdrive inbound must drop VLESS flow, got:\n%s", rendered)
	}

	link := cores.BuildClientShareLink(created.Inbound, created.Inbound.Clients[0], "198.51.100.40")
	for _, want := range []string{
		"vless://11111111-1111-4111-8111-111111111111@",
		"type=xdrive",
		"service=s3",
		"path=xdrive%2F",
		"secrets=ak-123%2Csk-456",
		"extra=",
		"encryption=mlkem768x25519plus.native.0rtt.client-key",
	} {
		if !strings.Contains(link, want) {
			t.Fatalf("xdrive share link missing %s: %s", want, link)
		}
	}
	if strings.Contains(link, "flow=") {
		t.Fatalf("xdrive share link must not contain flow=: %s", link)
	}
}

func TestNewXrayAndSingboxProtocolsRenderingAndShareLinks(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "EU-01",
		PublicHost: "198.51.100.55",
		Cores: map[string]protocol.CoreRuntimeStatus{
			cores.CoreXray:    {Installed: true, Running: true},
			cores.CoreSingbox: {Installed: true, Running: true},
		},
	}

	createIB := func(body string) protocol.InboundSpec {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.handleInbounds(rec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(body)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create inbound failed (%d): %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Inbound protocol.InboundSpec `json:"inbound"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return out.Inbound
	}

	// Xray native hysteria (Hysteria2) + masque
	xrHy := createIB(`{
		"workerId":"wk-1","core":"xray","protocol":"hysteria","port":8443,"remark":"XR-HY2",
		"streamSettings":{"network":"hysteria","security":"tls","tlsSettings":{"serverName":"hy.example.com","certFile":"/c.pem","keyFile":"/k.pem"}},
		"hysteria2Settings":{"upMbps":100,"downMbps":200,"obfsType":"salamander","obfsPassword":"obfs-secret","portHopping":"20000-20100"},
		"protocolSettings":{"udpIdleTimeout":90}
	}`)
	xrHy.Clients = []protocol.ClientSpec{{ID: "c1", Email: "u1", Password: "pw1", Enable: true}}

	xrMasque := createIB(`{
		"workerId":"wk-1","core":"xray","protocol":"masque","port":8444,"remark":"XR-MASQUE",
		"streamSettings":{"network":"masque","security":"tls","tlsSettings":{"serverName":"mq.example.com","certFile":"/c.pem","keyFile":"/k.pem"}},
		"protocolSettings":{"address":"10.10.0.1/24","mtu":1280,"path":"/.well-known/masque/ip/{target}/{ipproto}/","host":"mq.example.com"}
	}`)
	xrMasque.Clients = []protocol.ClientSpec{{ID: "c2", Email: "u2", Password: "pw2", Enable: true}}

	xrDrv, _ := cores.Get(cores.CoreXray)
	xrRaw, err := xrDrv.RenderConfig(cores.RenderContext{Inbounds: []protocol.InboundSpec{xrHy, xrMasque}, NowMs: 1000})
	if err != nil {
		t.Fatalf("xray render: %v", err)
	}
	for _, want := range []string{
		`"protocol": "hysteria"`,
		`"hysteriaSettings"`,
		`"udpIdleTimeout": 90`,
		`"type": "salamander"`,
		`"brutalUp": "100 mbps"`,
		`"protocol": "masque"`,
		`"masqueSettings"`,
		`"10.10.0.1/24"`,
	} {
		if !strings.Contains(xrRaw, want) {
			t.Fatalf("xray config missing %s:\n%s", want, xrRaw)
		}
	}
	hyLink := cores.BuildClientShareLink(xrHy, xrHy.Clients[0], "198.51.100.55")
	if !strings.HasPrefix(hyLink, "hysteria2://pw1@") || !strings.Contains(hyLink, "obfs=salamander") || !strings.Contains(hyLink, "mport=20000-20100") {
		t.Fatalf("unexpected xray hysteria share link: %s", hyLink)
	}

	// sing-box: naive, shadowtls, snell, direct, wireguard, tailscale, masque
	sbNaive := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"naive","port":1443,"remark":"SB-Naive","protocolSettings":{"network":"","quicCongestionControl":"bbr"}}`)
	sbNaive.Clients = []protocol.ClientSpec{{ID: "c1", TelemetryKey: "alice", Email: "alice", Password: "npw", Enable: true}}

	sbSTLS := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"shadowtls","port":1444,"remark":"SB-STLS","protocolSettings":{"version":"3","handshakeServer":"www.apple.com","handshakePort":443,"strictMode":true,"detour":"ss-in"}}`)
	sbSTLS.Clients = []protocol.ClientSpec{{ID: "c2", Email: "bob", Password: "stpw", Enable: true}}

	sbSnell := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"snell","port":24455,"remark":"SB-Snell","protocolSettings":{"version":"5","psk":"snell-secret-psk","obfsMode":"http"}}`)
	sbSnell.Clients = []protocol.ClientSpec{{ID: "c3", Email: "carol", Password: "uk1", Enable: true}}

	sbDirect := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"direct","port":12345,"remark":"SB-Direct","protocolSettings":{"overrideAddress":"1.1.1.1","overridePort":443,"network":"tcp"}}`)
	sbWG := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"wireguard","port":51820,"remark":"SB-WG"}`)
	sbTS := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"tailscale","port":41641,"remark":"SB-TS","protocolSettings":{"authKey":"tskey-auth-demo","hostname":"eu-exit","advertiseExitNode":true,"advertiseRoutes":"10.0.0.0/24"}}`)
	sbMasque := createIB(`{"workerId":"wk-1","core":"sing-box","protocol":"masque","port":1445,"remark":"SB-Masque","protocolSettings":{"address":"10.20.0.1/24","versions":"2,3"}}`)
	sbMasque.Clients = []protocol.ClientSpec{{ID: "c4", Email: "dave", Password: "mpw", Enable: true}}

	sbDrv, _ := cores.Get(cores.CoreSingbox)
	sbRaw, err := sbDrv.RenderConfig(cores.RenderContext{
		Inbounds: []protocol.InboundSpec{sbNaive, sbSTLS, sbSnell, sbDirect, sbWG, sbTS, sbMasque},
		NowMs:    1000,
	})
	if err != nil {
		t.Fatalf("sing-box render: %v", err)
	}
	var sbDoc map[string]any
	if err := json.Unmarshal([]byte(sbRaw), &sbDoc); err != nil {
		t.Fatalf("unmarshal sing-box json: %v", err)
	}
	inbs, _ := sbDoc["inbounds"].([]any)
	eps, _ := sbDoc["endpoints"].([]any)
	if len(inbs) != 4 || len(eps) != 3 {
		t.Fatalf("expected 4 sing-box inbounds (naive/shadowtls/snell/direct) and 3 endpoints (wireguard/tailscale/masque), got inbounds=%d endpoints=%d\n%s", len(inbs), len(eps), sbRaw)
	}
	for _, want := range []string{
		`"type": "naive"`,
		`"type": "shadowtls"`,
		`"detour": "ss-in"`,
		`"type": "snell"`,
		`"psk": "snell-secret-psk"`,
		`"type": "direct"`,
		`"override_address": "1.1.1.1"`,
		`"type": "wireguard"`,
		`"type": "tailscale"`,
		`"auth_key": "tskey-auth-demo"`,
		`"type": "masque"`,
		`"10.20.0.1/24"`,
	} {
		if !strings.Contains(sbRaw, want) {
			t.Fatalf("sing-box config missing %s:\n%s", want, sbRaw)
		}
	}
	if link := cores.BuildClientShareLink(sbNaive, sbNaive.Clients[0], "198.51.100.55"); !strings.HasPrefix(link, "naive+https://alice:npw@") {
		t.Fatalf("unexpected naive share link: %s", link)
	}
	if link := cores.BuildClientShareLink(sbSnell, sbSnell.Clients[0], "198.51.100.55"); !strings.HasPrefix(link, "snell://snell-secret-psk@") || !strings.Contains(link, "version=5") {
		t.Fatalf("unexpected snell share link: %s", link)
	}
}
