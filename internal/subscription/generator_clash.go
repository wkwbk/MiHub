package subscription

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

var legacyClashClientRe = regexp.MustCompile(`(?i)clashforwindows|clash[-.]for[-.]windows|\bcfw\b|clashx(?:$|[/. (])`)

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
		pMrs := preferMrsRules
		visOut := buildBuiltinVisualRules("clash", opts, resolved, &pMrs)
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
