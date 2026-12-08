package subscription

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// --- Clash Config Envelope & Multi-Socks ---

// CreateBaseClashConfig assembles the ordered Clash/Mihomo root OrderedMap.
func CreateBaseClashConfig(dns *OrderedMap, proxies []*OrderedMap, proxyGroups []*OrderedMap, ruleProviders *OrderedMap, rules []string, managedConfigUrl string, extraTopLevel ...OrderedKV) *OrderedMap {
	om := NewOrderedMap(
		OrderedKV{"mixed-port", 7890},
		OrderedKV{"allow-lan", false},
		OrderedKV{"bind-address", "127.0.0.1"},
		OrderedKV{"ipv6", false},
		OrderedKV{"mode", "rule"},
		OrderedKV{"log-level", "info"},
		OrderedKV{"unified-delay", true},
		OrderedKV{"tcp-concurrent", true},
		OrderedKV{"find-process-mode", "strict"},
		OrderedKV{"geodata-mode", true},
		OrderedKV{"geodata-loader", "memconservative"},
		OrderedKV{"geo-auto-update", true},
		OrderedKV{"geo-update-interval", 24},
	)
	for _, kv := range extraTopLevel {
		om.Set(kv.Key, kv.Value)
	}
	om.Set("sniffer", DefaultSnifferConfig())
	om.Set("dns", dns)
	om.Set("proxies", proxies)
	om.Set("proxy-groups", proxyGroups)
	if ruleProviders != nil && len(ruleProviders.Entries) > 0 {
		om.Set("rule-providers", ruleProviders)
	}
	om.Set("rules", rules)
	om.Set("profile", NewOrderedMap(
		OrderedKV{"store-selected", true},
		OrderedKV{"store-fake-ip", true},
		OrderedKV{"subscription-url", managedConfigUrl},
	))
	return om
}

// BuildMultiSocksBindings allocates deterministic local SOCKS5 listener ports for routable nodes.
func BuildMultiSocksBindings(nodes []*core.NodeIR, cfg *MultiSocksConfig) []MultiSocksBinding {
	if cfg == nil {
		return nil
	}
	var realNodes []*core.NodeIR
	for _, n := range nodes {
		if n != nil && strings.TrimSpace(n.Name) != "" && !core.IsVirtualInfoNode(n) {
			realNodes = append(realNodes, n)
		}
	}
	startPort := cfg.StartPort
	if startPort <= 0 {
		startPort = cfg.BasePort
	}
	if startPort < 1 || startPort > maxMultiSocksTcpPort {
		startPort = defaultMultiSocksStartPort
	}
	listen := cfg.Listen
	if listen != "0.0.0.0" {
		listen = "127.0.0.1"
	}
	maxPorts := cfg.MaxPorts
	if maxPorts < 1 {
		maxPorts = defaultMultiSocksMaxPorts
	}
	user := strings.TrimSpace(cfg.Username)
	pass := strings.TrimSpace(cfg.Password)
	hasAuth := user != "" && pass != ""

	var bindings []MultiSocksBinding
	for idx, n := range realNodes {
		if len(bindings) >= maxPorts {
			break
		}
		port := startPort + idx
		if port > maxMultiSocksTcpPort {
			break
		}
		pName := strings.TrimSpace(n.Name)
		meta := n.Metadata
		if meta == nil {
			extracted := core.ExtractNodeMetadata(pName)
			meta = &extracted
		}
		reg := "其他"
		if meta != nil && strings.TrimSpace(meta.Region) != "" {
			reg = strings.TrimSpace(meta.Region)
		}
		b := MultiSocksBinding{
			Port:      port,
			Listen:    listen,
			Protocol:  "socks5",
			Node:      n,
			Proxy:     pName,
			ProxyName: pName,
			Region:    reg,
		}
		if hasAuth {
			b.Username = user
			b.Password = pass
		}
		bindings = append(bindings, b)
	}
	return bindings
}

// BuildMihomoSocksListeners builds Mihomo `listeners` entries from MultiSocksBinding list.
func BuildMihomoSocksListeners(bindings []MultiSocksBinding) []*OrderedMap {
	if len(bindings) == 0 {
		return nil
	}
	out := make([]*OrderedMap, 0, len(bindings))
	for _, b := range bindings {
		om := NewOrderedMap(
			OrderedKV{"name", fmt.Sprintf("socks-%d", b.Port)},
			OrderedKV{"type", "socks"},
			OrderedKV{"listen", b.Listen},
			OrderedKV{"port", b.Port},
			OrderedKV{"proxy", b.ProxyName},
			OrderedKV{"udp", true},
		)
		if b.Username != "" && b.Password != "" {
			om.Set("users", []*OrderedMap{
				NewOrderedMap(OrderedKV{"username", b.Username}, OrderedKV{"password", b.Password}),
			})
		}
		out = append(out, om)
	}
	return out
}

// BuildLiteMultiSocksClashConfig creates the lightweight multi-socks-only Clash config.
func BuildLiteMultiSocksClashConfig(proxies []*OrderedMap, listeners []*OrderedMap, listen MultiSocksListen, clashApiFields []OrderedKV, managedConfigUrl string) *OrderedMap {
	proxyNames := make([]string, 0, len(proxies))
	for _, p := range proxies {
		if v, ok := p.Get("name"); ok {
			if s, ok := v.(string); ok && s != "" {
				proxyNames = append(proxyNames, s)
			}
		}
	}
	allowLan := listen == "0.0.0.0"
	bindAddr := "127.0.0.1"
	if allowLan {
		bindAddr = "*"
	}
	dnsOM := NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"ipv6", false},
		OrderedKV{"enhanced-mode", "fake-ip"},
		OrderedKV{"default-nameserver", []string{"223.5.5.5", "119.29.29.29"}},
		OrderedKV{"nameserver", []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"}},
	)
	om := NewOrderedMap(
		OrderedKV{"mixed-port", 7890},
		OrderedKV{"allow-lan", allowLan},
		OrderedKV{"bind-address", bindAddr},
		OrderedKV{"ipv6", false},
		OrderedKV{"mode", "rule"},
		OrderedKV{"log-level", "warning"},
		OrderedKV{"unified-delay", true},
		OrderedKV{"tcp-concurrent", true},
		OrderedKV{"find-process-mode", "off"},
	)
	for _, kv := range clashApiFields {
		om.Set(kv.Key, kv.Value)
	}
	om.Set("dns", dnsOM)
	om.Set("proxies", proxies)
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	groupMembers := append([]string{"DIRECT"}, proxyNames...)
	om.Set("proxy-groups", []*OrderedMap{
		NewOrderedMap(
			OrderedKV{"name", DefaultSelectGroup},
			OrderedKV{"type", "select"},
			OrderedKV{"proxies", groupMembers},
		),
	})
	om.Set("rules", []string{"MATCH,DIRECT"})
	profileOM := NewOrderedMap(
		OrderedKV{"store-selected", true},
		OrderedKV{"store-fake-ip", true},
	)
	if managedConfigUrl != "" {
		profileOM.Set("subscription-url", managedConfigUrl)
	}
	om.Set("profile", profileOM)
	return om
}

// ApplyMihomoChainProxyToClashMap applies x-mihub-chain-proxy rules to a raw Clash YAML config map.
func ApplyMihomoChainProxyToClashMap(parsed map[string]any, nodeIRs []*core.NodeIR, chainConfigs []ChainProxyConfig, enableDialerProxy bool) ([]*core.NodeIR, []any) {
	rawGroups, _ := parsed["proxy-groups"].([]any)
	if len(chainConfigs) == 0 || len(nodeIRs) == 0 || len(rawGroups) == 0 {
		return nodeIRs, rawGroups
	}
	var tplGroups []TemplateGroup
	rawByName := make(map[string]map[string]any, len(rawGroups))
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		gName := strings.TrimSpace(fmt.Sprintf("%v", gm["name"]))
		if gName == "" {
			continue
		}
		rawByName[gName] = gm
		gType := strings.TrimSpace(fmt.Sprintf("%v", gm["type"]))
		if gType == "" || gm["type"] == nil {
			gType = "select"
		}
		var members []string
		if arr, ok := gm["proxies"].([]any); ok {
			for _, m := range arr {
				if s := strings.TrimSpace(fmt.Sprintf("%v", m)); s != "" {
					members = append(members, s)
				}
			}
		}
		optsMap := make(map[string]any)
		for k, v := range gm {
			if k != "name" && k != "type" && k != "proxies" {
				optsMap[k] = v
			}
		}
		tplGroups = append(tplGroups, TemplateGroup{
			Name:    gName,
			Type:    gType,
			Members: members,
			Options: optsMap,
		})
	}
	model := &UnifiedTemplateModel{
		Proxies: append([]*core.NodeIR(nil), nodeIRs...),
		Groups:  tplGroups,
		Extras:  TemplateExtras{ChainProxy: chainConfigs},
	}
	ApplyMihomoChainProxy(model, enableDialerProxy)

	chainGroupNames := make(map[string]bool)
	for _, cc := range chainConfigs {
		if g := strings.TrimSpace(cc.Group); g != "" {
			chainGroupNames[g] = true
		}
		if e := strings.TrimSpace(cc.Entry); e != "" {
			chainGroupNames[e] = true
		}
	}
	dynamicKeys := []string{"include-all", "include-all-proxies", "use", "filter", "exclude-filter"}
	nextGroups := make([]any, 0, len(model.Groups))
	for _, g := range model.Groups {
		rawG := rawByName[g.Name]
		outG := make(map[string]any)
		for k, v := range rawG {
			outG[k] = v
		}
		outG["name"] = g.Name
		if g.Type != "" {
			outG["type"] = g.Type
		}
		_, hadProxies := rawG["proxies"]
		if chainGroupNames[g.Name] || rawG == nil || hadProxies {
			arr := make([]any, len(g.Members))
			for i, m := range g.Members {
				arr[i] = m
			}
			outG["proxies"] = arr
		}
		if enableDialerProxy && chainGroupNames[g.Name] {
			for _, dk := range dynamicKeys {
				delete(outG, dk)
			}
		}
		nextGroups = append(nextGroups, outG)
	}
	return model.Proxies, nextGroups
}

// ApplyMihomoChainProxy expands custom_chain_proxy rules in UnifiedTemplateModel.
func ApplyMihomoChainProxy(model *UnifiedTemplateModel, enableDialerProxy bool) {
	if model == nil || len(model.Extras.ChainProxy) == 0 || len(model.Proxies) == 0 {
		return
	}
	baseNames := make([]string, 0, len(model.Proxies))
	seenBase := make(map[string]bool)
	for _, p := range model.Proxies {
		if p != nil && p.Name != "" && !seenBase[p.Name] {
			seenBase[p.Name] = true
			baseNames = append(baseNames, p.Name)
		}
	}
	if len(baseNames) == 0 {
		return
	}
	usedNames := make(map[string]bool, len(baseNames))
	for _, n := range baseNames {
		usedNames[n] = true
	}
	reservedNames := make(map[string]bool)
	handledGroups := make(map[string]bool)
	landingNames := make(map[string]bool)
	for _, cfg := range model.Extras.ChainProxy {
		if g := strings.TrimSpace(cfg.Group); g != "" {
			landingNames[g] = true
		}
	}

	ensureGroup := func(name string, members []string) int {
		for i := range model.Groups {
			if model.Groups[i].Name == name {
				return i
			}
		}
		model.Groups = append(model.Groups, TemplateGroup{
			Name:    name,
			Type:    "select",
			Members: append([]string(nil), members...),
			Options: map[string]any{},
		})
		return len(model.Groups) - 1
	}

	dynamicKeys := []string{"include-all", "include-all-proxies", "use", "filter", "exclude-filter"}
	clearDyn := func(g *TemplateGroup) {
		g.Filters = nil
		for _, k := range dynamicKeys {
			delete(g.Options, k)
		}
	}

	baseProxiesSnap := append([]*core.NodeIR(nil), model.Proxies...)
	for _, cfg := range model.Extras.ChainProxy {
		landingName := strings.TrimSpace(cfg.Group)
		entryName := strings.TrimSpace(cfg.Entry)
		if landingName == "" || entryName == "" || landingName == entryName || handledGroups[landingName] || landingNames[entryName] {
			continue
		}
		handledGroups[landingName] = true
		prefix := cfg.Prefix
		if prefix == "" {
			prefix = landingName + " - "
		}
		entryIdx := ensureGroup(entryName, baseNames)
		landingIdx := ensureGroup(landingName, nil)
		if len(model.Groups[entryIdx].Members) == 0 {
			model.Groups[entryIdx].Members = append([]string(nil), baseNames...)
		}
		if !enableDialerProxy {
			if len(model.Groups[landingIdx].Members) == 0 {
				model.Groups[landingIdx].Members = append([]string(nil), baseNames...)
			}
			continue
		}

		copyNames := make([]string, 0, len(baseProxiesSnap))
		for _, bp := range baseProxiesSnap {
			if bp == nil || bp.Name == "" {
				continue
			}
			name := prefix + bp.Name
			suffix := 2
			for usedNames[name] {
				name = fmt.Sprintf("%s%s (%d)", prefix, bp.Name, suffix)
				suffix++
			}
			usedNames[name] = true
			reservedNames[name] = true
			cp := *bp
			cp.Name = name
			cp.DialerProxy = entryName
			model.Proxies = append(model.Proxies, &cp)
			copyNames = append(copyNames, name)
		}

		model.Groups[landingIdx].Type = "select"
		model.Groups[landingIdx].Members = copyNames
		clearDyn(&model.Groups[landingIdx])

		filteredEntry := make([]string, 0, len(model.Groups[entryIdx].Members))
		for _, m := range model.Groups[entryIdx].Members {
			if m != landingName && !reservedNames[m] {
				filteredEntry = append(filteredEntry, m)
			}
		}
		model.Groups[entryIdx].Members = filteredEntry
		clearDyn(&model.Groups[entryIdx])
	}
}

// --- Shadowrocket Ordering & Rule Bundle ---

var srRegions = []string{"美国", "香港", "台湾", "日本", "新加坡", "韩国", "英国", "德国", "法国", "加拿大", "澳大利亚"}
var (
	srFlagRe       = regexp.MustCompile(`^([\x{1F1E6}-\x{1F1FF}]{2})\s*`)
	srMultRe       = regexp.MustCompile(`(?i)(?:^|[-\s✨])(\d+(?:\.\d+)?\s*(?:x|×|倍))\s*[-–—]?\s*$`)
	srOptimizeRe   = regexp.MustCompile(`移动优化|[[\]【】✨]`)
	srSepRe        = regexp.MustCompile(`\s*[-–—|]+\s*`)
	srTrimDashRe   = regexp.MustCompile(`^[\s-]+|[\s-]+$`)
	srMultiDashRe  = regexp.MustCompile(`\s*--+\s*`)
	srBadNameChars = regexp.MustCompile(`[,="\\]+`)
	srSpaceRe      = regexp.MustCompile(`\s+`)
	srInfoNameRe   = regexp.MustCompile(`到期|剩余流量|流量剩余`)
	srInfoExpiryRe = regexp.MustCompile(`到期|剩余|流量|过期`)
	srLosAngelesRe = regexp.MustCompile(`(?i)洛杉矶|los\s*angeles`)
)

// Regional Chinese display names for ISO-3166-1 alpha-2 codes (matching JS Intl.DisplayNames(['zh-Hans'], {type:'region'})).
var zhHansRegions = map[string]string{
	"HK": "香港", "MO": "澳门", "TW": "台湾", "CN": "中国",
	"JP": "日本", "KR": "韩国", "SG": "新加坡", "US": "美国",
	"GB": "英国", "UK": "英国", "DE": "德国", "FR": "法国",
	"CA": "加拿大", "AU": "澳大利亚", "BR": "巴西", "ES": "西班牙",
	"NL": "荷兰", "RU": "俄罗斯", "IN": "印度", "TR": "土耳其",
	"ID": "印度尼西亚", "MY": "马来西亚", "TH": "泰国", "VN": "越南",
	"PH": "菲律宾", "IT": "意大利", "CH": "瑞士", "SE": "瑞典",
	"NO": "挪威", "FI": "芬兰", "DK": "丹麦", "IE": "爱尔兰",
	"PL": "波兰", "AT": "奥地利", "BE": "比利时", "PT": "葡萄牙",
	"UA": "乌克兰", "AR": "阿根廷", "MX": "墨西哥", "CL": "智利",
	"NZ": "新西兰", "ZA": "南非", "AE": "阿联酋", "IL": "以色列",
}

var zhHansRegionStripRe = func() map[string]*regexp.Regexp {
	m := make(map[string]*regexp.Regexp, len(zhHansRegions))
	for _, country := range zhHansRegions {
		if country == "" {
			continue
		}
		if _, exists := m[country]; !exists {
			m[country] = regexp.MustCompile(`(^|[-\s])` + regexp.QuoteMeta(country) + `(?:地区)?($|[-\s]|[0-9]|家宽)`)
		}
	}
	return m
}()

var srRegionRank = func() map[string]int {
	m := make(map[string]int, len(srRegions))
	for i, r := range srRegions {
		m[r] = i
	}
	return m
}()

func compactShadowrocketNodeName(original string) string {
	text := strings.TrimSpace(original)
	if text == "" {
		return "节点"
	}
	if srInfoNameRe.MatchString(text) {
		s := srBadNameChars.ReplaceAllString(text, " ")
		return strings.TrimSpace(srSpaceRe.ReplaceAllString(s, " "))
	}
	flag := ""
	if m := srFlagRe.FindStringSubmatch(text); m != nil {
		flag = m[1]
	}
	shownFlag := flag
	if shownFlag == "🇺🇲" {
		shownFlag = "🇺🇸"
	}
	if shownFlag == "🇮🇳" && strings.Contains(text, "印度尼西亚") {
		shownFlag = "🇮🇩"
	}
	multiplier := ""
	if m := srMultRe.FindStringSubmatch(text); m != nil {
		multiplier = m[1]
	}
	labels := srMultRe.ReplaceAllString(text, "")
	labels = srFlagRe.ReplaceAllString(labels, "")
	labels = srOptimizeRe.ReplaceAllString(labels, "")
	labels = srSepRe.ReplaceAllString(labels, "-")
	labels = srTrimDashRe.ReplaceAllString(labels, "")

	name := labels
	if shownFlag != "" {
		var code []byte
		for len(shownFlag) > 0 {
			r, sz := utf8.DecodeRuneInString(shownFlag)
			shownFlagCopy := r
			shownFlag = shownFlag[sz:]
			if shownFlagCopy >= 0x1F1E6 && shownFlagCopy <= 0x1F1FF {
				code = append(code, byte(shownFlagCopy-0x1F1E6+'A'))
			}
		}
		if len(code) == 2 {
			if country, ok := zhHansRegions[string(code)]; ok && country != "" {
				if re := zhHansRegionStripRe[country]; re != nil {
					name = re.ReplaceAllString(labels, "${1}${2}")
					name = srMultiDashRe.ReplaceAllString(name, "-")
					name = srTrimDashRe.ReplaceAllString(name, "")
				}
			}
		}
	}
	if flag == "🇺🇲" {
		shownFlag = "🇺🇸"
	} else if flag == "🇮🇳" && strings.Contains(text, "印度尼西亚") {
		shownFlag = "🇮🇩"
	} else {
		shownFlag = flag
	}
	name = strings.TrimSpace(srSpaceRe.ReplaceAllString(srBadNameChars.ReplaceAllString(name, " "), " "))
	if name == "" {
		name = "节点"
	}
	var parts []string
	if shownFlag != "" {
		parts = append(parts, shownFlag)
	}
	parts = append(parts, name)
	if multiplier != "" {
		parts = append(parts, multiplier)
	}
	return strings.Join(parts, " ")
}

func safeShadowrocketName(raw string) string {
	clean := strings.ReplaceAll(strings.ReplaceAll(raw, "\r", " "), "\n", " ")
	clean = srBadNameChars.ReplaceAllString(clean, " ")
	clean = strings.TrimSpace(srSpaceRe.ReplaceAllString(clean, " "))
	if clean == "" {
		return "Untitled"
	}
	return clean
}

// ShadowrocketProxyNames computes deduplicated Shadowrocket-safe proxy display names.
func ShadowrocketProxyNames(proxies []*core.NodeIR, reserved []string, compact bool) []string {
	used := make(map[string]bool)
	for _, r := range append(append([]string(nil), reserved...), "DIRECT", "PROXY", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE") {
		used[strings.ToLower(r)] = true
	}
	names := make([]string, len(proxies))
	var unchanged, changed []int
	for i, p := range proxies {
		origName := ""
		if p != nil {
			origName = p.Name
		}
		if compact {
			names[i] = compactShadowrocketNodeName(origName)
		} else {
			names[i] = safeShadowrocketName(origName)
		}
		if names[i] == origName {
			unchanged = append(unchanged, i)
		} else {
			changed = append(changed, i)
		}
	}
	order := append(unchanged, changed...)
	for _, idx := range order {
		base := names[idx]
		if base == "" {
			base = "节点"
		}
		name := base
		serial := 2
		for used[strings.ToLower(name)] {
			name = fmt.Sprintf("%s (%d)", base, serial)
			serial++
		}
		names[idx] = name
		used[strings.ToLower(name)] = true
	}
	return names
}

func shadowrocketIdentity(ir *core.NodeIR) string {
	if ir == nil || ir.Server == "" {
		return ""
	}
	secret := ""
	user := ""
	if ir.Auth != nil {
		if ir.Auth.UUID != "" {
			secret = ir.Auth.UUID
		} else if ir.Auth.Password != "" {
			secret = ir.Auth.Password
		}
		user = ir.Auth.Username
	}
	var b strings.Builder
	b.Grow(len(ir.Protocol) + len(ir.Server) + len(secret) + len(user) + 16)
	b.WriteByte('[')
	b.WriteString(strconv.Quote(strings.ToLower(ir.Protocol)))
	b.WriteByte(',')
	b.WriteString(strconv.Quote(strings.ToLower(ir.Server)))
	b.WriteByte(',')
	b.WriteString(strconv.Quote(secret))
	b.WriteByte(',')
	b.WriteString(strconv.Quote(user))
	b.WriteByte(']')
	return b.String()
}

// ManualProxySourceItem describes a subscription/manual node source entry for ManualProxyKeys.
type ManualProxySourceItem struct {
	URL              string
	Name             string
	Enabled          *bool
	IsFromSubProfile bool
	IsManualNode     *bool
}

var httpSchemePrefixRe = regexp.MustCompile(`(?i)^https?://`)

func isManualNodeSourceItem(src ManualProxySourceItem) bool {
	u := strings.TrimSpace(src.URL)
	if u == "" {
		return false
	}
	if src.IsManualNode != nil {
		return *src.IsManualNode
	}
	if !httpSchemePrefixRe.MatchString(u) {
		return true
	}
	return repo.IsHTTPProxyNodeURL(u)
}

// ManualProxyKeys extracts deterministic identity keys for enabled manual nodes (Los Angeles first).
func ManualProxyKeys(sources []ManualProxySourceItem) []string {
	var manual []ManualProxySourceItem
	for _, src := range sources {
		if src.Enabled != nil && !*src.Enabled {
			continue
		}
		if src.IsFromSubProfile || !isManualNodeSourceItem(src) {
			continue
		}
		manual = append(manual, src)
	}
	sort.SliceStable(manual, func(i, j int) bool {
		li := 0
		if srLosAngelesRe.MatchString(manual[i].Name) {
			li = 1
		}
		lj := 0
		if srLosAngelesRe.MatchString(manual[j].Name) {
			lj = 1
		}
		return lj < li
	})
	f := false
	var keys []string
	for _, src := range manual {
		irs := core.ParseURLsToNodeIRs([]string{src.URL}, core.BatchParseOptions{AddFlagEmoji: &f})
		for _, ir := range irs {
			if k := shadowrocketIdentity(ir); k != "" {
				keys = append(keys, k)
			}
		}
	}
	return keys
}

func shadowrocketRankAndRegion(ir *core.NodeIR, ranks map[string]int, preferredLen int) (int, string) {
	key := shadowrocketIdentity(ir)
	if key != "" {
		if rIdx, ok := ranks[key]; ok {
			return rIdx - preferredLen - 1, ""
		}
	}
	if ir != nil && srInfoExpiryRe.MatchString(ir.Name) {
		p := strings.ToLower(ir.Protocol)
		if p == "http" || p == "trojan" {
			return 1000, ""
		}
	}
	region := ""
	if ir != nil {
		region = core.ExtractNodeRegion(ir.Name)
	}
	if idx, ok := srRegionRank[region]; ok {
		return idx, region
	}
	return 100, region
}

// SortShadowrocketProxies sorts NodeIRs: preferred manual keys first, regions by srRegions order, info nodes last.
func SortShadowrocketProxies(proxies []*core.NodeIR, preferredKeys []string) []*core.NodeIR {
	ranks := make(map[string]int, len(preferredKeys))
	for i, k := range preferredKeys {
		ranks[k] = i
	}
	type sortItem struct {
		ir     *core.NodeIR
		rank   int
		region string
	}
	items := make([]sortItem, len(proxies))
	for i, ir := range proxies {
		r, reg := shadowrocketRankAndRegion(ir, ranks, len(preferredKeys))
		items[i] = sortItem{ir: ir, rank: r, region: reg}
	}
	zhCollator := collate.New(language.MustParse("zh-CN"))
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].rank != items[j].rank {
			return items[i].rank < items[j].rank
		}
		if items[i].rank == 100 {
			return zhCollator.CompareString(items[i].region, items[j].region) < 0
		}
		return false
	})
	out := make([]*core.NodeIR, len(items))
	for i, it := range items {
		out[i] = it.ir
	}
	return out
}

// SortShadowrocketNodeList sorts raw node URL lines for Shadowrocket base64 subscription output.
func SortShadowrocketNodeList(nodeList string, preferredKeys []string, compactNames bool) string {
	rawLines := strings.Split(strings.ReplaceAll(nodeList, "\r\n", "\n"), "\n")
	nonEmpty := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if strings.TrimSpace(l) != "" {
			nonEmpty = append(nonEmpty, l)
		}
	}
	if len(nonEmpty) == 0 {
		return ""
	}
	f := false
	parsedIRs := core.ParseURLsToNodeIRs(nonEmpty, core.BatchParseOptions{AddFlagEmoji: &f})

	ranks := make(map[string]int, len(preferredKeys))
	for i, k := range preferredKeys {
		ranks[k] = i
	}
	type entry struct {
		line   string
		ir     *core.NodeIR
		rank   int
		region string
	}
	entries := make([]entry, len(nonEmpty))
	for i, l := range nonEmpty {
		var ir *core.NodeIR
		if i < len(parsedIRs) && parsedIRs[i] != nil {
			ir = parsedIRs[i]
		} else {
			ir = &core.NodeIR{Name: "", Protocol: "unknown"}
		}
		r, reg := shadowrocketRankAndRegion(ir, ranks, len(preferredKeys))
		entries[i] = entry{line: l, ir: ir, rank: r, region: reg}
	}

	zhCollator := collate.New(language.MustParse("zh-CN"))
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].rank != entries[j].rank {
			return entries[i].rank < entries[j].rank
		}
		if entries[i].rank == 100 {
			return zhCollator.CompareString(entries[i].region, entries[j].region) < 0
		}
		return false
	})

	var names []string
	if compactNames {
		var named []*core.NodeIR
		for _, e := range entries {
			if e.ir.Name != "" {
				named = append(named, e.ir)
			}
		}
		names = ShadowrocketProxyNames(named, nil, true)
	}
	namedIdx := 0
	lines := make([]string, len(entries))
	for i, e := range entries {
		if !compactNames || e.ir.Name == "" {
			lines[i] = e.line
			continue
		}
		name := names[namedIdx]
		namedIdx++
		if name == e.ir.Name {
			lines[i] = e.line
		} else {
			lines[i] = core.SetNodeName(e.line, name)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// FormatShadowrocketRuleBundle formats bundled Shadowrocket rules skipping existing keys and rewriting `,PROXY,`.
func FormatShadowrocketRuleBundle(bundle []ShadowrocketRuleBundleEntry, managedProxy string, existingKeys map[string]bool) string {
	if len(bundle) == 0 {
		return ""
	}
	var out []string
	for _, entry := range bundle {
		if entry.Key != "" && existingKeys[entry.Key] {
			continue
		}
		txt := entry.Text
		if entry.Proxy {
			txt = strings.Replace(txt, ",PROXY,", ","+managedProxy+",", 1)
		}
		out = append(out, txt)
	}
	return strings.Join(out, "\n")
}
