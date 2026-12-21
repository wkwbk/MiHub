package subscription

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

func evalCompatURLs(nodes []string, targetFormat, ua string) CompatibilityReport {
	return EvaluateTargetCompatibilityIR(core.ParseURLsToNodeIRs(nodes, core.BatchParseOptions{}), nil, targetFormat, ua, nil)
}

func TestModernClientUserAgentDetection(t *testing.T) {
	cases := []struct {
		ua       string
		wantFmt  string
		wantMeta bool
		wantSBV  *SingboxClientVersion
	}{
		{ua: "OpenClash/0.46.0", wantFmt: "clash", wantMeta: true},
		{ua: "ShellCrash/1.9.1", wantFmt: "clash", wantMeta: true},
		{ua: "SFL/1.12.0", wantFmt: "singbox", wantMeta: false, wantSBV: &SingboxClientVersion{Major: 1, Minor: 12}},
		{ua: "V2RayTun/2.4.1", wantFmt: "base64", wantMeta: false},
		{ua: "Happ/2.3.0", wantFmt: "base64", wantMeta: false},
		{ua: "FoXray/1.0.8", wantFmt: "base64", wantMeta: false},
		{ua: "Husi/1.5.0", wantFmt: "base64", wantMeta: false},
	}
	for _, tc := range cases {
		if !IsKnownProxyClientAgent(tc.ua) {
			t.Fatalf("expected IsKnownProxyClientAgent(%q) = true", tc.ua)
		}
		if IsBrowserAgent(tc.ua) {
			t.Fatalf("expected IsBrowserAgent(%q) = false", tc.ua)
		}
		gotFmt := DetermineTargetFormat(tc.ua, map[string]string{})
		if gotFmt != tc.wantFmt {
			t.Fatalf("DetermineTargetFormat(%q) = %q, want %q", tc.ua, gotFmt, tc.wantFmt)
		}
		if gotMeta := IsMetaCore(tc.ua, map[string]string{}); gotMeta != tc.wantMeta {
			t.Fatalf("IsMetaCore(%q) = %v, want %v", tc.ua, gotMeta, tc.wantMeta)
		}
		gotSBV := ParseSingboxClientVersion(tc.ua, map[string]string{})
		if tc.wantSBV != nil {
			if gotSBV == nil || gotSBV.Major != tc.wantSBV.Major || gotSBV.Minor != tc.wantSBV.Minor {
				t.Fatalf("ParseSingboxClientVersion(%q) = %+v, want %+v", tc.ua, gotSBV, tc.wantSBV)
			}
		}
	}
}

func TestEvaluateTargetCompatibilityWithRealExporters(t *testing.T) {
	nodes := []string{
		"ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ=@198.51.100.1:8388#SS-Node",
		"vless://11111111-1111-1111-1111-111111111111@198.51.100.2:443?encryption=none&security=reality&sni=www.microsoft.com&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=123456&type=tcp#VLESS-Reality",
		"hysteria2://secret@198.51.100.3:443?sni=hy2.example.com#Hy2-Node",
	}

	clashMeta := evalCompatURLs(nodes, "clash", "clash-verge/v2.2.3")
	if clashMeta.TotalNodes != 3 || clashMeta.SupportedNodes != 3 || clashMeta.DroppedNodes != 0 {
		t.Fatalf("expected all 3 nodes supported in Clash Meta, got %+v", clashMeta)
	}

	clashLegacy := evalCompatURLs(nodes, "clash", "Clash-for-Windows/0.20.39")
	if clashLegacy.TotalNodes != 3 || len(clashLegacy.Warnings) == 0 {
		t.Fatalf("expected legacy non-Meta Clash warning, got %+v", clashLegacy)
	}

	sb := evalCompatURLs(nodes, "singbox", "SFA/1.12.0")
	if sb.TotalNodes != 3 || sb.SupportedNodes != 3 || sb.DroppedNodes != 0 {
		t.Fatalf("expected all 3 nodes supported in sing-box, got %+v", sb)
	}

	snellNodes := []string{"snell://psk@198.51.100.4:443?version=4#Snell-Node"}
	sbOld := evalCompatURLs(snellNodes, "singbox", "SFA/1.12.0")
	if sbOld.DroppedNodes != 1 || sbOld.SupportedNodes != 0 {
		t.Fatalf("expected snell dropped on sing-box <1.14, got %+v", sbOld)
	}
	sbNew := evalCompatURLs(snellNodes, "singbox", "SFA/1.14.0")
	if sbNew.DroppedNodes != 0 || sbNew.SupportedNodes != 1 {
		t.Fatalf("expected snell supported on sing-box >=1.14, got %+v", sbNew)
	}

	// Quantumult X does not support Hysteria2 -> exporter drops it cleanly.
	qx := evalCompatURLs(nodes, "quanx", "Quantumult%20X/1.4.2")
	if qx.TotalNodes != 3 || qx.SupportedNodes != 2 || qx.DroppedNodes != 1 || len(qx.Dropped) != 1 || len(qx.Warnings) == 0 {
		t.Fatalf("expected Quantumult X to drop 1 unsupported node cleanly, got %+v", qx)
	}
}
