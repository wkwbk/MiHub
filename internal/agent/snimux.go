package agent

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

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
	slices.Sort(out)
	return out
}

const sniMuxLoopbackBasePort = 20000

func enableInboundProxyProtocol(ib *protocol.InboundSpec) {
	if ib == nil {
		return
	}
	coreID := cores.EffectiveCore(*ib)
	netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))

	switch coreID {
	case cores.CoreXray:
		alreadyEnabled := (ib.StreamSettings.TCPSettings != nil && ib.StreamSettings.TCPSettings.AcceptProxyProtocol) ||
			(ib.StreamSettings.WSSettings != nil && ib.StreamSettings.WSSettings.AcceptProxyProtocol) ||
			(ib.StreamSettings.HTTPUpgradeSettings != nil && ib.StreamSettings.HTTPUpgradeSettings.AcceptProxyProtocol) ||
			(ib.StreamSettings.Sockopt != nil && ib.StreamSettings.Sockopt.Enabled && ib.StreamSettings.Sockopt.AcceptProxyProtocol)
		if alreadyEnabled {
			return
		}
		if netType == "" || netType == "tcp" {
			tcpCfg := &protocol.TCPSettings{}
			if ib.StreamSettings.TCPSettings != nil {
				cp := *ib.StreamSettings.TCPSettings
				tcpCfg = &cp
			}
			tcpCfg.AcceptProxyProtocol = true
			ib.StreamSettings.TCPSettings = tcpCfg
			return
		}
		sockCfg := &protocol.SockoptSettings{}
		if ib.StreamSettings.Sockopt != nil {
			cp := *ib.StreamSettings.Sockopt
			sockCfg = &cp
		}
		sockCfg.Enabled = true
		sockCfg.AcceptProxyProtocol = true
		ib.StreamSettings.Sockopt = sockCfg

	case cores.CoreSingbox:
		sockCfg := &protocol.SockoptSettings{}
		if ib.StreamSettings.Sockopt != nil {
			cp := *ib.StreamSettings.Sockopt
			sockCfg = &cp
		}
		sockCfg.Enabled = true
		sockCfg.AcceptProxyProtocol = true
		ib.StreamSettings.Sockopt = sockCfg
	}
}

// planWorkerSniMux groups enabled TCP TLS/REALITY inbounds with SniMux enabled by ListenPort.
// Matching inbounds are transparently re-bound to non-ephemeral loopback ports (20000+) with
// PROXY Protocol enabled in the returned effective slice, and matching SniMuxConfig listeners
// are returned for Worker's snimux.Manager.
func planWorkerSniMux(inbounds []protocol.InboundSpec) ([]protocol.InboundSpec, []protocol.SniMuxConfig) {
	effective := make([]protocol.InboundSpec, len(inbounds))
	copy(effective, inbounds)

	usedPorts := make(map[int]bool)
	for p := range cores.ReservedPorts() {
		usedPorts[p] = true
	}
	byPort := make(map[int][]int)
	for i, ib := range effective {
		usedPorts[ib.Port] = true
		if !ib.Enabled || !ib.SniMux {
			continue
		}
		if !cores.SupportsSniMux(ib.Core, ib.Protocol, ib.StreamSettings.Security) {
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
	slices.Sort(ports)

	nextLoopbackPort := sniMuxLoopbackBasePort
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
			enableInboundProxyProtocol(&effective[idx])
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
				ListenAddr:    listenAddr,
				ListenPort:    pubPort,
				Routes:        routes,
				FallbackAddr:  fallbackAddr,
				ProxyProtocol: true,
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
