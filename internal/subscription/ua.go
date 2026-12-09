package subscription

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	knownProxyClientRe = regexp.MustCompile(`(?i)clash|flclash|flyclash|butterfly|verge|v2ray|v2raytun|v2box|surge|loon|shadowrocket|quantumult|stash|shadowsocks|mihomo|mihomo\.party|meta|nekobox|nekoray|sfi|sfa|sfm|sft|sfl|sfra|sing-box|singbox|surfboard|hiddify|karing|egern|sparkle|nyanpasu|yuetu|月兔|cfw|clashforwindows|streisand|passwall|nikki|kitsunebi|potatso|exclave|sagernet|husi|matsuri|happ|foxray|throne|openclash|shellcrash|v2fly|xray`)
	imOrCrawlerRe      = regexp.MustCompile(`(?i)MicroMessenger|MQQBrowser|QQ/|WeCom|wxwork|DingTalk|Feishu|Lark|AliApp|AlipayClient|baiduboxapp|Baiduspider|Bytespider|BytedanceWebview|Weibo|TBS/|xiaohongshu|\bxhs\b|TelegramBot|WhatsApp|Discordbot|Slackbot|Twitterbot|facebookexternalhit|Facebot|LinkedInBot|SkypeUriPreview|HeadlessChrome|PhantomJS|Puppeteer|Playwright|Selenium`)
	browserMozillaRe   = regexp.MustCompile(`(?i)Mozilla`)
	browserEngineRe    = regexp.MustCompile(`(?i)Chrome|Safari|Edge|Opera|Firefox|Via|UCBrowser|Quark|MQQBrowser|Konqueror`)
	scriptOrHTTPLibRe  = regexp.MustCompile(`(?i)dio|dart|flutter|http-client|okhttp|axios|postman|curl|wget|go-http-client|python|java`)
	surgeVerRe         = regexp.MustCompile(`(?i)surge(?:\s*-?\s*mac)?/(\d+)`)
	digitsOnlyRe       = regexp.MustCompile(`^\d+$`)
	isMetaKeywordRe    = regexp.MustCompile(`(?i)mihomo|mihomo\.party|meta|verge|flclash|flyclash|butterfly|stash|nekoray|nekobox|party|surfboard|sparkle|nyanpasu|karing|nikki|openclash|shellcrash`)
	singboxQueryVerRe  = regexp.MustCompile(`(?i)^v?(\d+)\.(\d+)`)
	singboxUAVerRe     = regexp.MustCompile(`(?i)(?:sing-box|sfra)[/\s]+v?(\d+)\.(\d+)`)
	singboxClientVerRe = regexp.MustCompile(`(?i)(?:^|[\s(;])(?:sfa|sfi|sfm|sft|sfl)[/\s]+v?(\d+)\.(\d+)`)
)

// IsKnownProxyClientAgent checks whether User-Agent belongs to a known proxy client.
func IsKnownProxyClientAgent(userAgent string) bool {
	if userAgent == "" {
		return false
	}
	return knownProxyClientRe.MatchString(userAgent)
}

// IsCrawlerOrImAgent returns true for IM in-app browsers or social preview bots (never matching known proxy clients).
func IsCrawlerOrImAgent(userAgent string) bool {
	if userAgent == "" {
		return false
	}
	if IsKnownProxyClientAgent(userAgent) || strings.Contains(strings.ToLower(userAgent), "mihub-backend") {
		return false
	}
	return imOrCrawlerRe.MatchString(userAgent)
}

// IsBrowserAgent returns true when UA looks like a web browser rather than a proxy client or script.
func IsBrowserAgent(userAgent string) bool {
	if userAgent == "" {
		return false
	}
	return browserMozillaRe.MatchString(userAgent) &&
		browserEngineRe.MatchString(userAgent) &&
		!IsKnownProxyClientAgent(userAgent) &&
		!scriptOrHTTPLibRe.MatchString(userAgent)
}

var explicitFormatParamKeys = []string{
	"target", "flag", "clash", "singbox", "sing-box", "surge", "loon",
	"base64", "v2ray", "trojan", "quanx", "egern", "shadowrocket", "nodes", "raw", "callback_token",
}

// ShouldRouteToBrowserPortal determines whether a subscription request comes from an interactive web browser
// without explicit client format parameters.
func ShouldRouteToBrowserPortal(acceptHeader, userAgent string, searchParams map[string]string) bool {
	if searchParams != nil {
		for _, k := range explicitFormatParamKeys {
			if v, ok := searchParams[k]; ok {
				if k == "raw" && v != "1" && v != "true" {
					continue
				}
				if (k == "target" || k == "flag" || k == "callback_token") && v == "" {
					continue
				}
				return false
			}
		}
	}
	if IsKnownProxyClientAgent(userAgent) {
		return false
	}
	if IsBrowserAgent(userAgent) {
		return true
	}
	return strings.Contains(strings.ToLower(acceptHeader), "text/html") &&
		!scriptOrHTTPLibRe.MatchString(userAgent)
}

// IsHiddifyAgent returns true if User-Agent contains "hiddify" case-insensitively.
func IsHiddifyAgent(userAgent string) bool {
	return strings.Contains(strings.ToLower(userAgent), "hiddify")
}

// DetermineTargetFormat infers target subscription format from query params first, then User-Agent.
func DetermineTargetFormat(userAgent string, searchParams map[string]string) string {
	targetFormat := strings.TrimSpace(searchParams["target"])
	if targetFormat == "" {
		targetFormat = strings.TrimSpace(searchParams["flag"])
	}
	if targetFormat == "" {
		supported := []string{"clash", "singbox", "sing-box", "surge", "loon", "base64", "v2ray", "trojan", "quanx", "egern", "shadowrocket", "nodes"}
		for _, f := range supported {
			if _, ok := searchParams[f]; ok {
				switch f {
				case "v2ray", "trojan":
					targetFormat = "base64"
				case "sing-box":
					targetFormat = "singbox"
				default:
					targetFormat = f
				}
				break
			}
		}
	}
	if targetFormat == "" {
		if raw := strings.ToLower(strings.TrimSpace(searchParams["raw"])); raw == "1" || raw == "true" {
			return "nodes"
		}
	}

	if targetFormat != "" {
		lower := strings.ToLower(targetFormat)
		if lower == "singbox" || lower == "sing-box" {
			return "singbox"
		}
		if lower == "v2ray" || lower == "trojan" {
			return "base64"
		}
		if lower == "surge" {
			safeVer := 4
			if ver := searchParams["ver"]; digitsOnlyRe.MatchString(ver) {
				if n, err := strconv.Atoi(ver); err == nil {
					safeVer = n
				}
			}
			return "surge&ver=" + strconv.Itoa(safeVer)
		}
		if strings.HasPrefix(lower, "surge&ver=") {
			return lower
		}
		return targetFormat
	}

	ua := strings.ToLower(userAgent)
	if strings.Contains(ua, "surge") {
		if m := surgeVerRe.FindStringSubmatch(ua); m != nil {
			version, _ := strconv.Atoi(m[1])
			iosSurgeVer := version
			if iosSurgeVer < 2 {
				iosSurgeVer = 2
			}
			if strings.Contains(ua, "surge/") && !strings.Contains(ua, "mac") {
				iosSurgeVer = 4
			}
			return "surge&ver=" + strconv.Itoa(iosSurgeVer)
		}
		return "surge&ver=4"
	}

	uaMapping := [][2]string{
		{"hiddify", "singbox"},
		{"flclash", "clash"},
		{"flyclash", "clash"},
		{"butterfly", "clash"},
		{"mihomo", "clash"},
		{"clash.meta", "clash"},
		{"clash-verge", "clash"},
		{"mihomo.party", "clash"},
		{"mihomo-party", "clash"},
		{"clash-party", "clash"},
		{"clash party", "clash"},
		{"sparkle", "clash"},
		{"clash-nyanpasu", "clash"},
		{"nyanpasu", "clash"},
		{"nikki", "clash"},
		{"karing", "clash"},
		{"meta", "clash"},
		{"stash", "clash"},
		{"nekoray", "clash"},
		{"nekobox", "clash"},
		{"surfboard", "clash"},
		{"cfw", "clash"},
		{"clashforwindows", "clash"},
		{"openclash", "clash"},
		{"shellcrash", "clash"},
		{"egern", "egern"},
		{"yuetu", "clash"},
		{"月兔", "clash"},
		{"sing-box", "singbox"},
		{"singbox", "singbox"},
		{"sfra", "singbox"},
		{"sfa/", "singbox"},
		{"sfa ", "singbox"},
		{"sfi/", "singbox"},
		{"sfi ", "singbox"},
		{"sfm/", "singbox"},
		{"sfm ", "singbox"},
		{"sft/", "singbox"},
		{"sft ", "singbox"},
		{"sfl/", "singbox"},
		{"sfl ", "singbox"},
		{"shadowrocket", "base64"},
		{"v2raytun", "base64"},
		{"v2rayn", "base64"},
		{"v2rayng", "base64"},
		{"happ", "base64"},
		{"foxray", "base64"},
		{"husi", "base64"},
		{"exclave", "base64"},
		{"loon", "loon"},
		{"quantumult x", "quanx"},
		{"quantumult%20x", "quanx"},
		{"quantumult-x", "quanx"},
		{"quantumult", "quanx"},
		{"clash", "clash"},
	}

	for _, kv := range uaMapping {
		if strings.Contains(ua, kv[0]) {
			return kv[1]
		}
	}
	return "base64"
}

// IsMetaCore reports whether the client supports Mihomo / Clash.Meta extensions such as dialer-proxy.
func IsMetaCore(userAgent string, searchParams map[string]string) bool {
	if v := searchParams["meta"]; v == "1" || v == "true" {
		return true
	}
	if userAgent == "" {
		return false
	}
	ua := strings.ToLower(userAgent)
	if isMetaKeywordRe.MatchString(ua) {
		return true
	}
	return strings.Contains(ua, "clash") && !strings.Contains(ua, "clash-for-windows") && !strings.Contains(ua, "clash.for.windows")
}

// SingboxClientVersion represents parsed sing-box major.minor version.
type SingboxClientVersion struct {
	Major int
	Minor int
}

// ParseSingboxClientVersion extracts sing-box version from query params (?sbver= / ?singbox_version=) or UA.
func ParseSingboxClientVersion(userAgent string, searchParams map[string]string) *SingboxClientVersion {
	explicitVer := searchParams["sbver"]
	if explicitVer == "" {
		explicitVer = searchParams["singbox_version"]
	}
	if explicitVer != "" {
		if m := singboxQueryVerRe.FindStringSubmatch(strings.TrimSpace(explicitVer)); m != nil {
			maj, _ := strconv.Atoi(m[1])
			min, _ := strconv.Atoi(m[2])
			return &SingboxClientVersion{Major: maj, Minor: min}
		}
	}
	if userAgent == "" {
		return nil
	}
	if m := singboxUAVerRe.FindStringSubmatch(userAgent); m != nil {
		maj, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		return &SingboxClientVersion{Major: maj, Minor: min}
	}
	if m := singboxClientVerRe.FindStringSubmatch(userAgent); m != nil {
		maj, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		return &SingboxClientVersion{Major: maj, Minor: min}
	}
	return nil
}

// IsSingbox114OrLater returns true when parsed sing-box version >= 1.14.
func IsSingbox114OrLater(userAgent string, searchParams map[string]string) bool {
	ver := ParseSingboxClientVersion(userAgent, searchParams)
	if ver == nil {
		return false
	}
	return ver.Major > 1 || (ver.Major == 1 && ver.Minor >= 14)
}

// IsSingboxBefore114 returns true when parsed sing-box version < 1.14.
func IsSingboxBefore114(userAgent string, searchParams map[string]string) bool {
	ver := ParseSingboxClientVersion(userAgent, searchParams)
	if ver == nil {
		return false
	}
	return ver.Major < 1 || (ver.Major == 1 && ver.Minor < 14)
}
