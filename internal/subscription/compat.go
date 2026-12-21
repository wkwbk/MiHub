package subscription

import (
	"fmt"
	"slices"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// DroppedNodeItem describes a single node that could not be exported for the target client.
type DroppedNodeItem struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Reason   string `json:"reason"`
}

// CompatibilityReport summarizes how well a set of nodes exports to a target client format.
type CompatibilityReport struct {
	Target         string            `json:"target"`
	TotalNodes     int               `json:"totalNodes"`
	SupportedNodes int               `json:"supportedNodes"`
	DroppedNodes   int               `json:"droppedNodes"`
	ProxyProviders []string          `json:"proxyProviders,omitempty"`
	Dropped        []DroppedNodeItem `json:"dropped,omitempty"`
	Warnings       []string          `json:"warnings,omitempty"`
}

func extractNodeFallbackMeta(raw string) (string, string) {
	proto := "unknown"
	if idx := strings.Index(raw, "://"); idx > 0 {
		proto = strings.ToLower(strings.TrimSpace(raw[:idx]))
	}
	name := proto
	if fragIdx := strings.LastIndexByte(raw, '#'); fragIdx >= 0 && fragIdx+1 < len(raw) {
		cand := strings.TrimSpace(raw[fragIdx+1:])
		if cand != "" {
			name = cand
		}
	}
	if len(name) > 80 {
		name = name[:80] + "..."
	}
	return name, proto
}

// EvaluateTargetCompatibility checks each node URI against the real built-in exporter for targetFormat.
func EvaluateTargetCompatibility(nodeLines []string, targetFormat, ua string, params map[string]string) CompatibilityReport {
	lines := ParseNodeURLLines(strings.Join(nodeLines, "\n"), true)
	irs := make([]*core.NodeIR, 0, len(lines))
	for _, raw := range lines {
		parsed := core.ParseURLsToNodeIRs([]string{raw}, core.BatchParseOptions{})
		if len(parsed) == 0 || parsed[0] == nil {
			fbName, fbProto := extractNodeFallbackMeta(raw)
			irs = append(irs, &core.NodeIR{
				Name:      fbName,
				Protocol:  fbProto,
				SourceURL: raw,
			})
			continue
		}
		irs = append(irs, parsed[0])
	}
	return EvaluateTargetCompatibilityIR(irs, nil, targetFormat, ua, params)
}

// EvaluateTargetCompatibilityIR checks each structured NodeIR and Clash proxy-provider against the real built-in exporter for targetFormat.
func EvaluateTargetCompatibilityIR(nodeIRs []*core.NodeIR, proxyProviders []ClashProxyProviderSpec, targetFormat, ua string, params map[string]string) CompatibilityReport {
	norm := normalizeTargetFormat(targetFormat)
	if norm == "" {
		norm = "base64"
	}

	report := CompatibilityReport{
		Target:     norm,
		TotalNodes: len(nodeIRs),
	}

	if len(proxyProviders) > 0 {
		providerNames := make([]string, 0, len(proxyProviders))
		for idx, p := range proxyProviders {
			if strings.TrimSpace(p.URL) == "" {
				continue
			}
			nm := strings.TrimSpace(p.Name)
			if nm == "" {
				nm = fmt.Sprintf("provider-%d", idx+1)
			}
			providerNames = append(providerNames, nm)
		}
		if len(providerNames) > 0 {
			if norm == "clash" {
				report.ProxyProviders = providerNames
			} else {
				report.Warnings = append(
					report.Warnings,
					fmt.Sprintf("已跳过 %d 个 Clash Proxy-Provider 直通订阅 (%s)：仅支持 Clash/Mihomo 内核", len(providerNames), strings.Join(providerNames, ", ")),
				)
			}
		}
	}

	if len(nodeIRs) == 0 {
		return report
	}

	isMeta := IsMetaCore(ua, params)
	sbVer := ParseSingboxClientVersion(ua, params)
	trueVal := true
	droppedByProto := make(map[string]int)
	legacyMetaProtos := make(map[string]int)
	hasWireguardSingbox := false

	addDrop := func(name, proto, reason string) {
		report.DroppedNodes++
		droppedByProto[proto]++
		if len(report.Dropped) < 50 {
			report.Dropped = append(report.Dropped, DroppedNodeItem{
				Name:     name,
				Protocol: proto,
				Reason:   reason,
			})
		}
	}

	for _, ir := range nodeIRs {
		if ir == nil {
			addDrop("unknown", "unknown", "节点数据为空")
			continue
		}
		if ir.RawFormat == "" && ir.Server == "" && ir.Port == 0 {
			addDrop(ir.Name, ir.Protocol, "节点链接无法解析或缺少必填字段")
			continue
		}
		nodeName := strings.TrimSpace(ir.Name)
		if nodeName == "" {
			nodeName = ir.Protocol
		}
		proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if proto == "" {
			proto = "unknown"
		}

		supported := true
		dropReason := ""

		switch norm {
		case "clash", "clash-proxies":
			m := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{
				StripMetadata:               true,
				StripEchFingerprintConflict: &trueVal,
				ValidateClientFingerprint:   &trueVal,
			})
			if m == nil {
				supported = false
				if strings.HasPrefix(ir.RawFormat, "singbox-") {
					dropReason = fmt.Sprintf("仅支持 Sing-Box 内核 (%s)", proto)
				} else {
					dropReason = "Clash 导出器不支持该协议或传输参数"
				}
			} else if !isMeta {
				if proto == "vless" || proto == "hysteria2" || proto == "tuic" || proto == "anytls" || proto == "wireguard" || proto == "masque" || proto == "openvpn" ||
					(ir.TLS != nil && strings.EqualFold(ir.TLS.Security, "reality")) {
					legacyMetaProtos[proto]++
				}
			}
		case "singbox":
			if proto == "wireguard" || ir.RawFormat == "singbox-endpoint" {
				hasWireguardSingbox = true
				if BuildSingboxEndpointFromIR(ir) == nil {
					supported = false
					dropReason = "sing-box endpoint 导出器不支持该配置"
				}
			} else if BuildSingboxOutboundFromIR(ir, IsSingbox114OrLater(ua, params)) == nil {
				supported = false
				if ir.RawFormat == "clash" {
					dropReason = fmt.Sprintf("仅支持 Clash/Mihomo 内核 (%s)", proto)
				} else {
					dropReason = fmt.Sprintf("sing-box 导出器不支持 %s 协议或传输方式", proto)
				}
			}
		case "surge":
			if ir.RawFormat != "" && strings.TrimSpace(ir.SourceURL) == "" {
				supported = false
				dropReason = fmt.Sprintf("Surge 不支持原生 %s 协议配置", proto)
			} else if BuildSurgeProxyFromIR(ir, "builtin") == nil {
				supported = false
				dropReason = fmt.Sprintf("Surge 导出器不支持 %s 协议或传输方式", proto)
			}
		case "loon":
			if ir.RawFormat != "" && strings.TrimSpace(ir.SourceURL) == "" {
				supported = false
				dropReason = fmt.Sprintf("Loon 不支持原生 %s 协议配置", proto)
			} else if BuildLoonProxyLineFromIR(ir, "builtin") == "" {
				supported = false
				dropReason = fmt.Sprintf("Loon 导出器不支持 %s 协议或传输方式", proto)
			}
		case "quanx":
			if ir.RawFormat != "" && strings.TrimSpace(ir.SourceURL) == "" {
				supported = false
				dropReason = fmt.Sprintf("Quantumult X 不支持原生 %s 协议配置", proto)
			} else if BuildQuanxProxyLineFromIR(ir, true, false) == "" {
				supported = false
				dropReason = fmt.Sprintf("Quantumult X 导出器不支持 %s 协议或传输方式", proto)
			}
		default:
			// base64 / nodes accept only nodes representable as a standard URI.
			if strings.TrimSpace(ir.SourceURL) == "" {
				supported = false
				if ir.RawFormat == "clash" {
					dropReason = fmt.Sprintf("无标准 URI，仅支持 Clash/Mihomo 内核 (%s)", proto)
				} else if strings.HasPrefix(ir.RawFormat, "singbox-") {
					dropReason = fmt.Sprintf("无标准 URI，仅支持 Sing-Box 内核 (%s)", proto)
				} else {
					dropReason = fmt.Sprintf("%s 协议无标准分享 URI", proto)
				}
			}
		}

		if supported {
			report.SupportedNodes++
		} else {
			addDrop(nodeName, proto, dropReason)
		}
	}

	if report.DroppedNodes > 0 {
		protos := make([]string, 0, len(droppedByProto))
		for p, cnt := range droppedByProto {
			protos = append(protos, fmt.Sprintf("%s×%d", p, cnt))
		}
		slices.Sort(protos)
		report.Warnings = append(
			report.Warnings,
			fmt.Sprintf("目标格式 %s 过滤了 %d 个不兼容节点 (%s)", norm, report.DroppedNodes, strings.Join(protos, ", ")),
		)
	}
	if len(legacyMetaProtos) > 0 {
		protos := make([]string, 0, len(legacyMetaProtos))
		for p, cnt := range legacyMetaProtos {
			protos = append(protos, fmt.Sprintf("%s×%d", p, cnt))
		}
		slices.Sort(protos)
		report.Warnings = append(
			report.Warnings,
			fmt.Sprintf("当前 UA 识别为非 Mihomo/Meta 内核，节点中的现代协议 (%s) 需配合 Clash.Meta / Mihomo 使用", strings.Join(protos, ", ")),
		)
	}
	if hasWireguardSingbox && sbVer != nil && (sbVer.Major < 1 || (sbVer.Major == 1 && sbVer.Minor < 11)) {
		report.Warnings = append(
			report.Warnings,
			fmt.Sprintf("检测到 WireGuard 节点：sing-box %d.%d 建议使用 1.11+ 以完整支持 endpoints 段", sbVer.Major, sbVer.Minor),
		)
	}
	return report
}

// NodeClientCompatItem describes single-node compatibility for one client/core badge.
type NodeClientCompatItem struct {
	ID           string            `json:"id"`
	Label        string            `json:"label"`
	Supported    bool              `json:"supported"`
	ReasonKey    string            `json:"reasonKey,omitempty"`
	ReasonParams map[string]string `json:"reasonParams,omitempty"`
}

func compatDisplayProtocol(ir *core.NodeIR) string {
	if ir == nil {
		return "UNKNOWN"
	}
	proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
	if proto == "wireguard" && len(ir.RawConfig) > 0 && ir.RawConfig["amnezia-wg-option"] != nil {
		return "AMNEZIA-WG"
	}
	if proto == "" {
		return "UNKNOWN"
	}
	return strings.ToUpper(proto)
}

func compatNormalizedTransport(ir *core.NodeIR) string {
	if ir == nil || ir.Transport == nil {
		return "tcp"
	}
	t := strings.ToLower(strings.TrimSpace(ir.Transport.Type))
	switch t {
	case "", "tcp", "raw", "none":
		return "tcp"
	case "ws", "websocket":
		return "ws"
	case "grpc":
		return "grpc"
	case "h2", "http", "http2":
		return "h2"
	case "httpupgrade":
		return "httpupgrade"
	case "xhttp", "splithttp":
		return "xhttp"
	case "xdrive":
		return "xdrive"
	case "kcp", "mkcp":
		return "kcp"
	case "quic":
		return "quic"
	default:
		return t
	}
}

func compatHasVlessEncryption(ir *core.NodeIR) bool {
	if ir == nil || ir.Auth == nil {
		return false
	}
	enc := strings.TrimSpace(ir.Auth.Encryption)
	return enc != "" && !strings.EqualFold(enc, "none")
}

func compatIsRealityTLS(ir *core.NodeIR) bool {
	if ir == nil || ir.TLS == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(ir.TLS.Security), "reality") ||
		(ir.TLS.Reality != nil && strings.TrimSpace(ir.TLS.Reality.PublicKey) != "")
}

func compatSupportedItem(id, label string) NodeClientCompatItem {
	return NodeClientCompatItem{ID: id, Label: label, Supported: true}
}

func compatUnsupportedItem(id, label, reasonKey string, reasonParams map[string]string) NodeClientCompatItem {
	return NodeClientCompatItem{
		ID:           id,
		Label:        label,
		Supported:    false,
		ReasonKey:    reasonKey,
		ReasonParams: reasonParams,
	}
}

func compatUnsupportedProtocol(id, label string, ir *core.NodeIR) NodeClientCompatItem {
	return compatUnsupportedItem(id, label, "clientCompat.reasons.unsupportedProtocol", map[string]string{
		"protocol": compatDisplayProtocol(ir),
	})
}

func compatUnsupportedTransport(id, label, transport string) NodeClientCompatItem {
	return compatUnsupportedItem(id, label, "clientCompat.reasons.unsupportedTransport", map[string]string{
		"transport": transport,
	})
}

// EvaluateNodeClientBadges evaluates single-node compatibility across the 7 mainstream clients
// using MiHub's real built-in exporters and structured NodeIR metadata.
func EvaluateNodeClientBadges(ir *core.NodeIR) []NodeClientCompatItem {
	if ir == nil {
		return nil
	}
	proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
	if proto == "" || proto == "unknown" {
		return nil
	}
	if ir.RawFormat == "" && ir.Server == "" && ir.Port == 0 {
		return nil
	}

	transport := compatNormalizedTransport(ir)
	hasRawOnly := ir.RawFormat != "" && strings.TrimSpace(ir.SourceURL) == ""
	trueVal := true

	// 1. Xray (Base64 URI consumer)
	var xrayItem NodeClientCompatItem
	if strings.TrimSpace(ir.SourceURL) == "" {
		xrayItem = compatUnsupportedProtocol("xray", "Xray", ir)
	} else {
		switch proto {
		case "vless", "vmess", "trojan", "socks5", "socks", "http", "https", "wireguard":
			xrayItem = compatSupportedItem("xray", "Xray")
		case "ss":
			plugin := strings.ToLower(ppString(ir.ProtocolParams, "plugin"))
			if strings.HasPrefix(plugin, "shadow-tls") || ppString(ir.ProtocolParams, "shadowTlsPassword") != "" {
				xrayItem = compatUnsupportedItem("xray", "Xray", "clientCompat.reasons.unsupportedPlugin", map[string]string{
					"plugin": "shadow-tls",
				})
			} else {
				xrayItem = compatSupportedItem("xray", "Xray")
			}
		default:
			xrayItem = compatUnsupportedProtocol("xray", "Xray", ir)
		}
	}

	// 2. Sing-box (real built-in exporter dry-run)
	var singboxItem NodeClientCompatItem
	singboxSupported := false
	if proto == "wireguard" || proto == "masque" || proto == "tailscale" || ir.RawFormat == "singbox-endpoint" {
		singboxSupported = BuildSingboxEndpointFromIR(ir) != nil
	} else {
		singboxSupported = BuildSingboxOutboundFromIR(ir, true) != nil
	}
	if singboxSupported {
		singboxItem = compatSupportedItem("singbox", "Sing-box")
	} else if proto == "vless" && compatHasVlessEncryption(ir) {
		singboxItem = compatUnsupportedItem("singbox", "Sing-box", "clientCompat.reasons.unsupportedVlessEncryption", nil)
	} else if (proto == "vless" || proto == "vmess" || proto == "trojan") && (transport == "xhttp" || transport == "xdrive" || transport == "kcp") {
		singboxItem = compatUnsupportedTransport("singbox", "Sing-box", transport)
	} else {
		singboxItem = compatUnsupportedProtocol("singbox", "Sing-box", ir)
	}

	// 3. Mihomo (real built-in Clash/Mihomo exporter dry-run)
	var mihomoItem NodeClientCompatItem
	clashProxy := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{
		StripMetadata:               true,
		StripEchFingerprintConflict: &trueVal,
		ValidateClientFingerprint:   &trueVal,
	})
	if clashProxy != nil {
		mihomoItem = compatSupportedItem("mihomo", "Mihomo")
	} else if (proto == "vless" || proto == "vmess" || proto == "trojan") && (transport == "kcp" || transport == "xdrive") {
		mihomoItem = compatUnsupportedTransport("mihomo", "Mihomo", transport)
	} else {
		mihomoItem = compatUnsupportedProtocol("mihomo", "Mihomo", ir)
	}

	// 4. Surge (real built-in Surge exporter dry-run)
	var surgeItem NodeClientCompatItem
	if hasRawOnly {
		surgeItem = compatUnsupportedProtocol("surge", "Surge", ir)
	} else if BuildSurgeProxyFromIR(ir, "builtin") != nil {
		surgeItem = compatSupportedItem("surge", "Surge")
	} else if proto == "trojan" && compatIsRealityTLS(ir) {
		surgeItem = compatUnsupportedItem("surge", "Surge", "clientCompat.reasons.unsupportedReality", nil)
	} else if (proto == "vless" || proto == "vmess" || proto == "trojan") && transport != "" && transport != "tcp" {
		surgeItem = compatUnsupportedTransport("surge", "Surge", transport)
	} else {
		surgeItem = compatUnsupportedProtocol("surge", "Surge", ir)
	}

	// 5. Loon (real built-in Loon exporter dry-run)
	var loonItem NodeClientCompatItem
	if hasRawOnly {
		loonItem = compatUnsupportedProtocol("loon", "Loon", ir)
	} else if BuildLoonProxyLineFromIR(ir, "builtin") != "" {
		loonItem = compatSupportedItem("loon", "Loon")
	} else if proto == "vless" && compatHasVlessEncryption(ir) {
		loonItem = compatUnsupportedItem("loon", "Loon", "clientCompat.reasons.unsupportedVlessEncryption", nil)
	} else if (proto == "vless" || proto == "vmess" || proto == "trojan") && transport != "" && transport != "tcp" {
		loonItem = compatUnsupportedTransport("loon", "Loon", transport)
	} else {
		loonItem = compatUnsupportedProtocol("loon", "Loon", ir)
	}

	// 6. QuanX (real built-in Quantumult X exporter dry-run)
	var quanxItem NodeClientCompatItem
	if hasRawOnly {
		quanxItem = compatUnsupportedProtocol("quanx", "QuanX", ir)
	} else if BuildQuanxProxyLineFromIR(ir, true, false) != "" {
		quanxItem = compatSupportedItem("quanx", "QuanX")
	} else if proto == "vless" && compatHasVlessEncryption(ir) {
		quanxItem = compatUnsupportedItem("quanx", "QuanX", "clientCompat.reasons.unsupportedVlessEncryption", nil)
	} else if proto == "trojan" && compatIsRealityTLS(ir) {
		quanxItem = compatUnsupportedItem("quanx", "QuanX", "clientCompat.reasons.unsupportedReality", nil)
	} else if proto == "ss" && ir.Auth != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(ir.Auth.Cipher)), "2022-") {
		quanxItem = compatUnsupportedItem("quanx", "QuanX", "clientCompat.reasons.unsupportedSS2022", nil)
	} else if (proto == "vless" || proto == "vmess" || proto == "trojan") && transport != "" && transport != "tcp" {
		quanxItem = compatUnsupportedTransport("quanx", "QuanX", transport)
	} else {
		quanxItem = compatUnsupportedProtocol("quanx", "QuanX", ir)
	}

	// 7. Shadowrocket (Base64 URI consumer)
	var srItem NodeClientCompatItem
	if strings.TrimSpace(ir.SourceURL) == "" {
		srItem = compatUnsupportedProtocol("shadowrocket", "Shadowrocket", ir)
	} else {
		switch proto {
		case "vless", "vmess", "trojan":
			if transport == "kcp" || transport == "xdrive" {
				srItem = compatUnsupportedTransport("shadowrocket", "Shadowrocket", transport)
			} else {
				srItem = compatSupportedItem("shadowrocket", "Shadowrocket")
			}
		case "ss", "ssr", "hysteria2", "tuic", "anytls", "http", "https", "socks5", "socks", "wireguard":
			srItem = compatSupportedItem("shadowrocket", "Shadowrocket")
		default:
			srItem = compatUnsupportedProtocol("shadowrocket", "Shadowrocket", ir)
		}
	}

	return []NodeClientCompatItem{
		xrayItem,
		singboxItem,
		mihomoItem,
		surgeItem,
		loonItem,
		quanxItem,
		srItem,
	}
}
