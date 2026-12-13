package subscription

import "testing"

func TestParseClientAnalytics(t *testing.T) {
	cases := []struct {
		name            string
		ua              string
		wantKind        string
		wantClient      string
		wantBrowser     string
		wantBrowserType string
		wantOS          string
		wantDevice      string
		wantDeviceType  string
	}{
		{
			name:            "Clash Verge on Windows",
			ua:              "clash-verge/v1.7.7 (Windows NT 10.0; Win64; x64)",
			wantKind:        "proxy",
			wantClient:      "Clash Verge",
			wantBrowser:     "",
			wantBrowserType: "Proxy Client",
			wantOS:          "Windows",
			wantDevice:      "Windows PC",
			wantDeviceType:  "Desktop",
		},
		{
			name:            "Shadowrocket iOS",
			ua:              "Shadowrocket/2.2.50 (iPhone; iOS 17.4; Scale/3.00)",
			wantKind:        "proxy",
			wantClient:      "Shadowrocket",
			wantBrowser:     "",
			wantBrowserType: "Proxy Client",
			wantOS:          "iOS",
			wantDevice:      "iPhone",
			wantDeviceType:  "Mobile",
		},
		{
			name:            "OpenClash router",
			ua:              "OpenClash",
			wantKind:        "proxy",
			wantClient:      "OpenClash",
			wantBrowser:     "",
			wantBrowserType: "Proxy Client",
			wantOS:          "OpenWrt",
			wantDevice:      "Router",
			wantDeviceType:  "Router",
		},
		{
			name:            "sing-box SFM macOS",
			ua:              "SFM/1.10.0 (macOS; arm64)",
			wantKind:        "proxy",
			wantClient:      "sing-box (SFM)",
			wantBrowser:     "",
			wantBrowserType: "Proxy Client",
			wantOS:          "macOS",
			wantDevice:      "Mac",
			wantDeviceType:  "Desktop",
		},
		{
			name:            "Chrome Desktop Browser",
			ua:              "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
			wantKind:        "browser",
			wantClient:      "Chrome",
			wantBrowser:     "Chrome",
			wantBrowserType: "Desktop Browser",
			wantOS:          "Windows",
			wantDevice:      "Windows PC",
			wantDeviceType:  "Desktop",
		},
		{
			name:            "Edge Mobile Browser",
			ua:              "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 EdgiOS/120.0 Mobile/15E148 Safari/605.1.15",
			wantKind:        "browser",
			wantClient:      "Edge",
			wantBrowser:     "Edge",
			wantBrowserType: "Mobile Browser",
			wantOS:          "iOS",
			wantDevice:      "iPhone",
			wantDeviceType:  "Mobile",
		},
		{
			name:            "WeChat In-App Browser",
			ua:              "Mozilla/5.0 (Linux; Android 14; Mobile) AppleWebKit/537.36 MicroMessenger/8.0.48",
			wantKind:        "browser",
			wantClient:      "WeChat",
			wantBrowser:     "WeChat",
			wantBrowserType: "In-App Browser",
			wantOS:          "Android",
			wantDevice:      "Android Phone",
			wantDeviceType:  "Mobile",
		},
		{
			name:            "Baiduspider Bot",
			ua:              "Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)",
			wantKind:        "bot",
			wantClient:      "Baiduspider",
			wantBrowser:     "Baiduspider",
			wantBrowserType: "Crawler / Bot",
			wantOS:          "Unknown",
			wantDevice:      "Bot",
			wantDeviceType:  "Bot",
		},
		{
			name:            "curl CLI",
			ua:              "curl/8.6.0",
			wantKind:        "script",
			wantClient:      "curl",
			wantBrowser:     "",
			wantBrowserType: "CLI / Script",
			wantOS:          "Unknown",
			wantDevice:      "Unknown",
			wantDeviceType:  "Unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseClientAnalytics(tc.ua)
			if got.ClientKind != tc.wantKind ||
				got.ClientName != tc.wantClient ||
				got.Browser != tc.wantBrowser ||
				got.BrowserType != tc.wantBrowserType ||
				got.OS != tc.wantOS ||
				got.Device != tc.wantDevice ||
				got.DeviceType != tc.wantDeviceType {
				t.Fatalf("ParseClientAnalytics(%q) = %+v, want kind=%q client=%q browser=%q browserType=%q os=%q device=%q deviceType=%q",
					tc.ua, got, tc.wantKind, tc.wantClient, tc.wantBrowser, tc.wantBrowserType, tc.wantOS, tc.wantDevice, tc.wantDeviceType)
			}
		})
	}
}
