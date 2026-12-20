package subscription

import (
	"net/url"
	"regexp"
	"strings"
)

// Rule & GeoX upstream URLs and pinned commit revisions.
const (
	RevACL4SSR     = "054771ad40c0b40b5e54d98a5d959fbb911aae91"
	RevSingGeosite = "e15c5cbcfa72c589fada8dd3de60af9996119f95"
	RevSingGeoip   = "66c864fcfe1535549e0658569cb514dbd35756ba"
	RevBlackmatrix = "0b6897dc17e0c513d25449c935a9694818e32f0c"

	GhProxyBase            = "https://gh-proxy.org/"
	MetarulesBase          = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release"
	MetarulesMrsBase       = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo"
	MetarulesSingGeoipBase = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/geo/geoip"
	SingGeositeBase        = "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set"
	SingGeoipBase          = "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set"

	DefaultRelayGroup    = "🌍 总出口"
	RelayChainGroup      = "🔗 链式代理"
	RelayEntryGroup      = "🔗 中转节点"
	RelayCommonGroup     = "🚀 常用节点"
	DefaultSelectGroup   = "🚀 节点选择"
	DefaultAutoGroup     = "♻️ 自动选择"
	DefaultFallbackGroup = "🔯 故障转移"
	DefaultManualGroup   = "👋 手动切换"
	FinalFallbackGroup   = "🐟 漏网之鱼"
)

// GeoxUrls holds standard GeoX database URLs (ordered: geoip, geosite, mmdb, asn).
var GeoxUrls = [][2]string{
	{"geoip", MetarulesBase + "/geoip.dat"},
	{"geosite", MetarulesBase + "/geosite.dat"},
	{"mmdb", MetarulesBase + "/country.mmdb"},
	{"asn", MetarulesBase + "/GeoLite2-ASN.mmdb"},
}

var jsDelivrMatchRe = regexp.MustCompile(`^/gh/([^/@]+)/([^/@]+)@([^/]+)/(.+)$`)
var singboxCountryCodeRe = regexp.MustCompile(`^[a-z]{2}$`)

// PinRemoteRuleUrl rewrites GitHub raw/CDN URLs to pinned revisions and CDN/gh-proxy mirrors.
func PinRemoteRuleUrl(rawURL string, mirror bool, isChinaClient bool) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || !strings.HasPrefix(strings.ToLower(trimmed), "http") {
		return rawURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return rawURL
	}

	var parts []string
	for _, seg := range strings.Split(parsed.Path, "/") {
		if seg != "" {
			parts = append(parts, seg)
		}
	}

	pinnedRef := func(owner, repo, ref string) (string, bool) {
		key := strings.ToLower(owner + "/" + repo)
		switch key {
		case "acl4ssr/acl4ssr":
			return RevACL4SSR, true
		case "sagernet/sing-geosite":
			return RevSingGeosite, true
		case "sagernet/sing-geoip":
			return RevSingGeoip, true
		case "blackmatrix7/ios_rule_script":
			return RevBlackmatrix, true
		default:
			return ref, false
		}
	}

	isRawGithub := strings.EqualFold(parsed.Hostname(), "raw.githubusercontent.com") && len(parts) >= 4
	var isMirror bool
	if isRawGithub {
		owner, repo, ref := parts[0], parts[1], parts[2]
		filePath := strings.Join(parts[3:], "/")
		pinned, _ := pinnedRef(owner, repo, ref)
		if strings.ToLower(owner+"/"+repo) == "acl4ssr/acl4ssr" {
			resolvedURL := "https://raw.githubusercontent.com/" + owner + "/" + repo + "/" + pinned + "/" + filePath
			if !mirror {
				return resolvedURL
			}
			if isChinaClient {
				return GhProxyBase + resolvedURL
			}
			return resolvedURL
		}
		if mirror {
			return "https://cdn.jsdelivr.net/gh/" + owner + "/" + repo + "@" + pinned + "/" + filePath
		}
		return "https://raw.githubusercontent.com/" + owner + "/" + repo + "/" + pinned + "/" + filePath
	}

	if parsed.Hostname() == "cdn.jsdelivr.net" {
		if m := jsDelivrMatchRe.FindStringSubmatch(parsed.Path); m != nil {
			isMirror = true
			owner, repo, ref, filePath := m[1], m[2], m[3], m[4]
			pinned, known := pinnedRef(owner, repo, ref)
			if known {
				return "https://cdn.jsdelivr.net/gh/" + owner + "/" + repo + "@" + pinned + "/" + filePath
			}
		}
	}

	if isChinaClient && !isMirror {
		if strings.HasPrefix(trimmed, GhProxyBase) {
			return trimmed
		}
		if strings.Contains(strings.ToLower(trimmed), "github.com") || strings.Contains(strings.ToLower(trimmed), "githubusercontent.com") {
			return GhProxyBase + trimmed
		}
	}
	return rawURL
}

// ResolveSingboxGeoipRuleSetUrl returns the remote binary .srs URL for a sing-box geoip rule set tag.
func ResolveSingboxGeoipRuleSetUrl(tag string, isChinaClient bool) string {
	normalized := strings.ToLower(strings.TrimSpace(tag))
	if normalized == "" {
		normalized = "cn"
	}
	if singboxCountryCodeRe.MatchString(normalized) {
		return PinRemoteRuleUrl(SingGeoipBase+"/geoip-"+normalized+".srs", true, isChinaClient)
	}
	return MetarulesSingGeoipBase + "/" + normalized + ".srs"
}
