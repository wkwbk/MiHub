package subscription

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"gopkg.in/yaml.v3"
)

// --- Shadowrocket Config Renderer ---

// ShadowrocketClashSource holds the Clash-shaped structure used to render Shadowrocket .conf.
type ShadowrocketClashSource struct {
	Proxies       []*core.NodeIR
	ProxyGroups   []RegionPolicyGroup
	Rules         []TemplateRule
	RuleProviders map[string]struct {
		URL    string
		Format string
	}
	DNSDirectNameservers []string
}

var (
	srYoutubeAPIHosts    = map[string]bool{"youtube.googleapis.com": true, "youtubeembeddedplayer.googleapis.com": true, "youtubei.googleapis.com": true}
	srProtectedPolicyRe  = regexp.MustCompile(`(?i)(?:-|_|\s)US$|人工智能|(?:^|[^a-z])(ai|claude|openai|gemini|grok|mistral|deepseek|perplexity|copilot)(?:$|[^a-z])`)
	srReservedGroupRe    = regexp.MustCompile(`(?i)^(?:PROXY|DIRECT|REJECT|REJECT-DROP|PASS|COMPATIBLE)$`)
	srYoutubeRe          = regexp.MustCompile(`(?i)youtube`)
	srGoogleRe           = regexp.MustCompile(`(?i)google`)
	srDnsValidResolverRe = regexp.MustCompile(`(?i)^(?:https://|tls://|quic://|\d+\.\d+\.\d+\.\d+(?::\d+)?$)`)
	srDnsGroupRe         = regexp.MustCompile(`(?i)DNS.*出口`)
)

func isProtectedSRPolicy(name string) bool {
	return srProtectedPolicyRe.MatchString(name)
}

func parseSRRuleString(raw TemplateRule) (rType, value, policy string, extras []string, ok bool) {
	if !raw.IsString {
		pol := raw.Policy
		if pol == "" {
			pol = "DIRECT"
		}
		return strings.ToLower(raw.Type), raw.Value, pol, append([]string(nil), raw.Extras...), true
	}
	var parts []string
	for _, p := range strings.Split(raw.Raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) < 2 {
		return "", "", "", nil, false
	}
	t := strings.ToLower(parts[0])
	if t == "match" || t == "final" {
		return t, "", parts[1], parts[2:], true
	}
	pol := parts[1]
	if len(parts) > 2 {
		pol = parts[2]
	}
	var ext []string
	if len(parts) > 3 {
		ext = parts[3:]
	}
	return t, parts[1], pol, ext, true
}

func orderYouTubeApiRules(rules []TemplateRule) []TemplateRule {
	googleIdx := -1
	for i, r := range rules {
		if strings.ToLower(r.Type) == "domain-suffix" && r.Value == "googleapis.com" && srGoogleRe.MatchString(r.Policy) {
			googleIdx = i
			break
		}
	}
	if googleIdx < 0 {
		return rules
	}
	var ytRules []TemplateRule
	ytSet := make(map[int]bool)
	for i := googleIdx + 1; i < len(rules); i++ {
		r := rules[i]
		if strings.ToLower(r.Type) == "domain" && srYoutubeRe.MatchString(r.Policy) && srYoutubeAPIHosts[r.Value] {
			ytRules = append(ytRules, r)
			ytSet[i] = true
		}
	}
	if len(ytRules) == 0 {
		return rules
	}
	out := make([]TemplateRule, 0, len(rules))
	out = append(out, rules[:googleIdx]...)
	out = append(out, ytRules...)
	for i := googleIdx; i < len(rules); i++ {
		if !ytSet[i] {
			out = append(out, rules[i])
		}
	}
	return out
}

var (
	srResolverHashRe = regexp.MustCompile(`#.*$`)
	srResolverUDPRe  = regexp.MustCompile(`(?i)^udp://`)
)

func resolveSRDirectResolvers(rawList []string) []string {
	var cleaned []string
	for _, v := range rawList {
		c := strings.TrimSpace(srResolverUDPRe.ReplaceAllString(srResolverHashRe.ReplaceAllString(v, ""), ""))
		if srDnsValidResolverRe.MatchString(c) {
			cleaned = append(cleaned, c)
		}
	}
	if len(cleaned) > 0 {
		return cleaned
	}
	return []string{"https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query"}
}

// RenderShadowrocketConfigFromClash renders a Shadowrocket native INI .conf from a Clash-like source.
func RenderShadowrocketConfigFromClash(source ShadowrocketClashSource, opts BuiltinGeneratorOptions) string {
	interval := opts.Interval
	if interval <= 0 {
		interval = 86400
	}
	compactNames := true
	if opts.CompactNames != nil {
		compactNames = *opts.CompactNames
	}

	var parsedRules []TemplateRule
	for _, rawRule := range source.Rules {
		if rt, val, pol, ext, ok := parseSRRuleString(rawRule); ok {
			parsedRules = append(parsedRules, TemplateRule{Type: rt, Value: val, Policy: pol, Extras: ext})
		}
	}
	sortedProxies := SortShadowrocketProxies(source.Proxies, opts.PreferredProxyKeys)

	groupNames := make([]string, 0, len(source.ProxyGroups))
	for _, g := range source.ProxyGroups {
		if g.Name != "" {
			groupNames = append(groupNames, g.Name)
		}
	}
	targetProxyNames := ShadowrocketProxyNames(sortedProxies, groupNames, compactNames)
	aliases := make(map[string]string)
	for i, ir := range sortedProxies {
		if ir != nil && ir.Name != "" {
			aliases[ir.Name] = targetProxyNames[i]
		}
	}
	occupied := make(map[string]bool)
	for _, n := range targetProxyNames {
		occupied[n] = true
	}
	for _, n := range groupNames {
		occupied[n] = true
	}
	for _, orig := range groupNames {
		if srReservedGroupRe.MatchString(orig) {
			alias := "MiHub " + orig
			if strings.EqualFold(orig, "proxy") {
				alias = "MiHub 默认代理"
			}
			for occupied[alias] {
				alias += " 2"
			}
			aliases[orig] = alias
			occupied[alias] = true
			continue
		}
		clean := srScalar(orig)
		if clean != orig {
			alias := clean
			if alias == "" {
				alias = "Group"
			}
			for occupied[alias] {
				alias += " 2"
			}
			aliases[orig] = alias
			occupied[alias] = true
		}
	}

	resolvePolicy := func(val string) string {
		if a, ok := aliases[val]; ok {
			return a
		}
		return srPolicyName(val)
	}

	var proxyLines, wireguardSections []string
	validOrigProxyNames := make(map[string]bool)
	for i, ir := range sortedProxies {
		rendered := BuildShadowrocketProxyFromIR(ir, targetProxyNames[i])
		if rendered == nil {
			continue
		}
		proxyLines = append(proxyLines, rendered.ProxyLine)
		if rendered.WireguardSection != "" {
			wireguardSections = append(wireguardSections, rendered.WireguardSection)
		}
		if ir != nil && ir.Name != "" {
			validOrigProxyNames[ir.Name] = true
		}
	}

	primaryDnsGroup := ""
	for _, g := range source.ProxyGroups {
		if srDnsGroupRe.MatchString(g.Name) {
			primaryDnsGroup = g.Name
			break
		}
	}
	if primaryDnsGroup == "" {
		for _, g := range source.ProxyGroups {
			if isProtectedSRPolicy(g.Name) {
				primaryDnsGroup = g.Name
				break
			}
		}
	}
	if primaryDnsGroup == "" && len(groupNames) > 0 {
		primaryDnsGroup = groupNames[0]
	}

	foreignDNS := "https://1.1.1.1/dns-query,https://8.8.8.8/dns-query"
	if primaryDnsGroup != "" {
		enc := url.QueryEscape(resolvePolicy(primaryDnsGroup))
		// url.QueryEscape uses '+' for spaces whereas JS encodeURIComponent uses '%20'
		enc = strings.ReplaceAll(enc, "+", "%20")
		foreignDNS = fmt.Sprintf("https://1.1.1.1/dns-query#proxy=%s,https://8.8.8.8/dns-query#proxy=%s", enc, enc)
	}
	directDNSList := resolveSRDirectResolvers(source.DNSDirectNameservers)

	var sections []string
	if opts.ManagedConfigUrl != "" {
		sections = append(sections, fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false", opts.ManagedConfigUrl, interval))
	}
	sections = append(sections,
		"# MiHub native Shadowrocket configuration",
		"[General]",
		"ipv6 = false",
		"prefer-ipv6 = false",
		"dns-direct-system = false",
		"dns-server = "+foreignDNS,
		"direct-dns-server = "+strings.Join(directDNSList, ","),
		"proxy-dns-server = "+strings.Join(directDNSList, ","),
		"fallback-dns-server = "+foreignDNS,
		"udp-policy-not-supported-behaviour = REJECT",
		"",
		"[Proxy]",
		"DIRECT = direct",
	)
	sections = append(sections, proxyLines...)
	sections = append(sections, "")
	if len(wireguardSections) > 0 {
		sections = append(sections, wireguardSections...)
		sections = append(sections, "")
	}

	// [Proxy Group]
	sections = append(sections, "[Proxy Group]")
	ranks := make(map[string]int, len(sortedProxies))
	for i, p := range sortedProxies {
		if p != nil {
			ranks[p.Name] = i
		}
	}
	priorityOrder := []string{"OpenAI-US", "Claude-US", "Gemini-US", "Google-US", "PROXY", DefaultSelectGroup, DefaultRelayGroup}
	groupRank := func(name string) int {
		for idx, po := range priorityOrder {
			if po == name {
				return idx
			}
		}
		return len(priorityOrder)
	}
	validGroupSet := make(map[string]bool, len(groupNames))
	for _, n := range groupNames {
		validGroupSet[n] = true
	}
	orderedGroups := append([]RegionPolicyGroup(nil), source.ProxyGroups...)
	slices.SortStableFunc(orderedGroups, func(a, b RegionPolicyGroup) int {
		return cmp.Compare(groupRank(a.Name), groupRank(b.Name))
	})

	for _, group := range orderedGroups {
		if group.Name == "" {
			continue
		}
		rawType := strings.ToLower(strings.TrimSpace(group.Type))
		if rawType == "" {
			rawType = "select"
		}
		srType := "select"
		if rawType == "url-test" || rawType == "load-balance" {
			srType = "url-test"
		} else if rawType == "fallback" {
			srType = "fallback"
		}

		var members []string
		for _, m := range group.Proxies {
			if m == "" {
				continue
			}
			up := strings.ToUpper(m)
			if up == "DIRECT" || up == "REJECT" || up == "REJECT-DROP" || up == "PASS" {
				if srType == "select" {
					members = append(members, m)
				}
				continue
			}
			if validOrigProxyNames[m] || validGroupSet[m] {
				members = append(members, m)
			}
		}
		rankOfMember := func(m string) int {
			if r, ok := ranks[m]; ok {
				return r
			}
			return 10000
		}
		slices.SortStableFunc(members, func(a, b string) int {
			return cmp.Compare(rankOfMember(a), rankOfMember(b))
		})
		if len(members) == 0 {
			if isProtectedSRPolicy(group.Name) {
				members = []string{"REJECT"}
			} else {
				members = []string{"DIRECT"}
			}
		}

		hiddenVal := 0
		if group.Hidden != nil && *group.Hidden {
			hiddenVal = 1
		}
		extras := []string{fmt.Sprintf("hidden=%d", hiddenVal)}
		if srType == "select" && len(members) > 0 {
			extras = append(extras, "policy-select-name="+resolvePolicy(members[0]))
		}
		if srType == "url-test" || srType == "fallback" {
			u := group.Url
			if u == "" {
				u = DefaultTestUrl
			}
			iv := 300
			if group.Interval != nil {
				if n, err := strconv.Atoi(fmt.Sprintf("%v", group.Interval)); err == nil && n > 0 {
					iv = n
				}
			}
			extras = append(extras, "url="+srScalar(u), fmt.Sprintf("interval=%d", iv))
			if group.Tolerance != nil {
				tol := 50
				if n, err := strconv.Atoi(fmt.Sprintf("%v", group.Tolerance)); err == nil && n != 0 {
					tol = n
				}
				extras = append(extras, fmt.Sprintf("tolerance=%d", tol))
			}
		}
		if group.Timeout != nil {
			if tf, err := strconv.ParseFloat(fmt.Sprintf("%v", group.Timeout), 64); err == nil {
				to := int(math.Ceil(tf / 1000.0))
				if to < 1 {
					to = 1
				}
				extras = append(extras, fmt.Sprintf("timeout=%d", to))
			}
		}

		resolvedMembers := make([]string, len(members))
		for i, m := range members {
			resolvedMembers[i] = resolvePolicy(m)
		}
		sections = append(sections, fmt.Sprintf("%s = %s, %s, %s", resolvePolicy(group.Name), srType, strings.Join(resolvedMembers, ", "), strings.Join(extras, ", ")))
	}

	// [Rule]
	sections = append(sections, "", "[Rule]")
	var renderedRules []string
	for _, rule := range orderYouTubeApiRules(parsedRules) {
		rType := strings.ToLower(rule.Type)
		if rType == "" || strings.HasPrefix(rType, "process-") {
			continue
		}
		val := rule.Value
		if rType == "rule-set" {
			prov, hasProv := source.RuleProviders[val]
			if hasProv && (prov.Format == "mrs" || strings.HasSuffix(strings.ToLower(prov.URL), ".mrs")) {
				continue
			}
			if !hasProv && strings.HasSuffix(strings.ToLower(val), ".mrs") {
				continue
			}
			if hasProv && prov.URL != "" {
				val = PinRemoteRuleUrl(prov.URL, true, opts.IsChinaClient)
			} else if strings.HasPrefix(strings.ToLower(val), "http://") || strings.HasPrefix(strings.ToLower(val), "https://") {
				val = PinRemoteRuleUrl(val, true, opts.IsChinaClient)
			} else {
				continue
			}
		}
		rawPolicy := rule.Policy
		if rawPolicy == "" {
			rawPolicy = "DIRECT"
		}
		useSelectedProxy := false
		var filteredExtras []string
		hasForceRemoteDNS := false
		for _, ext := range rule.Extras {
			if ext == "use-selected-proxy" {
				useSelectedProxy = true
				continue
			}
			if ext == "force-remote-dns" {
				hasForceRemoteDNS = true
			}
			filteredExtras = append(filteredExtras, ext)
		}
		if (rType == "domain" || rType == "domain-suffix" || rType == "domain-keyword") &&
			(isProtectedSRPolicy(rawPolicy) || srYoutubeRe.MatchString(rawPolicy)) && !hasForceRemoteDNS {
			filteredExtras = append(filteredExtras, "force-remote-dns")
		}
		outPolicy := ""
		if useSelectedProxy {
			outPolicy = "PROXY"
		} else if up := strings.ToUpper(rawPolicy); up == "DIRECT" || up == "REJECT" || up == "REJECT-DROP" || up == "PASS" {
			outPolicy = up
		} else {
			outPolicy = resolvePolicy(rawPolicy)
		}

		if rType == "match" || rType == "final" {
			renderedRules = append(renderedRules, "FINAL,"+outPolicy)
		} else if rType == "geoip" {
			gv := val
			if gv == "" {
				gv = "CN"
			}
			row := append([]string{"GEOIP", srScalar(gv), outPolicy}, filteredExtras...)
			renderedRules = append(renderedRules, strings.Join(row, ","))
		} else {
			row := append([]string{strings.ToUpper(rType), srScalar(val), outPolicy}, filteredExtras...)
			renderedRules = append(renderedRules, strings.Join(row, ","))
		}
	}

	if len(renderedRules) == 0 {
		fb := "DIRECT"
		if len(groupNames) > 0 {
			fb = resolvePolicy(groupNames[0])
		}
		renderedRules = append(renderedRules, "FINAL,"+fb)
	}

	if len(opts.RuleBundle) > 0 {
		hasProxyGroup := false
		managedName := resolvePolicy(DefaultSelectGroup)
		for _, gn := range groupNames {
			if gn == "PROXY" {
				hasProxyGroup = true
				managedName = resolvePolicy("PROXY")
				break
			}
			if gn == DefaultSelectGroup {
				hasProxyGroup = true
			}
		}
		if hasProxyGroup {
			existingKeys := make(map[string]bool, len(renderedRules))
			finalIdx := -1
			for i, line := range renderedRules {
				if finalIdx < 0 && strings.HasPrefix(strings.ToUpper(line), "FINAL,") {
					finalIdx = i
				}
				segs := strings.SplitN(line, ",", 3)
				if len(segs) >= 2 {
					existingKeys[segs[0]+","+segs[1]] = true
				}
			}
			if bundledText := FormatShadowrocketRuleBundle(opts.RuleBundle, managedName, existingKeys); bundledText != "" {
				if finalIdx >= 0 {
					rear := append([]string{bundledText}, renderedRules[finalIdx:]...)
					renderedRules = append(renderedRules[:finalIdx], rear...)
				} else {
					renderedRules = append(renderedRules, bundledText)
				}
			}
		}
	}

	sections = append(sections, renderedRules...)
	return strings.Join(sections, "\n") + "\n"
}

// RenderShadowrocketFromTemplateModel renders a UnifiedTemplateModel to Shadowrocket INI .conf.
func RenderShadowrocketFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	if len(model.Extras.ChainProxy) > 0 {
		ApplyMihomoChainProxy(model, false)
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	ruleProviders := make(map[string]struct {
		URL    string
		Format string
	})
	ruleProviderMap := make(map[string]string)
	providerCounter := 0
	for _, r := range model.Rules {
		if r.IsString {
			continue
		}
		if strings.ToUpper(r.Type) != "RULE-SET" || r.Value == "" {
			continue
		}
		lv := strings.ToLower(r.Value)
		if !strings.HasPrefix(lv, "http://") && !strings.HasPrefix(lv, "https://") {
			continue
		}
		provURL := PinRemoteRuleUrl(r.Value, true, isChinaClient)
		if _, exists := ruleProviderMap[provURL]; exists {
			continue
		}
		pName := fmt.Sprintf("sr_rs_%d", providerCounter)
		providerCounter++
		ruleProviderMap[provURL] = pName
		ruleProviders[pName] = struct {
			URL    string
			Format string
		}{URL: provURL, Format: "text"}
	}

	groups := make([]RegionPolicyGroup, 0, len(model.Groups))
	for _, g := range model.Groups {
		if len(g.Members) == 0 && len(g.Filters) == 0 {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(g.Type))
		if t == "" {
			t = "select"
		}
		rpg := RegionPolicyGroup{
			Name:    g.Name,
			Type:    t,
			Proxies: append([]string(nil), g.Members...),
		}
		if g.Options != nil {
			if u, ok := g.Options["url"].(string); ok {
				rpg.Url = u
			}
			if iv, ok := g.Options["interval"]; ok {
				rpg.Interval = iv
			}
			if tol, ok := g.Options["tolerance"]; ok {
				rpg.Tolerance = tol
			}
			if to, ok := g.Options["timeout"]; ok {
				rpg.Timeout = to
			}
		}
		groups = append(groups, rpg)
	}

	rules := make([]TemplateRule, 0, len(model.Rules))
	for _, r := range model.Rules {
		if !r.IsString && strings.ToUpper(r.Type) == "RULE-SET" && r.Value != "" {
			provURL := PinRemoteRuleUrl(r.Value, true, isChinaClient)
			mapped := provURL
			if pName, ok := ruleProviderMap[provURL]; ok {
				mapped = pName
			}
			cp := r
			cp.Value = mapped
			rules = append(rules, cp)
		} else {
			rules = append(rules, r)
		}
	}

	src := ShadowrocketClashSource{
		Proxies:       model.Proxies,
		ProxyGroups:   groups,
		Rules:         rules,
		RuleProviders: ruleProviders,
	}
	nextOpts := opts
	if model.Settings.ManagedConfigUrl != "" {
		nextOpts.ManagedConfigUrl = model.Settings.ManagedConfigUrl
	}
	if model.Settings.Interval > 0 {
		nextOpts.Interval = model.Settings.Interval
	}
	nextOpts.IsChinaClient = isChinaClient
	return RenderShadowrocketConfigFromClash(src, nextOpts)
}

// RenderShadowrocketFromClashYAML adapts a rendered Clash YAML profile into Shadowrocket INI output.
func RenderShadowrocketFromClashYAML(clashYAML, nodeList string, opts BuiltinGeneratorOptions) string {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(clashYAML), &parsed); err != nil || parsed == nil {
		return ""
	}
	lines := ParseNodeURLLines(nodeList, false)
	irs := core.ParseURLsToNodeIRs(lines, core.BatchParseOptions{
		AddFlagEmoji:   opts.AddFlagEmoji,
		EnableUDP:      opts.EnableUdp,
		EnableTFO:      opts.EnableTfo,
		SkipCertVerify: boolVal(opts.SkipCertVerify),
	})
	DeduplicateNamesCollisionFreeIR(irs)

	var groups []RegionPolicyGroup
	if rawGroups, ok := parsed["proxy-groups"].([]any); ok {
		for _, el := range rawGroups {
			gm, ok := el.(map[string]any)
			if !ok || gm == nil {
				continue
			}
			gName := strings.TrimSpace(fmt.Sprintf("%v", gm["name"]))
			if gName == "" || gm["name"] == nil {
				continue
			}
			gType := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", gm["type"])))
			if gType == "" || gm["type"] == nil {
				gType = "select"
			}
			var proxies []string
			if arr, ok := gm["proxies"].([]any); ok {
				for _, p := range arr {
					if s := strings.TrimSpace(fmt.Sprintf("%v", p)); s != "" {
						proxies = append(proxies, s)
					}
				}
			}
			var hidden *bool
			if h, ok := gm["hidden"].(bool); ok {
				hidden = &h
			}
			var gURL string
			if u, ok := gm["url"].(string); ok {
				gURL = u
			}
			groups = append(groups, RegionPolicyGroup{
				Name:      gName,
				Type:      gType,
				Proxies:   proxies,
				Url:       gURL,
				Interval:  gm["interval"],
				Tolerance: gm["tolerance"],
				Timeout:   gm["timeout"],
				Hidden:    hidden,
			})
		}
	}

	ruleProviders := make(map[string]struct {
		URL    string
		Format string
	})
	if rawRP, ok := parsed["rule-providers"].(map[string]any); ok {
		for k, v := range rawRP {
			if rm, ok := v.(map[string]any); ok && rm != nil {
				u, _ := rm["url"].(string)
				f, _ := rm["format"].(string)
				ruleProviders[k] = struct {
					URL    string
					Format string
				}{URL: u, Format: f}
			}
		}
	}

	var rules []TemplateRule
	if rawRules, ok := parsed["rules"].([]any); ok {
		for _, el := range rawRules {
			if s := strings.TrimSpace(fmt.Sprintf("%v", el)); s != "" {
				if rt, val, pol, ext, ok := parseSRRuleString(TemplateRule{IsString: true, Raw: s}); ok {
					rules = append(rules, TemplateRule{Type: rt, Value: val, Policy: pol, Extras: ext})
				}
			}
		}
	}

	var directDNS []string
	if dnsMap, ok := parsed["dns"].(map[string]any); ok && dnsMap != nil {
		if arr, ok := dnsMap["direct-nameserver"].([]any); ok {
			for _, d := range arr {
				if s := strings.TrimSpace(fmt.Sprintf("%v", d)); s != "" {
					directDNS = append(directDNS, s)
				}
			}
		}
	}

	return RenderShadowrocketConfigFromClash(ShadowrocketClashSource{
		Proxies:              irs,
		ProxyGroups:          groups,
		Rules:                rules,
		RuleProviders:        ruleProviders,
		DNSDirectNameservers: directDNS,
	}, opts)
}
