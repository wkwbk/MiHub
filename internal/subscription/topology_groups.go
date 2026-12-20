package subscription

import (
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// --- Policy Group Topology ---

func dedupePreserveOrder(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func filterNonEmpty(items []string) []string {
	var out []string
	for _, s := range items {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isRegexFilterToken(member string) bool {
	return strings.HasPrefix(member, "(") || strings.Contains(member, ".*") || strings.Contains(member, "+") || strings.Contains(member, "$")
}

// GetMasterEntryGroupName returns the Layer-2 main group name.
func GetMasterEntryGroupName(isRelay bool) string {
	if isRelay {
		return DefaultRelayGroup
	}
	return DefaultSelectGroup
}

// BuildMasterGroupMembers builds Layer-2 main group members.
func BuildMasterGroupMembers(includeAutoSelect, includeFallback bool, regionNames []string, isRelay, includeDirect bool) []string {
	var list []string
	if isRelay {
		list = append(list, RelayChainGroup)
	}
	if includeAutoSelect {
		list = append(list, DefaultAutoGroup)
	}
	if includeFallback {
		list = append(list, DefaultFallbackGroup)
	}
	list = append(list, DefaultManualGroup)
	if isRelay {
		list = append(list, RelayCommonGroup)
	}
	list = append(list, regionNames...)
	if includeDirect {
		list = append(list, "DIRECT")
	}
	return dedupePreserveOrder(list)
}

// BuildRuleGroupCandidates builds Layer-3 rule group candidate members.
func BuildRuleGroupCandidates(action string, includeAutoSelect, includeFallback bool, regionNames []string, isRelay, includeDirect bool) []string {
	masterGroup := GetMasterEntryGroupName(isRelay)
	var proxyCandidates []string
	proxyCandidates = append(proxyCandidates, masterGroup)
	if isRelay {
		proxyCandidates = append(proxyCandidates, RelayChainGroup, RelayCommonGroup)
	}
	if includeAutoSelect {
		proxyCandidates = append(proxyCandidates, DefaultAutoGroup)
	}
	if includeFallback {
		proxyCandidates = append(proxyCandidates, DefaultFallbackGroup)
	}
	proxyCandidates = append(proxyCandidates, DefaultManualGroup)
	proxyCandidates = append(proxyCandidates, regionNames...)
	proxyCandidates = dedupePreserveOrder(proxyCandidates)

	switch action {
	case "reject":
		return dedupePreserveOrder(append([]string{"REJECT", "DIRECT"}, proxyCandidates...))
	case "direct":
		return dedupePreserveOrder(append([]string{"DIRECT"}, proxyCandidates...))
	default:
		if includeDirect {
			return dedupePreserveOrder(append(proxyCandidates, "DIRECT"))
		}
		return proxyCandidates
	}
}

// RemovePolicyGroupCycles runs 3-color DFS to break cycles while preserving DAG references.
func RemovePolicyGroupCycles[T any](groups []T, getName func(T) string, getMembers func(T) []string, setMembers func(T, []string) T) []T {
	groupNames := make(map[string]bool, len(groups))
	for _, g := range groups {
		if name := getName(g); name != "" {
			groupNames[name] = true
		}
	}
	edges := make(map[string][]string, len(groups))
	for _, g := range groups {
		name := getName(g)
		if name == "" {
			continue
		}
		if _, exists := edges[name]; exists {
			continue
		}
		edges[name] = append([]string(nil), getMembers(g)...)
	}

	state := make(map[string]int, len(groups)) // 0=unvisited, 1=visiting, 2=visited
	var dfs func(string)
	dfs = func(name string) {
		if state[name] != 0 {
			return
		}
		state[name] = 1
		orig := edges[name]
		filtered := make([]string, 0, len(orig))
		for _, member := range orig {
			if member == name {
				continue
			}
			if groupNames[member] {
				st := state[member]
				if st == 1 {
					continue
				}
				if st == 0 {
					dfs(member)
				}
			}
			filtered = append(filtered, member)
		}
		edges[name] = filtered
		state[name] = 2
	}

	for _, g := range groups {
		if name := getName(g); name != "" && state[name] == 0 {
			dfs(name)
		}
	}

	out := make([]T, len(groups))
	for i, g := range groups {
		name := getName(g)
		if getMembers(g) == nil {
			out[i] = g
		} else {
			out[i] = setMembers(g, edges[name])
		}
	}
	return out
}

// SanitizePolicyGroupGraph removes invalid targets and cycles, falling back empty groups to REJECT (🤖/🌐 DNS) or DIRECT.
func SanitizePolicyGroupGraph(proxyGroups []RegionPolicyGroup, proxies []RegionGroupNode) []RegionPolicyGroup {
	valid := make(map[string]bool, len(proxies)+len(proxyGroups)+len(BuiltinPolicyTokens))
	for _, p := range proxies {
		if p.Tag != "" {
			valid[p.Tag] = true
		} else if p.Name != "" {
			valid[p.Name] = true
		}
	}
	for _, g := range proxyGroups {
		if g.Name != "" {
			valid[g.Name] = true
		}
	}
	for _, tok := range BuiltinPolicyTokens {
		valid[tok] = true
	}

	filtered := make([]RegionPolicyGroup, len(proxyGroups))
	for i, g := range proxyGroups {
		cp := g
		var next []string
		for _, m := range g.Proxies {
			if m == g.Name {
				continue
			}
			if isRegexFilterToken(m) || valid[m] {
				next = append(next, m)
			}
		}
		cp.Proxies = dedupePreserveOrder(next)
		filtered[i] = cp
	}

	acyclic := RemovePolicyGroupCycles(filtered,
		func(g RegionPolicyGroup) string { return g.Name },
		func(g RegionPolicyGroup) []string { return g.Proxies },
		func(g RegionPolicyGroup, next []string) RegionPolicyGroup {
			g.Proxies = next
			return g
		},
	)

	for i := range acyclic {
		if len(acyclic[i].Proxies) == 0 && len(acyclic[i].Use) == 0 {
			failClosed := strings.HasPrefix(acyclic[i].Name, "🤖") || acyclic[i].Name == DNSProxyGroup
			if failClosed {
				acyclic[i].Proxies = []string{"REJECT"}
			} else {
				acyclic[i].Proxies = []string{"DIRECT"}
			}
		}
	}
	return acyclic
}

// BuildVisualPolicyGroups constructs the standard 3-layer policy group topology.
func BuildVisualPolicyGroups(proxies []RegionGroupNode, opts BuiltinGeneratorOptions) []RegionPolicyGroup {
	smartPreset := strings.ToLower(strings.TrimSpace(opts.SmartPreset))
	if smartPreset == "" {
		smartPreset = "balanced"
	}
	isRelay := opts.EnableRelay
	cvr := NormalizeCustomVisualRules(opts.CustomVisualRules, smartPreset)

	proxyNames := make([]string, 0, len(proxies))
	routableNames := make([]string, 0, len(proxies))
	for _, p := range proxies {
		name := p.Tag
		if name == "" {
			name = p.Name
		}
		proxyNames = append(proxyNames, name)
		irMock := &core.NodeIR{Name: name, Metadata: p.Metadata}
		if !IsInfoOnlyProxyIR(irMock) {
			routableNames = append(routableNames, name)
		}
	}
	nodeCandidates := proxyNames
	if len(nodeCandidates) == 0 {
		nodeCandidates = []string{"DIRECT"}
	}
	autoCandidates := routableNames
	if len(autoCandidates) == 0 {
		autoCandidates = nodeCandidates
	}

	var regionSelectGroups, regionSupportGroups []RegionPolicyGroup
	var regionNames []string
	if cvr.GroupByCountry {
		regionSelectGroups, regionSupportGroups, regionNames = BuildRegionPolicyGroups(proxies, opts, cvr.IncludeAutoSelect)
	}

	dnsMembers := routableNames
	if len(dnsMembers) == 0 {
		dnsMembers = proxyNames
	}
	if len(dnsMembers) == 0 {
		dnsMembers = []string{"REJECT"}
	}
	hTrue := true
	groups := []RegionPolicyGroup{
		{
			Name:    DNSProxyGroup,
			Type:    "url-test",
			Proxies: dnsMembers,
			Hidden:  &hTrue,
			Options: map[string]any{"url": DefaultTestUrl, "interval": 300, "tolerance": 50},
		},
	}

	if isRelay {
		chainMembers := make([]string, 0)
		chainMembers = append(chainMembers, RelayEntryGroup)
		if cvr.IncludeAutoSelect {
			chainMembers = append(chainMembers, DefaultAutoGroup)
		}
		chainMembers = append(chainMembers, DefaultManualGroup, "DIRECT")
		chainMembers = append(chainMembers, proxyNames...)

		entryMembers := make([]string, 0)
		if cvr.IncludeAutoSelect {
			entryMembers = append(entryMembers, DefaultAutoGroup)
		}
		entryMembers = append(entryMembers, DefaultManualGroup, "DIRECT")
		entryMembers = append(entryMembers, proxyNames...)

		groups = append(groups,
			RegionPolicyGroup{
				Name:    DefaultRelayGroup,
				Type:    "select",
				Proxies: BuildMasterGroupMembers(cvr.IncludeAutoSelect, true, regionNames, true, true),
			},
			RegionPolicyGroup{
				Name:    RelayChainGroup,
				Type:    "select",
				Proxies: chainMembers,
			},
			RegionPolicyGroup{
				Name:    RelayEntryGroup,
				Type:    "select",
				Proxies: entryMembers,
			},
			RegionPolicyGroup{
				Name:    RelayCommonGroup,
				Type:    "select",
				Proxies: BuildMasterGroupMembers(cvr.IncludeAutoSelect, true, regionNames, false, true),
			},
		)
	} else {
		groups = append(groups, RegionPolicyGroup{
			Name:    DefaultSelectGroup,
			Type:    "select",
			Proxies: BuildMasterGroupMembers(cvr.IncludeAutoSelect, true, regionNames, false, true),
		})
	}

	if cvr.IncludeAutoSelect {
		groups = append(groups, RegionPolicyGroup{Name: DefaultAutoGroup, Type: "url-test", Proxies: append([]string(nil), autoCandidates...)})
	}
	groups = append(groups,
		RegionPolicyGroup{Name: DefaultFallbackGroup, Type: "fallback", Proxies: append([]string(nil), autoCandidates...)},
		RegionPolicyGroup{Name: DefaultManualGroup, Type: "select", Proxies: append([]string(nil), nodeCandidates...)},
	)
	groups = append(groups, regionSelectGroups...)

	seenNames := make(map[string]bool, len(groups))
	for _, g := range groups {
		seenNames[g.Name] = true
	}
	for _, rule := range cvr.CustomRules {
		if seenNames[rule.Name] {
			continue
		}
		seenNames[rule.Name] = true
		groups = append(groups, RegionPolicyGroup{
			Name:    rule.Name,
			Type:    "select",
			Proxies: BuildRuleGroupCandidates(rule.Action, cvr.IncludeAutoSelect, true, regionNames, isRelay, true),
		})
	}
	for _, ruleID := range cvr.SelectedRules {
		cat, ok := VisualRuleMap[ruleID]
		if !ok || seenNames[cat.GroupName] {
			continue
		}
		seenNames[cat.GroupName] = true
		groups = append(groups, RegionPolicyGroup{
			Name:    cat.GroupName,
			Type:    "select",
			Proxies: BuildRuleGroupCandidates(cat.DefaultAction, cvr.IncludeAutoSelect, true, regionNames, isRelay, cat.ID != "ai_services"),
		})
	}
	if !seenNames[FinalFallbackGroup] {
		groups = append(groups, RegionPolicyGroup{
			Name:    FinalFallbackGroup,
			Type:    "select",
			Proxies: BuildRuleGroupCandidates("proxy", cvr.IncludeAutoSelect, true, regionNames, isRelay, true),
		})
	}
	groups = append(groups, regionSupportGroups...)
	return SanitizePolicyGroupGraph(groups, proxies)
}

// ResolveBuiltinPolicyGroupsResult holds resolved preset, relay flag, visual rules, and groups.
type ResolveBuiltinPolicyGroupsResult struct {
	SmartPreset       string
	IsRelay           bool
	CustomVisualRules NormalizedCustomVisualRules
	AdvancedBase      AdvancedBaseConfig
	ProxyGroups       []RegionPolicyGroup
}

// ResolveBuiltinPolicyGroups unifies option normalization and policy group construction.
func ResolveBuiltinPolicyGroups(proxies []RegionGroupNode, opts BuiltinGeneratorOptions) ResolveBuiltinPolicyGroupsResult {
	rawPreset := strings.ToLower(strings.TrimSpace(opts.SmartPreset))
	if rawPreset != "minimal" && rawPreset != "balanced" && rawPreset != "full" {
		rawPreset = "balanced"
	}
	isRelay := opts.EnableRelay
	cvr := NormalizeCustomVisualRules(opts.CustomVisualRules, rawPreset)
	var adv AdvancedBaseConfig
	if opts.AdvancedBaseConfig != nil {
		adv = *opts.AdvancedBaseConfig
	}
	if adv.ExternalController == "" {
		adv.ExternalController = "0.0.0.0:9090"
	}
	groups := BuildVisualPolicyGroups(proxies, BuiltinGeneratorOptions{
		SmartPreset:       rawPreset,
		EnableRelay:       isRelay,
		CustomVisualRules: opts.CustomVisualRules,
		RegionOverrides:   opts.RegionOverrides,
	})
	return ResolveBuiltinPolicyGroupsResult{
		SmartPreset:       rawPreset,
		IsRelay:           isRelay,
		CustomVisualRules: cvr,
		AdvancedBase:      adv,
		ProxyGroups:       groups,
	}
}

// ApplyIniRelayGroupPair injects `🔗 中转节点` + `落地节点` for Loom/Surge INI relay mode.
func ApplyIniRelayGroupPair(groups []RegionPolicyGroup, proxies []RegionGroupNode) []RegionPolicyGroup {
	nextGroups := make([]RegionPolicyGroup, len(groups))
	hasLanding := false
	entryIdx := -1
	for i, g := range groups {
		if g.Name == RelayChainGroup {
			cp := g
			cp.Type = "relay"
			cp.Proxies = []string{RelayEntryGroup, "落地节点"}
			nextGroups[i] = cp
		} else {
			nextGroups[i] = g
		}
		if g.Name == "落地节点" {
			hasLanding = true
		}
		if g.Name == RelayEntryGroup {
			entryIdx = i
		}
	}
	if !hasLanding {
		proxyNames := make([]string, 0, len(proxies))
		for _, p := range proxies {
			n := p.Name
			if n == "" {
				n = p.Tag
			}
			proxyNames = append(proxyNames, n)
		}
		landing := RegionPolicyGroup{
			Name:    "落地节点",
			Type:    "select",
			Proxies: append([]string{DefaultAutoGroup, DefaultManualGroup, "DIRECT"}, proxyNames...),
		}
		insertAt := len(nextGroups)
		if entryIdx >= 0 {
			insertAt = entryIdx + 1
		}
		rear := append([]RegionPolicyGroup{landing}, nextGroups[insertAt:]...)
		nextGroups = append(nextGroups[:insertAt], rear...)
	}
	return SanitizePolicyGroupGraph(nextGroups, proxies)
}

// MaterializeRelayChainNodes expands landing clones with `dialer-proxy` / `detour` for Clash/Sing-Box relay mode.
func MaterializeRelayChainNodes(nameKey, linkKey, linkTarget string, publicItems []*OrderedMap, proxyGroups []RegionPolicyGroup, allProxiesForPrune []RegionGroupNode) ([]*OrderedMap, []RegionPolicyGroup) {
	if linkTarget == "" {
		linkTarget = RelayEntryGroup
	}
	chainItems := make([]*OrderedMap, 0, len(publicItems))
	chainNames := make([]string, 0, len(publicItems))
	for _, item := range publicItems {
		cp := item.Clone()
		rawName, _ := cp.Get(nameKey)
		newName := RelayChainGroup + " - " + fmt.Sprintf("%v", rawName)
		cp.Set(nameKey, newName)
		cp.Set(linkKey, linkTarget)
		chainItems = append(chainItems, cp)
		chainNames = append(chainNames, newName)
	}
	nextGroups := make([]RegionPolicyGroup, len(proxyGroups))
	for i, g := range proxyGroups {
		if g.Name == RelayChainGroup {
			cp := g
			cp.Type = "select"
			cp.Proxies = chainNames
			nextGroups[i] = cp
		} else {
			nextGroups[i] = g
		}
	}
	pruneCandidates := make([]RegionGroupNode, 0, len(allProxiesForPrune)+len(chainNames))
	pruneCandidates = append(pruneCandidates, allProxiesForPrune...)
	for _, n := range chainNames {
		pruneCandidates = append(pruneCandidates, RegionGroupNode{Name: n, Tag: n})
	}
	combined := append(append([]*OrderedMap(nil), publicItems...), chainItems...)
	return combined, SanitizePolicyGroupGraph(nextGroups, pruneCandidates)
}

// FilterAutoGroupMembers removes direct/Terminal tokens from auto url-test/fallback/load-balance/urltest groups.
func FilterAutoGroupMembers(groupType string, members []string) []string {
	var clean []string
	for _, m := range members {
		if m != "" {
			clean = append(clean, m)
		}
	}
	if !autoGroupTypes[strings.ToLower(strings.TrimSpace(groupType))] {
		return clean
	}
	var out []string
	for _, m := range clean {
		if !directPolicyTokens[strings.ToUpper(m)] {
			out = append(out, m)
		}
	}
	return out
}

// FormatIniProxyGroupLine formats a Surge/Loon INI [Proxy Group] line.
func FormatIniProxyGroupLine(g RegionPolicyGroup, iconMap map[string]string, fallbackEmptyDirect, includeFilters bool, members []string) string {
	rawType := strings.ToLower(strings.TrimSpace(g.Type))
	gType := "select"
	switch rawType {
	case "url-test", "fallback", "relay", "load-balance":
		gType = rawType
	}
	if fallbackEmptyDirect && len(members) == 0 {
		members = []string{"DIRECT"}
	}
	extras := append([]string(nil), members...)
	if includeFilters && g.Filter != "" {
		extras = append(extras, "filter="+g.Filter)
	}
	if gType == "url-test" || gType == "fallback" {
		testURL := DefaultTestUrl
		interval := "300"
		tolerance := "50"
		if g.Url != "" {
			testURL = g.Url
		} else if u, ok := g.Options["url"]; ok && fmt.Sprintf("%v", u) != "" {
			testURL = fmt.Sprintf("%v", u)
		}
		if g.Interval != nil {
			interval = fmt.Sprintf("%v", g.Interval)
		} else if iv, ok := g.Options["interval"]; ok && fmt.Sprintf("%v", iv) != "" {
			interval = fmt.Sprintf("%v", iv)
		}
		if g.Tolerance != nil {
			tolerance = fmt.Sprintf("%v", g.Tolerance)
		} else if tol, ok := g.Options["tolerance"]; ok && fmt.Sprintf("%v", tol) != "" {
			tolerance = fmt.Sprintf("%v", tol)
		}
		extras = append(extras, "url="+testURL, "interval="+interval)
		if gType == "url-test" {
			extras = append(extras, "tolerance="+tolerance)
		}
	}
	if iconMap != nil {
		if icon, ok := iconMap[g.Name]; ok && icon != "" {
			extras = append(extras, "img-url="+icon)
		}
	}
	return g.Name + " = " + gType + ", " + strings.Join(extras, ", ")
}
