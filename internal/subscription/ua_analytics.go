package subscription

import "strings"

// ClientAnalytics holds normalized client, browser, OS, and device dimensions extracted from User-Agent.
type ClientAnalytics struct {
	ClientKind  string `json:"clientKind"`
	ClientName  string `json:"clientName"`
	Browser     string `json:"browser"`
	BrowserType string `json:"browserType"`
	OS          string `json:"os"`
	Device      string `json:"device"`
	DeviceType  string `json:"deviceType"`
}

type proxyClientMatcher struct {
	token      string
	label      string
	os         string
	device     string
	deviceType string
}

var proxyClientMatchers = []proxyClientMatcher{
	{token: "flclash", label: "FlClash"},
	{token: "flyclash", label: "FlyClash"},
	{token: "clash-verge", label: "Clash Verge"},
	{token: "clash.verge", label: "Clash Verge"},
	{token: "clash verge", label: "Clash Verge"},
	{token: "mihomo.party", label: "Mihomo Party"},
	{token: "mihomo-party", label: "Mihomo Party"},
	{token: "clash-party", label: "Clash Party"},
	{token: "clash party", label: "Clash Party"},
	{token: "nyanpasu", label: "Clash Nyanpasu"},
	{token: "sparkle", label: "Sparkle"},
	{token: "butterfly", label: "Butterfly"},
	{token: "openclash", label: "OpenClash", os: "OpenWrt", device: "Router", deviceType: "Router"},
	{token: "shellcrash", label: "ShellCrash", os: "OpenWrt", device: "Router", deviceType: "Router"},
	{token: "passwall", label: "PassWall", os: "OpenWrt", device: "Router", deviceType: "Router"},
	{token: "nikki", label: "Nikki", os: "OpenWrt", device: "Router", deviceType: "Router"},
	{token: "clashforwindows", label: "Clash for Windows", os: "Windows", device: "Windows PC", deviceType: "Desktop"},
	{token: "clash-for-windows", label: "Clash for Windows", os: "Windows", device: "Windows PC", deviceType: "Desktop"},
	{token: "clash.for.windows", label: "Clash for Windows", os: "Windows", device: "Windows PC", deviceType: "Desktop"},
	{token: "cfw", label: "Clash for Windows", os: "Windows", device: "Windows PC", deviceType: "Desktop"},
	{token: "shadowrocket", label: "Shadowrocket", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "quantumult x", label: "Quantumult X", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "quantumult%20x", label: "Quantumult X", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "quantumult-x", label: "Quantumult X", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "quantumult", label: "Quantumult", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "loon", label: "Loon", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "stash", label: "Stash", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "egern", label: "Egern", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "streisand", label: "Streisand", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "potatso", label: "Potatso", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "kitsunebi", label: "Kitsunebi"},
	{token: "surge", label: "Surge"},
	{token: "hiddify", label: "Hiddify"},
	{token: "karing", label: "Karing"},
	{token: "surfboard", label: "Surfboard", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "v2rayng", label: "v2rayNG", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "v2raytun", label: "v2RayTun"},
	{token: "v2rayn", label: "v2rayN", os: "Windows", device: "Windows PC", deviceType: "Desktop"},
	{token: "v2box", label: "V2Box"},
	{token: "nekobox", label: "NekoBox"},
	{token: "nekoray", label: "NekoRay"},
	{token: "happ", label: "Happ"},
	{token: "foxray", label: "FoXray"},
	{token: "husi", label: "husi", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "exclave", label: "Exclave", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "sagernet", label: "SagerNet", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "matsuri", label: "Matsuri", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "throne", label: "Throne"},
	{token: "sfa", label: "sing-box (SFA)", os: "Android", device: "Android Phone", deviceType: "Mobile"},
	{token: "sfi", label: "sing-box (SFI)", os: "iOS", device: "iPhone", deviceType: "Mobile"},
	{token: "sfm", label: "sing-box (SFM)", os: "macOS", device: "Mac", deviceType: "Desktop"},
	{token: "sft", label: "sing-box (SFT)", os: "tvOS", device: "Apple TV", deviceType: "TV"},
	{token: "sfl", label: "sing-box (SFL)", os: "Linux", device: "Linux Host", deviceType: "Desktop"},
	{token: "sfra", label: "sing-box"},
	{token: "sing-box", label: "sing-box"},
	{token: "singbox", label: "sing-box"},
	{token: "mihomo", label: "Mihomo"},
	{token: "clash.meta", label: "Clash Meta"},
	{token: "clash", label: "Clash"},
	{token: "shadowsocks", label: "Shadowsocks"},
	{token: "v2ray", label: "V2Ray"},
	{token: "v2fly", label: "V2Fly"},
	{token: "xray", label: "Xray"},
}

var inAppBrowserMatchers = [][2]string{
	{"micromessenger", "WeChat"},
	{"wecom", "WeCom"},
	{"wxwork", "WeCom"},
	{"dingtalk", "DingTalk"},
	{"feishu", "Feishu"},
	{"lark", "Lark"},
	{"mqqbrowser", "QQ Browser"},
	{"qq/", "QQ"},
	{"weibo", "Weibo"},
	{"alipayclient", "Alipay"},
	{"baiduboxapp", "Baidu App"},
	{"xiaohongshu", "Xiaohongshu"},
}

var botMatchers = [][2]string{
	{"baiduspider", "Baiduspider"},
	{"bytespider", "Bytespider"},
	{"googlebot", "Googlebot"},
	{"bingbot", "Bingbot"},
	{"telegrambot", "TelegramBot"},
	{"twitterbot", "Twitterbot"},
	{"facebookexternalhit", "FacebookBot"},
	{"facebot", "FacebookBot"},
	{"discordbot", "Discordbot"},
	{"slackbot", "Slackbot"},
	{"linkedinbot", "LinkedInBot"},
	{"whatsapp", "WhatsApp"},
	{"headlesschrome", "HeadlessChrome"},
	{"playwright", "Playwright"},
	{"puppeteer", "Puppeteer"},
	{"selenium", "Selenium"},
	{"phantomjs", "PhantomJS"},
}

var scriptMatchers = [][2]string{
	{"curl", "curl"},
	{"wget", "wget"},
	{"go-http-client", "Go-http-client"},
	{"python", "Python"},
	{"okhttp", "OkHttp"},
	{"axios", "Axios"},
	{"postman", "Postman"},
	{"dart", "Dart"},
	{"flutter", "Flutter"},
	{"dio", "Dio"},
	{"java", "Java"},
}

// ParseClientAnalytics classifies User-Agent into proxy client, browser, bot, script, OS, and device dimensions.
func ParseClientAnalytics(userAgent string) ClientAnalytics {
	trimmed := strings.TrimSpace(userAgent)
	if trimmed == "" || strings.EqualFold(trimmed, "Unknown") {
		return ClientAnalytics{
			ClientKind:  "unknown",
			ClientName:  "Unknown",
			Browser:     "",
			BrowserType: "Unknown",
			OS:          "Unknown",
			Device:      "Unknown",
			DeviceType:  "Unknown",
		}
	}

	lower := strings.ToLower(trimmed)
	osName, device, deviceType := parseOSAndDevice(lower)

	// 1. Known proxy clients
	if IsKnownProxyClientAgent(trimmed) {
		clientName := "Proxy Client"
		for _, m := range proxyClientMatchers {
			if strings.Contains(lower, m.token) {
				clientName = m.label
				if osName == "Unknown" && m.os != "" {
					osName = m.os
				}
				if device == "Unknown" && m.device != "" {
					device = m.device
				}
				if deviceType == "Unknown" && m.deviceType != "" {
					deviceType = m.deviceType
				}
				break
			}
		}
		// Special case: Surge Mac vs iOS Surge
		if clientName == "Surge" && osName == "Unknown" {
			if strings.Contains(lower, "mac") {
				osName, device, deviceType = "macOS", "Mac", "Desktop"
			} else {
				osName, device, deviceType = "iOS", "iPhone", "Mobile"
			}
		}
		return ClientAnalytics{
			ClientKind:  "proxy",
			ClientName:  clientName,
			Browser:     "",
			BrowserType: "Proxy Client",
			OS:          osName,
			Device:      device,
			DeviceType:  deviceType,
		}
	}

	// 2. Crawlers & In-App browsers
	if IsCrawlerOrImAgent(trimmed) {
		for _, kv := range inAppBrowserMatchers {
			if strings.Contains(lower, kv[0]) {
				return ClientAnalytics{
					ClientKind:  "browser",
					ClientName:  kv[1],
					Browser:     kv[1],
					BrowserType: "In-App Browser",
					OS:          osName,
					Device:      device,
					DeviceType:  deviceType,
				}
			}
		}
		botName := "Bot / Crawler"
		for _, kv := range botMatchers {
			if strings.Contains(lower, kv[0]) {
				botName = kv[1]
				break
			}
		}
		return ClientAnalytics{
			ClientKind:  "bot",
			ClientName:  botName,
			Browser:     botName,
			BrowserType: "Crawler / Bot",
			OS:          osName,
			Device:      "Bot",
			DeviceType:  "Bot",
		}
	}

	// 3. CLI / HTTP libraries
	if scriptOrHTTPLibRe.MatchString(trimmed) {
		scriptName := "HTTP Client"
		for _, kv := range scriptMatchers {
			if strings.Contains(lower, kv[0]) {
				scriptName = kv[1]
				break
			}
		}
		return ClientAnalytics{
			ClientKind:  "script",
			ClientName:  scriptName,
			Browser:     "",
			BrowserType: "CLI / Script",
			OS:          osName,
			Device:      device,
			DeviceType:  deviceType,
		}
	}

	// 4. Interactive web browsers
	if IsBrowserAgent(trimmed) {
		browser := parseBrowserName(lower)
		browserType := "Desktop Browser"
		if deviceType == "Mobile" || deviceType == "Tablet" {
			browserType = "Mobile Browser"
		}
		return ClientAnalytics{
			ClientKind:  "browser",
			ClientName:  browser,
			Browser:     browser,
			BrowserType: browserType,
			OS:          osName,
			Device:      device,
			DeviceType:  deviceType,
		}
	}

	// Fallback bot detection
	if strings.Contains(lower, "bot") || strings.Contains(lower, "spider") || strings.Contains(lower, "crawler") {
		return ClientAnalytics{
			ClientKind:  "bot",
			ClientName:  "Bot / Crawler",
			Browser:     "Bot",
			BrowserType: "Crawler / Bot",
			OS:          osName,
			Device:      "Bot",
			DeviceType:  "Bot",
		}
	}

	return ClientAnalytics{
		ClientKind:  "unknown",
		ClientName:  "Other",
		Browser:     "",
		BrowserType: "Unknown",
		OS:          osName,
		Device:      device,
		DeviceType:  deviceType,
	}
}

func parseBrowserName(lower string) string {
	switch {
	case strings.Contains(lower, "edg/") || strings.Contains(lower, "edge/") || strings.Contains(lower, "edgios/") || strings.Contains(lower, "edga/"):
		return "Edge"
	case strings.Contains(lower, "opr/") || strings.Contains(lower, "opera"):
		return "Opera"
	case strings.Contains(lower, "ucbrowser"):
		return "UC Browser"
	case strings.Contains(lower, "quark"):
		return "Quark"
	case strings.Contains(lower, "via/"):
		return "Via"
	case strings.Contains(lower, "firefox") || strings.Contains(lower, "fxios"):
		return "Firefox"
	case strings.Contains(lower, "crios") || strings.Contains(lower, "chrome"):
		return "Chrome"
	case strings.Contains(lower, "safari"):
		return "Safari"
	default:
		return "Browser"
	}
}

func parseOSAndDevice(lower string) (osName, device, deviceType string) {
	switch {
	case strings.Contains(lower, "ipad"):
		return "iPadOS", "iPad", "Tablet"
	case strings.Contains(lower, "iphone"):
		return "iOS", "iPhone", "Mobile"
	case strings.Contains(lower, "ipod"):
		return "iOS", "iPod", "Mobile"
	case strings.Contains(lower, "cfnetwork") || strings.Contains(lower, "darwin"):
		if strings.Contains(lower, "mac") || strings.Contains(lower, "x86_64") || strings.Contains(lower, "arm64") {
			return "macOS", "Mac", "Desktop"
		}
		return "iOS", "iPhone", "Mobile"
	case strings.Contains(lower, "android"):
		if strings.Contains(lower, "tablet") || (!strings.Contains(lower, "mobile") && strings.Contains(lower, "pad")) {
			return "Android", "Android Tablet", "Tablet"
		}
		return "Android", "Android Phone", "Mobile"
	case strings.Contains(lower, "windows"):
		return "Windows", "Windows PC", "Desktop"
	case strings.Contains(lower, "mac os x") || strings.Contains(lower, "macintosh") || strings.Contains(lower, "macos"):
		return "macOS", "Mac", "Desktop"
	case strings.Contains(lower, "openwrt"):
		return "OpenWrt", "Router", "Router"
	case strings.Contains(lower, "linux"):
		return "Linux", "Linux Host", "Desktop"
	case strings.Contains(lower, "ios"):
		return "iOS", "iPhone", "Mobile"
	default:
		return "Unknown", "Unknown", "Unknown"
	}
}
