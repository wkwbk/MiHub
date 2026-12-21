package subscription

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// GenerateBuiltinSurgeConfig generates complete native Surge INI configuration.
func GenerateBuiltinSurgeConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	interval := builtinManagedInterval(opts)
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

	visOut := buildBuiltinVisualRules("surge", opts, resolved, nil)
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
	interval := builtinManagedInterval(opts)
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

	visOut := buildBuiltinVisualRules("loon", opts, resolved, nil)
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
	interval := builtinManagedInterval(opts)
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

	visOut := buildBuiltinVisualRules("quanx", opts, resolved, nil)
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
