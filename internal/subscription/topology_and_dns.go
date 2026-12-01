package subscription

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"github.com/wkwbk/MiSub-Go/internal/core"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gopkg.in/yaml.v3"
)

const (
	DefaultTestUrl  = "http://www.gstatic.com/generate_204"
	QureIconRepo    = "https://raw.githubusercontent.com/Koolson/Qure/master/IconSet/Color"
	DNSProxyGroup   = "🌐 DNS 出口"
	SingboxCNRuleSet = "geosite-cn"

	defaultMultiSocksStartPort = 42000
	defaultMultiSocksMaxPorts  = 256
	maxMultiSocksTcpPort       = 65535
)

// DefaultBootstrapDNS is the default domestic IP DNS used to bootstrap DoH hostnames.
var DefaultBootstrapDNS = []string{"223.5.5.5", "119.29.29.29"}

// BuiltinPolicyTokens contains built-in terminal policy tokens.
var BuiltinPolicyTokens = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "ANY"}

var builtinPolicyTokenSet = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "ANY": true,
}

var autoGroupTypes = map[string]bool{
	"url-test": true, "fallback": true, "load-balance": true, "urltest": true,
}

var directPolicyTokens = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true,
}

// SingboxLocalRouteRules are prepended after sniffing rule in builtin Sing-Box generator.
var SingboxLocalRouteRules = []*OrderedMap{
	NewOrderedMap(
		OrderedKV{"ip_cidr", []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}},
		OrderedKV{"outbound", "DIRECT"},
	),
	NewOrderedMap(
		OrderedKV{"domain_suffix", []string{"localhost"}},
		OrderedKV{"outbound", "DIRECT"},
	),
}

// SingboxSniffRule is the first route rule for Sing-Box 1.11+.
var SingboxSniffRule = NewOrderedMap(OrderedKV{"action", "sniff"})

// PolicyGroupIcons maps common group names to Qure Color icon URLs for Loon/QuanX.
var PolicyGroupIcons = map[string]string{
	DefaultSelectGroup: QureIconRepo + "/Proxy.png",
	DefaultRelayGroup:  QureIconRepo + "/Proxy.png",
	FinalFallbackGroup: QureIconRepo + "/Final.png",
	RelayChainGroup:    QureIconRepo + "/Proxy.png",
	RelayEntryGroup:    QureIconRepo + "/Airport.png",
	"♻️ 自动选择":          QureIconRepo + "/Speedtest.png",
	"🔯 故障转移":          QureIconRepo + "/Relay.png",
	"🎬 视频广告":          QureIconRepo + "/Reject.png",
	"🎥 流媒体":           QureIconRepo + "/Video.png",
	"🍎 Apple":         QureIconRepo + "/Apple.png",
	"Ⓜ️ Microsoft":     QureIconRepo + "/Microsoft.png",
	"📲 Telegram":      QureIconRepo + "/Telegram.png",
	"🎧 Spotify":       QureIconRepo + "/Spotify.png",
	"🇭🇰 香港节点":        QureIconRepo + "/Hong_Kong.png",
	"🇹🇼 台湾节点":        QureIconRepo + "/Taiwan.png",
	"🇯🇵 日本节点":        QureIconRepo + "/Japan.png",
	"🇸🇬 狮城节点":        QureIconRepo + "/Singapore.png",
	"🇺🇸 美国节点":        QureIconRepo + "/United_States.png",
	"🇰🇷 韩国节点":        QureIconRepo + "/South_Korea.png",
	"🇬🇧 英国节点":        QureIconRepo + "/United_Kingdom.png",
}

var (
	controlCharsRe    = regexp.MustCompile(`[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]`)
	infoNodeNameRe    = regexp.MustCompile(`(?i)剩余流量|流量剩余|套餐到期|到期时间|过期时间|下次重置|距离重置|流量重置|官网地址|最新域名|最新官网|您的订阅已到期`)
	iniNeedsQuoteRe   = regexp.MustCompile(`[,\s"=]`)
	dnsSchemeRe       = regexp.MustCompile(`^(?:https|tls|quic|udp|tcp)://`)
	ipv4LiteralRe     = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}$`)
	ipv6BracketRe     = regexp.MustCompile(`(?i)^\[[0-9a-f:]+\]$`)
)

func boolVal(p *bool) bool {
	return p != nil && *p
}

// CleanControlChars strips non-whitespace ASCII control characters while preserving tabs and newlines.
func CleanControlChars(s string) string {
	return controlCharsRe.ReplaceAllString(s, "")
}

// SanitizeIniNodeName normalizes a proxy name for INI-based client configs.
func SanitizeIniNodeName(name string, stripQuotesAndSemicolon bool) string {
	if name == "" {
		return "Untitled"
	}
	safe := CleanControlChars(name)
	safe = strings.ReplaceAll(safe, ",", " ")
	safe = strings.ReplaceAll(safe, "=", "-")
	if stripQuotesAndSemicolon {
		safe = strings.ReplaceAll(safe, ";", " ")
		safe = strings.ReplaceAll(safe, `"`, "")
		safe = strings.ReplaceAll(safe, `'`, "")
	}
	safe = strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(safe, " "))
	if safe == "" {
		return "Untitled"
	}
	return safe
}

// QuoteIniValue quotes INI scalar values when containing delimiters, spaces, quotes, or `=`.
func QuoteIniValue(val any, emptyForFalsy bool) string {
	if val == nil {
		return ""
	}
	s := fmt.Sprintf("%v", val)
	if emptyForFalsy && (s == "" || s == "false" || s == "0") {
		return ""
	}
	if iniNeedsQuoteRe.MatchString(s) {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// ParseNodeURLLines splits a newline-separated list of node URLs, filtering comments and empty lines.
func ParseNodeURLLines(nodeList string, stripControl bool) []string {
	raw := nodeList
	if stripControl {
		raw = CleanControlChars(raw)
	}
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t)
		}
	}
	return out
}

// GetUniqueName implements the `_1`, `_2` suffix strategy for builtin client generators.
func GetUniqueName(baseName string, usedNames map[string]int) string {
	count := usedNames[baseName] + 1
	usedNames[baseName] = count
	if count == 1 {
		return baseName
	}
	return fmt.Sprintf("%s_%d", baseName, count-1)
}

// DeduplicateNamesCollisionFreeIR performs collision-free `_1`, `_2` renaming in place across []*core.NodeIR.
func DeduplicateNamesCollisionFreeIR(nodes []*core.NodeIR) {
	if len(nodes) == 0 {
		return
	}
	occupied := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		if n != nil && n.Name != "" {
			occupied[n.Name] = true
		}
	}
	seen := make(map[string]bool, len(nodes))
	counters := make(map[string]int, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		orig := strings.TrimSpace(n.Name)
		if orig == "" {
			orig = "Untitled"
		}
		if !seen[orig] {
			seen[orig] = true
			n.Name = orig
			occupied[orig] = true
			continue
		}
		idx := counters[orig] + 1
		cand := fmt.Sprintf("%s_%d", orig, idx)
		for occupied[cand] {
			idx++
			cand = fmt.Sprintf("%s_%d", orig, idx)
		}
		counters[orig] = idx
		n.Name = cand
		occupied[cand] = true
		seen[cand] = true
	}
}

// IsInfoOnlyProxyIR checks whether a NodeIR represents an informational banner rather than a routable proxy.
func IsInfoOnlyProxyIR(ir *core.NodeIR) bool {
	if ir == nil {
		return false
	}
	if core.IsVirtualInfoNode(ir) {
		return true
	}
	return infoNodeNameRe.MatchString(strings.TrimSpace(ir.Name))
}

// --- Region Grouping ---

// RegionGroupNode is a minimal node descriptor used for region grouping & policy pruning.
type RegionGroupNode struct {
	Name     string
	Tag      string
	Metadata *core.NodeIRMetadata
}

// RegionGroupBucket holds nodes matching one geographic region.
type RegionGroupBucket struct {
	Name        string
	Tags        []string
	Nodes       []RegionGroupNode
	Count       int
	SelectorTag string
	UrltestTag  string
	FallbackTag string
}

var regionDisplayConfig = map[string]struct{ flag, name string }{
	"香港":   {"🇭🇰", "香港节点"},
	"台湾":   {"🇹🇼", "台湾节点"},
	"日本":   {"🇯🇵", "日本节点"},
	"新加坡":  {"🇸🇬", "狮城节点"},
	"美国":   {"🇺🇸", "美国节点"},
	"韩国":   {"🇰🇷", "韩国节点"},
	"英国":   {"🇬🇧", "英国节点"},
	"德国":   {"🇩🇪", "德国节点"},
	"法国":   {"🇫🇷", "法国节点"},
	"加拿大":  {"🇨🇦", "加拿大节点"},
	"澳大利亚": {"🇦🇺", "澳洲节点"},
	"巴西":   {"🇧🇷", "巴西节点"},
	"西班牙":  {"🇪🇸", "西班牙节点"},
	"荷兰":   {"🇳🇱", "荷兰节点"},
	"俄罗斯":  {"🇷🇺", "俄国节点"},
	"印度":   {"🇮🇳", "印度节点"},
	"土耳其":  {"🇹🇷", "土耳其节点"},
}

var regionGroupPatterns = []struct {
	name    string
	region  string
	pattern *regexp.Regexp
}{
	{"🇭🇰 香港节点", "香港", regexp.MustCompile(`(?i)港|HK|Hong Kong`)},
	{"🇹🇼 台湾节点", "台湾", regexp.MustCompile(`(?i)台|TW|Taiwan`)},
	{"🇯🇵 日本节点", "日本", regexp.MustCompile(`(?i)日|JP|Japan`)},
	{"🇸🇬 狮城节点", "新加坡", regexp.MustCompile(`(?i)狮城|新|SG|Singapore`)},
	{"🇺🇸 美国节点", "美国", regexp.MustCompile(`(?i)美|US|America`)},
	{"🇰🇷 韩国节点", "韩国", regexp.MustCompile(`(?i)韩|KR|Korea`)},
	{"🇬🇧 英国节点", "英国", regexp.MustCompile(`(?i)英|UK|England`)},
	{"🇩🇪 德国节点", "德国", regexp.MustCompile(`(?i)德|DE|Germany`)},
	{"🇫🇷 法国节点", "法国", regexp.MustCompile(`(?i)法|FR|France`)},
	{"🇧🇷 巴西节点", "巴西", regexp.MustCompile(`(?i)巴西|BR|Brazil`)},
	{"🇪🇸 西班牙节点", "西班牙", regexp.MustCompile(`(?i)西班牙|ES|Spain`)},
	{"🇳🇱 荷兰节点", "荷兰", regexp.MustCompile(`(?i)荷兰|NL|Netherlands`)},
	{"🇦🇺 澳洲节点", "澳大利亚", regexp.MustCompile(`(?i)澳|AU|Australia`)},
}

type normalizedRegionOverride struct {
	re     *regexp2.Regexp
	region string
}

func normalizeRegionOverrides(overrides []RegionOverrideRule) []normalizedRegionOverride {
	if len(overrides) == 0 {
		return nil
	}
	var out []normalizedRegionOverride
	for _, r := range overrides {
		if r.Pattern == "" || r.Region == "" {
			continue
		}
		opts := regexp2.RegexOptions(regexp2.IgnoreCase)
		if r.Flags != "" && !strings.Contains(r.Flags, "i") {
			opts = regexp2.None
		}
		re, err := regexp2.Compile(r.Pattern, opts)
		if err != nil {
			continue
		}
		re.MatchTimeout = 200 * time.Millisecond
		out = append(out, normalizedRegionOverride{re: re, region: strings.TrimSpace(r.Region)})
	}
	return out
}

// GroupNodeLinesByRegion groups nodes into geographic display buckets.
func GroupNodeLinesByRegion(nodes []RegionGroupNode, overrides []RegionOverrideRule) []RegionGroupBucket {
	normOverrides := normalizeRegionOverrides(overrides)
	var groupOrder []string
	groupMap := make(map[string][]RegionGroupNode)

	for _, node := range nodes {
		tagName := node.Tag
		if tagName == "" {
			tagName = node.Name
		}
		region := "其他"
		matchedOverride := false
		for _, ov := range normOverrides {
			if m, err := ov.re.MatchString(tagName); err == nil && m {
				region = ov.region
				matchedOverride = true
				break
			}
		}
		if !matchedOverride {
			if node.Metadata != nil && node.Metadata.Region != "" && node.Metadata.Region != "其他" {
				region = node.Metadata.Region
			} else {
				for _, pat := range regionGroupPatterns {
					if pat.pattern.MatchString(tagName) {
						// Match region-groups.ts L125: han runes of preset name minus "节点"
						m := hanRunesRe.FindString(pat.name)
						if m != "" {
							region = strings.ReplaceAll(m, "节点", "")
						}
						break
					}
				}
			}
		}

		cfg, ok := regionDisplayConfig[region]
		groupName := "🌍 " + region + "节点"
		if ok {
			groupName = cfg.flag + " " + cfg.name
		}
		if _, exists := groupMap[groupName]; !exists {
			groupOrder = append(groupOrder, groupName)
		}
		groupMap[groupName] = append(groupMap[groupName], node)
	}

	out := make([]RegionGroupBucket, 0, len(groupOrder))
	for _, gName := range groupOrder {
		matched := groupMap[gName]
		tags := make([]string, 0, len(matched))
		for _, item := range matched {
			t := item.Tag
			if t == "" {
				t = item.Name
			}
			tags = append(tags, t)
		}
		out = append(out, RegionGroupBucket{
			Name:        gName,
			Tags:        tags,
			Nodes:       matched,
			Count:       len(matched),
			SelectorTag: gName + " 选择",
			UrltestTag:  gName + " 测速",
			FallbackTag: gName + " 兜底",
		})
	}
	return out
}

// BuildRegionPolicyGroups produces visible region select groups and hidden auto url-test groups.
func BuildRegionPolicyGroups(proxies []RegionGroupNode, opts BuiltinGeneratorOptions, includeAutoSelect bool) (selectGroups []RegionPolicyGroup, supportGroups []RegionPolicyGroup, regionNames []string) {
	regions := GroupNodeLinesByRegion(proxies, opts.RegionOverrides)
	for _, region := range regions {
		autoName := "⚡️ " + strings.ReplaceAll(region.Name, "节点", "") + " - 自动测速"
		regionNames = append(regionNames, region.Name)

		members := make([]string, 0, len(region.Tags)+1)
		if includeAutoSelect {
			members = append(members, autoName)
		}
		members = append(members, region.Tags...)
		selectGroups = append(selectGroups, RegionPolicyGroup{
			Name:    region.Name,
			Type:    "select",
			Proxies: members,
		})

		if includeAutoSelect {
			h := true
			supportGroups = append(supportGroups, RegionPolicyGroup{
				Name:    autoName,
				Type:    "url-test",
				Proxies: append([]string(nil), region.Tags...),
				Hidden:  &h,
				Options: map[string]any{
					"url":       DefaultTestUrl,
					"interval":  300,
					"tolerance": 50,
					"lazy":      true,
				},
			})
		}
	}
	return
}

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
		if len(acyclic[i].Proxies) == 0 {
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

// --- Safe DNS Config & Sniffer ---

var defaultDomesticDNS = []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"}
var defaultForeignDNS = []string{"https://8.8.8.8/dns-query", "https://1.1.1.1/dns-query"}

// DefaultSnifferConfig returns the ordered Clash/Mihomo sniffer mapping matching sniffing-config.ts.
func DefaultSnifferConfig() *OrderedMap {
	return NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"force-dns-mapping", true},
		OrderedKV{"parse-pure-ip", true},
		OrderedKV{"override-destination", true},
		OrderedKV{"sniff", NewOrderedMap(
			OrderedKV{"TLS", NewOrderedMap(OrderedKV{"ports", []any{443, 8443}})},
			OrderedKV{"HTTP", NewOrderedMap(OrderedKV{"ports", []any{80, "8080-8880"}}, OrderedKV{"override-destination", true})},
			OrderedKV{"QUIC", NewOrderedMap(OrderedKV{"ports", []any{443}})},
		)},
		OrderedKV{"skip-domain", []string{"Mijia Cloud", "+.push.apple.com"}},
	)
}

func withDNSProxy(val, group string) string {
	t := strings.TrimSpace(val)
	if t == "" || t == "system" {
		return t
	}
	return t + "#" + group
}

func resolveBootstrapDNS(domestic []string) []string {
	if len(domestic) == len(defaultDomesticDNS) && domestic[0] == defaultDomesticDNS[0] && domestic[1] == defaultDomesticDNS[1] {
		return append([]string(nil), DefaultBootstrapDNS...)
	}
	var ips []string
	seen := make(map[string]bool)
	for _, item := range domestic {
		raw := strings.TrimSpace(item)
		if raw == "" || raw == "system" {
			continue
		}
		cand := raw
		if !dnsSchemeRe.MatchString(raw) {
			cand = "udp://" + raw
		}
		u, err := url.Parse(cand)
		if err != nil {
			continue
		}
		host := u.Hostname()
		if !ipv4LiteralRe.MatchString(host) && !ipv6BracketRe.MatchString(u.Host) {
			continue
		}
		clean := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if clean == "::1" || strings.HasPrefix(clean, "127.") || strings.HasPrefix(clean, "0.") {
			continue
		}
		if !seen[clean] {
			seen[clean] = true
			ips = append(ips, clean)
		}
	}
	if len(ips) > 0 {
		return ips
	}
	return append([]string(nil), DefaultBootstrapDNS...)
}

func parseDNSOverride(raw string) map[string]any {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil
	}
	var jsonMap map[string]any
	if err := json.Unmarshal([]byte(t), &jsonMap); err == nil && jsonMap != nil {
		return jsonMap
	}
	var yamlMap map[string]any
	if err := yaml.Unmarshal([]byte(t), &yamlMap); err == nil && yamlMap != nil {
		return yamlMap
	}
	return nil
}

// ResolveDnsPolicy resolves clean/polluted mode and domestic/foreign resolvers from an optional override.
func ResolveDnsPolicy(raw string, modeOverride string) (mode string, domestic, foreign, polluted []string) {
	mode = strings.ToLower(strings.TrimSpace(modeOverride))
	override := parseDNSOverride(raw)
	input := override
	if p, ok := override["policy"].(map[string]any); ok {
		input = make(map[string]any, len(override)+len(p))
		for k, v := range override {
			input[k] = v
		}
		for k, v := range p {
			input[k] = v
		}
	}
	if mode == "" && input != nil {
		if m, ok := input["mode"].(string); ok && m != "" {
			mode = strings.ToLower(strings.TrimSpace(m))
		} else if m, ok := input["dns-mode"].(string); ok && m != "" {
			mode = strings.ToLower(strings.TrimSpace(m))
		}
	}
	if mode != "polluted" {
		mode = "clean"
	}

	pickList := func(keys []string, fallback []string) []string {
		if input == nil {
			return append([]string(nil), fallback...)
		}
		for _, k := range keys {
			v, ok := input[k]
			if !ok || v == nil {
				continue
			}
			var rawVals []string
			switch tv := v.(type) {
			case []any:
				for _, item := range tv {
					rawVals = append(rawVals, fmt.Sprintf("%v", item))
				}
			case []string:
				rawVals = tv
			case string:
				rawVals = []string{tv}
			}
			var cleaned []string
			for _, rv := range rawVals {
				r := strings.TrimSpace(rv)
				if idx := strings.IndexByte(r, '#'); idx >= 0 {
					r = strings.TrimSpace(r[:idx])
				}
				if r != "" && r != "system" {
					if dnsSchemeRe.MatchString(r) || ipv4LiteralRe.MatchString(r) || strings.Contains(r, ":") {
						cleaned = append(cleaned, r)
					}
				}
			}
			if len(cleaned) > 0 {
				return cleaned
			}
		}
		return append([]string(nil), fallback...)
	}

	domestic = pickList([]string{"domestic", "domesticNameservers", "domestic-nameserver", "default-nameserver"}, defaultDomesticDNS)
	foreign = pickList([]string{"foreign", "foreignNameservers", "foreign-nameserver", "nameserver"}, defaultForeignDNS)
	polluted = pickList([]string{"polluted", "pollutedNameservers", "polluted-nameserver", "fallback"}, defaultForeignDNS)
	return
}

// ResolveSafeDnsConfig constructs the ordered Clash DNS OrderedMap matching safe-dns.ts.
func ResolveSafeDnsConfig(rawOverride, mode, proxyGroup string, subPolicies []SubscriptionDnsPolicyEntry) *OrderedMap {
	if proxyGroup == "" {
		proxyGroup = DNSProxyGroup
	}
	parsed := parseDNSOverride(rawOverride)
	if parsed != nil {
		if parsed["enable"] != nil || parsed["enhanced-mode"] != nil || parsed["proxy-server-nameserver"] != nil {
			return projectMapByKeyOrder(parsed, []string{
				"enable", "ipv6", "cache-algorithm", "enhanced-mode", "fake-ip-range",
				"fake-ip-filter-mode", "fake-ip-filter", "use-hosts", "use-system-hosts",
				"respect-rules", "default-nameserver", "nameserver", "nameserver-policy",
				"proxy-server-nameserver", "direct-nameserver", "direct-nameserver-follow-policy",
			})
		}
	}

	resolvedMode, domestic, foreign, polluted := ResolveDnsPolicy(rawOverride, mode)
	activeForeign := foreign
	if resolvedMode == "polluted" {
		activeForeign = polluted
	}
	foreignProxied := make([]string, len(activeForeign))
	for i, f := range activeForeign {
		foreignProxied[i] = withDNSProxy(f, proxyGroup)
	}

	nsPolicy := NewOrderedMap(
		OrderedKV{"geosite:private", append([]string(nil), domestic...)},
		OrderedKV{"geosite:cn", append([]string(nil), domestic...)},
	)
	for _, sp := range subPolicies {
		if len(sp.DomainFilters) > 0 && len(sp.Servers) > 0 {
			for _, dom := range sp.DomainFilters {
				nsPolicy.Set(dom, sp.Servers)
			}
		}
	}
	nsPolicy.Set("geosite:geolocation-!cn", append([]string(nil), foreignProxied...))

	dns := NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"ipv6", false},
		OrderedKV{"cache-algorithm", "arc"},
		OrderedKV{"enhanced-mode", "fake-ip"},
		OrderedKV{"fake-ip-range", "198.18.0.1/16"},
		OrderedKV{"fake-ip-filter-mode", "blacklist"},
		OrderedKV{"fake-ip-filter", []string{
			"geosite:private",
			"geosite:category-ntp",
			"geosite:connectivity-check",
			"*.lan",
			"*.local",
			"localhost",
			"*.arpa",
			"+.msftconnecttest.com",
			"+.msftncsi.com",
			"localhost.ptlogin2.qq.com",
		}},
		OrderedKV{"use-hosts", true},
		OrderedKV{"use-system-hosts", true},
		OrderedKV{"respect-rules", true},
		OrderedKV{"default-nameserver", resolveBootstrapDNS(domestic)},
		OrderedKV{"nameserver", foreignProxied},
		OrderedKV{"nameserver-policy", nsPolicy},
		OrderedKV{"proxy-server-nameserver", append([]string(nil), domestic...)},
		OrderedKV{"direct-nameserver", append([]string(nil), domestic...)},
		OrderedKV{"direct-nameserver-follow-policy", true},
	)

	if resolvedMode == "polluted" {
		dns.Set("fallback", append([]string(nil), foreignProxied...))
		dns.Set("fallback-filter", NewOrderedMap(
			OrderedKV{"geoip", true},
			OrderedKV{"geoip-code", "CN"},
			OrderedKV{"ipcidr", []string{"240.0.0.0/4", "0.0.0.0/32", "127.0.0.0/8", "100.64.0.0/10"}},
		))
	}
	return dns
}

func parseSingboxResolver(rawVal, tag, detour string) *OrderedMap {
	raw := strings.TrimSpace(rawVal)
	cand := raw
	if !dnsSchemeRe.MatchString(raw) {
		cand = "udp://" + raw
	}
	u, err := url.Parse(cand)
	if err != nil {
		return NewOrderedMap(OrderedKV{"tag", tag}, OrderedKV{"type", "udp"}, OrderedKV{"server", "223.5.5.5"}, OrderedKV{"server_port", 53})
	}
	sType := strings.TrimSuffix(u.Scheme, ":")
	server := strings.TrimSuffix(strings.TrimPrefix(u.Hostname(), "["), "]")
	port := 53
	if u.Port() != "" {
		if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 {
			port = p
		}
	} else if sType == "https" {
		port = 443
	} else if sType == "tls" {
		port = 853
	}
	om := NewOrderedMap(
		OrderedKV{"tag", tag},
		OrderedKV{"type", sType},
		OrderedKV{"server", server},
		OrderedKV{"server_port", port},
	)
	if detour != "" && strings.ToUpper(detour) != "DIRECT" {
		om.Set("detour", detour)
	}
	if sType == "https" {
		p := u.Path
		if p == "" {
			p = "/dns-query"
		}
		om.Set("path", p)
	}
	if sType == "tls" {
		om.Set("tls", NewOrderedMap(OrderedKV{"enabled", true}, OrderedKV{"server_name", server}))
	}
	return om
}

func isIPDNSServer(server string) bool {
	c := strings.TrimSpace(server)
	return ipv4LiteralRe.MatchString(c) || strings.Contains(c, ":")
}

// BuildSingboxDnsConfig constructs the ordered Sing-Box DNS configuration object matching safe-dns.ts.
func BuildSingboxDnsConfig(rawOverride, mode, proxyGroup string) *OrderedMap {
	if proxyGroup == "" {
		proxyGroup = DNSProxyGroup
	}
	resolvedMode, domestic, foreign, polluted := ResolveDnsPolicy(rawOverride, mode)
	activeForeign := foreign
	if resolvedMode == "polluted" {
		activeForeign = polluted
	}
	var domesticServers, foreignServers []*OrderedMap
	for i, v := range domestic {
		domesticServers = append(domesticServers, parseSingboxResolver(v, fmt.Sprintf("dns-cn-%d", i+1), ""))
	}
	for i, v := range activeForeign {
		foreignServers = append(foreignServers, parseSingboxResolver(v, fmt.Sprintf("dns-foreign-%d", i+1), proxyGroup))
	}
	domesticTag := "dns-cn-1"
	if len(domesticServers) > 0 {
		if t, ok := domesticServers[0].Get("tag"); ok {
			domesticTag = fmt.Sprintf("%v", t)
		}
	}
	foreignTag := "dns-foreign-1"
	if len(foreignServers) > 0 {
		if t, ok := foreignServers[0].Get("tag"); ok {
			foreignTag = fmt.Sprintf("%v", t)
		}
	}
	servers := append(append([]*OrderedMap(nil), domesticServers...), foreignServers...)
	needsBootstrap := false
	for _, srv := range servers {
		sv, _ := srv.Get("server")
		if !isIPDNSServer(fmt.Sprintf("%v", sv)) {
			needsBootstrap = true
			break
		}
	}
	if needsBootstrap {
		bootstrapTag := ""
		for _, srv := range domesticServers {
			sv, _ := srv.Get("server")
			if isIPDNSServer(fmt.Sprintf("%v", sv)) {
				t, _ := srv.Get("tag")
				bootstrapTag = fmt.Sprintf("%v", t)
				break
			}
		}
		if bootstrapTag == "" {
			bootstrapTag = "dns-bootstrap"
			servers = append(servers, NewOrderedMap(
				OrderedKV{"tag", bootstrapTag},
				OrderedKV{"type", "udp"},
				OrderedKV{"server", DefaultBootstrapDNS[0]},
				OrderedKV{"server_port", 53},
			))
		}
		for _, srv := range servers {
			sv, _ := srv.Get("server")
			if !isIPDNSServer(fmt.Sprintf("%v", sv)) {
				srv.Set("domain_resolver", bootstrapTag)
			}
		}
	}

	return NewOrderedMap(
		OrderedKV{"strategy", "prefer_ipv4"},
		OrderedKV{"servers", servers},
		OrderedKV{"rules", []*OrderedMap{
			NewOrderedMap(OrderedKV{"rule_set", []string{SingboxCNRuleSet}}, OrderedKV{"action", "route"}, OrderedKV{"server", domesticTag}),
			NewOrderedMap(OrderedKV{"domain_suffix", []string{".cn", ".lan", ".local"}}, OrderedKV{"action", "route"}, OrderedKV{"server", domesticTag}),
		}},
		OrderedKV{"final", foreignTag},
	)
}

// --- Clash Config Envelope & Multi-Socks ---

// CreateBaseClashConfig assembles the ordered Clash/Mihomo root OrderedMap matching client-shared.ts.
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
	om := NewOrderedMap(
		OrderedKV{"mixed-port", 7890},
		OrderedKV{"allow-lan", allowLan},
		OrderedKV{"bind-address", bindAddr},
		OrderedKV{"ipv6", false},
		OrderedKV{"mode", "rule"},
		OrderedKV{"log-level", "info"},
		OrderedKV{"unified-delay", true},
		OrderedKV{"tcp-concurrent", true},
	)
	for _, kv := range clashApiFields {
		om.Set(kv.Key, kv.Value)
	}
	om.Set("proxies", proxies)
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	om.Set("proxy-groups", []*OrderedMap{
		NewOrderedMap(
			OrderedKV{"name", DefaultSelectGroup},
			OrderedKV{"type", "select"},
			OrderedKV{"proxies", append(proxyNames, "DIRECT")},
		),
	})
	om.Set("rules", []string{"MATCH," + DefaultSelectGroup})
	if managedConfigUrl != "" {
		om.Set("profile", NewOrderedMap(
			OrderedKV{"store-selected", true},
			OrderedKV{"subscription-url", managedConfigUrl},
		))
	}
	return om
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

func compactShadowrocketNodeName(original string) string {
	text := strings.TrimSpace(original)
	if text == "" {
		return "节点"
	}
	if srInfoNameRe.MatchString(text) {
		s := regexp.MustCompile(`[,="\\]`).ReplaceAllString(text, " ")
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
				re := regexp.MustCompile(`(^|[-\s])` + regexp.QuoteMeta(country) + `(?:地区)?($|[-\s]|[0-9]|家宽)`)
				name = re.ReplaceAllString(labels, "${1}${2}")
				name = srMultiDashRe.ReplaceAllString(name, "-")
				name = srTrimDashRe.ReplaceAllString(name, "")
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
	clean = regexp.MustCompile(`[,="\\]`).ReplaceAllString(clean, " ")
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
	b, _ := json.Marshal([]string{
		strings.ToLower(ir.Protocol),
		strings.ToLower(ir.Server),
		secret,
		user,
	})
	return string(b)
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

func isHTTPProxyNodeURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !httpSchemePrefixRe.MatchString(trimmed) {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	if u.User != nil && (u.User.Username() != "" || func() bool { _, has := u.User.Password(); return has }()) {
		return true
	}
	portStr := u.Port()
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return false
	}
	if u.Path != "" && u.Path != "/" {
		return false
	}
	if !strings.Contains(trimmed, "#") || u.Fragment == "" {
		return false
	}
	allowed := map[string]bool{"sni": true, "peer": true, "allowinsecure": true, "insecure": true, "fp": true, "alpn": true, "tls": true, "skip-cert-verify": true, "tfo": true}
	for k := range u.Query() {
		if !allowed[strings.ToLower(k)] {
			return false
		}
	}
	return true
}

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
	return isHTTPProxyNodeURL(u)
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

// SortShadowrocketProxies sorts NodeIRs: preferred manual keys first, regions by srRegions order, info nodes last.
func SortShadowrocketProxies(proxies []*core.NodeIR, preferredKeys []string) []*core.NodeIR {
	ranks := make(map[string]int, len(preferredKeys))
	for i, k := range preferredKeys {
		ranks[k] = i
	}
	rankOf := func(ir *core.NodeIR) int {
		key := shadowrocketIdentity(ir)
		if rIdx, ok := ranks[key]; key != "" && ok {
			return rIdx - len(preferredKeys) - 1
		}
		if ir != nil && srInfoExpiryRe.MatchString(ir.Name) {
			p := strings.ToLower(ir.Protocol)
			if p == "http" || p == "trojan" {
				return 1000
			}
		}
		region := ""
		if ir != nil {
			region = core.ExtractNodeRegion(ir.Name)
		}
		for idx, r := range srRegions {
			if r == region {
				return idx
			}
		}
		return 100
	}
	out := append([]*core.NodeIR(nil), proxies...)
	zhCollator := collate.New(language.MustParse("zh-CN"))
	sort.SliceStable(out, func(i, j int) bool {
		ri := rankOf(out[i])
		rj := rankOf(out[j])
		if ri != rj {
			return ri < rj
		}
		if ri == 100 {
			regI := core.ExtractNodeRegion(out[i].Name)
			regJ := core.ExtractNodeRegion(out[j].Name)
			return zhCollator.CompareString(regI, regJ) < 0
		}
		return false
	})
	return out
}

// SortShadowrocketNodeList sorts raw node URL lines for Shadowrocket base64 subscription output.
func SortShadowrocketNodeList(nodeList string, preferredKeys []string, compactNames bool) string {
	rawLines := strings.Split(strings.ReplaceAll(nodeList, "\r\n", "\n"), "\n")
	type entry struct {
		line string
		ir   *core.NodeIR
	}
	var entries []entry
	f := false
	for _, l := range rawLines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		irs := core.ParseURLsToNodeIRs([]string{l}, core.BatchParseOptions{AddFlagEmoji: &f})
		var ir *core.NodeIR
		if len(irs) > 0 {
			ir = irs[0]
		} else {
			ir = &core.NodeIR{Name: "", Protocol: "unknown"}
		}
		entries = append(entries, entry{line: l, ir: ir})
	}
	if len(entries) == 0 {
		return ""
	}
	ranks := make(map[string]int, len(preferredKeys))
	for i, k := range preferredKeys {
		ranks[k] = i
	}
	rankOf := func(ir *core.NodeIR) int {
		key := shadowrocketIdentity(ir)
		if rIdx, ok := ranks[key]; key != "" && ok {
			return rIdx - len(preferredKeys) - 1
		}
		if srInfoExpiryRe.MatchString(ir.Name) {
			p := strings.ToLower(ir.Protocol)
			if p == "http" || p == "trojan" {
				return 1000
			}
		}
		region := core.ExtractNodeRegion(ir.Name)
		for idx, r := range srRegions {
			if r == region {
				return idx
			}
		}
		return 100
	}
	zhCollator := collate.New(language.MustParse("zh-CN"))
	sort.SliceStable(entries, func(i, j int) bool {
		ri := rankOf(entries[i].ir)
		rj := rankOf(entries[j].ir)
		if ri != rj {
			return ri < rj
		}
		if ri == 100 {
			return zhCollator.CompareString(core.ExtractNodeRegion(entries[i].ir.Name), core.ExtractNodeRegion(entries[j].ir.Name)) < 0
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
