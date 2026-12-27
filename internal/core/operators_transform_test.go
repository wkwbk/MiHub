package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestOpSetPropertyTriStateFieldsAndMatchScope(t *testing.T) {
	hkVLESS := &NodeIR{
		Name:     "HK-Node-1",
		Protocol: "vless",
		Server:   "hk1.example.com",
		Port:     443,
		UDP:      BoolPtr(true),
		TFO:      BoolPtr(false),
		TLS: &NodeIRTls{
			Enabled:        true,
			Security:       "tls",
			SkipCertVerify: BoolPtr(true),
		},
		DialerProxy: "OldRelay",
		RawFormat:   "clash",
		RawConfig: map[string]any{
			"name":             "HK-Node-1",
			"type":             "vless",
			"server":           "hk1.example.com",
			"port":             443,
			"udp":              true,
			"tfo":              false,
			"skip-cert-verify": true,
			"dialer-proxy":     "OldRelay",
		},
	}

	usTrojan := &NodeIR{
		Name:     "US-Node-1",
		Protocol: "trojan",
		Server:   "us1.example.com",
		Port:     443,
		UDP:      BoolPtr(true),
		TLS: &NodeIRTls{
			Enabled:  true,
			Security: "tls",
		},
		RawFormat: "singbox-outbound",
		RawConfig: map[string]any{
			"type":        "trojan",
			"tag":         "US-Node-1",
			"server":      "us1.example.com",
			"server_port": 443,
			"tls": map[string]any{
				"enabled": true,
			},
		},
	}

	records := NodeIRsToRecords([]*NodeIR{hkVLESS, usTrojan}, false, false)

	// 1. Scoped set-property affecting only HK VLESS nodes matching regex.
	out := opSetProperty(records, map[string]any{
		"udp":              "false",
		"tfo":              true,
		"skipCertVerify":   "false",
		"clearDialerProxy": true,
		"interfaceName":    "eth0",
		"ipVersion":        "ipv4-prefer",
		"match": map[string]any{
			"enabled":   true,
			"pattern":   "^HK-",
			"protocols": []string{"vless"},
			"regions":   []string{"香港"},
		},
	})

	hk := out[0].IR
	if hk.UDP == nil || *hk.UDP != false {
		t.Fatalf("expected hk udp=false, got %v", hk.UDP)
	}
	if hk.TFO == nil || *hk.TFO != true {
		t.Fatalf("expected hk tfo=true, got %v", hk.TFO)
	}
	if hk.TLS == nil || hk.TLS.SkipCertVerify == nil || *hk.TLS.SkipCertVerify != false {
		t.Fatalf("expected hk skipCertVerify=false, got %+v", hk.TLS)
	}
	if hk.DialerProxy != "" {
		t.Fatalf("expected hk dialerProxy cleared, got %q", hk.DialerProxy)
	}
	if hk.InterfaceName != "eth0" || hk.IPVersion != "ipv4-prefer" {
		t.Fatalf("unexpected hk interface/ipVersion: %q / %q", hk.InterfaceName, hk.IPVersion)
	}
	if hk.RawConfig["udp"] != false || hk.RawConfig["tfo"] != true || hk.RawConfig["skip-cert-verify"] != false {
		t.Fatalf("clash raw config flags not synced: %+v", hk.RawConfig)
	}
	if _, exists := hk.RawConfig["dialer-proxy"]; exists {
		t.Fatalf("expected dialer-proxy deleted from clash raw config: %+v", hk.RawConfig)
	}
	if hk.RawConfig["interface-name"] != "eth0" || hk.RawConfig["ip-version"] != "ipv4-prefer" {
		t.Fatalf("clash raw config interface/ip-version mismatch: %+v", hk.RawConfig)
	}

	// US node must remain untouched by HK-scoped operator.
	if out[1].IR.UDP == nil || *out[1].IR.UDP != true {
		t.Fatalf("expected us udp untouched (true), got %v", out[1].IR.UDP)
	}
	if out[1].IR.InterfaceName != "" || out[1].IR.IPVersion != "" {
		t.Fatalf("expected us interface/ipVersion untouched, got %q / %q", out[1].IR.InterfaceName, out[1].IR.IPVersion)
	}

	// 2. Unscoped set-property sets dialerProxy and singbox-outbound raw fields.
	out2 := opSetProperty(out, map[string]any{
		"tfo":            true,
		"skipCertVerify": true,
		"dialerProxy":    "Relay-Group",
		"interfaceName":  "wg0",
		"ipVersion":      "ipv6",
		"match": map[string]any{
			"enabled":   true,
			"protocols": []string{"trojan"},
		},
	})
	us := out2[1].IR
	if us.DialerProxy != "Relay-Group" || us.InterfaceName != "wg0" || us.IPVersion != "ipv6" {
		t.Fatalf("unexpected us fields: dialer=%q iface=%q ipv=%q", us.DialerProxy, us.InterfaceName, us.IPVersion)
	}
	if us.RawConfig["detour"] != "Relay-Group" || us.RawConfig["bind_interface"] != "wg0" || us.RawConfig["domain_strategy"] != "ipv6_only" {
		t.Fatalf("singbox raw config not synced: %+v", us.RawConfig)
	}
	if us.RawConfig["tcp_fast_open"] != true {
		t.Fatalf("expected singbox tcp_fast_open=true, got %+v", us.RawConfig["tcp_fast_open"])
	}
	tlsMap, _ := us.RawConfig["tls"].(map[string]any)
	if tlsMap == nil || tlsMap["insecure"] != true {
		t.Fatalf("expected singbox tls.insecure=true, got %+v", us.RawConfig["tls"])
	}
}

func TestOpResolveDomainPreservesSNIAndHostAndHandlesUnresolved(t *testing.T) {
	emptySNI := ""
	explicitSNI := "cdn.custom.example"
	wsNoHost := &NodeIR{
		Name:     "HK-WS",
		Protocol: "vless",
		Server:   "ws.example.com",
		Port:     443,
		TLS:      &NodeIRTls{Enabled: true, Security: "tls", SNI: &emptySNI},
		Transport: &NodeIRTransport{
			Type: "ws",
			Path: "/ws",
		},
		RawFormat: "clash",
		RawConfig: map[string]any{
			"name":   "HK-WS",
			"type":   "vless",
			"server": "ws.example.com",
			"port":   443,
			"tls":    true,
		},
	}
	explicitTLS := &NodeIR{
		Name:      "JP-TLS",
		Protocol:  "trojan",
		Server:    "jp.example.com",
		Port:      443,
		TLS:       &NodeIRTls{Enabled: true, Security: "tls", SNI: &explicitSNI},
		RawFormat: "singbox-outbound",
		RawConfig: map[string]any{
			"type":        "trojan",
			"tag":         "JP-TLS",
			"server":      "jp.example.com",
			"server_port": 443,
			"tls": map[string]any{
				"enabled": true,
			},
		},
	}
	unresolved := &NodeIR{
		Name:     "SG-Dead",
		Protocol: "trojan",
		Server:   "dead.example.com",
		Port:     443,
	}

	records := NodeIRsToRecords([]*NodeIR{wsNoHost, explicitTLS, unresolved}, false, false)
	ctx := &OperatorContext{
		ResolveDomains: func(domains []string, provider string, ipType string) map[string]string {
			if provider != "cloudflare" || ipType != "IPv4" {
				t.Errorf("unexpected resolver args: provider=%q ipType=%q", provider, ipType)
			}
			return map[string]string{
				"ws.example.com": "198.51.100.10",
				"jp.example.com": "198.51.100.20",
			}
		},
	}

	// Keep unresolved
	kept := opResolveDomain(records, map[string]any{
		"provider":         "cloudflare",
		"ipType":           "IPv4",
		"removeUnresolved": false,
	}, ctx)
	if len(kept) != 3 {
		t.Fatalf("expected 3 records when removeUnresolved=false, got %d", len(kept))
	}
	if kept[0].IR.Server != "198.51.100.10" {
		t.Fatalf("expected ws server replaced with IP, got %q", kept[0].IR.Server)
	}
	if kept[0].IR.TLS == nil || kept[0].IR.TLS.SNI == nil || *kept[0].IR.TLS.SNI != "ws.example.com" {
		t.Fatalf("expected empty TLS SNI preserved as ws.example.com, got %+v", kept[0].IR.TLS)
	}
	if kept[0].IR.Transport == nil || kept[0].IR.Transport.Host != "ws.example.com" {
		t.Fatalf("expected empty WS Host preserved as ws.example.com, got %+v", kept[0].IR.Transport)
	}
	if kept[0].IR.RawConfig["server"] != "198.51.100.10" || kept[0].IR.RawConfig["servername"] != "ws.example.com" {
		t.Fatalf("expected clash raw server/servername updated, got %+v", kept[0].IR.RawConfig)
	}
	if kept[1].IR.Server != "198.51.100.20" {
		t.Fatalf("expected jp server replaced with IP, got %q", kept[1].IR.Server)
	}
	if kept[1].IR.TLS == nil || kept[1].IR.TLS.SNI == nil || *kept[1].IR.TLS.SNI != "cdn.custom.example" {
		t.Fatalf("expected explicit SNI untouched, got %+v", kept[1].IR.TLS)
	}
	if kept[1].IR.RawConfig["server"] != "198.51.100.20" {
		t.Fatalf("expected singbox raw server updated, got %+v", kept[1].IR.RawConfig)
	}
	tlsMap, _ := kept[1].IR.RawConfig["tls"].(map[string]any)
	if tlsMap["server_name"] != "jp.example.com" {
		t.Fatalf("expected singbox raw tls.server_name backfilled with original host, got %+v", tlsMap)
	}
	if kept[2].IR.Server != "dead.example.com" {
		t.Fatalf("expected unresolved node kept intact, got %q", kept[2].IR.Server)
	}

	// Remove unresolved
	pruned := opResolveDomain(records, map[string]any{
		"provider":         "cloudflare",
		"ipType":           "IPv4",
		"removeUnresolved": true,
	}, ctx)
	if len(pruned) != 2 {
		t.Fatalf("expected 2 records when removeUnresolved=true, got %d", len(pruned))
	}
}

func TestRunOperatorChainTraceIRFullDiff(t *testing.T) {
	irs := []*NodeIR{
		{Name: "HK Alpha", Protocol: "trojan", Server: "hk.example.com", Port: 443, UDP: BoolPtr(true)},
		{Name: "HK D", Protocol: "trojan", Server: "hk.example.com", Port: 443, UDP: BoolPtr(true)},
		{Name: "Expire Info", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "Dead JP", Protocol: "trojan", Server: "dead.example.com", Port: 443},
	}

	ops := []OperatorRule{
		{
			ID:      "op-filter",
			Type:    "filter",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"exclude": map[string]any{
					"enabled": true,
					"rules":   []any{map[string]any{"pattern": "Expire", "flags": "i"}},
				},
			},
		},
		{
			ID:      "op-dedup",
			Type:    "dedup",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"mode":            "serverPort",
				"includeProtocol": true,
			},
		},
		{
			ID:      "op-resolve",
			Type:    "resolve-domain",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"provider":         "auto",
				"ipType":           "IPv4",
				"removeUnresolved": true,
			},
		},
		{
			ID:      "op-prop",
			Type:    "set-property",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"udp":         "false",
				"dialerProxy": "Relay",
			},
		},
		{
			ID:      "op-rename",
			Type:    "rename",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"regex": map[string]any{
					"enabled": true,
					"rules":   []any{map[string]any{"pattern": "^HK Alpha$", "replacement": "HK-Prime", "flags": ""}},
				},
			},
		},
	}

	ctx := &OperatorContext{
		ResolveDomains: func(domains []string, provider string, ipType string) map[string]string {
			return map[string]string{"hk.example.com": "203.0.113.8"}
		},
	}

	trace := RunOperatorChainTraceIR(irs, ops, ctx)
	if trace.BeforeCount != 4 || trace.AfterCount != 1 {
		t.Fatalf("unexpected counts: before=%d after=%d", trace.BeforeCount, trace.AfterCount)
	}
	if trace.RemovedCount != 3 || trace.DedupedCount != 1 {
		t.Fatalf("unexpected removed/deduped: removed=%d deduped=%d", trace.RemovedCount, trace.DedupedCount)
	}
	if trace.RenamedCount != 1 || trace.ModifiedCount != 1 {
		t.Fatalf("unexpected renamed/modified: renamed=%d modified=%d", trace.RenamedCount, trace.ModifiedCount)
	}
	if len(trace.Steps) != 5 {
		t.Fatalf("expected 5 step summaries, got %d", len(trace.Steps))
	}
	if trace.Steps[0].RemovedCount != 1 || trace.Steps[1].RemovedCount != 1 || trace.Steps[2].RemovedCount != 1 {
		t.Fatalf("unexpected step funnel: %+v", trace.Steps)
	}

	if len(trace.Kept) != 1 {
		t.Fatalf("expected 1 kept item, got %d", len(trace.Kept))
	}
	kept := trace.Kept[0]
	if kept.OriginalName != "HK Alpha" || kept.FinalName != "HK-Prime" || !kept.Renamed {
		t.Fatalf("unexpected kept name diff: %+v", kept)
	}
	if kept.OriginalServer != "hk.example.com" || kept.FinalServer != "203.0.113.8" || !kept.PropertyChanged {
		t.Fatalf("unexpected kept server diff: %+v", kept)
	}
	wantProps := []string{"server", "udp", "dialerProxy"}
	if !reflect.DeepEqual(kept.ChangedProps, wantProps) {
		t.Fatalf("changedProps=%v, want %v", kept.ChangedProps, wantProps)
	}

	reasons := map[string]string{}
	for _, rm := range trace.Removed {
		reasons[rm.OriginalName] = rm.Reason
	}
	if reasons["Expire Info"] != "filtered" || reasons["HK D"] != "deduped" || reasons["Dead JP"] != "unresolved" {
		t.Fatalf("unexpected removal reasons: %+v", trace.Removed)
	}
}

func TestRenameFollowedBySetPropertyPreservesRenamedName(t *testing.T) {
	ir := ParseURLToNodeIR("vless://11111111-1111-1111-1111-111111111111@hk.example.com:443?security=tls#OriginalName", ParseNodeIROptions{})
	if ir == nil {
		t.Fatalf("expected non-nil parsed IR")
	}
	ops := []OperatorRule{
		{
			Type:    "rename",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"regex": map[string]any{
					"enabled": true,
					"rules": []any{
						map[string]any{"pattern": "^OriginalName$", "replacement": "RenamedHK"},
					},
				},
			},
		},
		{
			Type:    "set-property",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"udp": true,
			},
		},
	}
	out := RunOperatorChainIR([]*NodeIR{ir}, ops, &OperatorContext{})
	if len(out) != 1 {
		t.Fatalf("expected 1 output node, got %d", len(out))
	}
	if out[0].Name != "RenamedHK" {
		t.Fatalf("expected Name=RenamedHK after rename+set-property, got %q", out[0].Name)
	}
	if !strings.HasSuffix(out[0].SourceURL, "#RenamedHK") {
		t.Fatalf("expected SourceURL suffix #RenamedHK, got %q", out[0].SourceURL)
	}
}

func TestLargeFilterListAndUnsafeRegexGuards(t *testing.T) {
	// >2048 bytes of valid filter patterns must still match and filter nodes across chunks.
	var excludeLines []string
	for i := 0; i < 120; i++ {
		excludeLines = append(excludeLines, "VerySpecificExcludePrefix-"+string(rune('A'+(i%26)))+string(rune('0'+(i%10)))+"-Token-"+strings.Repeat("x", 18))
	}
	lastPattern := excludeLines[len(excludeLines)-1]
	keepIR := &NodeIR{Name: "HK-Keep-01", Protocol: "vless", Server: "hk.example.com", Port: 443}
	dropIR := &NodeIR{Name: lastPattern, Protocol: "vless", Server: "drop.example.com", Port: 443}
	rules := BuildRuleSet(excludeLines, false)
	if len(rules.NameRegexes) < 2 {
		t.Fatalf("expected multiple compiled chunks for >2048B patterns, got %d", len(rules.NameRegexes))
	}
	filtered := FilterNodesIR([]*NodeIR{keepIR, dropIR}, rules, false)
	if len(filtered) != 1 || filtered[0].Name != "HK-Keep-01" {
		t.Fatalf("expected >2048B filter list to exclude trailing pattern, got %+v", filtered)
	}

	// Unsafe nested quantifier regex must be skipped by sort comparator and set-property without poisoning cache.
	unsafePat := `(a+)+$`
	sorted := RunOperatorChainIR([]*NodeIR{keepIR}, []OperatorRule{
		{
			Type:    "sort",
			Enabled: BoolPtr(true),
			Params: map[string]any{
				"keys": []any{map[string]any{"key": "regex", "customOrder": []any{unsafePat}}},
			},
		},
	}, &OperatorContext{})
	if len(sorted) != 1 {
		t.Fatalf("expected sort with unsafe regex to preserve record cleanly")
	}
	records := NodeIRsToRecords([]*NodeIR{keepIR}, false, false)
	updated := opSetProperty(records, map[string]any{
		"udp": true,
		"match": map[string]any{
			"enabled": true,
			"pattern": unsafePat,
		},
	})
	if updated[0].IR.UDP != nil {
		t.Fatalf("expected unsafe match pattern not to match or modify node")
	}
}
