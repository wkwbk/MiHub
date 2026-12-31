package porthop

import (
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestRenderNftPortHopScript(t *testing.T) {
	if got := RenderNftPortHopScript(nil); got != "" {
		t.Fatalf("expected empty script for empty rules, got %q", got)
	}

	script := RenderNftPortHopScript([]protocol.PortHopRule{
		{Port: 9443, Ranges: "40000-41000"},
		{Port: 8443, Ranges: "20000-25000, 30000-35000, 20000-25000"},
	})

	for _, want := range []string{
		"table inet mihub_porthop",
		"delete table inet mihub_porthop",
		"type nat hook prerouting priority dstnat; policy accept;",
		"fib daddr type local udp dport { 20000-25000, 30000-35000 } redirect to :8443",
		"fib daddr type local udp dport { 40000-41000 } redirect to :9443",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
}

func TestRenderNftPortHopScriptRejectsMalformedOrInjectedRanges(t *testing.T) {
	script := RenderNftPortHopScript([]protocol.PortHopRule{
		{Port: 8443, Ranges: "20000-25000\nflush ruleset"},
		{Port: 8443, Ranges: "30000-20000"},
		{Port: 70000, Ranges: "20000-25000"},
		{Port: 0, Ranges: "20000-25000"},
	})
	if script != "" {
		t.Fatalf("expected invalid/injected port hop rules to be rejected, got:\n%s", script)
	}
}
