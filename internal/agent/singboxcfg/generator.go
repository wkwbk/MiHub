package singboxcfg

import (
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	SelfSignedPrefix    = selfsigned.Prefix
	DefaultClashAPIAddr = "127.0.0.1:10086"
	singGeositeSRSBase  = "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set"
	singGeoipSRSBase    = "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set"
)

// IsSingboxProtocol reports whether an inbound protocol is handled by sing-box by default.
func IsSingboxProtocol(proto string) bool {
	return protocol.IsSingboxProtocol(proto)
}

// ValidatePortHopping normalizes comma-separated UDP port ranges such as "20000-30000,40000-45000".
func ValidatePortHopping(raw string) (string, error) {
	return protocol.ValidatePortHopping(raw)
}

// InboundActive reports whether an inbound itself is enabled, unexpired, and within quota.
func InboundActive(ib protocol.InboundSpec, nowMs int64) bool {
	return protocol.InboundActive(ib, nowMs)
}

// RenderSingboxConfig builds a sing-box server JSON from active Hysteria2 / TUIC inbounds.
// Returns "" (empty string) when no active sing-box inbounds exist so Worker can stop sing-box.
func RenderSingboxConfig(inbounds []protocol.InboundSpec) (string, error) {
	return RenderSingboxConfigWithRoutingAt(inbounds, nil, nil, time.Now().UnixMilli())
}

// RenderSingboxConfigWithRouting builds sing-box server JSON with full outbounds, routing rules, and Clash API stats.
func RenderSingboxConfigWithRouting(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, time.Now().UnixMilli())
}

// RenderSingboxConfigWithRoutingAt builds sing-box server JSON with outbounds/routing evaluated at nowMs.
func RenderSingboxConfigWithRoutingAt(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	nowMs int64,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, nowMs)
}

// RenderSingboxConfigFull builds sing-box server JSON with balancers and observatory settings.
func RenderSingboxConfigFull(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	balancers []protocol.BalancerSpec,
	observatory *protocol.ObservatoryConfig,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, balancers, observatory, time.Now().UnixMilli())
}

// IsSingboxInbound reports whether an inbound should be rendered by sing-box.
func IsSingboxInbound(ib protocol.InboundSpec) bool {
	core := strings.ToLower(strings.TrimSpace(ib.Core))
	if core != "" {
		return core == "sing-box" || core == "singbox"
	}
	return IsSingboxProtocol(ib.Protocol)
}

// RenderSingboxConfigFullAt builds sing-box server JSON with balancers/routing evaluated at nowMs.
func RenderSingboxConfigFullAt(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	balancers []protocol.BalancerSpec,
	observatory *protocol.ObservatoryConfig,
	nowMs int64,
) (string, error) {
	sbInbounds := make([]map[string]any, 0)
	sbEndpoints := make([]map[string]any, 0)
	sbInboundTags := make(map[string]bool)
	for _, ib := range inbounds {
		if !IsSingboxInbound(ib) {
			continue
		}
		if !InboundActive(ib, nowMs) {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
		clientless := xraycfg.IsClientlessProtocol(proto)
		active := xraycfg.ActiveClients(ib, nowMs)
		if !clientless && len(active) == 0 {
			continue
		}

		listen := strings.TrimSpace(ib.Listen)
		if listen == "" {
			listen = "0.0.0.0"
		}
		tag := strings.TrimSpace(ib.Tag)
		if tag == "" {
			tag = fmt.Sprintf("%s-%d", proto, ib.Port)
		}

		switch proto {
		case "hysteria2":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "hysteria2",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			}
			if hy2 := ib.Hysteria2Settings; hy2 != nil {
				if hy2.UpMbps > 0 {
					entry["up_mbps"] = hy2.UpMbps
				}
				if hy2.DownMbps > 0 {
					entry["down_mbps"] = hy2.DownMbps
				}
				if hy2.IgnoreClientBandwidth {
					entry["ignore_client_bandwidth"] = true
				}
				if strings.EqualFold(hy2.ObfsType, "salamander") && strings.TrimSpace(hy2.ObfsPassword) != "" {
					entry["obfs"] = map[string]any{
						"type":     "salamander",
						"password": hy2.ObfsPassword,
					}
				}
			}
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "tuic":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"uuid":     c.UUID,
					"password": c.Password,
				})
			}
			cc := "bbr"
			zeroRTT := false
			if t := ib.TuicSettings; t != nil {
				if v := strings.ToLower(strings.TrimSpace(t.CongestionControl)); v != "" {
					cc = v
				}
				zeroRTT = t.ZeroRttHandshake
			}
			sbInbounds = append(sbInbounds, map[string]any{
				"type":               "tuic",
				"tag":                tag,
				"listen":             listen,
				"listen_port":        ib.Port,
				"users":              users,
				"congestion_control": cc,
				"zero_rtt_handshake": zeroRTT,
				"tls":                tlsCfg,
			})
			sbInboundTags[tag] = true

		case "anytls":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			sbInbounds = append(sbInbounds, map[string]any{
				"type":        "anytls",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			})
			sbInboundTags[tag] = true

		case "vless":
			netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
			secType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Security))
			allowFlow := (netType == "" || netType == "tcp") && (secType == "tls" || secType == "reality")
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				u := map[string]any{
					"name": c.Email,
					"uuid": c.UUID,
				}
				if allowFlow && strings.TrimSpace(c.Flow) != "" {
					u["flow"] = strings.TrimSpace(c.Flow)
				}
				users = append(users, u)
			}
			entry := map[string]any{
				"type":        "vless",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "vmess":
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":    c.Email,
					"uuid":    c.UUID,
					"alterId": 0,
				})
			}
			entry := map[string]any{
				"type":        "vmess",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "trojan":
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "trojan",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "shadowsocks":
			method := strings.TrimSpace(ib.Method)
			if method == "" {
				method = "2022-blake3-aes-128-gcm"
			}
			entry := map[string]any{
				"type":        "shadowsocks",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"method":      method,
			}
			if ssNet := strings.ToLower(strings.TrimSpace(ib.SSNetwork)); ssNet == "tcp" || ssNet == "udp" {
				entry["network"] = ssNet
			}
			if strings.TrimSpace(ib.Password) != "" {
				entry["password"] = strings.TrimSpace(ib.Password)
			}
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry["users"] = users
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "mixed":
			entry := map[string]any{
				"type":        "mixed",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if ib.MixedSettings != nil && ib.MixedSettings.Auth == "password" && len(ib.MixedSettings.Accounts) > 0 {
				users := make([]map[string]any, 0, len(ib.MixedSettings.Accounts))
				for _, acc := range ib.MixedSettings.Accounts {
					if strings.TrimSpace(acc.User) == "" {
						continue
					}
					users = append(users, map[string]any{
						"username": acc.User,
						"password": acc.Pass,
					})
				}
				if len(users) > 0 {
					entry["users"] = users
				}
			}
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "http":
			entry := map[string]any{
				"type":        "http",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if ib.HTTPSettings != nil && len(ib.HTTPSettings.Accounts) > 0 {
				users := make([]map[string]any, 0, len(ib.HTTPSettings.Accounts))
				for _, acc := range ib.HTTPSettings.Accounts {
					if strings.TrimSpace(acc.User) == "" {
						continue
					}
					users = append(users, map[string]any{
						"username": acc.User,
						"password": acc.Pass,
					})
				}
				if len(users) > 0 {
					entry["users"] = users
				}
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "naive":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"username": c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "naive",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			}
			if netMode := protocol.MapStr(ib.ProtocolSettings, "network"); netMode == "tcp" || netMode == "udp" {
				entry["network"] = netMode
			}
			if cc := protocol.MapStr(ib.ProtocolSettings, "quicCongestionControl"); cc != "" {
				entry["quic_congestion_control"] = cc
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "shadowtls":
			ver := protocol.MapInt(ib.ProtocolSettings, "version")
			if ver < 1 || ver > 3 {
				ver = 3
			}
			hsServer := protocol.MapStr(ib.ProtocolSettings, "handshakeServer")
			if hsServer == "" {
				hsServer = "www.microsoft.com"
			}
			hsPort := protocol.MapInt(ib.ProtocolSettings, "handshakePort")
			if hsPort <= 0 {
				hsPort = 443
			}
			entry := map[string]any{
				"type":        "shadowtls",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"version":     ver,
				"handshake": map[string]any{
					"server":      hsServer,
					"server_port": hsPort,
				},
			}
			if ver == 3 {
				users := make([]map[string]any, 0, len(active))
				for _, c := range active {
					users = append(users, map[string]any{
						"name":     c.Email,
						"password": c.Password,
					})
				}
				entry["users"] = users
				if mapBool(ib.ProtocolSettings, "strictMode", true) {
					entry["strict_mode"] = true
				}
			} else if len(active) > 0 {
				entry["password"] = active[0].Password
			}
			if ver >= 2 {
				if wsni := protocol.MapStr(ib.ProtocolSettings, "wildcardSni"); wsni != "" && wsni != "off" {
					entry["wildcard_sni"] = wsni
				}
			}
			if detour := protocol.MapStr(ib.ProtocolSettings, "detour"); detour != "" {
				entry["detour"] = detour
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "snell":
			ver := protocol.MapInt(ib.ProtocolSettings, "version")
			if ver != 5 && ver != 6 {
				ver = 5
			}
			psk := protocol.MapStr(ib.ProtocolSettings, "psk")
			if psk == "" && len(active) > 0 {
				psk = active[0].Password
			}
			entry := map[string]any{
				"type":        "snell",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"version":     ver,
				"psk":         psk,
			}
			if len(active) > 0 {
				users := make([]map[string]any, 0, len(active))
				for _, c := range active {
					users = append(users, map[string]any{
						"name":    c.Email,
						"userkey": c.Password,
					})
				}
				entry["users"] = users
			}
			if ver == 5 {
				if obfs := protocol.MapStr(ib.ProtocolSettings, "obfsMode"); obfs != "" && obfs != "none" {
					entry["obfs_mode"] = obfs
				}
			} else {
				if mode := protocol.MapStr(ib.ProtocolSettings, "v6Mode"); mode != "" && mode != "default" {
					entry["mode"] = mode
				}
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "direct":
			entry := map[string]any{
				"type":        "direct",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if netMode := protocol.MapStr(ib.ProtocolSettings, "network"); netMode == "tcp" || netMode == "udp" {
				entry["network"] = netMode
			}
			if addr := protocol.MapStr(ib.ProtocolSettings, "overrideAddress"); addr != "" {
				entry["override_address"] = addr
			}
			if port := protocol.MapInt(ib.ProtocolSettings, "overridePort"); port > 0 {
				entry["override_port"] = port
			}
			protocol.DeepMergeMap(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "wireguard":
			wg := ib.WireguardSettings
			if wg == nil || strings.TrimSpace(wg.SecretKey) == "" {
				continue
			}
			subnetIP := strings.TrimSpace(wg.SubnetIP)
			if subnetIP == "" {
				subnetIP = "10.0.0.0"
			}
			serverIP := subnetIP
			if parsed := net.ParseIP(subnetIP).To4(); parsed != nil && parsed[3] == 0 {
				parsed[3] = 1
				serverIP = parsed.String()
			}
			cidr := wg.SubnetCIDR
			if cidr <= 0 {
				cidr = 24
			}
			peers := make([]map[string]any, 0, len(wg.Peers))
			for _, p := range wg.Peers {
				if strings.TrimSpace(p.PublicKey) == "" {
					continue
				}
				peerObj := map[string]any{
					"public_key":  strings.TrimSpace(p.PublicKey),
					"allowed_ips": p.AllowedIPs,
				}
				if strings.TrimSpace(p.PreSharedKey) != "" {
					peerObj["pre_shared_key"] = strings.TrimSpace(p.PreSharedKey)
				}
				if p.KeepAlive > 0 {
					peerObj["persistent_keepalive_interval"] = p.KeepAlive
				}
				peers = append(peers, peerObj)
			}
			ep := map[string]any{
				"type":        "wireguard",
				"tag":         tag,
				"address":     []string{fmt.Sprintf("%s/%d", serverIP, cidr)},
				"private_key": strings.TrimSpace(wg.SecretKey),
				"listen_port": ib.Port,
				"peers":       peers,
			}
			if wg.MTU > 0 {
				ep["mtu"] = wg.MTU
			}
			protocol.DeepMergeMap(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true

		case "tailscale":
			stateDir := protocol.MapStr(ib.ProtocolSettings, "stateDirectory")
			if stateDir == "" {
				stateDir = "./tailscale/" + sanitizeDomain(tag)
			}
			hostname := protocol.MapStr(ib.ProtocolSettings, "hostname")
			if hostname == "" {
				hostname = tag
			}
			ep := map[string]any{
				"type":            "tailscale",
				"tag":             tag,
				"state_directory": stateDir,
				"hostname":        hostname,
			}
			if ak := protocol.MapStr(ib.ProtocolSettings, "authKey"); ak != "" {
				ep["auth_key"] = ak
			}
			if cu := protocol.MapStr(ib.ProtocolSettings, "controlUrl"); cu != "" {
				ep["control_url"] = cu
			}
			if ib.Port > 0 {
				ep["listen_port"] = ib.Port
			}
			if mapBool(ib.ProtocolSettings, "advertiseExitNode", true) {
				ep["advertise_exit_node"] = true
			}
			if routes := splitCSVMapString(ib.ProtocolSettings, "advertiseRoutes"); len(routes) > 0 {
				ep["advertise_routes"] = routes
			}
			if mapBool(ib.ProtocolSettings, "acceptRoutes", false) {
				ep["accept_routes"] = true
			}
			if mapBool(ib.ProtocolSettings, "ephemeral", false) {
				ep["ephemeral"] = true
			}
			protocol.DeepMergeMap(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true

		case "masque":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"username": c.Email,
					"password": c.Password,
				})
			}
			addrs := splitCSVMapString(ib.ProtocolSettings, "address")
			if len(addrs) == 0 {
				addrs = []string{"10.0.0.1/24"}
			}
			ep := map[string]any{
				"type":        "masque",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"address":     addrs,
				"tls":         tlsCfg,
			}
			if p := protocol.MapStr(ib.ProtocolSettings, "path"); p != "" {
				ep["path"] = p
			}
			if vers := parseCSVInts(protocol.MapStr(ib.ProtocolSettings, "versions")); len(vers) > 0 {
				ep["version"] = vers
			}
			if routes := splitCSVMapString(ib.ProtocolSettings, "advertiseRoutes"); len(routes) > 0 {
				ep["advertise_routes"] = routes
			}
			protocol.DeepMergeMap(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true
		}
	}

	if len(sbInbounds) == 0 && len(sbEndpoints) == 0 {
		return "", nil
	}

	sbOutbounds := make([]map[string]any, 0, len(outbounds)+1)
	validTargets := make(map[string]bool)
	blockedTags := map[string]bool{"blocked": true}
	hasDirect := false
	needsLocalDNS := false
	defaultTarget := ""
	defaultIsBlocked := false

	for _, ob := range outbounds {
		rendered, isEndpoint, isBlocked := translateSingboxOutbound(ob, &needsLocalDNS)
		if isBlocked {
			if ob.Tag != "" {
				blockedTags[ob.Tag] = true
				if ob.IsDefault {
					defaultIsBlocked = true
				}
			}
			continue
		}
		if rendered == nil {
			continue
		}
		tag, _ := rendered["tag"].(string)
		if tag == "direct" {
			hasDirect = true
		}
		validTargets[tag] = true
		if isEndpoint {
			sbEndpoints = append(sbEndpoints, rendered)
		} else {
			sbOutbounds = append(sbOutbounds, rendered)
		}
		if ob.IsDefault {
			defaultTarget = tag
			defaultIsBlocked = false
		}
	}

	if !hasDirect {
		sbOutbounds = append([]map[string]any{{
			"type": "direct",
			"tag":  "direct",
		}}, sbOutbounds...)
		validTargets["direct"] = true
	}

	probeURL := "https://www.gstatic.com/generate_204"
	probeInterval := "1m"
	if observatory != nil {
		if strings.TrimSpace(observatory.ProbeURL) != "" {
			probeURL = strings.TrimSpace(observatory.ProbeURL)
		}
		if strings.TrimSpace(observatory.ProbeInterval) != "" {
			probeInterval = strings.TrimSpace(observatory.ProbeInterval)
		}
	}
	for _, b := range balancers {
		if !b.Enabled || strings.TrimSpace(b.Tag) == "" || len(b.Selector) == 0 || validTargets[b.Tag] {
			continue
		}
		var memberTags []string
		for _, tag := range xraycfg.MatchSelectorOutboundTags(b.Selector, outbounds) {
			if validTargets[tag] {
				memberTags = append(memberTags, tag)
			}
		}
		if len(memberTags) == 0 {
			continue
		}
		strategy := strings.TrimSpace(b.Strategy)
		if strategy == "leastPing" || strategy == "leastLoad" {
			sbOutbounds = append(sbOutbounds, map[string]any{
				"type":      "urltest",
				"tag":       b.Tag,
				"outbounds": memberTags,
				"url":       probeURL,
				"interval":  probeInterval,
			})
		} else {
			sbOutbounds = append(sbOutbounds, map[string]any{
				"type":      "selector",
				"tag":       b.Tag,
				"outbounds": memberTags,
				"default":   memberTags[0],
			})
		}
		validTargets[b.Tag] = true
	}

	finalTag := "direct"
	if defaultTarget != "" && validTargets[defaultTarget] {
		finalTag = defaultTarget
	}

	downloadDetour := ""
	if validTargets["direct"] {
		downloadDetour = "direct"
	}
	rsCollector := newSingboxRuleSetCollector(downloadDetour)

	routeRules := []map[string]any{
		{"action": "sniff"},
	}
	if len(rules) == 0 {
		routeRules = append(routeRules, map[string]any{
			"ip_is_private": true,
			"action":        "reject",
		})
	} else {
		for _, r := range rules {
			if !r.Enabled {
				continue
			}
			if sbRule, ok := translateSingboxRule(r, sbInboundTags, validTargets, blockedTags, rsCollector); ok {
				routeRules = append(routeRules, sbRule)
			}
		}
	}
	if defaultIsBlocked {
		routeRules = append(routeRules, map[string]any{
			"action": "reject",
		})
	}

	routeDoc := map[string]any{
		"rules": routeRules,
		"final": finalTag,
	}
	if ruleSets := rsCollector.list(); len(ruleSets) > 0 {
		routeDoc["rule_set"] = ruleSets
	}

	doc := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": DefaultClashAPIAddr,
			},
		},
		"inbounds":  sbInbounds,
		"outbounds": sbOutbounds,
		"route":     routeDoc,
	}
	if needsLocalDNS {
		doc["dns"] = map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "local-dns"},
			},
		}
	}
	if len(sbEndpoints) > 0 {
		doc["endpoints"] = sbEndpoints
	}

	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

func mapBool(m map[string]any, key string, fallback bool) bool {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return fallback
}

func splitCSVMapString(m map[string]any, key string) []string {
	raw := protocol.MapStr(m, key)
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseCSVInts(raw string) []int {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []int
	for _, part := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}
