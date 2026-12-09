package api

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

var htmlTitleTagRe = regexp.MustCompile(`(?is)<title>.*?</title>`)

func resolveQueryTargetFormat(ua string, profile map[string]any, searchParams map[string]string) string {
	targetFormat := subscription.DetermineTargetFormat(ua, searchParams)
	if searchParams["target"] == "" && searchParams["flag"] == "" {
		if client := strings.TrimSpace(searchParams["client"]); client != "" {
			return subscription.DetermineTargetFormat(ua, mergeParamTarget(searchParams, client))
		}
		if profile != nil {
			if t := trimmedStr(profile, "target"); t != "" {
				return subscription.DetermineTargetFormat(ua, mergeParamTarget(searchParams, t))
			}
		}
	}
	return targetFormat
}

func isRawNodeTarget(targetFormat string) bool {
	switch strings.ToLower(strings.TrimSpace(targetFormat)) {
	case "base64", "nodes", "v2rayn", "raw", "trojan", "v2ray":
		return true
	default:
		return false
	}
}

func applyMultiSocksMap(cfg *subscription.MultiSocksConfig, raw any) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return
	}
	if b, ok := m["enabled"].(bool); ok {
		cfg.Enabled = b
	}
	if b, ok := m["lite"].(bool); ok {
		cfg.Lite = b
	}
	if n, ok := repo.ToInt64(m["startPort"]); ok && n > 0 {
		cfg.StartPort = int(n)
	}
	if n, ok := repo.ToInt64(m["basePort"]); ok && n > 0 {
		cfg.BasePort = int(n)
	}
	if n, ok := repo.ToInt64(m["maxPorts"]); ok && n > 0 {
		cfg.MaxPorts = int(n)
	}
	if s := trimmedStr(m, "listen"); s == "0.0.0.0" || s == "127.0.0.1" {
		cfg.Listen = s
	}
	if s, ok := m["username"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.Username = strings.TrimSpace(s)
	}
	if s, ok := m["password"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.Password = strings.TrimSpace(s)
	}
}

func applyFlatMultiSocksFields(cfg *subscription.MultiSocksConfig, src map[string]any) {
	if src == nil {
		return
	}
	if b, ok := src["multiSocksEnabled"].(bool); ok {
		cfg.Enabled = b
	}
	if b, ok := src["multiSocksLite"].(bool); ok {
		cfg.Lite = b
	}
	if n, ok := repo.ToInt64(src["multiSocksStartPort"]); ok && n > 0 {
		cfg.StartPort = int(n)
	}
	if n, ok := repo.ToInt64(src["multiSocksMaxPorts"]); ok && n > 0 {
		cfg.MaxPorts = int(n)
	}
	if s := trimmedStr(src, "multiSocksListen"); s == "0.0.0.0" || s == "127.0.0.1" {
		cfg.Listen = s
	}
	if s := trimmedStr(src, "multiSocksUsername"); s != "" {
		cfg.Username = s
	}
	if s := trimmedStr(src, "multiSocksPassword"); s != "" {
		cfg.Password = s
	}
}

func applyDefaultMultiSocksFields(cfg *subscription.MultiSocksConfig, src map[string]any) {
	if src == nil {
		return
	}
	if b, ok := src["defaultMultiSocksEnabled"].(bool); ok {
		cfg.Enabled = b
	}
	if b, ok := src["defaultMultiSocksLite"].(bool); ok {
		cfg.Lite = b
	}
	if n, ok := repo.ToInt64(src["defaultMultiSocksStartPort"]); ok && n > 0 {
		cfg.StartPort = int(n)
	}
	if s := trimmedStr(src, "defaultMultiSocksListen"); s == "0.0.0.0" || s == "127.0.0.1" {
		cfg.Listen = s
	}
}

func resolveMultiSocksOptions(profile, settingsMain map[string]any, searchParams map[string]string) *subscription.MultiSocksConfig {
	cfg := &subscription.MultiSocksConfig{}
	if settingsMain != nil {
		applyDefaultMultiSocksFields(cfg, settingsMain)
		applyFlatMultiSocksFields(cfg, settingsMain)
		applyMultiSocksMap(cfg, settingsMain["multiSocks"])
	}
	if profile != nil {
		applyFlatMultiSocksFields(cfg, profile)
		applyMultiSocksMap(cfg, profile["multiSocks"])
	}

	switch strings.ToLower(strings.TrimSpace(searchParams["mode"])) {
	case "multi-socks", "multisocks":
		cfg.Enabled = true
		cfg.Lite = false
		cfg.ExplicitByQuery = true
	case "multi-socks-lite", "multisocks-lite":
		cfg.Enabled = true
		cfg.Lite = true
		cfg.ExplicitByQuery = true
	}

	if b, ok := parseOptionalBoolStr(searchParams["socks"]); ok {
		cfg.Enabled = b
		if b {
			cfg.ExplicitByQuery = true
		}
	}
	if b, ok := parseOptionalBoolStr(searchParams["multi-socks"]); ok {
		cfg.Enabled = b
		if b {
			cfg.ExplicitByQuery = true
		}
	}
	if b, ok := parseOptionalBoolStr(searchParams["lite"]); ok {
		cfg.Lite = b
	}
	for _, key := range []string{"socks_port", "start_port", "startport", "base_port"} {
		if raw := strings.TrimSpace(searchParams[key]); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 65535 {
				cfg.StartPort = n
			}
		}
	}
	if raw := strings.TrimSpace(searchParams["max_ports"]); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			cfg.MaxPorts = n
		}
	}
	if listen := strings.TrimSpace(searchParams["listen"]); listen == "0.0.0.0" || listen == "127.0.0.1" {
		cfg.Listen = listen
	}
	if u := strings.TrimSpace(searchParams["socks_user"]); u != "" {
		cfg.Username = u
	}
	if p := strings.TrimSpace(searchParams["socks_pass"]); p != "" {
		cfg.Password = p
	}

	if !cfg.Enabled {
		return nil
	}
	if cfg.StartPort <= 0 && cfg.BasePort > 0 {
		cfg.StartPort = cfg.BasePort
	}
	if cfg.StartPort <= 0 {
		cfg.StartPort = 42001
	}
	if cfg.MaxPorts <= 0 {
		cfg.MaxPorts = 300
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1"
	}
	return cfg
}

func resolveRegionOverrides(profile, settingsMain map[string]any) []subscription.RegionOverrideRule {
	var rawList []any
	if profile != nil {
		if arr, ok := profile["regionOverrides"].([]any); ok && len(arr) > 0 {
			rawList = arr
		}
	}
	if len(rawList) == 0 && settingsMain != nil {
		if arr, ok := settingsMain["regionOverrides"].([]any); ok && len(arr) > 0 {
			rawList = arr
		}
	}
	if len(rawList) == 0 {
		return nil
	}
	out := make([]subscription.RegionOverrideRule, 0, len(rawList))
	for _, item := range rawList {
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			continue
		}
		pat := trimmedStr(m, "pattern")
		reg := trimmedStr(m, "region")
		if pat == "" || reg == "" {
			continue
		}
		out = append(out, subscription.RegionOverrideRule{
			Pattern: pat,
			Region:  reg,
			Flags:   trimmedStr(m, "flags"),
		})
	}
	return out
}

func resolveEffectiveInterval(profile, settingsMain map[string]any) (headerHours int, intervalSec int, explicitZero bool) {
	tryRead := func(m map[string]any, keys ...string) (int, bool) {
		if m == nil {
			return 0, false
		}
		for _, k := range keys {
			if raw, exists := m[k]; exists && raw != nil {
				if n, ok := repo.ToInt64(raw); ok && n >= 0 {
					return int(n), true
				}
			}
		}
		return 0, false
	}

	val, found := tryRead(profile, "interval", "profileUpdateInterval")
	if !found {
		val, found = tryRead(settingsMain, "profileUpdateInterval", "interval")
	}
	if !found {
		return 24, 86400, false
	}
	if val == 0 {
		return 0, 0, true
	}
	if val <= 720 {
		return val, val * 3600, false
	}
	hours := val / 3600
	if hours <= 0 {
		hours = 1
	}
	return hours, val, false
}

func resolveIsChinaClient(r *http.Request, searchParams map[string]string) bool {
	if b, ok := parseOptionalBoolStr(searchParams["mirror"]); ok {
		return b
	}
	if r != nil && auth.IsTrustedProxyRequest(r) {
		if country := strings.TrimSpace(r.Header.Get("CF-IPCountry")); country != "" {
			return strings.EqualFold(country, "CN")
		}
	}
	return true
}

func parseRenameQueryToOperator(renameRaw string) *core.OperatorRule {
	trimmed := strings.TrimSpace(renameRaw)
	if trimmed == "" {
		return nil
	}
	normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "`", "\n")
	var rules []any
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.Index(line, "@")
		if idx <= 0 {
			continue
		}
		pat := line[:idx]
		rep := line[idx+1:]
		if !core.IsSafeUserRegexPattern(pat, 512) {
			continue
		}
		rules = append(rules, map[string]any{
			"pattern":     pat,
			"replacement": rep,
			"flags":       "g",
		})
	}
	if len(rules) == 0 {
		return nil
	}
	return &core.OperatorRule{
		Type: "rename",
		Params: map[string]any{
			"regex": map[string]any{
				"enabled": true,
				"rules":   rules,
			},
		},
	}
}

func applyPlusAsSpaceToManualURL(rawURL string) string {
	idx := strings.LastIndexByte(rawURL, '#')
	if idx == -1 || idx >= len(rawURL)-1 {
		return rawURL
	}
	name := core.JSDecodeURIComponent(rawURL[idx+1:])
	if !strings.Contains(name, "+") {
		return rawURL
	}
	name = strings.ReplaceAll(name, "+", " ")
	return rawURL[:idx+1] + core.JSEncodeURIComponent(name)
}

func sanitizePortalSubscriptionURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	q := u.Query()
	q.Del("refresh")
	q.Del("nocache")
	u.RawQuery = q.Encode()
	return u.String()
}

func rewritePortalTitleHTML(htmlStr string, portalCustomPage map[string]any, fallbackTitle string) string {
	if portalCustomPage == nil {
		return htmlStr
	}
	hideBranding, _ := portalCustomPage["hideBranding"].(bool)
	if !hideBranding {
		return htmlStr
	}
	customTitle := trimmedStr(portalCustomPage, "title")
	if customTitle == "" {
		customTitle = strings.TrimSpace(fallbackTitle)
	}
	if customTitle == "" || strings.EqualFold(customTitle, "MiHub") {
		customTitle = "Subscription"
	}
	replacement := "<title>" + html.EscapeString(customTitle) + "</title>"
	if htmlTitleTagRe.MatchString(htmlStr) {
		return htmlTitleTagRe.ReplaceAllString(htmlStr, replacement)
	}
	return strings.Replace(htmlStr, "<head>", "<head>\n  "+replacement, 1)
}

func extractNodeMatchNames(rawURL string) []string {
	var names []string
	if n := strings.TrimSpace(core.ExtractName(rawURL)); n != "" {
		names = append(names, n)
	}
	if info := core.ParseNodeInfo(rawURL); strings.TrimSpace(info.Name) != "" {
		pn := strings.TrimSpace(info.Name)
		if len(names) == 0 || names[0] != pn {
			names = append(names, pn)
		}
	}
	return names
}
