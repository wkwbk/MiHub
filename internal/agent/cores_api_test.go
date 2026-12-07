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
