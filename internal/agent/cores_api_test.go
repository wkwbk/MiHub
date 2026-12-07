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
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:               "wk-1",
		Name:             "SG-01",
		PublicHost:       "198.51.100.30",
		XrayInstalled:    true,
		XrayRunning:      true,
		SingboxInstalled: true,
		SingboxRunning:   true,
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
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:            "wk-1",
		Name:          "US-01",
		PublicHost:    "198.51.100.40",
		XrayInstalled: true,
		XrayRunning:   true,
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
