package subscription

import (
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

var (
	clashUnsupportedPrefixes = []string{"naive+https://", "naive+quic://", "naive+http://", "hysteria://"}
	clashSpaceRe             = regexp.MustCompile(`\s+`)
)

func cleanNodeIRControlChars(ir *core.NodeIR) {
	if ir == nil {
		return
	}
	ir.Name = CleanControlChars(ir.Name)
	ir.Server = CleanControlChars(ir.Server)
}

// IsClashUnsupportedURL reports whether the proxy URL scheme lacks Clash/Mihomo proxy support.
func IsClashUnsupportedURL(rawURL string) bool {
	low := strings.ToLower(strings.TrimSpace(rawURL))
	for _, prefix := range clashUnsupportedPrefixes {
		if strings.HasPrefix(low, prefix) {
			return true
		}
	}
	return false
}

func isNativeUDPProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "hysteria2", "tuic", "hysteria", "wireguard", "masque", "openvpn":
		return true
	}
	return false
}

func isTLSCapableForSkipCert(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "wireguard", "openvpn":
		return false
	}
	return true
}

func resolveGeneratorNodeIRs(nodeList string, opts BuiltinGeneratorOptions, filterClashUnsupported bool) []*core.NodeIR {
	if len(opts.NodeIRs) > 0 {
		addEmoji := opts.AddFlagEmoji == nil || *opts.AddFlagEmoji
		res := make([]*core.NodeIR, 0, len(opts.NodeIRs))
		for _, rawIR := range opts.NodeIRs {
			if rawIR == nil {
				continue
			}
			if filterClashUnsupported && rawIR.SourceURL != "" && IsClashUnsupportedURL(rawIR.SourceURL) {
				continue
			}
			if filterClashUnsupported && rawIR.RawFormat == "" {
				lp := strings.ToLower(strings.TrimSpace(rawIR.Protocol))
				if lp == "hysteria" || strings.HasPrefix(lp, "naive+") {
					continue
				}
			}
			ir := core.CloneNodeIR(rawIR)
			if !core.IsVirtualInfoNode(ir) && ir.Server != "" && core.IsLocalProxyEndpoint(ir) {
				continue
			}
			if opts.EnableTfo != nil && ir.RawFormat == "" && ir.TFO == nil {
				ir.TFO = core.BoolPtr(*opts.EnableTfo)
			}
			if opts.EnableUdp != nil && ir.RawFormat == "" && ir.UDP == nil {
				if isNativeUDPProtocol(ir.Protocol) {
					ir.UDP = core.BoolPtr(true)
				} else {
					ir.UDP = core.BoolPtr(*opts.EnableUdp)
				}
			}
			if boolVal(opts.SkipCertVerify) && isTLSCapableForSkipCert(ir.Protocol) && (ir.TLS == nil || ir.TLS.SkipCertVerify == nil) {
				if ir.TLS == nil {
					ir.TLS = &core.NodeIRTls{Enabled: false, Security: "none"}
				}
				ir.TLS.SkipCertVerify = core.BoolPtr(true)
			}
			if addEmoji && ir.Metadata != nil && ir.Metadata.Flag != "" && !strings.Contains(ir.Name, ir.Metadata.Flag) {
				ir = core.SetNodeIRName(ir, ir.Metadata.Flag+" "+ir.Name)
			}
			cleanNodeIRControlChars(ir)
			res = append(res, ir)
		}
		DeduplicateNamesCollisionFreeIR(res)
		return res
	}
	rawLines := ParseNodeURLLines(nodeList, true)
	urls := make([]string, 0, len(rawLines))
	for _, u := range rawLines {
		if filterClashUnsupported && IsClashUnsupportedURL(u) {
			continue
		}
		urls = append(urls, u)
	}
	irs := core.ParseURLsToNodeIRs(urls, core.BatchParseOptions{
		AddFlagEmoji:   opts.AddFlagEmoji,
		EnableUDP:      opts.EnableUdp,
		EnableTFO:      opts.EnableTfo,
		SkipCertVerify: boolVal(opts.SkipCertVerify),
	})
	for _, ir := range irs {
		cleanNodeIRControlChars(ir)
	}
	DeduplicateNamesCollisionFreeIR(irs)
	return irs
}

func parseClashNodeIRs(nodeList string, opts BuiltinGeneratorOptions) []*core.NodeIR {
	return resolveGeneratorNodeIRs(nodeList, opts, true)
}

func parseBuiltinNodeIRs(nodeList string, opts BuiltinGeneratorOptions) []*core.NodeIR {
	return resolveGeneratorNodeIRs(nodeList, opts, false)
}

func resolveIniProxyGroupLines(nodes []RegionGroupNode, opts BuiltinGeneratorOptions, icons map[string]string) (ResolveBuiltinPolicyGroupsResult, []string) {
	resolved := ResolveBuiltinPolicyGroups(nodes, opts)
	groups := resolved.ProxyGroups
	if resolved.IsRelay {
		groups = ApplyIniRelayGroupPair(groups, nodes)
	}
	lines := make([]string, 0, len(groups))
	for _, g := range groups {
		lines = append(lines, FormatIniProxyGroupLine(g, icons, false, false, g.Proxies))
	}
	return resolved, lines
}

func builtinManagedInterval(opts BuiltinGeneratorOptions) int {
	if opts.Interval > 0 {
		return opts.Interval
	}
	return 86400
}

func buildBuiltinVisualRules(target string, opts BuiltinGeneratorOptions, resolved ResolveBuiltinPolicyGroupsResult, preferMrsRules *bool) VisualRulesAndProvidersResult {
	visOpts := opts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	if preferMrsRules != nil {
		visOpts.PreferMrsRules = preferMrsRules
	}
	return BuildVisualRulesAndProviders(target, visOpts)
}
