package porthop

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

const (
	portHopTable  = "mihub_porthop"
	nftCmdTimeout = 3 * time.Second
)

// RenderNftPortHopScript builds an atomic nftables DNAT script redirecting Hysteria2
// UDP port-hopping ranges to each inbound's listening UDP port. Returns "" when empty.
func RenderNftPortHopScript(rules []protocol.PortHopRule) string {
	type cleaned struct {
		port   int
		ranges []string
	}
	byPort := make(map[int][]string)
	for _, r := range rules {
		if r.Port <= 0 || r.Port > 65535 || strings.TrimSpace(r.Ranges) == "" {
			continue
		}
		validated, err := protocol.ValidatePortHopping(r.Ranges)
		if err != nil || validated == "" {
			continue
		}
		for _, part := range strings.Split(validated, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				byPort[r.Port] = append(byPort[r.Port], p)
			}
		}
	}
	if len(byPort) == 0 {
		return ""
	}

	ports := make([]int, 0, len(byPort))
	for port := range byPort {
		ports = append(ports, port)
	}
	slices.Sort(ports)

	entries := make([]cleaned, 0, len(ports))
	for _, port := range ports {
		seen := make(map[string]bool)
		var uniq []string
		for _, r := range byPort[port] {
			if !seen[r] {
				seen[r] = true
				uniq = append(uniq, r)
			}
		}
		slices.Sort(uniq)
		if len(uniq) > 0 {
			entries = append(entries, cleaned{port: port, ranges: uniq})
		}
	}
	if len(entries) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("table inet %s\n", portHopTable))
	b.WriteString(fmt.Sprintf("delete table inet %s\n", portHopTable))
	b.WriteString(fmt.Sprintf("table inet %s {\n", portHopTable))
	b.WriteString("  chain prerouting {\n")
	b.WriteString("    type nat hook prerouting priority dstnat; policy accept;\n")
	for _, e := range entries {
		b.WriteString(fmt.Sprintf("    udp dport { %s } redirect to :%d\n", strings.Join(e.ranges, ", "), e.port))
	}
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}

// SyncPortHopping applies or removes nftables UDP redirect rules for Hysteria2 port hopping.
func SyncPortHopping(rules []protocol.PortHopRule, logs *sysmon.RingLog) {
	if runtime.GOOS != "linux" {
		if len(rules) > 0 && logs != nil {
			logs.AppendLine("[netutil] Hysteria2 port hopping requires Linux nftables; skipped on " + runtime.GOOS)
		}
		return
	}
	nftBin, err := exec.LookPath("nft")
	if err != nil {
		if len(rules) > 0 && logs != nil {
			logs.AppendLine("[netutil] nft binary not found; Hysteria2 port hopping skipped (install nftables to enable)")
		}
		return
	}

	script := RenderNftPortHopScript(rules)
	if script == "" {
		CleanupPortHopping()
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), nftCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, nftBin, "-f", "-")
	cmd.Stdin = bytes.NewBufferString(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if logs != nil {
			logs.AppendLine(fmt.Sprintf("[netutil] apply nft port hopping failed: %v (%s)", err, strings.TrimSpace(string(out))))
		}
		return
	}
	if logs != nil {
		logs.AppendLine(fmt.Sprintf("[netutil] applied nftables UDP port hopping for %d inbound(s)", len(rules)))
	}
}

// CleanupPortHopping removes the mihub_porthop nftables table on Linux.
func CleanupPortHopping() {
	if runtime.GOOS != "linux" {
		return
	}
	nftBin, err := exec.LookPath("nft")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), nftCmdTimeout)
	defer cancel()
	_ = exec.CommandContext(ctx, nftBin, "delete", "table", "inet", portHopTable).Run()
}
