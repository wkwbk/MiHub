package subscription

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"gopkg.in/yaml.v3"
)

// --- Clash Renderer helpers & public API ---

var acl4ssrRootProviderFiles = map[string]bool{
	"apple": true, "banad": true, "baneasylist": true, "baneasylistchina": true,
	"baneasyprivacy": true, "banprogramad": true, "chinacompanyip": true, "chinadomain": true,
	"chinaip": true, "chinaipv6": true, "chinamedia": true, "download": true,
	"localareanetwork": true, "mjj": true, "proxylite": true, "proxygfwlist": true,
	"proxymedia": true, "unban": true,
}

var acl4ssrIpcidrProviderFiles = map[string]bool{
	"amazonip": true, "chinacompanyip": true, "chinaip": true, "chinaipv6": true, "netflixip": true,
}

var acl4ssrRootListOnlyFiles = map[string]bool{
	"localareanetwork": true, "banad": true, "banprogramad": true, "chinamedia": true,
	"proxymedia": true, "chinadomain": true, "download": true, "unban": true,
}

var (
	clashRulesetPathRe   = regexp.MustCompile(`(?i)/Clash/.*\.(list|txt)$`)
	clashRootListFileRe  = regexp.MustCompile(`(?i)/Clash/[^/]+\.(list|txt)$`)
	clashRulesetDirRe    = regexp.MustCompile(`(?i)/Clash/Ruleset/`)
	clashDirRe           = regexp.MustCompile(`(?i)/Clash/`)
	listOrTxtExtRe       = regexp.MustCompile(`(?i)\.(list|txt)$`)
	ruleSetExtRe         = regexp.MustCompile(`(?i)\.(yaml|yml|list|txt|conf|mrs)$`)
	yamlListTxtConfExtRe = regexp.MustCompile(`(?i)\.(yaml|yml|list|txt|conf)$`)
	nonAlnumRe           = regexp.MustCompile(`[^a-zA-Z0-9]`)
)

func stripGhProxyPrefix(sourceURL string) string {
	return strings.TrimPrefix(sourceURL, GhProxyBase)
}

func toClashRuleProviderUrl(sourceURL string) string {
	clean := stripGhProxyPrefix(sourceURL)
	if !strings.HasPrefix(strings.ToLower(clean), "http://") && !strings.HasPrefix(strings.ToLower(clean), "https://") {
		return sourceURL
	}
	u, err := url.Parse(clean)
	if err != nil {
		return sourceURL
	}
	var mirrorMatch []string
	if u.Hostname() == "cdn.jsdelivr.net" {
		mirrorMatch = jsDelivrMatchRe.FindStringSubmatch(u.Path)
	}
	var pathParts []string
	if mirrorMatch != nil {
		pathParts = append([]string{mirrorMatch[1], mirrorMatch[2], mirrorMatch[3]}, strings.Split(mirrorMatch[4], "/")...)
	} else {
		for _, seg := range strings.Split(u.Path, "/") {
			if seg != "" {
				pathParts = append(pathParts, seg)
			}
		}
	}
	isGithubRaw := strings.HasSuffix(strings.ToLower(u.Hostname()), "raw.githubusercontent.com")
	if !isGithubRaw && mirrorMatch == nil {
		return sourceURL
	}
	if len(pathParts) < 4 {
		return sourceURL
	}
	owner, repo := pathParts[0], pathParts[1]
	if strings.ToLower(owner) != "acl4ssr" || strings.ToLower(repo) != "acl4ssr" {
		return sourceURL
	}
	repoPath := "/" + strings.Join(pathParts[3:], "/")
	if !clashRulesetPathRe.MatchString(repoPath) {
		return sourceURL
	}
	segs := strings.Split(repoPath, "/")
	base := segs[len(segs)-1]
	fileName := listOrTxtExtRe.ReplaceAllString(base, "")
	if clashRootListFileRe.MatchString(repoPath) && acl4ssrRootListOnlyFiles[strings.ToLower(fileName)] {
		return sourceURL
	}
	var newPath string
	if clashRulesetDirRe.MatchString(repoPath) {
		newPath = clashRulesetDirRe.ReplaceAllString(repoPath, "/Clash/Providers/Ruleset/")
	} else if acl4ssrRootProviderFiles[strings.ToLower(fileName)] {
		newPath = clashDirRe.ReplaceAllString(repoPath, "/Clash/Providers/")
	} else {
		newPath = clashDirRe.ReplaceAllString(repoPath, "/Clash/Providers/Ruleset/")
	}
	newPath = listOrTxtExtRe.ReplaceAllString(newPath, ".yaml")
	if mirrorMatch != nil {
		return fmt.Sprintf("https://cdn.jsdelivr.net/gh/%s/%s@%s%s", owner, repo, mirrorMatch[3], newPath)
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s%s", owner, repo, pathParts[2], newPath)
}

func isMrsProviderUrl(providerURL string) bool {
	u, err := url.Parse(stripGhProxyPrefix(providerURL))
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".mrs")
}

func getRuleProviderBehavior(providerURL string) string {
	u, err := url.Parse(stripGhProxyPrefix(providerURL))
	if err != nil {
		return "classical"
	}
	p := u.Path
	if strings.HasSuffix(strings.ToLower(p), ".mrs") {
		if strings.Contains(strings.ToLower(p), "/geoip/") {
			return "ipcidr"
		}
		return "domain"
	}
	segs := strings.Split(p, "/")
	stem := yamlListTxtConfExtRe.ReplaceAllString(segs[len(segs)-1], "")
	if acl4ssrIpcidrProviderFiles[strings.ToLower(stem)] {
		return "ipcidr"
	}
	return "classical"
}

func mapClashGroupType(t string) string {
	n := strings.ToLower(strings.TrimSpace(t))
	switch n {
	case "url-test", "fallback", "load-balance", "select":
		return n
	default:
		return "select"
	}
}

func mapClashTemplateRule(rule TemplateRule, providerMap map[string]string) string {
	if rule.IsString {
		return rule.Raw
	}
	t := strings.ToUpper(rule.Type)
	if t == "" {
		return ""
	}
	extras := ""
	if len(rule.Extras) > 0 {
		extras = "," + strings.Join(rule.Extras, ",")
	}
	if t == "MATCH" || t == "FINAL" {
		return "MATCH," + rule.Policy
	}
	if t == "GEOIP" {
		v := rule.Value
		if v == "" {
			v = "CN"
		}
		return "GEOIP," + v + "," + rule.Policy + extras
	}
	if t == "RULE-SET" {
		pName := providerMap[rule.Value]
		if pName == "" {
			pName = rule.Value
		}
		return "RULE-SET," + pName + "," + rule.Policy + extras
	}
	return t + "," + rule.Value + "," + rule.Policy + extras
}

func sanitizeClashProxiesForOrderedOutput(irs []*core.NodeIR, stripEchFPConflict bool) []*OrderedMap {
	out := make([]*OrderedMap, 0, len(irs))
	tVal := true
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		m := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{
			StripMetadata:               true,
			StripEchFingerprintConflict: &stripEchFPConflict,
			ValidateClientFingerprint:   &tVal,
		})
		if m != nil {
			out = append(out, ClashProxyToOrderedMap(m))
		}
	}
	return out
}

// RenderClashFromTemplateModel renders a UnifiedTemplateModel to Clash/Mihomo YAML.
func RenderClashFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	if len(model.Extras.ChainProxy) > 0 {
		ApplyMihomoChainProxy(model, model.Meta.IsMeta)
	}

	ruleProviders := NewOrderedMap()
	ruleProviderMap := make(map[string]string)
	providerCounter := 0

	for _, rule := range model.Rules {
		if rule.IsString {
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t != "RULE-SET" || rule.Value == "" {
			continue
		}
		lowVal := strings.ToLower(rule.Value)
		if !strings.HasPrefix(lowVal, "http://") && !strings.HasPrefix(lowVal, "https://") {
			continue
		}
		providerURL := PinRemoteRuleUrl(toClashRuleProviderUrl(rule.Value), true, isChinaClient)
		if _, exists := ruleProviderMap[providerURL]; exists {
			continue
		}
		nameHint := "rs"
		if u, err := url.Parse(stripGhProxyPrefix(providerURL)); err == nil {
			segs := strings.Split(u.Path, "/")
			fn := ruleSetExtRe.ReplaceAllString(segs[len(segs)-1], "")
			if fn != "" {
				nameHint = strings.ToLower(nonAlnumRe.ReplaceAllString(fn, "_"))
			}
		}
		providerName := fmt.Sprintf("%s_%d", nameHint, providerCounter)
		providerCounter++
		ruleProviderMap[providerURL] = providerName

		usesText := listOrTxtExtRe.MatchString(providerURL)
		usesMrs := isMrsProviderUrl(providerURL)
		ext := "yaml"
		if usesText {
			ext = "list"
		} else if usesMrs {
			ext = "mrs"
		}
		p := NewOrderedMap(
			OrderedKV{"type", "http"},
			OrderedKV{"behavior", getRuleProviderBehavior(providerURL)},
			OrderedKV{"url", providerURL},
			OrderedKV{"path", fmt.Sprintf("./ruleset/%s.%s", providerName, ext)},
			OrderedKV{"interval", 86400},
		)
		if usesText {
			p.Set("format", "text")
		}
		if usesMrs {
			p.Set("format", "mrs")
		}
		ruleProviders.Set(providerName, p)
	}

	proxyProvidersMap, providerNames := BuildClashProxyProvidersMap(opts.ProxyProviders, model.Settings.Interval)
	publicProxies := sanitizeClashProxiesForOrderedOutput(model.Proxies, true)
	var listeners []*OrderedMap
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled {
		bindings := BuildMultiSocksBindings(model.Proxies, opts.MultiSocks)
		listeners = BuildMihomoSocksListeners(bindings)
		if opts.MultiSocks.Lite {
			liteCfg := BuildLiteMultiSocksClashConfig(
				publicProxies,
				listeners,
				opts.MultiSocks.Listen,
				[]OrderedKV{{"external-controller", "127.0.0.1:9090"}},
				model.Settings.ManagedConfigUrl,
			)
			y, _ := MarshalYAML(liteCfg, YAMLMarshalOpts{})
			return y
		}
	}

	var providerGroups []*OrderedMap
	var providerGroupNames []string
	if len(providerNames) > 0 {
		existingNames := make(map[string]bool, len(model.Groups))
		for _, g := range model.Groups {
			existingNames[g.Name] = true
		}
		for _, pName := range providerNames {
			gName := "📦 " + pName
			if existingNames[gName] {
				idx := 2
				for existingNames[fmt.Sprintf("%s-%d", gName, idx)] {
					idx++
				}
				gName = fmt.Sprintf("%s-%d", gName, idx)
			}
			existingNames[gName] = true
			providerGroupNames = append(providerGroupNames, gName)
			providerGroups = append(providerGroups, NewOrderedMap(
				OrderedKV{"name", gName},
				OrderedKV{"type", "select"},
				OrderedKV{"use", []string{pName}},
			))
		}
	}

	proxyGroups := make([]*OrderedMap, 0, len(model.Groups)+len(providerGroups))
	insertedProviderGroups := false
	for _, g := range model.Groups {
		if len(g.Members) == 0 && len(g.Filters) == 0 && len(providerNames) == 0 {
			continue
		}
		mappedType := mapClashGroupType(g.Type)
		isAuto := mappedType == "url-test" || mappedType == "fallback"
		filteredMembers := FilterAutoGroupMembers(mappedType, g.Members)
		attachProviderUse := len(providerNames) > 0 && (isAuto || mappedType == "load-balance" || len(g.Filters) > 0 ||
			g.Name == DNSProxyGroup || g.Name == DefaultAutoGroup || g.Name == DefaultFallbackGroup || g.Name == DefaultManualGroup)

		if len(providerGroupNames) > 0 && (g.Name == DefaultSelectGroup || g.Name == DefaultRelayGroup || g.Name == RelayCommonGroup) {
			filteredMembers = insertGroupMembersBeforeDirect(filteredMembers, providerGroupNames, DefaultManualGroup)
		}
		if attachProviderUse && len(publicProxies) == 0 {
			var next []string
			for _, m := range filteredMembers {
				if m != "DIRECT" && m != "REJECT" {
					next = append(next, m)
				}
			}
			filteredMembers = next
		}

		om := NewOrderedMap(
			OrderedKV{"name", g.Name},
			OrderedKV{"type", mappedType},
		)
		if len(filteredMembers) > 0 || !attachProviderUse {
			om.Set("proxies", filteredMembers)
		}
		if attachProviderUse {
			om.Set("use", append([]string(nil), providerNames...))
		}
		if len(g.Filters) > 0 {
			om.Set("filter", strings.Join(g.Filters, "|"))
		}
		// Match JS spread: ...groupOptions, ...(isAutoType && groupOptions.lazy === undefined ? { lazy: true } : {})
		if g.Options != nil {
			// Deterministic ordering of group options as parsed
			optKeys := make([]string, 0, len(g.Options))
			prefOpt := []string{"url", "interval", "tolerance", "lazy", "strategy"}
			seenOpt := make(map[string]bool)
			for _, pk := range prefOpt {
				if v, ok := g.Options[pk]; ok {
					optKeys = append(optKeys, pk)
					seenOpt[pk] = true
					_ = v
				}
			}
			var restOpt []string
			for k := range g.Options {
				if !seenOpt[k] {
					restOpt = append(restOpt, k)
				}
			}
			slices.Sort(restOpt)
			optKeys = append(optKeys, restOpt...)
			for _, k := range optKeys {
				om.Set(k, g.Options[k])
			}
		}
		if isAuto {
			if _, hasLazy := g.Options["lazy"]; !hasLazy {
				om.Set("lazy", true)
			}
		}
		proxyGroups = append(proxyGroups, om)
		if g.Name == DefaultManualGroup && len(providerGroups) > 0 && !insertedProviderGroups {
			proxyGroups = append(proxyGroups, providerGroups...)
			insertedProviderGroups = true
		}
	}
	if len(providerGroups) > 0 && !insertedProviderGroups {
		proxyGroups = append(proxyGroups, providerGroups...)
	}

	rules := make([]string, 0, len(model.Rules))
	for _, rawRule := range model.Rules {
		if !rawRule.IsString && strings.ToUpper(rawRule.Type) == "RULE-SET" && rawRule.Value != "" {
			r := rawRule
			r.Value = PinRemoteRuleUrl(toClashRuleProviderUrl(rawRule.Value), true, isChinaClient)
			if s := mapClashTemplateRule(r, ruleProviderMap); s != "" {
				rules = append(rules, s)
			}
			continue
		}
		if s := mapClashTemplateRule(rawRule, ruleProviderMap); s != "" {
			rules = append(rules, s)
		}
	}

	geoxOM := NewOrderedMap()
	for _, kv := range GeoxUrls {
		geoxOM.Set(kv[0], kv[1])
	}
	extraTop := []OrderedKV{
		{"external-controller", "127.0.0.1:9090"},
		{"geox-url", geoxOM},
	}
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled && opts.MultiSocks.Listen == "0.0.0.0" {
		extraTop = append(extraTop, OrderedKV{"allow-lan", true}, OrderedKV{"bind-address", "*"})
	}
	if len(listeners) > 0 {
		extraTop = append(extraTop, OrderedKV{"listeners", listeners})
	}

	sanitizeClashDialerProxyRefs(publicProxies, proxyGroups)
	dnsCfg := ResolveSafeDnsConfig(model.Settings.CustomDnsOverride, model.Settings.DnsMode, DNSProxyGroup)
	cfg := CreateBaseClashConfig(dnsCfg, publicProxies, proxyProvidersMap, proxyGroups, ruleProviders, rules, model.Settings.ManagedConfigUrl, extraTop...)
	y, _ := MarshalYAML(cfg, YAMLMarshalOpts{})
	return y
}

// RenderClashFromIniTemplate parses an INI template and renders Clash YAML.
func RenderClashFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	model := BuildOptimizedIniTemplateModel(templateText, nodeList, "clash", opts)
	return RenderClashFromTemplateModel(model, opts)
}

func normalizeYamlChainConfigs(parsed map[string]any) []ChainProxyConfig {
	rawDecl, ok := parsed["x-mihub-chain-proxy"]
	if !ok || rawDecl == nil {
		return nil
	}
	delete(parsed, "x-mihub-chain-proxy")
	var decls []any
	switch v := rawDecl.(type) {
	case []any:
		decls = v
	case map[string]any:
		decls = []any{v}
	}
	var out []ChainProxyConfig
	for _, el := range decls {
		m, ok := el.(map[string]any)
		if !ok || m == nil {
			continue
		}
		strOf := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
			return ""
		}
		out = append(out, ChainProxyConfig{
			Group:  strOf("group", "landing-group"),
			Entry:  strOf("entry", "entry-group"),
			Prefix: strOf("prefix", "clone-prefix"),
		})
	}
	return out
}

// RenderClashYamlProfileTemplate renders a full Clash YAML profile template with proxies, chain-proxy, & safe DNS.
func RenderClashYamlProfileTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(templateText), &parsed); err != nil || parsed == nil {
		return ""
	}
	chainConfigs := normalizeYamlChainConfigs(parsed)

	irs := resolveGeneratorNodeIRs(nodeList, opts, true)
	enableMeta := true
	if opts.IsMeta != nil {
		enableMeta = *opts.IsMeta
	}
	if len(chainConfigs) > 0 {
		var nextGroups []any
		irs, nextGroups = ApplyMihomoChainProxyToClashMap(parsed, irs, chainConfigs, enableMeta)
		if len(nextGroups) > 0 {
			parsed["proxy-groups"] = nextGroups
		}
	}

	expandClashYamlTemplatePlaceholders(parsed, irs, opts.FileName)

	var listeners []*OrderedMap
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled {
		listeners = BuildMihomoSocksListeners(BuildMultiSocksBindings(irs, opts.MultiSocks))
	}
	allowLan := opts.MultiSocks != nil && opts.MultiSocks.Enabled && opts.MultiSocks.Listen == "0.0.0.0"
	bindAddr := "127.0.0.1"
	if allowLan {
		bindAddr = "*"
	}

	rawDNS := strings.TrimSpace(opts.CustomDnsOverride)
	if rawDNS == "" {
		if dnsObj, ok := parsed["dns"].(map[string]any); ok && dnsObj != nil {
			if b, err := json.Marshal(dnsObj); err == nil {
				rawDNS = string(b)
			}
		}
	}
	safeDNS := ResolveSafeDnsConfig(rawDNS, opts.DnsMode, DNSProxyGroup)

	om := projectMapByKeyOrder(parsed, nil)
	om.Set("allow-lan", allowLan)
	om.Set("bind-address", bindAddr)
	om.Set("ipv6", false)
	if _, ok := parsed["unified-delay"]; !ok {
		om.Set("unified-delay", true)
	}
	if _, ok := parsed["tcp-concurrent"]; !ok {
		om.Set("tcp-concurrent", true)
	}
	if _, ok := parsed["geodata-mode"]; !ok {
		om.Set("geodata-mode", true)
	}
	if _, ok := parsed["geodata-loader"]; !ok {
		om.Set("geodata-loader", "memconservative")
	}
	geoxOM := NewOrderedMap()
	for _, kv := range GeoxUrls {
		geoxOM.Set(kv[0], kv[1])
	}
	if _, ok := parsed["geox-url"]; !ok {
		om.Set("geox-url", geoxOM)
	}
	om.Set("external-controller", "127.0.0.1:9090")
	om.Set("dns", safeDNS)
	publicProxies := sanitizeClashProxiesForOrderedOutput(irs, true)
	var groupOrdered []*OrderedMap
	if rawPG, ok := parsed["proxy-groups"].([]any); ok {
		for _, el := range rawPG {
			if gm, ok := el.(map[string]any); ok {
				groupOrdered = append(groupOrdered, ClashProxyToOrderedMap(gm))
			}
		}
	}
	sanitizeClashDialerProxyRefs(publicProxies, groupOrdered)
	om.Set("proxies", publicProxies)
	if proxyProvidersMap, _ := BuildClashProxyProvidersMap(opts.ProxyProviders, opts.Interval); proxyProvidersMap != nil && len(proxyProvidersMap.Entries) > 0 {
		if existingRaw, hasExisting := om.Get("proxy-providers"); hasExisting {
			if existingMap, ok := existingRaw.(map[string]any); ok && existingMap != nil {
				merged := projectMapByKeyOrder(existingMap, nil)
				for _, kv := range proxyProvidersMap.Entries {
					if _, dup := merged.Get(kv.Key); !dup {
						merged.Set(kv.Key, kv.Value)
					}
				}
				om.Set("proxy-providers", merged)
			} else {
				om.Set("proxy-providers", proxyProvidersMap)
			}
		} else {
			om.Set("proxy-providers", proxyProvidersMap)
		}
	}
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	y, _ := MarshalYAML(om, YAMLMarshalOpts{})
	return y
}

func expandClashYamlTemplatePlaceholders(parsed map[string]any, irs []*core.NodeIR, fileName string) {
	if parsed == nil {
		return
	}
	rawGroups, _ := parsed["proxy-groups"].([]any)
	tplGroups := make([]TemplateGroup, 0, len(rawGroups))
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		g := TemplateGroup{
			Name: fmt.Sprintf("%v", gm["name"]),
			Type: fmt.Sprintf("%v", gm["type"]),
		}
		if ps, ok := gm["proxies"].([]any); ok {
			for _, p := range ps {
				g.Members = append(g.Members, fmt.Sprintf("%v", p))
			}
		}
		tplGroups = append(tplGroups, g)
	}
	vars := BuildTemplateVariableValues(irs, tplGroups, fileName, "clash")

	// First pass: expand group names and proxies.
	expand := NewScalarTemplateExpander(vars)
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		if name, ok := gm["name"].(string); ok {
			gm["name"] = expand(name)
		}
		if ps, ok := gm["proxies"].([]any); ok {
			var next []any
			seen := make(map[string]bool)
			for _, p := range ps {
				s := fmt.Sprintf("%v", p)
				if expanded, matched := ExpandMemberListTemplateVar(s, vars); matched {
					for _, item := range expanded {
						if !seen[item] {
							seen[item] = true
							next = append(next, item)
						}
					}
				} else {
					val := expand(s)
					if val != "" && !seen[val] {
						seen[val] = true
						next = append(next, val)
					}
				}
			}
			gm["proxies"] = next
		}
	}

	if rules, ok := parsed["rules"].([]any); ok {
		var nextRules []any
		for _, r := range rules {
			s := fmt.Sprintf("%v", r)
			if strings.TrimSpace(s) == "<%rules%>" {
				for _, dr := range vars.DefaultRules {
					nextRules = append(nextRules, dr)
				}
			} else {
				nextRules = append(nextRules, expand(s))
			}
		}
		parsed["rules"] = nextRules
	}
}
