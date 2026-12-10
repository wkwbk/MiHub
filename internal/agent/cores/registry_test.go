package cores

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestCatalogContainsRegisteredCoresAndPresets(t *testing.T) {
	cat := Catalog()
	if !cat.Success {
		t.Fatalf("expected catalog success=true")
	}
	if len(cat.Cores) < 2 {
		t.Fatalf("expected at least 2 built-in cores, got %d", len(cat.Cores))
	}
	if cat.Cores[0].ID != CoreXray || cat.Cores[1].ID != CoreSingbox {
		t.Fatalf("unexpected core order: %+v", cat.Cores)
	}
	if len(cat.Presets) == 0 {
		t.Fatalf("expected built-in presets in catalog")
	}
}

func TestResolveEnforcesCoreProtocolMatrix(t *testing.T) {
	// Default core resolution when core is omitted.
	drv, cap, err := Resolve("", "vless")
	if err != nil || drv.ID() != CoreXray || !ContainsString(cap.AllowedNetworks, "xhttp") {
		t.Fatalf("expected vless default to xray with xhttp, got drv=%v cap=%+v err=%v", drv, cap, err)
	}

	drv, cap, err = Resolve("", "hysteria2")
	if err != nil || drv.ID() != CoreSingbox || cap.DefaultNetwork != "udp" {
		t.Fatalf("expected hysteria2 default to sing-box udp, got drv=%v cap=%+v err=%v", drv, cap, err)
	}

	// Same protocol on sing-box has sing-box-specific capabilities (no xhttp/kcp, supports self-signed TLS).
	drv, cap, err = Resolve("sing-box", "vless")
	if err != nil {
		t.Fatalf("expected sing-box to support vless: %v", err)
	}
	if drv.ID() != CoreSingbox {
		t.Fatalf("expected sing-box driver, got %s", drv.ID())
	}
	if ContainsString(cap.AllowedNetworks, "xhttp") || ContainsString(cap.AllowedNetworks, "kcp") {
		t.Fatalf("sing-box vless should not advertise xhttp/kcp: %+v", cap.AllowedNetworks)
	}
	if !cap.SupportsSelfSignedTls || cap.SupportsFallbacks || cap.CanSockopt {
		t.Fatalf("unexpected sing-box vless capability flags: %+v", cap)
	}

	// Unsupported combinations must fail with clear errors.
	if _, _, err := Resolve("xray", "hysteria2"); err == nil {
		t.Fatalf("expected xray + hysteria2 to fail")
	}
	if _, _, err := Resolve("sing-box", "dokodemo-door"); err == nil {
		t.Fatalf("expected sing-box + dokodemo-door to fail")
	}
	if _, _, err := Resolve("nonexistent-core", "vless"); err == nil {
		t.Fatalf("expected nonexistent core to fail")
	}
}

func TestMultiCoreSameProtocolIsolationAndRendering(t *testing.T) {
	xrayVless := protocol.InboundSpec{
		ID:       "ib-xr-1",
		Core:     CoreXray,
		Tag:      "xr-vless",
		Remark:   "Xray VLESS",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     24443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "xhttp",
			Security: "reality",
			XHTTPSettings: &protocol.XHTTPSettings{
				Path: "/xh",
				Mode: "auto",
			},
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  "priv-xr",
				PublicKey:   "pub-xr",
				ShortIds:    []string{"11223344"},
			},
		},
		Clients: []protocol.ClientSpec{
			{ID: "c1", Email: "alice@example.com", UUID: "11111111-1111-4111-8111-111111111111", Enable: true},
		},
	}

	sbVless := protocol.InboundSpec{
		ID:       "ib-sb-1",
		Core:     CoreSingbox,
		Tag:      "sb-vless",
		Remark:   "Singbox VLESS",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     24453,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "reality",
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PrivateKey:  "priv-sb",
				PublicKey:   "pub-sb",
				ShortIds:    []string{"aabbccdd"},
			},
		},
		Clients: []protocol.ClientSpec{
			{ID: "c1", Email: "alice@example.com", UUID: "11111111-1111-4111-8111-111111111111", Flow: "xtls-rprx-vision", Enable: true},
		},
	}

	ctx := RenderContext{
		Inbounds: []protocol.InboundSpec{xrayVless, sbVless},
		NowMs:    1000,
	}

	xrDrv, _ := Get(CoreXray)
	xrRaw, err := xrDrv.RenderConfig(ctx)
	if err != nil {
		t.Fatalf("xray render failed: %v", err)
	}
	if !strings.Contains(xrRaw, `"tag": "xr-vless"`) || strings.Contains(xrRaw, `"tag": "sb-vless"`) {
		t.Fatalf("xray config should include xr-vless and exclude sb-vless:\n%s", xrRaw)
	}

	sbDrv, _ := Get(CoreSingbox)
	sbRaw, err := sbDrv.RenderConfig(ctx)
	if err != nil {
		t.Fatalf("sing-box render failed: %v", err)
	}
	if !strings.Contains(sbRaw, `"tag": "sb-vless"`) || strings.Contains(sbRaw, `"tag": "xr-vless"`) {
		t.Fatalf("sing-box config should include sb-vless and exclude xr-vless:\n%s", sbRaw)
	}

	var sbDoc map[string]any
	if err := json.Unmarshal([]byte(sbRaw), &sbDoc); err != nil {
		t.Fatalf("invalid sing-box json: %v", err)
	}
	inbounds, _ := sbDoc["inbounds"].([]any)
	if len(inbounds) != 1 {
		t.Fatalf("expected 1 sing-box inbound, got %d", len(inbounds))
	}
	ibObj := inbounds[0].(map[string]any)
	if ibObj["type"] != "vless" || ibObj["listen_port"] != float64(24453) {
		t.Fatalf("unexpected sing-box vless inbound: %+v", ibObj)
	}
	tlsObj, _ := ibObj["tls"].(map[string]any)
	realityObj, _ := tlsObj["reality"].(map[string]any)
	if realityObj == nil || realityObj["private_key"] != "priv-sb" {
		t.Fatalf("expected sing-box reality block, got %+v", tlsObj)
	}

	link := BuildClientShareLink(sbVless, sbVless.Clients[0], "edge.example.com")
	if !strings.HasPrefix(link, "vless://") || !strings.Contains(link, "pbk=pub-sb") {
		t.Fatalf("expected valid vless share link for sing-box inbound, got %q", link)
	}
}

func TestFrontendCoreCatalogMatchesBackendRegistry(t *testing.T) {
	cat := Catalog()
	expectedPayload := struct {
		Cores      []CoreDescriptor               `json:"cores"`
		Presets    []InboundPresetDescriptor      `json:"presets"`
		Transports map[string]TransportDescriptor `json:"transports"`
	}{
		Cores:      cat.Cores,
		Presets:    cat.Presets,
		Transports: cat.Transports,
	}
	wantBytes, err := json.MarshalIndent(expectedPayload, "", "  ")
	if err != nil {
		t.Fatalf("marshal expected catalog: %v", err)
	}
	want := string(wantBytes) + "\n"

	jsonPath := filepath.Join("..", "..", "..", "web", "src", "components", "agents", "modals", "inbound-editor", "core-catalog.generated.json")
	gotBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go run ./scripts/gen-core-catalog.go`)", jsonPath, err)
	}
	if string(gotBytes) != want {
		t.Fatalf("frontend core-catalog.generated.json is out of sync with Go cores.Catalog(); run `go run ./scripts/gen-core-catalog.go`")
	}
}
