package netutil

import (
	"strings"
	"testing"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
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
		"table inet misub_porthop",
		"delete table inet misub_porthop",
		"type nat hook prerouting priority dstnat; policy accept;",
		"udp dport { 20000-25000, 30000-35000 } redirect to :8443",
		"udp dport { 40000-41000 } redirect to :9443",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
}
