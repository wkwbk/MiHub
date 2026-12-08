package subscription

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/dlclark/regexp2"
	"github.com/wkwbk/MiHub/internal/core"
)

const (
	DefaultTestUrl   = "http://www.gstatic.com/generate_204"
	QureIconRepo     = "https://raw.githubusercontent.com/Koolson/Qure/master/IconSet/Color"
	DNSProxyGroup    = "🌐 DNS 出口"
	SingboxCNRuleSet = "geosite-cn"

	defaultMultiSocksStartPort = 42001
	defaultMultiSocksMaxPorts  = 300
	maxMultiSocksTcpPort       = 65535
)

// DefaultBootstrapDNS is the default domestic IP DNS used to bootstrap DoH hostnames.
var DefaultBootstrapDNS = []string{"223.5.5.5", "119.29.29.29"}

// BuiltinPolicyTokens contains built-in terminal policy tokens.
var BuiltinPolicyTokens = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "ANY"}

var multiSpaceRe = regexp.MustCompile(`\s+`)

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
	"🔯 故障转移":           QureIconRepo + "/Relay.png",
	"🎬 视频广告":           QureIconRepo + "/Reject.png",
	"🎥 流媒体":            QureIconRepo + "/Video.png",
	"🍎 Apple":          QureIconRepo + "/Apple.png",
	"Ⓜ️ Microsoft":     QureIconRepo + "/Microsoft.png",
	"📲 Telegram":       QureIconRepo + "/Telegram.png",
	"🎧 Spotify":        QureIconRepo + "/Spotify.png",
	"🇭🇰 香港节点":          QureIconRepo + "/Hong_Kong.png",
	"🇹🇼 台湾节点":          QureIconRepo + "/Taiwan.png",
	"🇯🇵 日本节点":          QureIconRepo + "/Japan.png",
	"🇸🇬 狮城节点":          QureIconRepo + "/Singapore.png",
	"🇺🇸 美国节点":          QureIconRepo + "/United_States.png",
	"🇰🇷 韩国节点":          QureIconRepo + "/South_Korea.png",
	"🇬🇧 英国节点":          QureIconRepo + "/United_Kingdom.png",
}

var (
	controlCharsRe  = regexp.MustCompile(`[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]`)
	infoNodeNameRe  = regexp.MustCompile(`(?i)剩余流量|流量剩余|套餐到期|到期时间|过期时间|下次重置|距离重置|流量重置|官网地址|最新域名|最新官网|您的订阅已到期`)
	iniNeedsQuoteRe = regexp.MustCompile(`[,\s"=]`)
	dnsSchemeRe     = regexp.MustCompile(`^(?:https|tls|quic|udp|tcp)://`)
	ipv4LiteralRe   = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}$`)
	ipv6BracketRe   = regexp.MustCompile(`(?i)^\[[0-9a-f:]+\]$`)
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
	safe = strings.TrimSpace(multiSpaceRe.ReplaceAllString(safe, " "))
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

func compileSafeTemplateRegex(pattern, flags string) *regexp2.Regexp {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "(?i)") {
		trimmed = strings.TrimSpace(trimmed[len("(?i)"):])
		if !strings.ContainsAny(flags, "iI") {
			flags += "i"
		}
	}
	if !core.IsSafeUserRegexPattern(trimmed, 512) {
		return nil
	}
	re, err := core.CompileUserRegex(trimmed, flags)
	if err != nil {
		return nil
	}
	return re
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
		flags := r.Flags
		if flags == "" {
			flags = "i"
		}
		re := compileSafeTemplateRegex(r.Pattern, flags)
		if re == nil {
			continue
		}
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
			if core.UserRegexMatch(ov.re, tagName) {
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
						region = pat.region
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
