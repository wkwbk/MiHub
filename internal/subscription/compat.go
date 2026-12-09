package subscription

import (
	"fmt"
	"sort"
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
	norm := normalizeTargetFormat(targetFormat)
	if norm == "" {
		norm = "base64"
	}

	report := CompatibilityReport{
		Target:     norm,
		TotalNodes: len(lines),
	}
	if len(lines) == 0 {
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

	for _, raw := range lines {
		fbName, fbProto := extractNodeFallbackMeta(raw)
		irs := core.ParseURLsToNodeIRs([]string{raw}, core.BatchParseOptions{})
		if len(irs) == 0 || irs[0] == nil {
			addDrop(fbName, fbProto, "节点链接无法解析或缺少必填字段")
			continue
		}
		ir := irs[0]
		nodeName := strings.TrimSpace(ir.Name)
		if nodeName == "" {
			nodeName = fbName
		}
		proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if proto == "" {
			proto = fbProto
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
				dropReason = "Clash 导出器不支持该协议或传输参数"
			} else if !isMeta {
				if proto == "vless" || proto == "hysteria2" || proto == "tuic" || proto == "anytls" || proto == "wireguard" ||
					(ir.TLS != nil && strings.EqualFold(ir.TLS.Security, "reality")) {
					legacyMetaProtos[proto]++
				}
			}
		case "singbox":
			if proto == "wireguard" {
				hasWireguardSingbox = true
				if BuildSingboxEndpointFromIR(ir) == nil {
					supported = false
					dropReason = "sing-box endpoint 导出器不支持该 WireGuard 配置"
				}
			} else if BuildSingboxOutboundFromIR(ir, IsSingbox114OrLater(ua, params)) == nil {
				supported = false
				dropReason = fmt.Sprintf("sing-box 导出器不支持 %s 协议或传输方式", proto)
			}
		case "surge":
			if BuildSurgeProxyFromIR(ir, "builtin") == nil {
				supported = false
				dropReason = fmt.Sprintf("Surge 导出器不支持 %s 协议或传输方式", proto)
			}
		case "loon":
			if BuildLoonProxyLineFromIR(ir, "builtin") == "" {
				supported = false
				dropReason = fmt.Sprintf("Loon 导出器不支持 %s 协议或传输方式", proto)
			}
		case "quanx":
			if BuildQuanxProxyLineFromIR(ir, true, false) == "" {
				supported = false
				dropReason = fmt.Sprintf("Quantumult X 导出器不支持 %s 协议或传输方式", proto)
			}
		case "egern":
			if BuildEgernProxyFromIR(ir) == nil {
				supported = false
				dropReason = fmt.Sprintf("Egern 导出器不支持 %s 协议或传输方式", proto)
			}
		case "shadowrocket":
			if BuildShadowrocketProxyFromIR(ir, nodeName) == nil {
				supported = false
				dropReason = fmt.Sprintf("Shadowrocket 导出器不支持 %s 协议或传输方式", proto)
			}
		default:
			// base64 / nodes accept any parsed NodeIR URI.
			supported = true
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
		sort.Strings(protos)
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
		sort.Strings(protos)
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
