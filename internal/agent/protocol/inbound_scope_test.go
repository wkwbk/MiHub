package protocol

import "testing"

func TestInboundScopeNormalized(t *testing.T) {
	def := DefaultInboundScope()
	if def.Enabled {
		t.Fatal("default InboundScope must be disabled")
	}
	if def.Mode != ScopeModeSelector || def.TagMatchMode != TagMatchModeAny || def.HostOverrideMode != HostOverrideModeBoth {
		t.Fatalf("unexpected default scope: %+v", def)
	}
	if !def.EffectiveIncludeClientless() {
		t.Fatal("expected EffectiveIncludeClientless true by default")
	}

	norm, err := (InboundScope{
		Enabled:          true,
		Mode:             "SELECTOR",
		WorkerIDs:        []string{" wk-1 ", "wk-1", ""},
		Regions:          []string{"JP", "jp", "US"},
		Protocols:        []string{"VLESS", "vless", "Trojan"},
		TagMatchMode:     "ALL",
		HostOverrideMode: "DIRECT_ONLY",
		NameTemplate:     "  {workerName}-{remark}  ",
	}).Normalized()
	if err != nil {
		t.Fatalf("Normalized failed: %v", err)
	}
	if norm.Mode != ScopeModeSelector || norm.TagMatchMode != TagMatchModeAll || norm.HostOverrideMode != HostOverrideModeDirectOnly {
		t.Fatalf("unexpected normalized enums: %+v", norm)
	}
	if len(norm.WorkerIDs) != 1 || norm.WorkerIDs[0] != "wk-1" {
		t.Fatalf("unexpected workerIds: %+v", norm.WorkerIDs)
	}
	if len(norm.Regions) != 2 || norm.Regions[0] != "JP" || norm.Regions[1] != "US" {
		t.Fatalf("unexpected regions: %+v", norm.Regions)
	}
	if len(norm.Protocols) != 2 || norm.Protocols[0] != "vless" || norm.Protocols[1] != "trojan" {
		t.Fatalf("unexpected protocols: %+v", norm.Protocols)
	}
	if norm.NameTemplate != "{workerName}-{remark}" {
		t.Fatalf("unexpected nameTemplate: %q", norm.NameTemplate)
	}

	if _, err := (InboundScope{Mode: "bogus"}).Normalized(); err == nil {
		t.Fatal("expected invalid mode error")
	}
	if _, err := (InboundScope{TagMatchMode: "bogus"}).Normalized(); err == nil {
		t.Fatal("expected invalid tagMatchMode error")
	}
	if _, err := (InboundScope{HostOverrideMode: "bogus"}).Normalized(); err == nil {
		t.Fatal("expected invalid hostOverrideMode error")
	}
}
