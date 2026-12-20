package subscription

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

var (
	clashUnsupportedPrefixes = []string{"naive+https://", "naive+quic://", "naive+http://", "hysteria://"}
	legacyClashClientRe      = regexp.MustCompile(`(?i)clashforwindows|clash[-.]for[-.]windows|\bcfw\b|clashx(?:$|[/. (])`)
	clashSpaceRe             = regexp.MustCompile(`\s+`)
)

func isLegacyClashClientUA(ua string) bool {
	if !legacyClashClientRe.MatchString(ua) {
		return false
	}
	// Negative lookahead equivalent for `clashx(?!\.meta)`
	if strings.Contains(strings.ToLower(ua), "clashx.meta") {
		return false
	}
	return true
}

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

func sanitizeClashDialerProxyRefs(proxies []*OrderedMap, proxyGroups []*OrderedMap) {
	validNames := map[string]bool{
		"DIRECT":      true,
		"REJECT":      true,
		"REJECT-DROP": true,
		"PASS":        true,
		"COMPATIBLE":  true,
	}
	for _, p := range proxies {
		if p == nil {
			continue
		}
		if nm, ok := p.Get("name"); ok {
			if s := strings.TrimSpace(fmt.Sprintf("%v", nm)); s != "" {
				validNames[s] = true
			}
		}
	}
	for _, g := range proxyGroups {
		if g == nil {
			continue
		}
		if nm, ok := g.Get("name"); ok {
			if s := strings.TrimSpace(fmt.Sprintf("%v", nm)); s != "" {
				validNames[s] = true
			}
		}
	}
	for _, p := range proxies {
		if p == nil {
			continue
		}
		dpAny, has := p.Get("dialer-proxy")
		if !has || dpAny == nil {
			continue
		}
		dp := strings.TrimSpace(fmt.Sprintf("%v", dpAny))
		selfName := ""
		if nm, ok := p.Get("name"); ok {
			selfName = strings.TrimSpace(fmt.Sprintf("%v", nm))
		}
		if dp == "" || dp == selfName || !validNames[dp] {
			p.Delete("dialer-proxy")
		}
	}
}

func sanitizeSingboxDetourRefs(outbounds, endpoints, groupOutbounds []*OrderedMap) {
	validTags := map[string]bool{
		"direct": true,
		"block":  true,
		"DIRECT": true,
		"REJECT": true,
	}
	for _, list := range [][]*OrderedMap{outbounds, endpoints, groupOutbounds} {
		for _, item := range list {
			if item == nil {
				continue
			}
			if tv, ok := item.Get("tag"); ok {
				if s := strings.TrimSpace(fmt.Sprintf("%v", tv)); s != "" {
					validTags[s] = true
				}
			}
		}
	}
	for _, list := range [][]*OrderedMap{outbounds, endpoints} {
		for _, item := range list {
			if item == nil {
				continue
			}
			dAny, has := item.Get("detour")
			if !has || dAny == nil {
				continue
			}
			d := strings.TrimSpace(fmt.Sprintf("%v", dAny))
			selfTag := ""
			if tv, ok := item.Get("tag"); ok {
				selfTag = strings.TrimSpace(fmt.Sprintf("%v", tv))
			}
			if d == "" || d == selfTag || !validTags[d] {
				item.Delete("detour")
			}
		}
	}
}

func isSingboxEndpointType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "wireguard", "masque", "tailscale":
		return true
	}
	return false
}

func parseClashNodeIRs(nodeList string, opts BuiltinGeneratorOptions) []*core.NodeIR {
	return resolveGeneratorNodeIRs(nodeList, opts, true)
}

func parseBuiltinNodeIRs(nodeList string, opts BuiltinGeneratorOptions) []*core.NodeIR {
	return resolveGeneratorNodeIRs(nodeList, opts, false)
}

func filterUnusedDNSProxyGroup(groups []RegionPolicyGroup, opts BuiltinGeneratorOptions) []RegionPolicyGroup {
	if strings.TrimSpace(opts.CustomDnsOverride) == "" || strings.Contains(opts.CustomDnsOverride, DNSProxyGroup) {
		return groups
	}
	filtered := make([]RegionPolicyGroup, 0, len(groups))
	for _, g := range groups {
		if g.Name != DNSProxyGroup {
			filtered = append(filtered, g)
		}
	}
	return filtered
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

func toRegionGroupNodesFromIRs(irs []*core.NodeIR) []RegionGroupNode {
	out := make([]RegionGroupNode, 0, len(irs))
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		out = append(out, RegionGroupNode{
			Name:     ir.Name,
			Tag:      ir.Name,
			Metadata: ir.Metadata,
		})
	}
	return out
}

func normalizeClashProxyGroupsToOrdered(groups []RegionPolicyGroup) []*OrderedMap {
	out := make([]*OrderedMap, 0, len(groups))
	for _, g := range groups {
		om := NewOrderedMap(
			OrderedKV{"name", g.Name},
			OrderedKV{"type", g.Type},
		)
		if len(g.Proxies) > 0 || len(g.Use) == 0 {
			om.Set("proxies", g.Proxies)
		}
		if len(g.Use) > 0 {
			om.Set("use", g.Use)
		}
		if g.Hidden != nil {
			om.Set("hidden", *g.Hidden)
		}
		if g.Options != nil {
			if u, ok := g.Options["url"]; ok && u != nil {
				om.Set("url", u)
			}
			if iv, ok := g.Options["interval"]; ok && iv != nil {
				om.Set("interval", iv)
			}
			if tol, ok := g.Options["tolerance"]; ok && tol != nil {
				om.Set("tolerance", tol)
			}
			if lz, ok := g.Options["lazy"]; ok && lz != nil {
				om.Set("lazy", lz)
			}
		}
		if g.Type == "url-test" || g.Type == "fallback" {
			if _, ok := om.Get("url"); !ok {
				om.Set("url", DefaultTestUrl)
			}
			if _, ok := om.Get("interval"); !ok {
				om.Set("interval", 300)
			}
			if _, ok := om.Get("lazy"); !ok {
				om.Set("lazy", true)
			}
			if g.Type == "url-test" {
				if _, ok := om.Get("tolerance"); !ok {
					om.Set("tolerance", 50)
				}
			}
		}
		out = append(out, om)
	}
	return out
}

// GenerateBuiltinClashConfig generates complete Clash / Mihomo YAML configuration.
func GenerateBuiltinClashConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	ua := opts.UserAgent
	enableMihomoSyntax := (opts.IsMeta != nil && *opts.IsMeta) || IsMetaCore(ua, opts.SearchParams)
	isHiddifyClient := opts.HiddifyCompatible || IsHiddifyAgent(ua)
	isStashClient := strings.Contains(strings.ToLower(ua), "stash")
	isLegacyClient := isLegacyClashClientUA(ua)
	preferMrsRules := !isStashClient && !isLegacyClient
	if opts.PreferMrsRules != nil {
		preferMrsRules = *opts.PreferMrsRules
	}

	proxyProvidersMap, providerNames := BuildClashProxyProvidersMap(opts.ProxyProviders, opts.Interval)

	nodeIRs := parseClashNodeIRs(nodeList, opts)
	if len(nodeIRs) == 0 && len(providerNames) == 0 {
		return "# No valid proxies found\nproxies: []\n"
	}

	rawProxies := sanitizeClashProxiesForOrderedOutput(nodeIRs, true)
	if len(rawProxies) == 0 && len(providerNames) == 0 {
		return "# No valid proxies found\nproxies: []\n"
	}

	regionNodes := toRegionGroupNodesFromIRs(nodeIRs)
	resolved := ResolveBuiltinPolicyGroups(regionNodes, opts)
	adv := resolved.AdvancedBase

	var clashApiFields []OrderedKV
	if adv.EnableClashApi {
		ec := adv.ExternalController
		if ec == "" {
			ec = "0.0.0.0:9090"
		}
		clashApiFields = []OrderedKV{
			{"external-controller", ec},
			{"external-ui", "ui"},
		}
		if adv.ExternalUiDownloadUrl != "" {
			clashApiFields = append(clashApiFields, OrderedKV{"external-ui-url", adv.ExternalUiDownloadUrl})
		}
	} else {
		clashApiFields = []OrderedKV{{"external-controller", "127.0.0.1:9090"}}
	}

	if opts.MultiSocks != nil && opts.MultiSocks.Enabled && opts.MultiSocks.Lite && !isHiddifyClient {
		bindings := BuildMultiSocksBindings(nodeIRs, opts.MultiSocks)
		listeners := BuildMihomoSocksListeners(bindings)
		liteCfg := BuildLiteMultiSocksClashConfig(rawProxies, listeners, opts.MultiSocks.Listen, clashApiFields, opts.ManagedConfigUrl)
		liteYaml, _ := MarshalYAML(liteCfg, YAMLMarshalOpts{})
		if isStashClient && strings.TrimSpace(opts.ManagedConfigUrl) != "" {
			liteYaml = "#SUBSCRIBED " + opts.ManagedConfigUrl + "\n" + liteYaml
		}
		return CleanControlChars(liteYaml)
	}

	proxyGroups := resolved.ProxyGroups
	var ruleProviders *OrderedMap
	var clashRules []string
	if isHiddifyClient {
		ruleProviders = NewOrderedMap()
		sel := DefaultSelectGroup
		if resolved.IsRelay {
			sel = DefaultRelayGroup
		}
		clashRules = []string{"MATCH," + sel}
	} else {
		visOpts := opts
		visOpts.SmartPreset = resolved.SmartPreset
		visOpts.EnableRelay = resolved.IsRelay
		pMrs := preferMrsRules
		visOpts.PreferMrsRules = &pMrs
		visOut := BuildVisualRulesAndProviders("clash", visOpts)
		ruleProviders = visOut.ClashProviders
		clashRules = visOut.StringRules
	}

	publicProxies := rawProxies
	if resolved.IsRelay && enableMihomoSyntax {
		hasRelayChain := false
		for _, g := range proxyGroups {
			if g.Name == RelayChainGroup {
				hasRelayChain = true
				break
			}
		}
		if hasRelayChain {
			publicProxies, proxyGroups = MaterializeRelayChainNodes("name", "dialer-proxy", RelayEntryGroup, publicProxies, proxyGroups, regionNodes)
		}
	}

	proxyGroups = AttachClashProxyProvidersToGroups(proxyGroups, providerNames, len(publicProxies) > 0)
	proxyGroups = filterUnusedDNSProxyGroup(proxyGroups, opts)
	orderedGroups := normalizeClashProxyGroupsToOrdered(proxyGroups)
	sanitizeClashDialerProxyRefs(publicProxies, orderedGroups)

	dnsConfig := ResolveSafeDnsConfig(opts.CustomDnsOverride, opts.DnsMode, DNSProxyGroup)
	geoxOM := NewOrderedMap()
	for _, kv := range GeoxUrls {
		geoxOM.Set(kv[0], kv[1])
	}
	extraTop := append(append([]OrderedKV(nil), clashApiFields...), OrderedKV{"geox-url", geoxOM})

	cfg := CreateBaseClashConfig(dnsConfig, publicProxies, proxyProvidersMap, orderedGroups, ruleProviders, clashRules, opts.ManagedConfigUrl, extraTop...)
	if adv.BaseConfig != nil {
		if rawClashYaml, ok := adv.BaseConfig.Clash.(string); ok && rawClashYaml != "" {
			cfg = ApplyClashBaseConfigOverride(cfg, rawClashYaml)
		}
	}
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled {
		bindings := BuildMultiSocksBindings(nodeIRs, opts.MultiSocks)
		listeners := BuildMihomoSocksListeners(bindings)
		if len(listeners) > 0 {
			cfg.Set("listeners", listeners)
		}
		if opts.MultiSocks.Listen == "0.0.0.0" {
			cfg.Set("allow-lan", true)
			cfg.Set("bind-address", "*")
		}
	}

	yamlStr, _ := MarshalYAML(cfg, YAMLMarshalOpts{})
	if isStashClient && strings.TrimSpace(opts.ManagedConfigUrl) != "" {
		yamlStr = "#SUBSCRIBED " + opts.ManagedConfigUrl + "\n" + yamlStr
	}
	return CleanControlChars(yamlStr)
}

// GenerateProxiesOnly emits only the Clash `proxies:` block.
func GenerateProxiesOnly(nodeList string, opts BuiltinGeneratorOptions) string {
	nodeIRs := parseClashNodeIRs(nodeList, opts)
	publicProxies := sanitizeClashProxiesForOrderedOutput(nodeIRs, true)
	cfg := NewOrderedMap(OrderedKV{"proxies", publicProxies})
	y, _ := MarshalYAML(cfg, YAMLMarshalOpts{})
	return CleanControlChars(y)
}

// GenerateBuiltinSingboxConfig generates complete Sing-Box 1.12/1.14+ JSON configuration.
func GenerateBuiltinSingboxConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	useHttpClients := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)
	allowSnell := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)
	nodeIRs := parseBuiltinNodeIRs(nodeList, opts)

	var outbounds, endpoints, nodeItems []*OrderedMap
	var allRegionNodes []RegionGroupNode
	usedNames := make(map[string]int)

	for _, ir := range nodeIRs {
		if ir == nil {
			continue
		}
		baseName := strings.TrimSpace(clashSpaceRe.ReplaceAllString(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(ir.Name, "\r", " "), "\n", " "), "\t", " "), " "))
		if baseName == "" {
			baseName = "Untitled"
		}
		uniqueName := GetUniqueName(baseName, usedNames)
		cp := *ir
		cp.Name = uniqueName

		if ep := BuildSingboxEndpointFromIR(&cp); ep != nil {
			endpoints = append(endpoints, ep)
			nodeItems = append(nodeItems, ep)
			tagV, _ := ep.Get("tag")
			t := fmt.Sprintf("%v", tagV)
			allRegionNodes = append(allRegionNodes, RegionGroupNode{Name: t, Tag: t, Metadata: cp.Metadata})
			continue
		}
		if ob := BuildSingboxOutboundFromIR(&cp, allowSnell); ob != nil {
			outbounds = append(outbounds, ob)
			nodeItems = append(nodeItems, ob)
			tagV, _ := ob.Get("tag")
			t := fmt.Sprintf("%v", tagV)
			allRegionNodes = append(allRegionNodes, RegionGroupNode{Name: t, Tag: t, Metadata: cp.Metadata})
		}
	}

	resolved := ResolveBuiltinPolicyGroups(allRegionNodes, opts)
	proxyGroups := resolved.ProxyGroups
	adv := resolved.AdvancedBase

	if resolved.IsRelay {
		items, nextGroups := MaterializeRelayChainNodes("tag", "detour", RelayEntryGroup, nodeItems, proxyGroups, allRegionNodes)
		if len(items) > 0 {
			outbounds = nil
			endpoints = nil
			for _, it := range items {
				ty, _ := it.Get("type")
				if isSingboxEndpointType(fmt.Sprintf("%v", ty)) {
					endpoints = append(endpoints, it)
				} else {
					outbounds = append(outbounds, it)
				}
			}
		}
		proxyGroups = nextGroups
	}

	groupOutbounds := make([]*OrderedMap, 0, len(proxyGroups))
	for _, g := range proxyGroups {
		gType := "selector"
		if g.Type == "url-test" || g.Type == "fallback" {
			gType = "urltest"
		}
		om := NewOrderedMap(
			OrderedKV{"tag", g.Name},
			OrderedKV{"type", gType},
			OrderedKV{"outbounds", g.Proxies},
		)
		if gType == "selector" && len(g.Proxies) > 0 {
			om.Set("default", g.Proxies[0])
		}
		if gType == "urltest" {
			om.Set("url", DefaultTestUrl)
			om.Set("interval", "10m")
			om.Set("tolerance", 50)
			om.Set("idle_timeout", "30m")
		}
		groupOutbounds = append(groupOutbounds, om)
	}

	visOpts := opts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	visOut := BuildVisualRulesAndProviders("singbox", visOpts)

	dnsCnRS := GetSingboxDnsRuleSet(opts.IsChinaClient)
	seenTags := map[string]bool{dnsCnRS.Tag: true}
	ruleSets := []SingboxRuleSetDef{dnsCnRS}
	for _, rs := range visOut.SingboxRuleSets {
		if !seenTags[rs.Tag] {
			seenTags[rs.Tag] = true
			ruleSets = append(ruleSets, rs)
		}
	}

	routeRules := make([]*OrderedMap, 0, 1+len(SingboxLocalRouteRules)+len(visOut.SingboxRules))
	routeRules = append(routeRules, SingboxSniffRule)
	routeRules = append(routeRules, SingboxLocalRouteRules...)
	routeRules = append(routeRules, visOut.SingboxRules...)

	dnsConfig := BuildSingboxDnsConfig(opts.CustomDnsOverride, opts.DnsMode, DNSProxyGroup)
	sanitizeSingboxDetourRefs(outbounds, endpoints, groupOutbounds)
	var clashApi *OrderedMap
	if adv.EnableClashApi {
		ec := adv.ExternalController
		if ec == "" {
			ec = "0.0.0.0:9090"
		}
		clashApi = NewOrderedMap(
			OrderedKV{"external_controller", ec},
			OrderedKV{"external_ui", "ui"},
		)
		if adv.ExternalUiDownloadUrl != "" {
			clashApi.Set("external_ui_download_url", adv.ExternalUiDownloadUrl)
		}
	}

	cfg := BuildSingboxConfigEnvelope(dnsConfig, outbounds, endpoints, groupOutbounds, FinalFallbackGroup, ruleSets, routeRules, clashApi, useHttpClients)
	if adv.BaseConfig != nil {
		if rawSB, ok := adv.BaseConfig.Singbox.(string); ok && rawSB != "" {
			cfg = ApplySingboxBaseConfigOverride(cfg, rawSB)
		}
	}
	out, _ := MarshalJSONOrdered(cfg)
	return out
}

// GenerateBuiltinShadowrocketConfig builds a complete native Shadowrocket .conf configuration.
func GenerateBuiltinShadowrocketConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	f := false
	clashOpts := opts
	clashOpts.PreferMrsRules = &f
	// Compute structured components matching builtin-clash-generator + renderShadowrocketConfigFromClash!
	nodeIRs := parseClashNodeIRs(nodeList, clashOpts)
	if len(nodeIRs) == 0 {
		return "[General]\nipv6 = false\nprefer-ipv6 = false\n\n[Proxy]\nDIRECT = direct\n\n[Proxy Group]\n\n[Rule]\nFINAL,DIRECT\n"
	}
	regionNodes := toRegionGroupNodesFromIRs(nodeIRs)
	resolved := ResolveBuiltinPolicyGroups(regionNodes, clashOpts)
	proxyGroups := resolved.ProxyGroups
	isHiddify := clashOpts.HiddifyCompatible || IsHiddifyAgent(clashOpts.UserAgent)
	var rules []TemplateRule
	ruleProviders := make(map[string]struct {
		URL    string
		Format string
	})
	if isHiddify {
		sel := DefaultSelectGroup
		if resolved.IsRelay {
			sel = DefaultRelayGroup
		}
		rules = []TemplateRule{{IsString: true, Raw: "MATCH," + sel}}
	} else {
		visOpts := clashOpts
		visOpts.SmartPreset = resolved.SmartPreset
		visOpts.EnableRelay = resolved.IsRelay
		visOut := BuildVisualRulesAndProviders("clash", visOpts)
		for _, r := range visOut.StringRules {
			rules = append(rules, TemplateRule{IsString: true, Raw: r})
		}
		for _, kv := range visOut.ClashProviders.Entries {
			if om, ok := kv.Value.(*OrderedMap); ok {
				uV, _ := om.Get("url")
				fV, _ := om.Get("format")
				fStr := ""
				if fV != nil {
					fStr = fmt.Sprintf("%v", fV)
				}
				ruleProviders[kv.Key] = struct {
					URL    string
					Format string
				}{URL: fmt.Sprintf("%v", uV), Format: fStr}
			}
		}
	}

	if resolved.IsRelay && ((opts.IsMeta != nil && *opts.IsMeta) || IsMetaCore(opts.UserAgent, opts.SearchParams)) {
		hasRelay := false
		for _, g := range proxyGroups {
			if g.Name == RelayChainGroup {
				hasRelay = true
				break
			}
		}
		if hasRelay {
			var extras []*core.NodeIR
			for _, ir := range nodeIRs {
				cp := *ir
				cp.Name = RelayChainGroup + " - " + ir.Name
				cp.DialerProxy = RelayEntryGroup
				extras = append(extras, &cp)
			}
			nodeIRs = append(nodeIRs, extras...)
			var prune []RegionGroupNode
			prune = append(prune, regionNodes...)
			for _, e := range extras {
				prune = append(prune, RegionGroupNode{Name: e.Name, Tag: e.Name})
			}
			for i := range proxyGroups {
				if proxyGroups[i].Name == RelayChainGroup {
					proxyGroups[i].Type = "select"
					var cNames []string
					for _, e := range extras {
						cNames = append(cNames, e.Name)
					}
					proxyGroups[i].Proxies = cNames
				}
			}
			proxyGroups = SanitizePolicyGroupGraph(proxyGroups, prune)
		}
	}

	proxyGroups = filterUnusedDNSProxyGroup(proxyGroups, opts)

	_, domesticDNS, _, _ := ResolveDnsPolicy(opts.CustomDnsOverride, opts.DnsMode)
	normalizedGroups := make([]RegionPolicyGroup, len(proxyGroups))
	for i, g := range proxyGroups {
		cp := g
		if cp.Options != nil {
			if cp.Url == "" {
				if u, ok := cp.Options["url"].(string); ok {
					cp.Url = u
				}
			}
			if cp.Interval == nil {
				if iv, ok := cp.Options["interval"]; ok {
					cp.Interval = iv
				}
			}
			if cp.Tolerance == nil {
				if tol, ok := cp.Options["tolerance"]; ok {
					cp.Tolerance = tol
				}
			}
			if cp.Lazy == nil {
				if lz, ok := cp.Options["lazy"].(bool); ok {
					cp.Lazy = &lz
				}
			}
		}
		if cp.Type == "url-test" || cp.Type == "fallback" {
			if cp.Url == "" {
				cp.Url = DefaultTestUrl
			}
			if cp.Interval == nil {
				cp.Interval = 300
			}
			if cp.Type == "url-test" && cp.Tolerance == nil {
				cp.Tolerance = 50
			}
		}
		normalizedGroups[i] = cp
	}
	src := ShadowrocketClashSource{
		Proxies:              nodeIRs,
		ProxyGroups:          normalizedGroups,
		Rules:                rules,
		RuleProviders:        ruleProviders,
		DNSDirectNameservers: domesticDNS,
	}
	return RenderShadowrocketConfigFromClash(src, opts)
}

// GenerateBuiltinSurgeConfig generates complete native Surge INI configuration.
func GenerateBuiltinSurgeConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	interval := opts.Interval
	if interval <= 0 {
		interval = 86400
	}
	nodeIRs := parseBuiltinNodeIRs(nodeList, opts)

	type surgeRes struct {
		res *SurgeProxyExportResult
		ir  *core.NodeIR
	}
	var results []surgeRes
	var baseNames []string
	for _, ir := range nodeIRs {
		if r := BuildSurgeProxyFromIR(ir, "builtin"); r != nil {
			results = append(results, surgeRes{res: r, ir: ir})
			baseNames = append(baseNames, SanitizeIniNodeName(ir.Name, false))
		}
	}

	usedNames := make(map[string]int)
	var finalLines []string
	var wgSections []string
	var groupingNodes []RegionGroupNode
	for i, item := range results {
		baseName := baseNames[i]
		uniqueName := GetUniqueName(baseName, usedNames)
		proxyLine := item.res.ProxyLine
		wgSec := item.res.WireguardSection
		if uniqueName != baseName {
			proxyLine = strings.Replace(proxyLine, baseName+" = ", uniqueName+" = ", 1)
			if wgSec != "" {
				oldTag := GetSurgeWireGuardSectionName(baseName, false)
				newTag := GetSurgeWireGuardSectionName(uniqueName, false)
				wgSec = strings.ReplaceAll(wgSec, oldTag, newTag)
			}
		}
		finalLines = append(finalLines, proxyLine)
		if wgSec != "" {
			wgSections = append(wgSections, wgSec)
		}
		groupingNodes = append(groupingNodes, RegionGroupNode{Tag: uniqueName, Name: uniqueName, Metadata: item.ir.Metadata})
	}

	if len(finalLines) == 0 {
		return "[General]\nloglevel = notify\n\n[Proxy]\nDIRECT = direct\n\n[Proxy Group]\n\n[Rule]\nFINAL,DIRECT\n"
	}

	managedLine := ""
	if opts.ManagedConfigUrl != "" {
		managedLine = fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false\n\n", opts.ManagedConfigUrl, interval)
	}
	sections := []string{
		managedLine + "[General]\nloglevel = notify\nskip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local\ndns-server = 119.29.29.29, 223.5.5.5, system\nencrypted-dns-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query",
		"[Proxy]\nDIRECT = direct\n" + strings.Join(finalLines, "\n"),
	}

	resolved, groupLines := resolveIniProxyGroupLines(groupingNodes, opts, nil)
	sections = append(sections, "[Proxy Group]\n"+strings.Join(groupLines, "\n"))

	visOpts := opts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	visOut := BuildVisualRulesAndProviders("surge", visOpts)
	ruleLines := []string{
		"# 基础分流",
		"DOMAIN-SUFFIX,localhost,DIRECT",
		"IP-CIDR,127.0.0.1/8,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
	}
	ruleLines = append(ruleLines, visOut.StringRules...)
	ruleLines = append(ruleLines, "FINAL,"+FinalFallbackGroup+",dns-failed")
	sections = append(sections, "[Rule]\n"+strings.Join(filterNonEmpty(ruleLines), "\n"))

	if len(wgSections) > 0 {
		sections = append(sections, strings.Join(wgSections, "\n\n"))
	}
	if resolved.AdvancedBase.BaseConfig != nil {
		if rawSurge, ok := resolved.AdvancedBase.BaseConfig.Surge.(string); ok && rawSurge != "" {
			sections = ApplySurgeBaseConfigOverride(sections, rawSurge, managedLine)
		}
	}
	return strings.Join(sections, "\n\n") + "\n"
}

// GenerateBuiltinLoonConfig generates complete native Loon INI configuration.
func GenerateBuiltinLoonConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	interval := opts.Interval
	if interval <= 0 {
		interval = 86400
	}
	nodeIRs := parseBuiltinNodeIRs(nodeList, opts)

	var proxyLines []string
	var nodesWithMeta []RegionGroupNode
	usedNames := make(map[string]int)
	for _, ir := range nodeIRs {
		if ir == nil {
			continue
		}
		baseName := SanitizeIniNodeName(ir.Name, false)
		uniqueName := GetUniqueName(baseName, usedNames)
		cp := *ir
		cp.Name = uniqueName
		if l := BuildLoonProxyLineFromIR(&cp, "builtin"); l != "" {
			proxyLines = append(proxyLines, l)
			nodesWithMeta = append(nodesWithMeta, RegionGroupNode{Name: uniqueName, Tag: uniqueName, Metadata: cp.Metadata})
		}
	}

	if len(proxyLines) == 0 {
		return "[Proxy]\nDIRECT = direct\n"
	}

	var sections []string
	if opts.ManagedConfigUrl != "" {
		sections = append(sections, fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false", opts.ManagedConfigUrl, interval))
	}
	sections = append(sections,
		"[General]\nipv6 = false\ndns-server = system, 223.5.5.5, 119.29.29.29\ndoh-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query\ngeoip-url = https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb\nskip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local\nproxy-test-url = http://www.gstatic.com/generate_204\nresource-parser = https://raw.githubusercontent.com/sub-store-org/Sub-Store/master/scripts/sub-store-parser.js",
		"[Proxy]\nDIRECT = direct\n"+strings.Join(proxyLines, "\n"),
	)

	resolved, groupLines := resolveIniProxyGroupLines(nodesWithMeta, opts, PolicyGroupIcons)
	sections = append(sections, "[Proxy Group]\n"+strings.Join(groupLines, "\n"))

	visOpts := opts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	visOut := BuildVisualRulesAndProviders("loon", visOpts)
	ruleLines := []string{
		"# 基础分流",
		"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
	}
	ruleLines = append(ruleLines, visOut.StringRules...)
	ruleLines = append(ruleLines, "FINAL,"+FinalFallbackGroup)
	sections = append(sections, "[Rule]\n"+strings.Join(filterNonEmpty(ruleLines), "\n"))
	return strings.Join(sections, "\n\n") + "\n"
}

var (
	qxHostSuffixRe  = regexp.MustCompile(`(?i)^HOST-SUFFIX`)
	qxHostKeywordRe = regexp.MustCompile(`(?i)^HOST-KEYWORD`)
	qxHostRe        = regexp.MustCompile(`(?i)^HOST,`)
	qxIpCidrRe      = regexp.MustCompile(`(?i)^IP-CIDR`)
	qxGeoipRe       = regexp.MustCompile(`(?i)^GEOIP`)
	qxFinalRe       = regexp.MustCompile(`(?i)^FINAL`)
	qxDirectRe      = regexp.MustCompile(`,\s*DIRECT\b`)
	qxRejectRe      = regexp.MustCompile(`,\s*REJECT\b`)
	qxFilterRemRe   = regexp.MustCompile(`(?i)^filter_remote,\s*`)
	qxFinalStartRe  = regexp.MustCompile(`(?i)^final\b`)
)

// GenerateBuiltinQuanxConfig generates complete native Quantumult X configuration.
func GenerateBuiltinQuanxConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	interval := opts.Interval
	if interval <= 0 {
		interval = 86400
	}
	nodeIRs := parseBuiltinNodeIRs(nodeList, opts)

	var proxyLines []string
	var nodesWithMeta []RegionGroupNode
	usedNames := make(map[string]int)
	for _, ir := range nodeIRs {
		if ir == nil {
			continue
		}
		baseName := SanitizeIniNodeName(ir.Name, true)
		uniqueName := GetUniqueName(baseName, usedNames)
		cp := *ir
		cp.Name = uniqueName
		if l := BuildQuanxProxyLineFromIR(&cp, true, true); l != "" {
			proxyLines = append(proxyLines, l)
			nodesWithMeta = append(nodesWithMeta, RegionGroupNode{Name: uniqueName, Tag: uniqueName, Metadata: cp.Metadata})
		}
	}

	if len(proxyLines) == 0 {
		hdr := ""
		if opts.ManagedConfigUrl != "" {
			hdr = fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false\n\n", opts.ManagedConfigUrl, interval)
		}
		return hdr + "[general]\nserver_check_url = http://www.gstatic.com/generate_204\nexcluded_routes = 192.168.0.0/16, 172.16.0.0/12, 100.64.0.0/10, 10.0.0.0/8\n\n[dns]\nno-ipv6\nserver = 223.5.5.5\nserver = 119.29.29.29\ndoh-server = https://223.5.5.5/dns-query\n\n[server_remote]\n\n[server_local]\n\n[rewrite_remote]\n\n[rewrite_local]\n\n[mitm]\n"
	}

	var sections []string
	if opts.ManagedConfigUrl != "" {
		sections = append(sections, fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false", opts.ManagedConfigUrl, interval))
	}
	sections = append(sections,
		"[general]\nserver_check_url = http://www.gstatic.com/generate_204\nexcluded_routes = 192.168.0.0/16, 172.16.0.0/12, 100.64.0.0/10, 10.0.0.0/8",
		"[dns]\nno-ipv6\nserver = 223.5.5.5\nserver = 119.29.29.29\ndoh-server = https://223.5.5.5/dns-query",
		"[server_remote]",
		"[server_local]\n"+strings.Join(proxyLines, "\n"),
	)

	resolved := ResolveBuiltinPolicyGroups(nodesWithMeta, opts)
	normMember := func(m string) string {
		up := strings.ToUpper(m)
		if up == "DIRECT" {
			return "direct"
		}
		if up == "REJECT" || up == "REJECT-DROP" {
			return "reject"
		}
		return m
	}
	groupLines := make([]string, 0, len(resolved.ProxyGroups))
	for _, g := range resolved.ProxyGroups {
		gType := "static"
		if g.Type == "url-test" {
			gType = "url-latency-benchmark"
		} else if g.Type == "fallback" {
			gType = "available"
		}
		members := make([]string, len(g.Proxies))
		for i, m := range g.Proxies {
			members[i] = normMember(m)
		}
		icon := ""
		if u, ok := PolicyGroupIcons[g.Name]; ok && u != "" {
			icon = ", img-url=" + u
		}
		extra := ""
		if gType == "url-latency-benchmark" {
			extra = ", check-interval=300, tolerance=50"
		}
		groupLines = append(groupLines, fmt.Sprintf("%s=%s, %s%s%s", gType, g.Name, strings.Join(members, ", "), extra, icon))
	}
	sections = append(sections, "[policy]\n"+strings.Join(groupLines, "\n"))

	visOpts := opts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	visOut := BuildVisualRulesAndProviders("quanx", visOpts)
	var remoteRules, localRules []string
	for _, r := range visOut.StringRules {
		if strings.HasPrefix(r, "filter_remote") {
			remoteRules = append(remoteRules, qxFilterRemRe.ReplaceAllString(r, ""))
		} else {
			lr := qxHostSuffixRe.ReplaceAllString(r, "host-suffix")
			lr = qxHostKeywordRe.ReplaceAllString(lr, "host-keyword")
			lr = qxHostRe.ReplaceAllString(lr, "host,")
			lr = qxIpCidrRe.ReplaceAllString(lr, "ip-cidr")
			lr = qxGeoipRe.ReplaceAllString(lr, "geoip")
			lr = qxFinalRe.ReplaceAllString(lr, "final")
			lr = qxDirectRe.ReplaceAllString(lr, ", direct")
			lr = qxRejectRe.ReplaceAllString(lr, ", reject")
			localRules = append(localRules, lr)
		}
	}

	localRuleLines := []string{
		"; 基础分流",
		"host-suffix, localhost, direct",
		"host-suffix, local, direct",
		"ip-cidr, 127.0.0.0/8, direct",
		"ip-cidr, 10.0.0.0/8, direct",
		"ip-cidr, 100.64.0.0/10, direct",
		"ip-cidr, 172.16.0.0/12, direct",
		"ip-cidr, 192.168.0.0/16, direct",
	}
	localRuleLines = append(localRuleLines, localRules...)
	hasFinal := false
	for _, lr := range localRules {
		if qxFinalStartRe.MatchString(lr) {
			hasFinal = true
			break
		}
	}
	if !hasFinal {
		localRuleLines = append(localRuleLines, "final, "+FinalFallbackGroup)
	}
	sections = append(sections,
		"[filter_remote]\n"+strings.Join(remoteRules, "\n"),
		"[filter_local]\n"+strings.Join(filterNonEmpty(localRuleLines), "\n"),
		"[rewrite_remote]",
		"[rewrite_local]",
		"[mitm]",
	)
	return strings.Join(sections, "\n\n") + "\n"
}

// GenerateBuiltinEgernConfig builds an Egern YAML configuration.
// Default balanced Smart mode preserves the clash_mihub_minimal baseline, while custom visual rules,
// non-balanced presets, or relay mode render via the Smart visual rules engine.
func GenerateBuiltinEgernConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	renderOpts := opts
	if renderOpts.FileName == "" {
		renderOpts.FileName = "MiHub"
	}
	if renderOpts.Interval <= 0 {
		renderOpts.Interval = 86400
	}
	if renderOpts.InjectSmartGroups == nil {
		t := true
		renderOpts.InjectSmartGroups = &t
	}

	preset := strings.ToLower(strings.TrimSpace(renderOpts.SmartPreset))
	useDefaultBaseline := renderOpts.CustomVisualRules == nil &&
		!renderOpts.EnableRelay &&
		(preset == "" || preset == "balanced")

	if useDefaultBaseline {
		tmpl, ok := GetBuiltinTemplate("clash_mihub_minimal")
		if !ok {
			tmpl, ok = GetBuiltinTemplate("clash_acl4ssr_lite")
		}
		if !ok || tmpl.Content == "" {
			return ""
		}
		model := BuildOptimizedIniTemplateModel(tmpl.Content, nodeList, "egern", renderOpts)
		return RenderEgernFromTemplateModel(model, renderOpts)
	}

	nodeIRs := parseBuiltinNodeIRs(nodeList, renderOpts)
	usedNames := make(map[string]int, len(nodeIRs))
	proxies := make([]*core.NodeIR, 0, len(nodeIRs))
	for _, ir := range nodeIRs {
		if ir == nil {
			continue
		}
		cp := *ir
		cleanNodeIRControlChars(&cp)
		baseName := strings.TrimSpace(cp.Name)
		if baseName == "" {
			baseName = "Untitled"
		}
		cp.Name = GetUniqueName(baseName, usedNames)
		proxies = append(proxies, &cp)
	}

	nodesWithMeta := toRegionGroupNodesFromIRs(proxies)
	resolved := ResolveBuiltinPolicyGroups(nodesWithMeta, renderOpts)
	groups := make([]TemplateGroup, 0, len(resolved.ProxyGroups))
	for _, g := range resolved.ProxyGroups {
		groups = append(groups, TemplateGroup{
			Name:    g.Name,
			Type:    g.Type,
			Members: append([]string(nil), g.Proxies...),
			Options: g.Options,
		})
	}

	visOpts := renderOpts
	visOpts.SmartPreset = resolved.SmartPreset
	visOpts.EnableRelay = resolved.IsRelay
	visOut := BuildVisualRulesAndProviders("surge", visOpts)

	rules := make([]TemplateRule, 0, len(visOut.StringRules)+5)
	rules = append(rules,
		TemplateRule{Type: "IP-CIDR", Value: "127.0.0.0/8", Policy: "DIRECT"},
		TemplateRule{Type: "IP-CIDR", Value: "10.0.0.0/8", Policy: "DIRECT"},
		TemplateRule{Type: "IP-CIDR", Value: "172.16.0.0/12", Policy: "DIRECT"},
		TemplateRule{Type: "IP-CIDR", Value: "192.168.0.0/16", Policy: "DIRECT"},
	)
	for _, line := range visOut.StringRules {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		parts := strings.Split(trimmed, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) < 2 {
			continue
		}
		rType := strings.ToUpper(parts[0])
		if rType == "FINAL" || rType == "MATCH" {
			rules = append(rules, TemplateRule{Type: rType, Policy: parts[1]})
			continue
		}
		if len(parts) < 3 {
			continue
		}
		rules = append(rules, TemplateRule{Type: rType, Value: parts[1], Policy: parts[2]})
	}
	rules = append(rules, TemplateRule{Type: "FINAL", Policy: FinalFallbackGroup})

	model := &UnifiedTemplateModel{
		Proxies: proxies,
		Groups:  groups,
		Rules:   rules,
		Settings: TemplateSettings{
			ManagedConfigUrl: renderOpts.ManagedConfigUrl,
			Interval:         renderOpts.Interval,
			IsChinaClient:    renderOpts.IsChinaClient,
		},
	}
	return RenderEgernFromTemplateModel(model, renderOpts)
}
