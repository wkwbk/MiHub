package subscription

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// VisualRuleCategories defines the 18 built-in visual routing categories in exact order.
var VisualRuleCategories = []VisualRuleCategory{
	{
		ID:            "ad_block",
		Emoji:         "🛑",
		LabelZh:       "广告拦截",
		LabelEn:       "Ad Block",
		GroupName:     "🛑 广告拦截",
		DefaultAction: "reject",
		Geosite:       []string{"category-ads-all"},
		ClashProvider: "ACL4SSR/Clash/BanAD.list",
		SurgeList:     "ACL4SSR/Clash/BanAD.list",
	},
	{
		ID:            "ai_services",
		Emoji:         "💬",
		LabelZh:       "AI 服务",
		LabelEn:       "AI Services",
		GroupName:     "💬 AI 服务",
		DefaultAction: "proxy",
		Geosite:       []string{"openai", "anthropic", "google-gemini"},
		Domains: []string{
			"chatgpt.com",
			"openai.com",
			"claude.ai",
			"anthropic.com",
			"gemini.google.com",
			"perplexity.ai",
			"x.ai",
			"grok.com",
		},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/OpenAi.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/OpenAi.list",
	},
	{
		ID:            "bilibili",
		Emoji:         "📺",
		LabelZh:       "哔哩哔哩",
		LabelEn:       "Bilibili",
		GroupName:     "📺 哔哩哔哩",
		DefaultAction: "direct",
		Geosite:       []string{"bilibili"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Bilibili.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Bilibili.list",
	},
	{
		ID:            "youtube",
		Emoji:         "📹",
		LabelZh:       "油管视频",
		LabelEn:       "YouTube",
		GroupName:     "📹 油管视频",
		DefaultAction: "proxy",
		Geosite:       []string{"youtube"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/YouTube.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/YouTube.list",
	},
	{
		ID:            "google",
		Emoji:         "🔍",
		LabelZh:       "谷歌服务",
		LabelEn:       "Google",
		GroupName:     "🔍 谷歌服务",
		DefaultAction: "proxy",
		Geosite:       []string{"google"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Google.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Google.list",
	},
	{
		ID:            "private",
		Emoji:         "🏠",
		LabelZh:       "私有网络",
		LabelEn:       "Private",
		GroupName:     "🏠 私有网络",
		DefaultAction: "direct",
		Geosite:       []string{"private"},
		Geoip:         []string{"private"},
		Domains:       []string{"localhost", "local"},
		IpCidrs:       []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		ClashProvider: "ACL4SSR/Clash/LocalAreaNetwork.list",
		SurgeList:     "ACL4SSR/Clash/LocalAreaNetwork.list",
	},
	{
		ID:            "cn_services",
		Emoji:         "🔒",
		LabelZh:       "国内服务",
		LabelEn:       "CN Services",
		GroupName:     "🔒 国内服务",
		DefaultAction: "direct",
		Geosite:       []string{"cn"},
		Geoip:         []string{"cn"},
		ClashProvider: "ACL4SSR/Clash/ChinaDomain.list",
		SurgeList:     "ACL4SSR/Clash/ChinaDomain.list",
	},
	{
		ID:            "telegram",
		Emoji:         "📲",
		LabelZh:       "电报消息",
		LabelEn:       "Telegram",
		GroupName:     "📲 电报消息",
		DefaultAction: "proxy",
		Geosite:       []string{"telegram"},
		Geoip:         []string{"telegram"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Telegram.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Telegram.list",
	},
	{
		ID:            "github",
		Emoji:         "🐱",
		LabelZh:       "Github",
		LabelEn:       "GitHub",
		GroupName:     "🐱 Github",
		DefaultAction: "proxy",
		Geosite:       []string{"github"},
		Domains:       []string{"github.com", "githubusercontent.com", "githubassets.com"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Github.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Github.list",
	},
	{
		ID:            "microsoft",
		Emoji:         "Ⓜ️",
		LabelZh:       "微软服务",
		LabelEn:       "Microsoft",
		GroupName:     "Ⓜ️ 微软服务",
		DefaultAction: "direct",
		Geosite:       []string{"microsoft"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Microsoft.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Microsoft.list",
	},
	{
		ID:            "apple",
		Emoji:         "🍏",
		LabelZh:       "苹果服务",
		LabelEn:       "Apple",
		GroupName:     "🍏 苹果服务",
		DefaultAction: "direct",
		Geosite:       []string{"apple"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Apple.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Apple.list",
	},
	{
		ID:            "social_media",
		Emoji:         "🌐",
		LabelZh:       "社交媒体",
		LabelEn:       "Social Media",
		GroupName:     "🌐 社交媒体",
		DefaultAction: "proxy",
		Geosite:       []string{"twitter", "facebook", "instagram", "tiktok"},
		Domains:       []string{"x.com", "twitter.com", "facebook.com", "instagram.com", "reddit.com", "discord.com"},
		ClashProvider: "ACL4SSR/Clash/Providers/ProxyGFWlist.yaml",
		SurgeList:     "ACL4SSR/Clash/ProxyGFWlist.list",
	},
	{
		ID:            "streaming",
		Emoji:         "🎬",
		LabelZh:       "流媒体",
		LabelEn:       "Streaming",
		GroupName:     "🎬 流媒体",
		DefaultAction: "proxy",
		Geosite:       []string{"netflix", "disney", "spotify"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/Netflix.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/Netflix.list",
	},
	{
		ID:            "gaming",
		Emoji:         "🎮",
		LabelZh:       "游戏平台",
		LabelEn:       "Gaming",
		GroupName:     "🎮 游戏平台",
		DefaultAction: "direct",
		Geosite:       []string{"steam", "epicgames"},
		ClashProvider: "ACL4SSR/Clash/Providers/Ruleset/SteamCN.yaml",
		SurgeList:     "ACL4SSR/Clash/Ruleset/SteamCN.list",
	},
	{
		ID:            "education",
		Emoji:         "📚",
		LabelZh:       "教育资源",
		LabelEn:       "Education",
		GroupName:     "📚 教育资源",
		DefaultAction: "direct",
		Geosite:       []string{"category-scholar-!cn", "category-scholar-cn"},
		Domains:       []string{"coursera.org", "edx.org", "arxiv.org", "ieee.org", "scholar.google.com"},
	},
	{
		ID:            "finance",
		Emoji:         "💰",
		LabelZh:       "金融服务",
		LabelEn:       "Finance",
		GroupName:     "💰 金融服务",
		DefaultAction: "proxy",
		Geosite:       []string{"paypal"},
		Domains:       []string{"paypal.com", "stripe.com", "wise.com", "binance.com", "okx.com"},
	},
	{
		ID:            "cloud",
		Emoji:         "☁️",
		LabelZh:       "云服务",
		LabelEn:       "Cloud Services",
		GroupName:     "☁️ 云服务",
		DefaultAction: "proxy",
		Geosite:       []string{"cloudflare", "aws"},
		Domains:       []string{"cloudflare.com", "amazonaws.com", "digitalocean.com", "vercel.com"},
	},
	{
		ID:            "non_cn",
		Emoji:         "🌍",
		LabelZh:       "非中国",
		LabelEn:       "Non-CN",
		GroupName:     "🌍 非中国",
		DefaultAction: "proxy",
		Geosite:       []string{"geolocation-!cn"},
		ClashProvider: "ACL4SSR/Clash/Providers/ProxyLite.yaml",
		SurgeList:     "ACL4SSR/Clash/ProxyLite.list",
	},
}

// VisualRuleMap maps category IDs to their VisualRuleCategory definitions.
var VisualRuleMap = func() map[string]VisualRuleCategory {
	m := make(map[string]VisualRuleCategory, len(VisualRuleCategories))
	for _, cat := range VisualRuleCategories {
		m[cat.ID] = cat
	}
	return m
}()

// VisualRulePresets defines preset selected category lists.
var VisualRulePresets = map[string][]string{
	"minimal":  {"private", "cn_services", "non_cn"},
	"balanced": {"ai_services", "youtube", "google", "private", "cn_services", "telegram", "github", "non_cn"},
	"full": func() []string {
		ids := make([]string, 0, len(VisualRuleCategories))
		for _, c := range VisualRuleCategories {
			ids = append(ids, c.ID)
		}
		return ids
	}(),
}

// GetSmartPresetRuleIds resolves preset category IDs.
func GetSmartPresetRuleIds(preset string) []string {
	norm := strings.ToLower(strings.TrimSpace(preset))
	if list, ok := VisualRulePresets[norm]; ok {
		return append([]string(nil), list...)
	}
	return append([]string(nil), VisualRulePresets["balanced"]...)
}

// NormalizeCustomVisualRules normalizes user visual rules with preset fallback.
func NormalizeCustomVisualRules(raw *CustomVisualRulesConfig, smartPreset string) NormalizedCustomVisualRules {
	var selected []string
	if raw != nil && raw.SelectedRules != nil {
		seen := make(map[string]bool)
		for _, id := range raw.SelectedRules {
			if _, ok := VisualRuleMap[id]; ok && !seen[id] {
				seen[id] = true
				selected = append(selected, id)
			}
		}
	} else {
		selected = GetSmartPresetRuleIds(smartPreset)
	}

	var customRules []CustomVisualRule
	if raw != nil {
		for _, r := range raw.CustomRules {
			name := strings.TrimSpace(r.Name)
			if name == "" {
				continue
			}
			action := strings.ToLower(strings.TrimSpace(r.Action))
			if action != "proxy" && action != "direct" && action != "reject" {
				action = "proxy"
			}
			customRules = append(customRules, CustomVisualRule{
				Name:          name,
				Action:        action,
				DomainSuffix:  cleanStringSlice(r.DomainSuffix),
				DomainKeyword: cleanStringSlice(r.DomainKeyword),
				IpCidr:        cleanStringSlice(r.IpCidr),
				SrcIpCidr:     cleanStringSlice(r.SrcIpCidr),
				RuleSet:       cleanStringSlice(r.RuleSet),
			})
		}
	}

	groupByCountry := true
	includeAutoSelect := true
	if raw != nil {
		if raw.GroupByCountry != nil {
			groupByCountry = *raw.GroupByCountry
		}
		if raw.IncludeAutoSelect != nil {
			includeAutoSelect = *raw.IncludeAutoSelect
		}
	}

	return NormalizedCustomVisualRules{
		SelectedRules:     selected,
		CustomRules:       customRules,
		GroupByCountry:    groupByCountry,
		IncludeAutoSelect: includeAutoSelect,
	}
}

func cleanStringSlice(in []string) []string {
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

const acl4ssrBase = "https://raw.githubusercontent.com/ACL4SSR/ACL4SSR/master"

func resolveAcl4ssrUrl(relativePath string, isChinaClient bool) string {
	if relativePath == "" {
		return ""
	}
	stripped := relativePath
	if len(stripped) >= 8 && strings.EqualFold(stripped[:8], "ACL4SSR/") {
		stripped = stripped[8:]
	}
	return PinRemoteRuleUrl(acl4ssrBase+"/"+stripped, true, isChinaClient)
}

func buildMetaMrsProvider(kind, tag string) *OrderedMap {
	return NewOrderedMap(
		OrderedKV{"type", "http"},
		OrderedKV{"format", "mrs"},
		OrderedKV{"behavior", func() string {
			if kind == "geoip" {
				return "ipcidr"
			}
			return "domain"
		}()},
		OrderedKV{"url", MetarulesMrsBase + "/" + kind + "/" + tag + ".mrs"},
		OrderedKV{"path", "./ruleset/" + kind + "-" + tag + ".mrs"},
		OrderedKV{"interval", 86400},
	)
}

// SingboxRuleSetDef defines a sing-box remote rule_set entry.
type SingboxRuleSetDef struct {
	Tag            string `json:"tag"`
	Type           string `json:"type"`
	Format         string `json:"format"`
	Url            string `json:"url"`
	DownloadDetour string `json:"download_detour,omitempty"`
	UpdateInterval string `json:"update_interval,omitempty"`
}

func (d SingboxRuleSetDef) ToOrderedMap() *OrderedMap {
	om := NewOrderedMap(
		OrderedKV{"tag", d.Tag},
		OrderedKV{"type", d.Type},
		OrderedKV{"format", d.Format},
		OrderedKV{"url", d.Url},
	)
	if d.UpdateInterval != "" {
		om.Set("update_interval", d.UpdateInterval)
	}
	if d.DownloadDetour != "" {
		om.Set("download_detour", d.DownloadDetour)
	}
	return om
}

// VisualRulesAndProvidersResult holds generated rules and provider definitions for a target format.
type VisualRulesAndProvidersResult struct {
	StringRules     []string
	SingboxRules    []*OrderedMap
	ClashProviders  *OrderedMap // ordered map of providerName -> *OrderedMap
	SingboxRuleSets []SingboxRuleSetDef
}

// BuildVisualRulesAndProviders builds visual rules and provider definitions for Clash / Singbox / Surge / Loon / QuanX.
func BuildVisualRulesAndProviders(format string, opts BuiltinGeneratorOptions) VisualRulesAndProvidersResult {
	smartPreset := strings.ToLower(strings.TrimSpace(opts.SmartPreset))
	if smartPreset == "" {
		smartPreset = "balanced"
	}
	cvr := NormalizeCustomVisualRules(opts.CustomVisualRules, smartPreset)
	normFmt := strings.ToLower(strings.TrimSpace(format))
	if normFmt == "" {
		normFmt = "clash"
	}

	res := VisualRulesAndProvidersResult{
		ClashProviders: NewOrderedMap(),
	}
	singboxSetOrder := make([]string, 0)
	singboxSets := make(map[string]SingboxRuleSetDef)

	addSingboxGeosite := func(tagName string) string {
		tag := "geosite-" + tagName
		if _, ok := singboxSets[tag]; !ok {
			singboxSetOrder = append(singboxSetOrder, tag)
			singboxSets[tag] = SingboxRuleSetDef{
				Tag:            tag,
				Type:           "remote",
				Format:         "binary",
				Url:            PinRemoteRuleUrl(SingGeositeBase+"/geosite-"+tagName+".srs", true, opts.IsChinaClient),
				UpdateInterval: "24h",
			}
		}
		return tag
	}
	addSingboxGeoip := func(tagName string) string {
		tag := "geoip-" + tagName
		if _, ok := singboxSets[tag]; !ok {
			singboxSetOrder = append(singboxSetOrder, tag)
			singboxSets[tag] = SingboxRuleSetDef{
				Tag:            tag,
				Type:           "remote",
				Format:         "binary",
				Url:            ResolveSingboxGeoipRuleSetUrl(tagName, opts.IsChinaClient),
				UpdateInterval: "24h",
			}
		}
		return tag
	}

	// 1. Custom visual rules
	for _, custom := range cvr.CustomRules {
		target := custom.Name
		switch normFmt {
		case "singbox", "sing-box":
			if len(custom.SrcIpCidr) > 0 {
				res.SingboxRules = append(res.SingboxRules, NewOrderedMap(OrderedKV{"source_ip_cidr", custom.SrcIpCidr}, OrderedKV{"outbound", target}))
			}
			if len(custom.DomainSuffix) > 0 {
				res.SingboxRules = append(res.SingboxRules, NewOrderedMap(OrderedKV{"domain_suffix", custom.DomainSuffix}, OrderedKV{"outbound", target}))
			}
			if len(custom.DomainKeyword) > 0 {
				res.SingboxRules = append(res.SingboxRules, NewOrderedMap(OrderedKV{"domain_keyword", custom.DomainKeyword}, OrderedKV{"outbound", target}))
			}
			if len(custom.RuleSet) > 0 {
				tags := make([]string, 0, len(custom.RuleSet))
				for _, s := range custom.RuleSet {
					tags = append(tags, addSingboxGeosite(s))
				}
				res.SingboxRules = append(res.SingboxRules, NewOrderedMap(OrderedKV{"rule_set", tags}, OrderedKV{"outbound", target}))
			}
			if len(custom.IpCidr) > 0 {
				res.SingboxRules = append(res.SingboxRules, NewOrderedMap(OrderedKV{"ip_cidr", custom.IpCidr}, OrderedKV{"outbound", target}))
			}
		case "surge", "loon":
			for _, cidr := range custom.SrcIpCidr {
				res.StringRules = append(res.StringRules, "SRC-IP-CIDR,"+cidr+","+target)
			}
			for _, d := range custom.DomainSuffix {
				res.StringRules = append(res.StringRules, "DOMAIN-SUFFIX,"+d+","+target)
			}
			for _, k := range custom.DomainKeyword {
				res.StringRules = append(res.StringRules, "DOMAIN-KEYWORD,"+k+","+target)
			}
			for _, cidr := range custom.IpCidr {
				res.StringRules = append(res.StringRules, "IP-CIDR,"+cidr+","+target+",no-resolve")
			}
		case "quanx":
			for _, d := range custom.DomainSuffix {
				res.StringRules = append(res.StringRules, "HOST-SUFFIX,"+d+","+target)
			}
			for _, k := range custom.DomainKeyword {
				res.StringRules = append(res.StringRules, "HOST-KEYWORD,"+k+","+target)
			}
			for _, cidr := range custom.IpCidr {
				res.StringRules = append(res.StringRules, "IP-CIDR,"+cidr+","+target)
			}
		default:
			for _, cidr := range custom.SrcIpCidr {
				res.StringRules = append(res.StringRules, "SRC-IP-CIDR,"+cidr+","+target)
			}
			for _, d := range custom.DomainSuffix {
				res.StringRules = append(res.StringRules, "DOMAIN-SUFFIX,"+d+","+target)
			}
			for _, k := range custom.DomainKeyword {
				res.StringRules = append(res.StringRules, "DOMAIN-KEYWORD,"+k+","+target)
			}
			for _, s := range custom.RuleSet {
				res.StringRules = append(res.StringRules, "GEOSITE,"+s+","+target)
			}
			for _, cidr := range custom.IpCidr {
				res.StringRules = append(res.StringRules, "IP-CIDR,"+cidr+","+target+",no-resolve")
			}
		}
	}

	// 2. Builtin categories (domains first, then IPs)
	var domainStrings []string
	var ipStrings []string
	var domainSingbox []*OrderedMap
	var ipSingbox []*OrderedMap

	supplementalDomainCategories := map[string]bool{
		"ai_services": true, "social_media": true, "finance": true, "cloud": true, "education": true,
	}
	useMrs := opts.PreferMrsRules == nil || *opts.PreferMrsRules
	seenClashRuleKeys := make(map[string]bool)

	for _, ruleID := range cvr.SelectedRules {
		cat, ok := VisualRuleMap[ruleID]
		if !ok {
			continue
		}
		target := cat.GroupName
		switch {
		case normFmt == "singbox" || normFmt == "sing-box":
			if len(cat.Geosite) > 0 {
				tags := make([]string, 0, len(cat.Geosite))
				for _, s := range cat.Geosite {
					tags = append(tags, addSingboxGeosite(s))
				}
				domainSingbox = append(domainSingbox, NewOrderedMap(OrderedKV{"rule_set", tags}, OrderedKV{"outbound", target}))
			}
			if len(cat.Domains) > 0 && cat.ID != "private" {
				domains := append([]string(nil), cat.Domains...)
				domainSingbox = append(domainSingbox, NewOrderedMap(OrderedKV{"domain_suffix", domains}, OrderedKV{"outbound", target}))
			}
			if len(cat.Geoip) > 0 {
				tags := make([]string, 0, len(cat.Geoip))
				for _, g := range cat.Geoip {
					tags = append(tags, addSingboxGeoip(g))
				}
				ipSingbox = append(ipSingbox, NewOrderedMap(OrderedKV{"rule_set", tags}, OrderedKV{"outbound", target}))
			}
			if len(cat.IpCidrs) > 0 {
				cidrs := append([]string(nil), cat.IpCidrs...)
				ipSingbox = append(ipSingbox, NewOrderedMap(OrderedKV{"ip_cidr", cidrs}, OrderedKV{"outbound", target}))
			}
		case normFmt == "surge" || normFmt == "loon":
			if cat.SurgeList != "" {
				domainStrings = append(domainStrings, "RULE-SET,"+resolveAcl4ssrUrl(cat.SurgeList, opts.IsChinaClient)+","+target)
			} else {
				for _, d := range cat.Domains {
					domainStrings = append(domainStrings, "DOMAIN-SUFFIX,"+d+","+target)
				}
				for _, cidr := range cat.IpCidrs {
					ipStrings = append(ipStrings, "IP-CIDR,"+cidr+","+target+",no-resolve")
				}
			}
			if cat.ID == "cn_services" {
				ipStrings = append(ipStrings, "GEOIP,CN,"+target+",no-resolve")
			}
		case normFmt == "quanx":
			if cat.SurgeList != "" {
				domainStrings = append(domainStrings,
					"filter_remote, "+resolveAcl4ssrUrl(cat.SurgeList, opts.IsChinaClient)+", tag="+cat.GroupName+", force-policy="+target+", update-interval=86400")
			} else {
				for _, d := range cat.Domains {
					domainStrings = append(domainStrings, "HOST-SUFFIX,"+d+","+target)
				}
				for _, cidr := range cat.IpCidrs {
					ipStrings = append(ipStrings, "IP-CIDR,"+cidr+","+target)
				}
			}
			if cat.ID == "cn_services" {
				ipStrings = append(ipStrings, "GEOIP,CN,"+target)
			}
		case useMrs:
			for _, site := range cat.Geosite {
				providerKey := "geosite-" + site
				if _, exists := res.ClashProviders.Get(providerKey); !exists {
					res.ClashProviders.Set(providerKey, buildMetaMrsProvider("geosite", site))
				}
				line := "RULE-SET," + providerKey + "," + target
				if !seenClashRuleKeys[line] {
					seenClashRuleKeys[line] = true
					domainStrings = append(domainStrings, line)
				}
			}
			if (len(cat.Geosite) == 0 || supplementalDomainCategories[cat.ID]) && len(cat.Domains) > 0 {
				for _, d := range cat.Domains {
					line := "DOMAIN-SUFFIX," + d + "," + target
					if !seenClashRuleKeys[line] {
						seenClashRuleKeys[line] = true
						domainStrings = append(domainStrings, line)
					}
				}
			}
			for _, g := range cat.Geoip {
				providerKey := "geoip-" + g
				if _, exists := res.ClashProviders.Get(providerKey); !exists {
					res.ClashProviders.Set(providerKey, buildMetaMrsProvider("geoip", g))
				}
				line := "RULE-SET," + providerKey + "," + target + ",no-resolve"
				if !seenClashRuleKeys[line] {
					seenClashRuleKeys[line] = true
					ipStrings = append(ipStrings, line)
				}
			}
			if len(cat.Geoip) == 0 && len(cat.IpCidrs) > 0 {
				for _, cidr := range cat.IpCidrs {
					line := "IP-CIDR," + cidr + "," + target + ",no-resolve"
					if !seenClashRuleKeys[line] {
						seenClashRuleKeys[line] = true
						ipStrings = append(ipStrings, line)
					}
				}
			}
		default:
			if cat.ClashProvider != "" {
				providerKey := "VIS_" + strings.ToUpper(cat.ID)
				providerUrl := resolveAcl4ssrUrl(cat.ClashProvider, opts.IsChinaClient)
				lowerURL := strings.ToLower(providerUrl)
				isTextList := strings.HasSuffix(lowerURL, ".list") || strings.HasSuffix(lowerURL, ".txt")
				ext := "yaml"
				if isTextList {
					ext = "list"
				}
				p := NewOrderedMap(
					OrderedKV{"type", "http"},
					OrderedKV{"behavior", "classical"},
					OrderedKV{"url", providerUrl},
					OrderedKV{"path", "./ruleset/" + providerKey + "." + ext},
					OrderedKV{"interval", 86400},
				)
				if isTextList {
					p.Set("format", "text")
				}
				res.ClashProviders.Set(providerKey, p)
				domainStrings = append(domainStrings, "RULE-SET,"+providerKey+","+target)
			} else {
				for _, d := range cat.Domains {
					domainStrings = append(domainStrings, "DOMAIN-SUFFIX,"+d+","+target)
				}
				for _, cidr := range cat.IpCidrs {
					ipStrings = append(ipStrings, "IP-CIDR,"+cidr+","+target+",no-resolve")
				}
			}
			if cat.ID == "cn_services" {
				ipStrings = append(ipStrings, "GEOIP,CN,"+target+",no-resolve")
			}
		}
	}

	res.StringRules = append(res.StringRules, domainStrings...)
	res.StringRules = append(res.StringRules, ipStrings...)
	res.SingboxRules = append(res.SingboxRules, domainSingbox...)
	res.SingboxRules = append(res.SingboxRules, ipSingbox...)
	if normFmt == "clash" {
		res.StringRules = append(res.StringRules, "MATCH,"+FinalFallbackGroup)
	}
	for _, tag := range singboxSetOrder {
		res.SingboxRuleSets = append(res.SingboxRuleSets, singboxSets[tag])
	}
	return res
}

var clashProtectedKeys = map[string]bool{
	"proxies": true, "proxy-groups": true, "rules": true, "rule-providers": true,
}

// ApplyClashBaseConfigOverride safely merges non-protected keys from a raw YAML override onto config.
func ApplyClashBaseConfigOverride(config *OrderedMap, rawYaml string) *OrderedMap {
	trimmed := strings.TrimSpace(rawYaml)
	if trimmed == "" || config == nil {
		return config
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &parsed); err != nil || parsed == nil {
		return config
	}
	next := config.Clone()
	for k, v := range parsed {
		if clashProtectedKeys[k] {
			continue
		}
		if vMap, ok := v.(map[string]any); ok {
			if existing, ok := next.Get(k); ok {
				if eOM, ok := existing.(*OrderedMap); ok {
					merged := eOM.Clone()
					for sk, sv := range vMap {
						merged.Set(sk, sv)
					}
					next.Set(k, merged)
					continue
				}
			}
		}
		next.Set(k, v)
	}
	return next
}

// ApplySingboxBaseConfigOverride safely merges non-protected keys from a raw JSON override onto config.
func ApplySingboxBaseConfigOverride(config *OrderedMap, rawJson string) *OrderedMap {
	trimmed := strings.TrimSpace(rawJson)
	if trimmed == "" || config == nil {
		return config
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil || parsed == nil {
		return config
	}
	next := config.Clone()
	for k, v := range parsed {
		if k == "outbounds" || k == "endpoints" {
			continue
		}
		if k == "route" {
			if rMap, ok := v.(map[string]any); ok {
				if existing, ok := next.Get("route"); ok {
					if eOM, ok := existing.(*OrderedMap); ok {
						merged := eOM.Clone()
						for rk, rv := range rMap {
							if rk == "rule_set" || rk == "rules" {
								continue
							}
							merged.Set(rk, rv)
						}
						next.Set("route", merged)
					}
				}
			}
			continue
		}
		if k == "experimental" {
			if eMap, ok := v.(map[string]any); ok {
				if existing, ok := next.Get("experimental"); ok {
					if eOM, ok := existing.(*OrderedMap); ok {
						merged := eOM.Clone()
						for ek, ev := range eMap {
							merged.Set(ek, ev)
						}
						next.Set("experimental", merged)
					}
				}
			}
			continue
		}
		next.Set(k, v)
	}
	return next
}

var surgeProtectedSections = map[string]bool{
	"proxy": true, "proxy group": true, "rule": true,
}

// ApplySurgeBaseConfigOverride merges non-protected Surge INI sections from a raw INI override onto sections.
func ApplySurgeBaseConfigOverride(generatedSections []string, rawIni string, managedLine string) []string {
	trimmed := strings.TrimSpace(rawIni)
	if trimmed == "" {
		return generatedSections
	}
	var sectionOrder []string
	customSections := make(map[string][]string)
	var currentSection string
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if m := iniSectionRe.FindStringSubmatch(line); m != nil {
			currentSection = strings.TrimSpace(m[1])
			if _, exists := customSections[currentSection]; !exists {
				customSections[currentSection] = nil
				sectionOrder = append(sectionOrder, currentSection)
			}
			continue
		}
		if currentSection != "" && line != "" && !strings.HasPrefix(line, "#!MANAGED-CONFIG") {
			customSections[currentSection] = append(customSections[currentSection], rawLine)
		}
	}
	if len(sectionOrder) == 0 {
		return generatedSections
	}
	result := append([]string(nil), generatedSections...)
	for _, secName := range sectionOrder {
		lower := strings.ToLower(secName)
		if surgeProtectedSections[lower] {
			continue
		}
		secLines := customSections[secName]
		if lower == "general" && len(result) > 0 {
			result[0] = managedLine + "[General]\n" + strings.Join(secLines, "\n")
		} else {
			result = append(result, "["+secName+"]\n"+strings.Join(secLines, "\n"))
		}
	}
	return result
}

// GenerateSubconverterIniConfig renders external Subconverter INI rulesets and proxy groups from visual rule selections.
func GenerateSubconverterIniConfig(cvr NormalizedCustomVisualRules) string {
	selectedIDs := cvr.SelectedRules
	if len(selectedIDs) == 0 {
		selectedIDs = GetSmartPresetRuleIds("balanced")
	}
	lines := []string{"[custom]"}

	for _, custom := range cvr.CustomRules {
		for _, cidr := range custom.SrcIpCidr {
			lines = append(lines, fmt.Sprintf("ruleset=%s,[]SRC-IP-CIDR,%s", custom.Name, cidr))
		}
		for _, d := range custom.DomainSuffix {
			lines = append(lines, fmt.Sprintf("ruleset=%s,[]DOMAIN-SUFFIX,%s", custom.Name, d))
		}
		for _, k := range custom.DomainKeyword {
			lines = append(lines, fmt.Sprintf("ruleset=%s,[]DOMAIN-KEYWORD,%s", custom.Name, k))
		}
		for _, site := range custom.RuleSet {
			lines = append(lines, fmt.Sprintf("ruleset=%s,[]GEOSITE,%s", custom.Name, site))
		}
		for _, cidr := range custom.IpCidr {
			lines = append(lines, fmt.Sprintf("ruleset=%s,[]IP-CIDR,%s,no-resolve", custom.Name, cidr))
		}
	}

	var domainIni, ipIni []string
	for _, ruleID := range selectedIDs {
		cat, ok := VisualRuleMap[ruleID]
		if !ok {
			continue
		}
		if cat.SurgeList != "" {
			domainIni = append(domainIni, fmt.Sprintf("ruleset=%s,%s", cat.GroupName, resolveAcl4ssrUrl(cat.SurgeList, false)))
		} else {
			for _, d := range cat.Domains {
				domainIni = append(domainIni, fmt.Sprintf("ruleset=%s,[]DOMAIN-SUFFIX,%s", cat.GroupName, d))
			}
			for _, cidr := range cat.IpCidrs {
				ipIni = append(ipIni, fmt.Sprintf("ruleset=%s,[]IP-CIDR,%s,no-resolve", cat.GroupName, cidr))
			}
		}
		if cat.ID == "cn_services" {
			ipIni = append(ipIni, fmt.Sprintf("ruleset=%s,[]GEOIP,CN", cat.GroupName))
		}
	}
	lines = append(lines, domainIni...)
	lines = append(lines, ipIni...)
	lines = append(lines, fmt.Sprintf("ruleset=%s,[]FINAL", FinalFallbackGroup), "")

	regionRegexGroups := []struct {
		Name  string
		Regex string
	}{
		{"🇭🇰 香港节点", "(港|HK|Hong Kong|HongKong)"},
		{"🇹🇼 台湾节点", "(台|TW|Taiwan|新北|彰化)"},
		{"🇸🇬 狮城节点", "(新加坡|坡|狮城|SG|Singapore)"},
		{"🇯🇵 日本节点", "(日本|川日|东京|大阪|泉日|埼玉|沪日|深日|JP|Japan)"},
		{"🇺🇸 美国节点", "(美|波特兰|达拉斯|俄勒冈|凤凰城|费利蒙|硅谷|拉斯维加斯|洛杉矶|圣何塞|圣克拉拉|西雅图|芝加哥|US|United States)"},
		{"🇰🇷 韩国节点", "(KR|Korea|KOR|首尔|韩|韓)"},
	}

	var regionNames []string
	if cvr.GroupByCountry {
		for _, r := range regionRegexGroups {
			regionNames = append(regionNames, r.Name)
		}
	}
	toIniRefs := func(members []string) string {
		refs := make([]string, len(members))
		for i, m := range members {
			refs[i] = "[]" + m
		}
		return strings.Join(refs, "`")
	}

	autoGroup := "♻️ 自动选择"
	lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`select`%s",
		DefaultSelectGroup,
		toIniRefs(BuildMasterGroupMembers(cvr.IncludeAutoSelect, true, regionNames, false, true)),
	))
	if cvr.IncludeAutoSelect {
		lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`url-test`.*`%s`300,,50", autoGroup, DefaultTestUrl))
	}
	lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`fallback`.*`%s`300,,50", DefaultFallbackGroup, DefaultTestUrl))
	lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`select`.*", DefaultManualGroup))

	emitted := map[string]bool{
		DefaultSelectGroup:   true,
		autoGroup:            true,
		DefaultFallbackGroup: true,
		DefaultManualGroup:   true,
	}
	for _, custom := range cvr.CustomRules {
		if emitted[custom.Name] {
			continue
		}
		emitted[custom.Name] = true
		members := toIniRefs(BuildRuleGroupCandidates(custom.Action, cvr.IncludeAutoSelect, true, regionNames, false, true))
		lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`select`%s", custom.Name, members))
	}
	for _, ruleID := range selectedIDs {
		cat, ok := VisualRuleMap[ruleID]
		if !ok || emitted[cat.GroupName] {
			continue
		}
		emitted[cat.GroupName] = true
		members := toIniRefs(BuildRuleGroupCandidates(cat.DefaultAction, cvr.IncludeAutoSelect, true, regionNames, false, cat.ID != "ai_services"))
		lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`select`%s", cat.GroupName, members))
	}
	if !emitted[FinalFallbackGroup] {
		emitted[FinalFallbackGroup] = true
		members := toIniRefs(BuildRuleGroupCandidates("proxy", cvr.IncludeAutoSelect, true, regionNames, false, true))
		lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`select`%s", FinalFallbackGroup, members))
	}
	if cvr.GroupByCountry {
		for _, r := range regionRegexGroups {
			lines = append(lines, fmt.Sprintf("custom_proxy_group=%s`url-test`%s`%s`300,,50", r.Name, r.Regex, DefaultTestUrl))
		}
	}

	lines = append(lines, "", "enable_rule_generator=true", "overwrite_original_rules=true")
	return strings.Join(lines, "\n") + "\n"
}
