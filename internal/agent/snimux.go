package agent

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

func supportsSniMux(proto, security string) bool {
	p := strings.ToLower(strings.TrimSpace(proto))
	sec := strings.ToLower(strings.TrimSpace(security))
	if sec != "tls" && sec != "reality" {
		return false
	}
	switch p {
	case "vless", "vmess", "trojan", "anytls":
		return true
	default:
		return false
	}
}

func extractInboundSNIs(ib protocol.InboundSpec) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(s string) {
		n := strings.ToLower(strings.TrimSpace(s))
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}

	switch strings.ToLower(strings.TrimSpace(ib.StreamSettings.Security)) {
	case "reality":
		if ib.StreamSettings.RealitySettings != nil {
			for _, name := range ib.StreamSettings.RealitySettings.ServerNames {
				add(name)
			}
		}
	case "tls":
		if ib.StreamSettings.TLSSettings != nil {
			add(ib.StreamSettings.TLSSettings.ServerName)
		}
	}
	sort.Strings(out)
	return out
}

// planWorkerSniMux groups enabled TCP TLS/REALITY inbounds with SniMux enabled by ListenPort.
// Matching inbounds are transparently re-bound to local loopback ports (41000+) in the returned
// effective slice, and matching SniMuxConfig listeners are returned for Worker's snimux.Manager.
func planWorkerSniMux(inbounds []protocol.InboundSpec) ([]protocol.InboundSpec, []protocol.SniMuxConfig) {
	effective := make([]protocol.InboundSpec, len(inbounds))
	copy(effective, inbounds)

	usedPorts := make(map[int]bool)
	byPort := make(map[int][]int)
	for i, ib := range effective {
		usedPorts[ib.Port] = true
		if !ib.Enabled || !ib.SniMux {
			continue
		}
		if !supportsSniMux(ib.Protocol, ib.StreamSettings.Security) {
			continue
		}
		byPort[ib.Port] = append(byPort[ib.Port], i)
	}
	if len(byPort) == 0 {
		return effective, nil
	}

	ports := make([]int, 0, len(byPort))
	for p := range byPort {
		ports = append(ports, p)
	}
	sort.Ints(ports)

	nextLoopbackPort := 41000
	allocPort := func() int {
		for usedPorts[nextLoopbackPort] {
			nextLoopbackPort++
		}
		p := nextLoopbackPort
		usedPorts[p] = true
		nextLoopbackPort++
		return p
	}

	var muxConfigs []protocol.SniMuxConfig
	for _, pubPort := range ports {
		idxs := byPort[pubPort]
		listenAddr := "0.0.0.0"
		if firstListen := strings.TrimSpace(effective[idxs[0]].Listen); firstListen != "" {
			listenAddr = firstListen
		}

		var routes []protocol.SniMuxRoute
		var fallbackAddr string
		for _, idx := range idxs {
			backendPort := allocPort()
			targetAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(backendPort))
			effective[idx].Listen = "127.0.0.1"
			effective[idx].Port = backendPort
			if fallbackAddr == "" {
				fallbackAddr = targetAddr
			}
			for _, sni := range extractInboundSNIs(effective[idx]) {
				routes = append(routes, protocol.SniMuxRoute{
					ServerName: sni,
					TargetAddr: targetAddr,
				})
			}
		}

		if len(routes) > 0 || fallbackAddr != "" {
			muxConfigs = append(muxConfigs, protocol.SniMuxConfig{
				ListenAddr:   listenAddr,
				ListenPort:   pubPort,
				Routes:       routes,
				FallbackAddr: fallbackAddr,
			})
		}
	}
	return effective, muxConfigs
}

func findSNIOverlap(a, b []string) string {
	set := make(map[string]bool, len(a))
	for _, s := range a {
		set[strings.ToLower(strings.TrimSpace(s))] = true
	}
	for _, s := range b {
		norm := strings.ToLower(strings.TrimSpace(s))
		if norm != "" && set[norm] {
			return norm
		}
	}
	return ""
}

func formatSniMuxConflict(otherName string, port int, reason string) string {
	return fmt.Sprintf("端口复用冲突（:%d 与入站「%s」）: %s", port, otherName, reason)
}
