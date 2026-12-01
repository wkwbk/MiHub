package subscription

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/wkwbk/MiSub-Go/internal/core"
)

var (
	iniSectionRe        = regexp.MustCompile(`^\[(.+)\]$`)
	iniStripPrefixRe    = regexp.MustCompile(`(?i)^(?:clash-classic|surge|quanx|loon|sing-box|singbox):`)
	iniAclNumsRe        = regexp.MustCompile(`^\d+(?:,\s*\d*)*$`)
	iniAclFilterCharsRe = regexp.MustCompile(`[*+\[\]?|]`)
	iniMainGroupRe      = regexp.MustCompile(`(?i)选择|proxy|default|global|main`)
	iniMainSelectRe     = regexp.MustCompile(`(?i)选择|Proxy|Default|Global|Main|select`)
	iniAiGroupNameRe    = regexp.MustCompile(`(?i)人工智能|智能\s*ai|(?:^|[^a-z])(ai|claude|openai|gemini|grok|mistral|deepseek|perplexity|copilot)(?:$|[^a-z])`)
	hanRunesRe          = regexp.MustCompile(`[\x{4e00}-\x{9fa5}]+`)
	nonSemanticStartRe  = regexp.MustCompile(`^[^\x{4e00}-\x{9fa5}A-Za-z0-9]+`)
	semanticSepRe       = regexp.MustCompile(`[\s_-]+`)
)

func parseIniSections(templateText string) (sectionOrder []string, sections map[string][]string) {
	lines := regexp.MustCompile(`\r?\n`).Split(templateText, -1)
	sections = make(map[string][]string)
	current := "custom"

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if m := iniSectionRe.FindStringSubmatch(line); m != nil {
			current = strings.ToLower(strings.TrimSpace(m[1]))
			if _, ok := sections[current]; !ok {
				sections[current] = nil
				sectionOrder = append(sectionOrder, current)
			}
			continue
		}
		if _, ok := sections[current]; !ok {
			sectionOrder = append(sectionOrder, current)
		}
		sections[current] = append(sections[current], rawLine)
	}
	return sectionOrder, sections
}

func parseIniGroupLine(line string) *TemplateGroup {
	eqIdx := strings.IndexByte(line, '=')
	if eqIdx < 0 {
		return nil
	}
	name := strings.TrimSpace(line[:eqIdx])
	rest := line[eqIdx+1:]
	var bodyParts []string
	for _, p := range strings.Split(rest, ",") {
		if t := strings.TrimSpace(p); t != "" {
			bodyParts = append(bodyParts, t)
		}
	}
	if len(bodyParts) == 0 {
		return nil
	}
	gType := bodyParts[0]
	var members []string
	options := make(map[string]any)
	for _, part := range bodyParts[1:] {
		if idx := strings.IndexByte(part, '='); idx >= 0 {
			options[strings.TrimSpace(part[:idx])] = strings.TrimSpace(part[idx+1:])
		} else {
			members = append(members, part)
		}
	}
	return &TemplateGroup{
		Name:    name,
		Type:    gType,
		Members: members,
		Options: options,
	}
}

func parseIniRuleLine(line string) *TemplateRule {
	var parts []string
	for _, p := range strings.Split(line, ",") {
		if t := strings.TrimSpace(p); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) < 2 {
		return nil
	}
	rule := &TemplateRule{
		Type: strings.ToLower(parts[0]),
	}
	if len(parts) > 2 {
		rule.Value = parts[1]
		rule.Policy = parts[2]
	} else {
		rule.Policy = parts[1]
	}
	if len(parts) > 3 {
		rule.Extras = parts[3:]
	}
	return rule
}

func parseAclRuleSetLine(line string, isChinaClient bool) *TemplateRule {
	// Strip case-insensitive "ruleset="
	raw := line
	if len(raw) >= 8 && strings.EqualFold(raw[:8], "ruleset=") {
		raw = raw[8:]
	}
	parts := strings.Split(raw, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 2 {
		return nil
	}
	policy := parts[0]
	source := strings.Join(parts[1:], ",")
	source = iniStripPrefixRe.ReplaceAllString(source, "")

	if strings.HasPrefix(source, "[]") {
		inlineValue := source[2:]
		var inlineParts []string
		for _, p := range strings.Split(inlineValue, ",") {
			if t := strings.TrimSpace(p); t != "" {
				inlineParts = append(inlineParts, t)
			}
		}
		ruleType := ""
		if len(inlineParts) > 0 {
			ruleType = strings.ToLower(inlineParts[0])
		}
		val := ""
		if len(inlineParts) > 1 {
			val = inlineParts[1]
		}
		var extras []string
		if len(inlineParts) > 2 {
			extras = inlineParts[2:]
		}
		return &TemplateRule{
			Type:   ruleType,
			Value:  val,
			Policy: policy,
			Source: "inline",
			Extras: extras,
		}
	}

	return &TemplateRule{
		Type:   "rule-set",
		Value:  PinRemoteRuleUrl(source, true, isChinaClient),
		Policy: policy,
		Source: "remote",
	}
}

func parseAclProxyGroupLine(line string) *TemplateGroup {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 19 || !strings.EqualFold(trimmed[:19], "custom_proxy_group=") {
		return nil
	}
	raw := trimmed[19:]
	var parts []string
	for _, p := range strings.Split(raw, "`") {
		if t := strings.TrimSpace(p); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) < 2 {
		return nil
	}
	name := parts[0]
	gType := parts[1]
	var members []string
	var filters []string
	options := make(map[string]any)

	for _, part := range parts[2:] {
		if strings.HasPrefix(part, "[]") {
			members = append(members, part[2:])
			continue
		}
		lower := strings.ToLower(part)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			options["url"] = part
			continue
		}
		if iniAclNumsRe.MatchString(part) {
			var nums []int
			for _, seg := range strings.Split(part, ",") {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				if n, err := strconv.Atoi(seg); err == nil {
					nums = append(nums, n)
				}
			}
			if len(nums) > 0 {
				if _, ok := options["interval"]; !ok {
					options["interval"] = nums[0]
				}
				if len(nums) > 1 {
					if _, ok := options["tolerance"]; !ok {
						options["tolerance"] = nums[1]
					}
				}
			}
			continue
		}
		if part == ".*" || (strings.HasPrefix(part, "(") && strings.HasSuffix(part, ")")) {
			if part == ".*" {
				filters = append(filters, ".*")
			} else {
				filters = append(filters, part[1:len(part)-1])
			}
			continue
		}
		if part == "," {
			continue
		}
		if part != "" && !strings.Contains(part, "=") {
			if iniAclFilterCharsRe.MatchString(part) {
				filters = append(filters, part)
			} else {
				members = append(members, part)
			}
		}
	}
	return &TemplateGroup{
		Name:    name,
		Type:    gType,
		Members: members,
		Filters: filters,
		Options: options,
	}
}

func parseChainProxyLine(line string) *ChainProxyConfig {
	trimmed := strings.TrimLeft(line, " \t\r\n")
	if len(trimmed) < 19 || !strings.EqualFold(trimmed[:19], "custom_chain_proxy=") {
		return nil
	}
	raw := trimmed[19:]
	parts := strings.Split(raw, "`")
	group := ""
	if len(parts) > 0 {
		group = strings.TrimSpace(parts[0])
	}
	entry := ""
	if len(parts) > 1 {
		entry = strings.TrimSpace(parts[1])
	}
	if group == "" || entry == "" || group == entry {
		return nil
	}
	prefix := ""
	if len(parts) > 2 {
		prefix = parts[2]
	}
	return &ChainProxyConfig{Group: group, Entry: entry, Prefix: prefix}
}

// ParseIniTemplate parses an INI / ACL4SSR template string into a UnifiedTemplateModel.
func ParseIniTemplate(templateText string, opts BuiltinGeneratorOptions, proxies []*core.NodeIR, targetFormat string) *UnifiedTemplateModel {
	_, sections := parseIniSections(templateText)
	aclCustomLines := sections["custom"]

	var parsedAclGroups []TemplateGroup
	var parsedAclRules []TemplateRule
	var parsedChainProxy []ChainProxyConfig

	for _, line := range aclCustomLines {
		t := strings.TrimSpace(line)
		lt := strings.ToLower(t)
		switch {
		case strings.HasPrefix(lt, "custom_proxy_group="):
			if g := parseAclProxyGroupLine(t); g != nil {
				parsedAclGroups = append(parsedAclGroups, *g)
			}
		case strings.HasPrefix(lt, "ruleset="):
			if r := parseAclRuleSetLine(t, opts.IsChinaClient); r != nil {
				parsedAclRules = append(parsedAclRules, *r)
			}
		case strings.HasPrefix(lt, "custom_chain_proxy="):
			if c := parseChainProxyLine(t); c != nil {
				parsedChainProxy = append(parsedChainProxy, *c)
			}
		}
	}

	var groups []TemplateGroup
	for _, line := range sections["proxy group"] {
		if g := parseIniGroupLine(line); g != nil {
			groups = append(groups, *g)
		}
	}
	groups = append(groups, parsedAclGroups...)

	var rules []TemplateRule
	for _, line := range sections["rule"] {
		if r := parseIniRuleLine(line); r != nil {
			rules = append(rules, *r)
		}
	}
	rules = append(rules, parsedAclRules...)

	injectSmart := true
	if opts.InjectSmartGroups != nil {
		injectSmart = *opts.InjectSmartGroups
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 86400
	}
	fileName := opts.FileName
	if fileName == "" {
		fileName = "MiSub"
	}
	if targetFormat == "" {
		targetFormat = "clash"
	}
	dnsMode := opts.DnsMode
	if dnsMode == "" {
		dnsMode = "clean"
	}

	return &UnifiedTemplateModel{
		Meta: TemplateMeta{
			Name:              fileName,
			Source:            "ini",
			Target:            targetFormat,
			InjectSmartGroups: injectSmart,
			IsMeta:            opts.IsMeta != nil && *opts.IsMeta,
		},
		Proxies: proxies,
		Groups:  groups,
		Rules:   rules,
		Settings: TemplateSettings{
			ManagedConfigUrl:  opts.ManagedConfigUrl,
			Interval:          interval,
			SkipCertVerify:    opts.SkipCertVerify != nil && *opts.SkipCertVerify,
			EnableUdp:         opts.EnableUdp != nil && *opts.EnableUdp,
			CustomDnsOverride: opts.CustomDnsOverride,
			DnsMode:           dnsMode,
			RegionOverrides:   opts.RegionOverrides,
			IsChinaClient:     opts.IsChinaClient,
		},
		Extras: TemplateExtras{
			ChainProxy: parsedChainProxy,
		},
	}
}

// BuildOptimizedIniTemplateModel parses an INI template + nodeList and applies smart optimizations.
func BuildOptimizedIniTemplateModel(templateText string, nodeList string, targetFormat string, opts BuiltinGeneratorOptions) *UnifiedTemplateModel {
	lines := ParseNodeURLLines(nodeList, false)
	proxies := core.ParseURLsToNodeIRs(lines, core.BatchParseOptions{
		AddFlagEmoji:   opts.AddFlagEmoji,
		EnableUDP:      opts.EnableUdp,
		EnableTFO:      opts.EnableTfo,
		SkipCertVerify: boolVal(opts.SkipCertVerify),
	})
	DeduplicateNamesCollisionFreeIR(proxies)
	model := ParseIniTemplate(templateText, opts, proxies, targetFormat)
	return ApplySmartModelOptimizations(model)
}

func ruleKey(r TemplateRule) string {
	if r.IsString {
		return r.Raw
	}
	return r.Type + "|" + r.Value + "|" + r.Policy
}

func resolveGroupFilters(model *UnifiedTemplateModel) {
	proxyNames := make([]string, 0, len(model.Proxies))
	for _, p := range model.Proxies {
		if p != nil && p.Name != "" {
			proxyNames = append(proxyNames, p.Name)
		}
	}
	if len(proxyNames) == 0 {
		return
	}
	for i := range model.Groups {
		g := &model.Groups[i]
		if len(g.Filters) == 0 {
			continue
		}
		seen := make(map[string]bool, len(g.Members))
		members := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			if !seen[m] {
				seen[m] = true
				members = append(members, m)
			}
		}
		for _, filter := range g.Filters {
			if filter == ".*" {
				for _, name := range proxyNames {
					if !seen[name] {
						seen[name] = true
						members = append(members, name)
					}
				}
				continue
			}
			re, err := regexp2.Compile(filter, regexp2.IgnoreCase)
			if err != nil {
				continue
			}
			re.MatchTimeout = 200 * time.Millisecond
			for _, name := range proxyNames {
				matched, err := re.MatchString(name)
				if err == nil && matched && !seen[name] {
					seen[name] = true
					members = append(members, name)
				}
			}
		}
		g.Members = members
	}
}

func pruneEmptyGroups(model *UnifiedTemplateModel) {
	changed := true
	for changed {
		changed = false
		empty := make(map[string]bool)
		for _, g := range model.Groups {
			if len(g.Members) == 0 {
				empty[g.Name] = true
			}
		}
		if len(empty) == 0 {
			break
		}
		nextGroups := make([]TemplateGroup, 0, len(model.Groups))
		for _, g := range model.Groups {
			if !empty[g.Name] {
				nextGroups = append(nextGroups, g)
			} else {
				changed = true
			}
		}
		model.Groups = nextGroups
		for i := range model.Groups {
			filtered := make([]string, 0, len(model.Groups[i].Members))
			for _, m := range model.Groups[i].Members {
				if !empty[m] {
					filtered = append(filtered, m)
				} else {
					changed = true
				}
			}
			model.Groups[i].Members = filtered
		}
		nextRules := make([]TemplateRule, 0, len(model.Rules))
		for _, r := range model.Rules {
			if !r.IsString && empty[r.Policy] {
				changed = true
				continue
			}
			nextRules = append(nextRules, r)
		}
		model.Rules = nextRules
	}
}

func normalizeGroupSemanticName(name string) string {
	s := nonSemanticStartRe.ReplaceAllString(name, "")
	s = semanticSepRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "节点", "")
	return strings.ToLower(s)
}

func hasEquivalentRegionGroup(model *UnifiedTemplateModel, region RegionGroupBucket) bool {
	regionTags := make(map[string]bool, len(region.Tags))
	for _, t := range region.Tags {
		regionTags[t] = true
	}
	normRegion := normalizeGroupSemanticName(region.Name)
	for _, g := range model.Groups {
		if normalizeGroupSemanticName(g.Name) == normRegion {
			return true
		}
		if len(g.Members) == 0 {
			continue
		}
		overlap := 0
		for _, m := range g.Members {
			if regionTags[m] {
				overlap++
			}
		}
		if overlap > 0 && overlap == len(g.Members) && overlap == len(regionTags) {
			return true
		}
	}
	return false
}

func dedupeGroupsByName(model *UnifiedTemplateModel) {
	var merged []TemplateGroup
	indexByName := make(map[string]int)
	for _, g := range model.Groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		if idx, exists := indexByName[name]; !exists {
			indexByName[name] = len(merged)
			optsCopy := make(map[string]any, len(g.Options))
			for k, v := range g.Options {
				optsCopy[k] = v
			}
			merged = append(merged, TemplateGroup{
				Name:    name,
				Type:    g.Type,
				Members: dedupePreserveOrder(filterNonEmpty(g.Members)),
				Filters: dedupePreserveOrder(filterNonEmpty(g.Filters)),
				Options: optsCopy,
				Hidden:  g.Hidden,
			})
		} else {
			ex := &merged[idx]
			ex.Members = dedupePreserveOrder(append(ex.Members, filterNonEmpty(g.Members)...))
			ex.Filters = dedupePreserveOrder(append(ex.Filters, filterNonEmpty(g.Filters)...))
			for k, v := range g.Options {
				ex.Options[k] = v
			}
			if (ex.Type == "" || ex.Type == "select") && g.Type != "" {
				ex.Type = g.Type
			}
		}
	}
	model.Groups = merged
}

func expandMagicPlaceholders(model *UnifiedTemplateModel) {
	var regionNames []string
	regionSet := make(map[string]bool)
	for _, g := range model.Groups {
		if g.Type == "url-test" && !strings.Contains(g.Name, "自动") && !regionSet[g.Name] {
			regionSet[g.Name] = true
			regionNames = append(regionNames, g.Name)
		}
	}
	var protocolNames []string
	protoSet := make(map[string]bool)
	for _, g := range model.Groups {
		if strings.Contains(g.Name, "节点") && !regionSet[g.Name] && !protoSet[g.Name] {
			protoSet[g.Name] = true
			protocolNames = append(protocolNames, g.Name)
		}
	}
	for i := range model.Groups {
		var next []string
		for _, m := range model.Groups[i].Members {
			switch m {
			case "<%regionStrategyChain%>", "<%region_strategy_chain%>":
				next = append(next, regionNames...)
			case "<%protocolStrategyChain%>", "<%protocol_strategy_chain%>":
				next = append(next, protocolNames...)
			case "<%all_strategy_groups%>", "<%primary_strategy_chain%>":
				next = append(next, regionNames...)
				next = append(next, protocolNames...)
			default:
				next = append(next, m)
			}
		}
		model.Groups[i].Members = next
	}
}

func pruneInvalidMembers(model *UnifiedTemplateModel) {
	valid := make(map[string]bool)
	for _, p := range model.Proxies {
		if p != nil && p.Name != "" {
			valid[p.Name] = true
		}
	}
	for _, g := range model.Groups {
		valid[g.Name] = true
	}
	for _, tok := range []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS"} {
		valid[tok] = true
	}

	for i := range model.Groups {
		seen := make(map[string]bool)
		var next []string
		for _, m := range model.Groups[i].Members {
			if m == model.Groups[i].Name || !valid[m] || seen[m] {
				continue
			}
			seen[m] = true
			next = append(next, m)
		}
		model.Groups[i].Members = next
	}

	model.Groups = RemovePolicyGroupCycles(model.Groups,
		func(g TemplateGroup) string { return g.Name },
		func(g TemplateGroup) []string { return g.Members },
		func(g TemplateGroup, next []string) TemplateGroup {
			g.Members = next
			return g
		},
	)
}

func ensureDnsProxyGroup(model *UnifiedTemplateModel) {
	for _, g := range model.Groups {
		if g.Name == DNSProxyGroup {
			return
		}
	}
	var allNames, routableNames []string
	for _, p := range model.Proxies {
		if p == nil || p.Name == "" {
			continue
		}
		allNames = append(allNames, p.Name)
		if !IsInfoOnlyProxyIR(p) {
			routableNames = append(routableNames, p.Name)
		}
	}
	members := routableNames
	if len(members) == 0 {
		members = allNames
	}
	if len(members) == 0 {
		members = []string{"REJECT"}
	}
	model.Groups = append(model.Groups, TemplateGroup{
		Name:    DNSProxyGroup,
		Type:    "url-test",
		Members: members,
		Options: map[string]any{
			"url":       DefaultTestUrl,
			"interval":  600,
			"tolerance": 50,
			"lazy":      true,
		},
	})
}

func proxyOnlyMembers(members []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, m := range members {
		upper := strings.ToUpper(m)
		if upper == "DIRECT" || upper == "REJECT-DROP" || upper == "PASS" || m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func ensureAiPolicy(model *UnifiedTemplateModel) {
	var firstAiMembers, fallbackMembers []string
	foundAi := false
	foundMain := false
	for _, g := range model.Groups {
		isAi := iniAiGroupNameRe.MatchString(g.Name)
		if isAi && !foundAi {
			foundAi = true
			firstAiMembers = g.Members
		}
		if !isAi && !foundMain && iniMainGroupRe.MatchString(g.Name) {
			foundMain = true
			fallbackMembers = g.Members
		}
	}

	preferred := proxyOnlyMembers(firstAiMembers)
	fallback := proxyOnlyMembers(fallbackMembers)
	var nodeMembers []string
	for _, p := range model.Proxies {
		if p != nil && p.Name != "" {
			nodeMembers = append(nodeMembers, p.Name)
		}
	}
	var aiMembers []string
	seen := make(map[string]bool)
	addList := func(items []string) {
		for _, item := range items {
			if item != "" && !seen[item] {
				seen[item] = true
				aiMembers = append(aiMembers, item)
			}
		}
	}
	if len(preferred) > 0 {
		addList(preferred)
	} else {
		addList(fallback)
		if len(fallback) == 0 {
			addList(nodeMembers)
		}
	}
	nodeCandidates := aiMembers
	if len(nodeCandidates) == 0 {
		nodeCandidates = []string{"REJECT"}
	}

	for i := range model.Groups {
		if iniAiGroupNameRe.MatchString(model.Groups[i].Name) {
			m := proxyOnlyMembers(model.Groups[i].Members)
			if len(m) == 0 {
				m = []string{"REJECT"}
			}
			model.Groups[i].Members = m
		}
	}

	existing := make(map[string]bool, len(model.Groups))
	for _, g := range model.Groups {
		existing[g.Name] = true
	}
	if !existing["🤖 AI 自动"] {
		model.Groups = append(model.Groups, TemplateGroup{
			Name:    "🤖 AI 自动",
			Type:    "url-test",
			Members: append([]string(nil), nodeCandidates...),
			Options: map[string]any{"url": DefaultTestUrl, "interval": 300, "tolerance": 50, "lazy": true},
		})
		existing["🤖 AI 自动"] = true
	}
	if !existing["🤖 AI 故障转移"] {
		model.Groups = append(model.Groups, TemplateGroup{
			Name:    "🤖 AI 故障转移",
			Type:    "fallback",
			Members: append([]string(nil), nodeCandidates...),
			Options: map[string]any{"url": DefaultTestUrl, "interval": 300, "tolerance": 50, "lazy": true},
		})
		existing["🤖 AI 故障转移"] = true
	}
	if !existing["🤖 智能 AI"] {
		model.Groups = append(model.Groups, TemplateGroup{
			Name:    "🤖 智能 AI",
			Type:    "select",
			Members: []string{"🤖 AI 自动", "🤖 AI 故障转移"},
		})
		existing["🤖 智能 AI"] = true
	}
	for _, svc := range AIServiceRules {
		gName := "🤖 " + svc.Name
		if !existing[gName] {
			model.Groups = append(model.Groups, TemplateGroup{
				Name:    gName,
				Type:    "select",
				Members: []string{"🤖 AI 自动", "🤖 AI 故障转移"},
				Options: map[string]any{},
			})
			existing[gName] = true
		}
	}

	existingRules := make(map[string]bool, len(model.Rules))
	for _, r := range model.Rules {
		existingRules[ruleKey(r)] = true
	}
	for _, svc := range AIServiceRules {
		policy := "🤖 " + svc.Name
		for _, dom := range svc.Domains {
			k := "domain-suffix|" + dom + "|" + policy
			if !existingRules[k] {
				model.Rules = append(model.Rules, TemplateRule{
					Type:   "domain-suffix",
					Value:  dom,
					Policy: policy,
					Source: "inline",
				})
			}
		}
	}
}

// ApplySmartModelOptimizations runs filter resolution, DNS/AI/region group injection, placeholder expansion, and pruning.
func ApplySmartModelOptimizations(model *UnifiedTemplateModel) *UnifiedTemplateModel {
	if model == nil {
		return nil
	}
	resolveGroupFilters(model)

	if strings.TrimSpace(model.Settings.CustomDnsOverride) == "" {
		ensureDnsProxyGroup(model)
	}

	if model.Meta.InjectSmartGroups {
		ensureAiPolicy(model)

		var entries []RegionGroupNode
		for _, p := range model.Proxies {
			if p != nil && p.Name != "" {
				// Note: template-processor.ts intentionally passes { name, tag } WITHOUT metadata,
				// preserving region pattern fallback behavior.
				entries = append(entries, RegionGroupNode{Name: p.Name, Tag: p.Name})
			}
		}
		if len(entries) > 0 {
			regions := GroupNodeLinesByRegion(entries, model.Settings.RegionOverrides)
			for _, region := range regions {
				if hasEquivalentRegionGroup(model, region) {
					continue
				}
				model.Groups = append(model.Groups, TemplateGroup{
					Name:    region.Name,
					Type:    "url-test",
					Members: region.Tags,
					Options: map[string]any{
						"url":       DefaultTestUrl,
						"interval":  "300",
						"tolerance": "50",
						"lazy":      true,
					},
				})
			}
		}
	}

	expandMagicPlaceholders(model)

	if model.Meta.InjectSmartGroups {
		targetIdx := -1
		for i, g := range model.Groups {
			if iniMainSelectRe.MatchString(g.Name) {
				targetIdx = i
				break
			}
		}
		if targetIdx >= 0 && len(model.Groups[targetIdx].Members) == 0 {
			targetName := model.Groups[targetIdx].Name
			var available []string
			for _, g := range model.Groups {
				if g.Name != targetName && (g.Type == "url-test" || g.Type == "fallback") {
					available = append(available, g.Name)
				}
			}
			model.Groups[targetIdx].Members = append(model.Groups[targetIdx].Members, available...)
		}
	}

	dedupeGroupsByName(model)
	pruneInvalidMembers(model)
	pruneEmptyGroups(model)
	return model
}
