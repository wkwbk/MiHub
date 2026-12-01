package subscription

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/wkwbk/MiSub-Go/internal/core"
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
	clashRulesetPathRe     = regexp.MustCompile(`(?i)/Clash/.*\.(list|txt)$`)
	clashRootListFileRe    = regexp.MustCompile(`(?i)/Clash/[^/]+\.(list|txt)$`)
	clashRulesetDirRe      = regexp.MustCompile(`(?i)/Clash/Ruleset/`)
	clashDirRe             = regexp.MustCompile(`(?i)/Clash/`)
	listOrTxtExtRe         = regexp.MustCompile(`(?i)\.(list|txt)$`)
	ruleSetExtRe           = regexp.MustCompile(`(?i)\.(yaml|yml|list|txt|conf|mrs)$`)
	yamlListTxtConfExtRe   = regexp.MustCompile(`(?i)\.(yaml|yml|list|txt|conf)$`)
	nonAlnumRe             = regexp.MustCompile(`[^a-zA-Z0-9]`)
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

	proxyGroups := make([]*OrderedMap, 0, len(model.Groups))
	for _, g := range model.Groups {
		if len(g.Members) == 0 && len(g.Filters) == 0 {
			continue
		}
		mappedType := mapClashGroupType(g.Type)
		isAuto := mappedType == "url-test" || mappedType == "fallback"
		om := NewOrderedMap(
			OrderedKV{"name", g.Name},
			OrderedKV{"type", mappedType},
			OrderedKV{"proxies", FilterAutoGroupMembers(mappedType, g.Members)},
		)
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
			sort.Strings(restOpt)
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

	dnsCfg := ResolveSafeDnsConfig(model.Settings.CustomDnsOverride, model.Settings.DnsMode, DNSProxyGroup, opts.SubscriptionDnsPolicies)
	cfg := CreateBaseClashConfig(dnsCfg, publicProxies, proxyGroups, ruleProviders, rules, model.Settings.ManagedConfigUrl, extraTop...)
	y, _ := MarshalYAML(cfg, YAMLMarshalOpts{})
	return y
}

// RenderClashFromIniTemplate parses an INI template and renders Clash YAML.
func RenderClashFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	model := BuildOptimizedIniTemplateModel(templateText, nodeList, "clash", opts)
	return RenderClashFromTemplateModel(model, opts)
}

// --- Sing-Box Template Renderer ---

var clashListToSingboxSRS = map[string]struct {
	geosite []string
	geoip   []string
}{
	"localareanetwork": {geosite: []string{"private"}, geoip: []string{"private"}},
	"banad":            {geosite: []string{"category-ads-all"}},
	"banprogramad":     {geosite: []string{"category-ads-all"}},
	"telegram":         {geosite: []string{"telegram"}, geoip: []string{"telegram"}},
	"openai":           {geosite: []string{"openai"}},
	"claude":           {geosite: []string{"anthropic"}},
	"ai":               {geosite: []string{"category-ai-!cn"}},
	"youtube":          {geosite: []string{"youtube"}},
	"netflix":          {geosite: []string{"netflix"}, geoip: []string{"netflix"}},
	"steam":            {geosite: []string{"steam"}},
	"steamcn":          {geosite: []string{"steam@cn"}},
	"epic":             {geosite: []string{"epicgames"}},
	"sony":             {geosite: []string{"sony"}},
	"proxygfwlist":     {geosite: []string{"geolocation-!cn"}},
	"proxylite":        {geosite: []string{"geolocation-!cn"}},
	"proxymedia":       {geosite: []string{"category-entertainment@!cn"}},
	"chinadomain":      {geosite: []string{"cn"}},
	"chinamedia":       {geosite: []string{"category-entertainment@cn"}},
	"apple":            {geosite: []string{"apple"}},
	"microsoft":        {geosite: []string{"microsoft"}},
	"onedrive":         {geosite: []string{"onedrive"}},
	"bing":             {geosite: []string{"bing"}},
	"googlecn":         {geosite: []string{"google@cn"}},
	"googlefcm":        {geosite: []string{"google"}},
	"google":           {geosite: []string{"google"}},
	"bilibili":         {geosite: []string{"bilibili"}},
	"bilibilihmt":      {geosite: []string{"bilibili"}},
	"bahamut":          {geosite: []string{"bahamut"}},
	"neteasemusic":     {geosite: []string{"netease"}},
	"nintendo":         {geosite: []string{"nintendo"}},
	"origin":           {geosite: []string{"ea"}},
	"github":           {geosite: []string{"github"}},
	"playstore":        {geosite: []string{"google-play"}},
	"chinacompanyip":   {geoip: []string{"cn"}},
	"chinaip":          {geoip: []string{"cn"}},
	"chinaipv6":        {geoip: []string{"cn"}},
	"cloudflarecidr":   {geoip: []string{"cloudflare"}},
}

func extractPathname(rawURL string) string {
	clean := strings.TrimSpace(stripGhProxyPrefix(rawURL))
	if clean == "" {
		return ""
	}
	if u, err := url.Parse(clean); err == nil {
		return u.Path
	}
	clean = strings.SplitN(clean, "#", 2)[0]
	clean = strings.SplitN(clean, "?", 2)[0]
	return clean
}

func resolveRemoteRuleSetForSingbox(rawURL, policy string, isChinaClient bool) (tags []string, ruleSets []SingboxRuleSetDef, ok bool) {
	pathname := extractPathname(rawURL)
	lowPath := strings.ToLower(pathname)
	if strings.HasSuffix(lowPath, ".srs") {
		tag := sanitizeSingboxTag(policy + "_" + rawURL)
		return []string{tag}, []SingboxRuleSetDef{{
			Tag: tag, Type: "remote", Format: "binary",
			Url: PinRemoteRuleUrl(rawURL, true, isChinaClient), UpdateInterval: "24h",
		}}, true
	}
	if strings.HasSuffix(lowPath, ".json") {
		tag := sanitizeSingboxTag(policy + "_" + rawURL)
		return []string{tag}, []SingboxRuleSetDef{{
			Tag: tag, Type: "remote", Format: "source",
			Url: PinRemoteRuleUrl(rawURL, true, isChinaClient), UpdateInterval: "24h",
		}}, true
	}
	if yamlListTxtConfExtRe.MatchString(pathname) {
		segs := strings.Split(pathname, "/")
		stem := strings.ToLower(yamlListTxtConfExtRe.ReplaceAllString(segs[len(segs)-1], ""))
		mapping, exists := clashListToSingboxSRS[stem]
		if !exists {
			return nil, nil, false
		}
		for _, site := range mapping.geosite {
			tag := "geosite-" + site
			tags = append(tags, tag)
			ruleSets = append(ruleSets, SingboxRuleSetDef{
				Tag: tag, Type: "remote", Format: "binary",
				Url: PinRemoteRuleUrl(SingGeositeBase+"/geosite-"+site+".srs", true, isChinaClient), UpdateInterval: "24h",
			})
		}
		for _, ip := range mapping.geoip {
			tag := "geoip-" + ip
			tags = append(tags, tag)
			ruleSets = append(ruleSets, SingboxRuleSetDef{
				Tag: tag, Type: "remote", Format: "binary",
				Url: ResolveSingboxGeoipRuleSetUrl(ip, isChinaClient), UpdateInterval: "24h",
			})
		}
		return tags, ruleSets, len(tags) > 0
	}
	tag := sanitizeSingboxTag(policy + "_" + rawURL)
	return []string{tag}, []SingboxRuleSetDef{{
		Tag: tag, Type: "remote", Format: "source",
		Url: PinRemoteRuleUrl(rawURL, true, isChinaClient), UpdateInterval: "24h",
	}}, true
}

// GetSingboxDnsRuleSet returns the singbox geosite-cn rule_set required by DNS routing.
func GetSingboxDnsRuleSet(isChinaClient bool) SingboxRuleSetDef {
	return SingboxRuleSetDef{
		Tag:            SingboxCNRuleSet,
		Type:           "remote",
		Format:         "binary",
		Url:            PinRemoteRuleUrl(SingGeositeBase+"/"+SingboxCNRuleSet+".srs", true, isChinaClient),
		UpdateInterval: "24h",
	}
}

// RenderSingboxFromTemplateModel renders a UnifiedTemplateModel into Sing-Box JSON.
func RenderSingboxFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	useHttpClients := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)
	allowSnell := !IsSingboxBefore114(opts.UserAgent, opts.SearchParams)

	var proxyOutbounds, endpoints []*OrderedMap
	skippedTags := make(map[string]bool)
	for _, ir := range model.Proxies {
		if ir == nil {
			continue
		}
		if ep := BuildSingboxEndpointFromIR(ir); ep != nil {
			endpoints = append(endpoints, ep)
			continue
		}
		if ob := BuildSingboxOutboundFromIR(ir, allowSnell); ob != nil {
			proxyOutbounds = append(proxyOutbounds, ob)
		} else if ir.Name != "" {
			skippedTags[sanitizeSingboxTag(ir.Name)] = true
		}
	}
	for _, item := range append(append([]*OrderedMap(nil), proxyOutbounds...), endpoints...) {
		if t, ok := item.Get("tag"); ok {
			delete(skippedTags, fmt.Sprintf("%v", t))
		}
	}

	type candGroup struct {
		g          TemplateGroup
		tag        string
		mappedType string
		outbounds  []string
	}
	var cands []*candGroup
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		mt := "selector"
		if strings.ToLower(g.Type) == "url-test" {
			mt = "urltest"
		}
		var filtered []string
		for _, m := range g.Members {
			if !skippedTags[m] && !skippedTags[sanitizeSingboxTag(m)] {
				filtered = append(filtered, m)
			}
		}
		cands = append(cands, &candGroup{
			g:          g,
			tag:        sanitizeSingboxTag(g.Name),
			mappedType: mt,
			outbounds:  FilterAutoGroupMembers(mt, filtered),
		})
	}
	dropped := make(map[string]bool)
	changed := true
	for changed {
		changed = false
		for _, item := range cands {
			if dropped[item.tag] {
				continue
			}
			var next []string
			for _, m := range item.outbounds {
				if !dropped[m] && !dropped[sanitizeSingboxTag(m)] {
					next = append(next, m)
				}
			}
			item.outbounds = next
			if item.mappedType == "urltest" && len(next) == 0 {
				dropped[item.tag] = true
				changed = true
			}
		}
	}
	var groupOutbounds []*OrderedMap
	for _, item := range cands {
		if dropped[item.tag] {
			continue
		}
		obs := item.outbounds
		if item.mappedType == "selector" && len(obs) == 0 {
			obs = []string{"DIRECT"}
		}
		om := NewOrderedMap(
			OrderedKV{"tag", item.tag},
			OrderedKV{"type", item.mappedType},
			OrderedKV{"outbounds", obs},
		)
		if item.mappedType == "urltest" {
			u := DefaultTestUrl
			if v, ok := item.g.Options["url"]; ok && fmt.Sprintf("%v", v) != "" {
				u = fmt.Sprintf("%v", v)
			}
			iv := "300"
			if v, ok := item.g.Options["interval"]; ok && fmt.Sprintf("%v", v) != "" {
				iv = fmt.Sprintf("%v", v)
			}
			om.Set("url", u)
			om.Set("interval", iv+"s")
			om.Set("idle_timeout", "30m")
		}
		if item.mappedType == "selector" && len(obs) > 0 {
			om.Set("default", obs[0])
		}
		groupOutbounds = append(groupOutbounds, om)
	}

	seenRS := make(map[string]bool)
	var ruleSetObjects []SingboxRuleSetDef
	addRS := func(d SingboxRuleSetDef) {
		if !seenRS[d.Tag] {
			seenRS[d.Tag] = true
			ruleSetObjects = append(ruleSetObjects, d)
		}
	}
	addRS(GetSingboxDnsRuleSet(isChinaClient))
	for _, rule := range model.Rules {
		if rule.IsString {
			continue
		}
		rt := strings.ToLower(rule.Type)
		if rt == "rule-set" {
			if rule.Source != "remote" && !strings.HasPrefix(strings.ToLower(rule.Value), "http") {
				continue
			}
			_, sets, ok := resolveRemoteRuleSetForSingbox(rule.Value, rule.Policy, isChinaClient)
			if ok {
				for _, s := range sets {
					addRS(s)
				}
			}
		} else if rt == "geoip" || rt == "geosite" {
			val := strings.ToLower(rule.Value)
			if val == "" {
				val = "cn"
			}
			u := PinRemoteRuleUrl(SingGeositeBase+"/geosite-"+val+".srs", true, isChinaClient)
			if rt == "geoip" {
				u = ResolveSingboxGeoipRuleSetUrl(val, isChinaClient)
			}
			addRS(SingboxRuleSetDef{
				Tag: rt + "-" + val, Type: "remote", Format: "binary", Url: u, UpdateInterval: "24h",
			})
		}
	}

	routeRules := []*OrderedMap{SingboxSniffRule}
	for _, rule := range model.Rules {
		if rule.IsString {
			continue
		}
		rt := strings.ToLower(rule.Type)
		switch rt {
		case "rule-set":
			if rule.Source == "remote" || strings.HasPrefix(strings.ToLower(rule.Value), "http") {
				if tags, _, ok := resolveRemoteRuleSetForSingbox(rule.Value, rule.Policy, isChinaClient); ok {
					routeRules = append(routeRules, NewOrderedMap(OrderedKV{"rule_set", tags}, OrderedKV{"outbound", rule.Policy}))
				}
			} else {
				routeRules = append(routeRules, NewOrderedMap(OrderedKV{"rule_set", []string{sanitizeSingboxTag(rule.Policy + "_" + rule.Value)}}, OrderedKV{"outbound", rule.Policy}))
			}
		case "geoip":
			val := strings.ToLower(rule.Value)
			if val == "" {
				val = "cn"
			}
			routeRules = append(routeRules, NewOrderedMap(OrderedKV{"rule_set", []string{"geoip-" + val}}, OrderedKV{"outbound", rule.Policy}))
		case "geosite":
			val := strings.ToLower(rule.Value)
			if val == "" {
				val = "cn"
			}
			routeRules = append(routeRules, NewOrderedMap(OrderedKV{"rule_set", []string{"geosite-" + val}}, OrderedKV{"outbound", rule.Policy}))
		case "match", "final":
			routeRules = append(routeRules, NewOrderedMap(OrderedKV{"outbound", rule.Policy}))
		case "domain-suffix":
			routeRules = append(routeRules, NewOrderedMap(OrderedKV{"domain_suffix", []string{rule.Value}}, OrderedKV{"outbound", rule.Policy}))
		case "domain-keyword":
			routeRules = append(routeRules, NewOrderedMap(OrderedKV{"domain_keyword", []string{rule.Value}}, OrderedKV{"outbound", rule.Policy}))
		}
	}

	defaultOutbound := "DIRECT"
	for _, g := range model.Groups {
		if g.Name != DNSProxyGroup {
			defaultOutbound = g.Name
			break
		}
	}
	dnsConfig := BuildSingboxDnsConfig(model.Settings.CustomDnsOverride, model.Settings.DnsMode, DNSProxyGroup)
	cfg := BuildSingboxConfigEnvelope(dnsConfig, proxyOutbounds, endpoints, groupOutbounds, defaultOutbound, ruleSetObjects, routeRules, nil, useHttpClients)
	out, _ := MarshalJSONOrdered(cfg)
	return out
}

// RenderSingboxFromIniTemplate parses an INI template and renders Sing-Box JSON.
func RenderSingboxFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	model := BuildOptimizedIniTemplateModel(templateText, nodeList, "singbox", opts)
	return RenderSingboxFromTemplateModel(model, opts)
}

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
	srYoutubeAPIHosts  = map[string]bool{"youtube.googleapis.com": true, "youtubeembeddedplayer.googleapis.com": true, "youtubei.googleapis.com": true}
	srProtectedPolicyRe = regexp.MustCompile(`(?i)(?:-|_|\s)US$|人工智能|(?:^|[^a-z])(ai|claude|openai|gemini|grok|mistral|deepseek|perplexity|copilot)(?:$|[^a-z])`)
	srReservedGroupRe   = regexp.MustCompile(`(?i)^(?:PROXY|DIRECT|REJECT|REJECT-DROP|PASS|COMPATIBLE)$`)
	srYoutubeRe         = regexp.MustCompile(`(?i)youtube`)
	srGoogleRe          = regexp.MustCompile(`(?i)google`)
	srDnsValidResolverRe = regexp.MustCompile(`(?i)^(?:https://|tls://|quic://|\d+\.\d+\.\d+\.\d+(?::\d+)?$)`)
	srDnsGroupRe        = regexp.MustCompile(`(?i)DNS.*出口`)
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

func resolveSRDirectResolvers(rawList []string) []string {
	var cleaned []string
	hashRe := regexp.MustCompile(`#.*$`)
	udpPrefixRe := regexp.MustCompile(`(?i)^udp://`)
	for _, v := range rawList {
		c := strings.TrimSpace(udpPrefixRe.ReplaceAllString(hashRe.ReplaceAllString(v, ""), ""))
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
			alias := "MiSub " + orig
			if strings.EqualFold(orig, "proxy") {
				alias = "MiSub 默认代理"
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
		"# MiSub native Shadowrocket configuration",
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
	sort.SliceStable(orderedGroups, func(i, j int) bool {
		return groupRank(orderedGroups[i].Name) < groupRank(orderedGroups[j].Name)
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
		sort.SliceStable(members, func(i, j int) bool {
			return rankOfMember(members[i]) < rankOfMember(members[j])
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

// --- Surge, Loon, QuanX, Egern Template Renderers ---

// RenderSurgeFromTemplateModel renders a UnifiedTemplateModel to Surge INI.
func RenderSurgeFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, wgSections []string
	for _, ir := range model.Proxies {
		if res := BuildSurgeProxyFromIR(ir, "template"); res != nil {
			proxyLines = append(proxyLines, res.ProxyLine)
			if res.WireguardSection != "" {
				wgSections = append(wgSections, res.WireguardSection)
			}
		}
	}
	var groupLines []string
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		rpg := RegionPolicyGroup{Name: g.Name, Type: g.Type, Options: g.Options}
		members := FilterAutoGroupMembers(g.Type, g.Members)
		groupLines = append(groupLines, FormatIniProxyGroupLine(rpg, nil, true, false, members))
	}
	var ruleLines []string
	for _, rule := range model.Rules {
		if rule.IsString {
			ruleLines = append(ruleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "" {
			continue
		}
		ext := ""
		if len(rule.Extras) > 0 {
			ext = "," + strings.Join(rule.Extras, ",")
		}
		switch t {
		case "RULE-SET":
			ruleLines = append(ruleLines, "RULE-SET,"+PinRemoteRuleUrl(rule.Value, true, isChinaClient)+","+rule.Policy+ext)
		case "MATCH", "FINAL":
			ruleLines = append(ruleLines, "FINAL,"+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			ruleLines = append(ruleLines, "GEOIP,"+v+","+rule.Policy+ext)
		default:
			ruleLines = append(ruleLines, t+","+rule.Value+","+rule.Policy+ext)
		}
	}

	out := []string{
		"[General]",
		"loglevel = notify",
		"dns-server = 223.5.5.5, 119.29.29.29",
		"encrypted-dns-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query",
		"skip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local, elpass.app, e.crashlytics.com, captive.apple.com, ::ffff:0:0:0:0/1, ::ffff:128:0:0:0/1, fe80::/10, fc00::/7, ::1/128",
		"bypass-tun = 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10",
		"ipv6 = true",
		"ipv6-vif = auto",
		"internet-test-url = http://www.apple.com/library/test/success.html",
		"proxy-test-url = http://www.gstatic.com/generate_204",
		"test-timeout = 5",
		"",
		"[Proxy]",
	}
	out = append(out, proxyLines...)
	out = append(out, "")
	if len(wgSections) > 0 {
		out = append(out, strings.Join(wgSections, "\n\n"), "")
	}
	out = append(out, "[Proxy Group]")
	out = append(out, groupLines...)
	out = append(out, "", "[Rule]")
	out = append(out, ruleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderSurgeFromIniTemplate renders Surge INI from a template text and nodeList.
func RenderSurgeFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderSurgeFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "surge&ver=4", opts), opts)
}

// RenderLoonFromTemplateModel renders a UnifiedTemplateModel to Loon INI.
func RenderLoonFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, groupLines, ruleLines, remoteRuleLines []string
	for _, ir := range model.Proxies {
		if l := BuildLoonProxyLineFromIR(ir, "template"); l != "" {
			proxyLines = append(proxyLines, l)
		}
	}
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		rpg := RegionPolicyGroup{Name: g.Name, Type: g.Type, Filter: strings.Join(g.Filters, "|"), Options: g.Options}
		members := FilterAutoGroupMembers(g.Type, g.Members)
		groupLines = append(groupLines, FormatIniProxyGroupLine(rpg, nil, false, true, members))
	}
	for _, rule := range model.Rules {
		if rule.IsString {
			ruleLines = append(ruleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "RULE-SET" || rule.Source == "remote" {
			if t == "RULE-SET" && rule.Value != "" && rule.Policy != "" {
				remoteRuleLines = append(remoteRuleLines, fmt.Sprintf("%s, policy=%s, enabled=true", PinRemoteRuleUrl(rule.Value, true, isChinaClient), rule.Policy))
			}
			continue
		}
		if t == "" {
			continue
		}
		ext := ""
		if len(rule.Extras) > 0 {
			ext = "," + strings.Join(rule.Extras, ",")
		}
		switch t {
		case "MATCH", "FINAL":
			ruleLines = append(ruleLines, "FINAL,"+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			ruleLines = append(ruleLines, "GEOIP,"+v+","+rule.Policy+ext)
		default:
			ruleLines = append(ruleLines, t+","+rule.Value+","+rule.Policy+ext)
		}
	}

	out := []string{
		"[General]",
		"ip-mode = ipv4-preferred",
		"dns-server = 223.5.5.5, 119.29.29.29",
		"doh-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query",
		"skip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local, elpass.app, e.crashlytics.com, captive.apple.com, ::ffff:0:0:0:0/1, ::ffff:128:0:0:0/1, fe80::/10, fc00::/7, ::1/128",
		"bypass-tun = 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10",
		"interface-mode = auto",
		"disable-stun = true",
		"allow-udp-proxy = true",
		"allow-wifi-access = false",
		"wifi-access-http-port = 7222",
		"wifi-access-socks5-port = 7221",
		"resource-parser = https://github.com/sub-store-org/Sub-Store/releases/latest/download/sub-store-parser.loon.min.js",
		"geoip-url = https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb",
		"proxy-test-url = http://www.gstatic.com/generate_204",
		"internet-test-url = http://www.apple.com/library/test/success.html",
		"",
		"[Proxy]",
	}
	out = append(out, proxyLines...)
	out = append(out, "", "[Proxy Group]")
	out = append(out, groupLines...)
	out = append(out, "", "[Rule]")
	out = append(out, ruleLines...)
	out = append(out, "", "[Remote Rule]")
	out = append(out, remoteRuleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderLoonFromIniTemplate renders Loon INI from a template text and nodeList.
func RenderLoonFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderLoonFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "loon", opts), opts)
}

// RenderQuanxFromTemplateModel renders a UnifiedTemplateModel to Quantumult X INI.
func RenderQuanxFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, groupLines, filterRemoteLines, localRuleLines []string
	for _, ir := range model.Proxies {
		if l := BuildQuanxProxyLineFromIR(ir, false, false); l != "" {
			proxyLines = append(proxyLines, l)
		}
	}
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		gType := strings.ToLower(strings.TrimSpace(g.Type))
		if gType == "" {
			gType = "select"
		}
		members := strings.Join(FilterAutoGroupMembers(gType, g.Members), ", ")
		tol := "50"
		if v, ok := g.Options["tolerance"]; ok && fmt.Sprintf("%v", v) != "" {
			tol = fmt.Sprintf("%v", v)
		}
		iv := "300"
		if v, ok := g.Options["interval"]; ok && fmt.Sprintf("%v", v) != "" {
			iv = fmt.Sprintf("%v", v)
		}
		switch gType {
		case "url-test", "url-latency-benchmark":
			groupLines = append(groupLines, fmt.Sprintf("url-latency-benchmark=%s, %s, check-interval=%s, tolerance=%s", g.Name, members, iv, tol))
		case "fallback", "available":
			groupLines = append(groupLines, fmt.Sprintf("available=%s, %s", g.Name, members))
		default:
			groupLines = append(groupLines, fmt.Sprintf("static=%s, %s", g.Name, members))
		}
	}
	for _, rule := range model.Rules {
		if !rule.IsString && strings.ToUpper(rule.Type) == "RULE-SET" && strings.HasPrefix(rule.Value, "http") {
			filterRemoteLines = append(filterRemoteLines, fmt.Sprintf("filter_remote, %s, tag=%s, force-policy=%s, update-interval=86400, enabled=true", PinRemoteRuleUrl(rule.Value, true, isChinaClient), rule.Policy, rule.Policy))
			continue
		}
		if rule.IsString {
			localRuleLines = append(localRuleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "" || t == "RULE-SET" {
			continue
		}
		switch t {
		case "MATCH", "FINAL":
			localRuleLines = append(localRuleLines, "FINAL,"+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			localRuleLines = append(localRuleLines, "GEOIP,"+v+","+rule.Policy)
		default:
			localRuleLines = append(localRuleLines, t+","+rule.Value+","+rule.Policy)
		}
	}

	out := []string{
		"[general]",
		"; 监听端口",
		"network_check_url=http://www.gstatic.com/generate_204",
		"server_check_url=http://www.gstatic.com/generate_204",
		"",
		"[dns]",
		"no-ipv6",
		"server = 223.5.5.5",
		"server = 114.114.114.114",
		"doh-server = https://223.5.5.5/dns-query",
		"",
		"[server_local]",
	}
	out = append(out, proxyLines...)
	out = append(out, "", "[policy]")
	out = append(out, groupLines...)
	out = append(out, "", "[filter_remote]")
	out = append(out, filterRemoteLines...)
	out = append(out, "", "[filter_local]")
	out = append(out, localRuleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderQuanxFromIniTemplate renders Quantumult X INI from a template text and nodeList.
func RenderQuanxFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderQuanxFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "quanx", opts), opts)
}

// RenderEgernFromTemplateModel renders a UnifiedTemplateModel to Egern YAML with double-quoted strings.
func RenderEgernFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient

	proxies := make([]*OrderedMap, 0, len(model.Proxies))
	for _, ir := range model.Proxies {
		if ep := BuildEgernProxyFromIR(ir); ep != nil {
			proxies = append(proxies, ep)
		}
	}

	policyGroups := make([]*OrderedMap, 0, len(model.Groups))
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		gType := strings.ToLower(egernS(g.Type))
		if gType == "" {
			gType = "select"
		}
		policies := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			if m != "" {
				policies = append(policies, egernS(m))
			}
		}
		iv := 600
		if g.Options != nil && g.Options["interval"] != nil {
			if n, err := strconv.Atoi(fmt.Sprintf("%v", g.Options["interval"])); err == nil && n != 0 {
				iv = n
			}
		}
		tol := 100
		if g.Options != nil && g.Options["tolerance"] != nil {
			if n, err := strconv.Atoi(fmt.Sprintf("%v", g.Options["tolerance"])); err == nil && n != 0 {
				tol = n
			}
		}
		switch gType {
		case "url-test", "urltest", "auto-test":
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"auto_test", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
				OrderedKV{"interval", iv},
				OrderedKV{"tolerance", tol},
			)}))
		case "fallback":
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"fallback", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
				OrderedKV{"interval", iv},
			)}))
		default:
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"select", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
			)}))
		}
	}

	rules := make([]*OrderedMap, 0, len(model.Rules))
	for _, r := range model.Rules {
		if r.IsString {
			continue
		}
		t := strings.ToLower(egernS(r.Type))
		if t == "" {
			continue
		}
		pol := egernS(r.Policy)
		if pol == "" {
			pol = "DIRECT"
		}
		val := egernS(r.Value)
		if t == "final" || t == "match" {
			rules = append(rules, NewOrderedMap(OrderedKV{"default", NewOrderedMap(OrderedKV{"policy", pol})}))
			continue
		}
		if t == "rule-set" && (strings.HasPrefix(strings.ToLower(val), "http://") || strings.HasPrefix(strings.ToLower(val), "https://")) {
			rules = append(rules, NewOrderedMap(OrderedKV{"rule_set", NewOrderedMap(
				OrderedKV{"match", PinRemoteRuleUrl(val, true, isChinaClient)},
				OrderedKV{"policy", pol},
				OrderedKV{"update_interval", 86400},
			)}))
			continue
		}
		targetType := strings.ReplaceAll(t, "-", "_")
		rules = append(rules, NewOrderedMap(OrderedKV{targetType, NewOrderedMap(
			OrderedKV{"match", val},
			OrderedKV{"policy", pol},
		)}))
	}

	cfg := NewOrderedMap(
		OrderedKV{"general", NewOrderedMap(
			OrderedKV{"dns_server", []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query", "223.5.5.5"}},
			OrderedKV{"ipv6", false},
		)},
		OrderedKV{"proxies", proxies},
		OrderedKV{"policy_groups", policyGroups},
		OrderedKV{"rules", rules},
	)
	if model.Settings.ManagedConfigUrl != "" {
		iv := model.Settings.Interval
		if iv <= 0 {
			iv = 86400
		}
		cfg.Set("auto_update", NewOrderedMap(
			OrderedKV{"url", egernS(model.Settings.ManagedConfigUrl)},
			OrderedKV{"interval", iv},
		))
	}
	y, _ := MarshalYAML(cfg, YAMLMarshalOpts{ForceQuotes: true, DoubleQuote: true})
	return y
}

// RenderClashYamlProfileTemplate renders a full Clash YAML profile template with proxies & safe DNS.
func RenderClashYamlProfileTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(templateText), &doc); err != nil {
		return ""
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(templateText), &parsed); err != nil || parsed == nil {
		return ""
	}
	delete(parsed, "x-misub-chain-proxy")

	lines := ParseNodeURLLines(nodeList, false)
	irs := core.ParseURLsToNodeIRs(lines, core.BatchParseOptions{
		AddFlagEmoji:   opts.AddFlagEmoji,
		EnableUDP:      opts.EnableUdp,
		EnableTFO:      opts.EnableTfo,
		SkipCertVerify: boolVal(opts.SkipCertVerify),
	})
	DeduplicateNamesCollisionFreeIR(irs)
	var listeners []*OrderedMap
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled {
		listeners = BuildMihomoSocksListeners(BuildMultiSocksBindings(irs, opts.MultiSocks))
	}
	allowLan := opts.MultiSocks != nil && opts.MultiSocks.Enabled && opts.MultiSocks.Listen == "0.0.0.0"
	bindAddr := "127.0.0.1"
	if allowLan {
		bindAddr = "*"
	}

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
	om.Set("proxies", sanitizeClashProxiesForOrderedOutput(irs, true))
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	y, _ := MarshalYAML(om, YAMLMarshalOpts{DoubleQuote: true})
	return y
}
