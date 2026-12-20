package subscription

import (
	"fmt"
	"net/url"
	"strings"
)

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
	allowSnell := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)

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
	sanitizeSingboxDetourRefs(proxyOutbounds, endpoints, groupOutbounds)
	cfg := BuildSingboxConfigEnvelope(dnsConfig, proxyOutbounds, endpoints, groupOutbounds, defaultOutbound, ruleSetObjects, routeRules, nil, useHttpClients)
	out, _ := MarshalJSONOrdered(cfg)
	return out
}

// RenderSingboxFromIniTemplate parses an INI template and renders Sing-Box JSON.
func RenderSingboxFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	model := BuildOptimizedIniTemplateModel(templateText, nodeList, "singbox", opts)
	return RenderSingboxFromTemplateModel(model, opts)
}
