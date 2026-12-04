package subscription

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/netutil"
)

const DefaultSubconverterBackend = "subapi.cmliussss.net"

// TransformFlags holds resolved boolean transform switches.
type TransformFlags struct {
	EnableUdp       bool
	SkipCertVerify  bool
	EnableFlagEmoji bool
	EnableTfo       bool
}

// TransformPlan describes the resolved subscription transformation mode and parameters.
type TransformPlan struct {
	Mode               string // "smart" | "template" | "external"
	Backend            string
	TemplateURL        string
	TemplateSource     TemplateSourceDescriptor
	Sort               bool
	Tfo                bool
	List               bool
	SmartPreset        string
	EnableRelay        bool
	CustomVisualRules  *CustomVisualRulesConfig
	AdvancedBaseConfig *AdvancedBaseConfig
	Flags              TransformFlags
}

func parseQueryBoolParam(params map[string]string, key string) *bool {
	if params == nil {
		return nil
	}
	v, ok := params[key]
	if !ok {
		return nil
	}
	lower := strings.ToLower(strings.TrimSpace(v))
	if lower == "true" || lower == "1" {
		b := true
		return &b
	}
	if lower == "false" || lower == "0" {
		b := false
		return &b
	}
	return nil
}

func normalizeTransformModeStr(raw any) string {
	s := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
	if raw == nil {
		return ""
	}
	switch s {
	case "smart", "template", "external":
		return s
	default:
		return ""
	}
}

func normalizeSmartPresetStr(raw any) string {
	s := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
	if raw == nil {
		return ""
	}
	switch s {
	case "minimal", "balanced", "full":
		return s
	default:
		return ""
	}
}

func mapBoolOpt(m map[string]any, key string) *bool {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(bool); ok {
		return &v
	}
	return nil
}

func toBoolDefault(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		lower := strings.ToLower(strings.TrimSpace(s))
		if lower == "true" || lower == "1" {
			return true
		}
		if lower == "false" || lower == "0" {
			return false
		}
	}
	return def
}

// ResolveAddFlagEmoji determines the effective addFlagEmoji setting from global config.
func ResolveAddFlagEmoji(_ map[string]any, settingsMain map[string]any) *bool {
	if settingsMain != nil {
		if b, ok := settingsMain["enableFlagEmoji"].(bool); ok {
			return &b
		}
	}
	return nil
}

// ResolveTemplateSourceDescriptor parses a templateConfig string into a TemplateSourceDescriptor.
func ResolveTemplateSourceDescriptor(raw string) TemplateSourceDescriptor {
	tpl := strings.TrimSpace(raw)
	if tpl == "" {
		return TemplateSourceDescriptor{Kind: "none"}
	}
	if strings.HasPrefix(tpl, "builtin:") {
		return TemplateSourceDescriptor{Kind: "builtin", Value: strings.TrimPrefix(tpl, "builtin:")}
	}
	if strings.HasPrefix(tpl, "custom:") {
		return TemplateSourceDescriptor{Kind: "custom", Value: strings.TrimPrefix(tpl, "custom:")}
	}
	lower := strings.ToLower(tpl)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return TemplateSourceDescriptor{Kind: "remote", Value: tpl}
	}
	return TemplateSourceDescriptor{Kind: "builtin", Value: tpl}
}

// ResolveEffectiveTransformPlan resolves URL query > profile > global settings into a TransformPlan.
func ResolveEffectiveTransformPlan(profile, settingsMain map[string]any, searchParams map[string]string, userAgent string) TransformPlan {
	globalUdp := toBoolDefault(settingsMain["enableUdp"], true)
	globalScv := toBoolDefault(settingsMain["skipCertVerify"], false)
	profileUdp := mapBoolOpt(profile, "enableUdp")
	profileScv := mapBoolOpt(profile, "skipCertVerify")

	enableUdp := globalUdp
	if profileUdp != nil {
		enableUdp = *profileUdp
	}
	if q := parseQueryBoolParam(searchParams, "udp"); q != nil {
		enableUdp = *q
	}

	skipCert := globalScv
	if profileScv != nil {
		skipCert = *profileScv
	}
	if q := parseQueryBoolParam(searchParams, "scv"); q != nil {
		skipCert = *q
	}

	enableEmoji := true
	if resolved := ResolveAddFlagEmoji(profile, settingsMain); resolved != nil {
		enableEmoji = *resolved
	}
	if q := parseQueryBoolParam(searchParams, "emoji"); q != nil {
		enableEmoji = *q
	}

	enableTfo := false
	if q := parseQueryBoolParam(searchParams, "tfo"); q != nil {
		enableTfo = *q
	}

	flags := TransformFlags{
		EnableUdp:       enableUdp,
		SkipCertVerify:  skipCert,
		EnableFlagEmoji: enableEmoji,
		EnableTfo:       enableTfo,
	}

	profileMode := normalizeTransformModeStr(profile["transformMode"])
	globalMode := normalizeTransformModeStr(settingsMain["transformMode"])
	rawModeParam := normalizeTransformModeStr(searchParams["mode"])
	rawEngineParam := strings.ToLower(strings.TrimSpace(searchParams["engine"]))
	rawBuiltinParam := strings.ToLower(strings.TrimSpace(searchParams["builtin"]))

	hasExplicitFormat := false
	for _, fk := range []string{"target", "clash", "singbox", "sing-box", "surge", "loon", "quanx", "egern", "base64", "v2ray", "trojan", "nodes"} {
		if _, ok := searchParams[fk]; ok {
			if fk == "target" && searchParams[fk] == "" {
				continue
			}
			hasExplicitFormat = true
			break
		}
	}

	mode := ""
	switch {
	case rawModeParam != "":
		mode = rawModeParam
	case rawEngineParam == "external" || rawBuiltinParam == "external":
		mode = "external"
	case rawEngineParam == "builtin" || rawBuiltinParam == "true" || rawBuiltinParam == "1" || rawBuiltinParam == "builtin":
		baseMode := profileMode
		if baseMode == "" {
			baseMode = globalMode
		}
		if baseMode == "" || baseMode == "external" {
			mode = "smart"
		} else {
			mode = baseMode
		}
	default:
		mode = profileMode
		if mode == "" {
			mode = globalMode
		}
		if mode == "" {
			mode = "smart"
		}
		if !hasExplicitFormat && IsHiddifyAgent(userAgent) && mode == "external" {
			mode = "smart"
		}
	}

	queryPreset := normalizeSmartPresetStr(searchParams["preset"])
	var profilePreset string
	if profileMode == "smart" {
		profilePreset = normalizeSmartPresetStr(profile["smartPreset"])
	}
	globalPreset := normalizeSmartPresetStr(settingsMain["smartPreset"])
	smartPreset := queryPreset
	if smartPreset == "" {
		smartPreset = profilePreset
	}
	if smartPreset == "" {
		smartPreset = globalPreset
	}
	if smartPreset == "" {
		smartPreset = "balanced"
	}

	enableRelay := toBoolDefault(settingsMain["enableRelay"], false)
	if pr := mapBoolOpt(profile, "enableRelay"); pr != nil {
		enableRelay = *pr
	}
	if strings.EqualFold(strings.TrimSpace(searchParams["level"]), "relay") {
		enableRelay = true
	}
	if qr := parseQueryBoolParam(searchParams, "relay"); qr != nil {
		enableRelay = *qr
	}

	var adv AdvancedBaseConfig
	if rawAdv := settingsMain["advancedBaseConfig"]; rawAdv != nil {
		if b, err := json.Marshal(rawAdv); err == nil {
			_ = json.Unmarshal(b, &adv)
		}
	}

	// Merge customVisualRules inheriting global groupByCountry / includeAutoSelect when omitted on profile.
	globalCVR, _ := settingsMain["customVisualRules"].(map[string]any)
	mergedCVRMap := make(map[string]any)
	for k, v := range globalCVR {
		mergedCVRMap[k] = v
	}
	if queryPreset != "" {
		if profileMode == "smart" {
			if profCVR, ok := profile["customVisualRules"].(map[string]any); ok {
				if cr, exists := profCVR["customRules"]; exists {
					mergedCVRMap["customRules"] = cr
				}
			}
		}
		delete(mergedCVRMap, "selectedRules")
	} else if profileMode == "smart" {
		if profCVR, ok := profile["customVisualRules"].(map[string]any); ok && profCVR != nil {
			for k, v := range profCVR {
				mergedCVRMap[k] = v
			}
		}
	} else if profilePreset != "" {
		delete(mergedCVRMap, "selectedRules")
	}
	var cvr CustomVisualRulesConfig
	if len(mergedCVRMap) > 0 {
		if b, err := json.Marshal(mergedCVRMap); err == nil {
			_ = json.Unmarshal(b, &cvr)
		}
	}

	if mode == "external" {
		useProfileExt := profileMode == "external"
		var profExt, globExt map[string]any
		if profile != nil {
			profExt, _ = profile["externalBackend"].(map[string]any)
		}
		if settingsMain != nil {
			globExt, _ = settingsMain["externalBackend"].(map[string]any)
		}
		backend := strings.TrimSpace(searchParams["backend"])
		if backend == "" && useProfileExt && profExt != nil {
			backend, _ = profExt["url"].(string)
		}
		if strings.TrimSpace(backend) == "" && globExt != nil {
			backend, _ = globExt["url"].(string)
		}
		backend = strings.TrimSpace(backend)

		tplURL := strings.TrimSpace(searchParams["config"])
		if tplURL == "" && useProfileExt && profExt != nil {
			tplURL, _ = profExt["templateUrl"].(string)
		}
		if strings.TrimSpace(tplURL) == "" && globExt != nil {
			tplURL, _ = globExt["templateUrl"].(string)
		}
		tplURL = strings.TrimSpace(tplURL)

		resolveExtBool := func(qKey, field string) bool {
			if q := parseQueryBoolParam(searchParams, qKey); q != nil {
				return *q
			}
			if useProfileExt && profExt != nil {
				if b, ok := profExt[field].(bool); ok {
					return b
				}
			}
			if globExt != nil {
				return toBoolDefault(globExt[field], false)
			}
			return false
		}
		sortVal := resolveExtBool("sort", "sort")
		tfoVal := resolveExtBool("tfo", "tfo")
		listVal := resolveExtBool("list", "list")
		flags.EnableTfo = tfoVal

		return TransformPlan{
			Mode:               "external",
			Backend:            backend,
			TemplateURL:        tplURL,
			TemplateSource:     ResolveTemplateSourceDescriptor(tplURL),
			Sort:               sortVal,
			Tfo:                tfoVal,
			List:               listVal,
			SmartPreset:        smartPreset,
			EnableRelay:        enableRelay,
			CustomVisualRules:  &cvr,
			AdvancedBaseConfig: &adv,
			Flags:              flags,
		}
	}

	if mode == "template" {
		rawTpl := ""
		if profileMode == "template" && profile != nil {
			rawTpl, _ = profile["templateConfig"].(string)
		} else if settingsMain != nil {
			rawTpl, _ = settingsMain["templateConfig"].(string)
		}
		return TransformPlan{
			Mode:               "template",
			TemplateSource:     ResolveTemplateSourceDescriptor(rawTpl),
			SmartPreset:        smartPreset,
			EnableRelay:        enableRelay,
			CustomVisualRules:  &cvr,
			AdvancedBaseConfig: &adv,
			Flags:              flags,
		}
	}

	return TransformPlan{
		Mode:               "smart",
		TemplateSource:     TemplateSourceDescriptor{Kind: "none"},
		SmartPreset:        smartPreset,
		EnableRelay:        enableRelay,
		CustomVisualRules:  &cvr,
		AdvancedBaseConfig: &adv,
		Flags:              flags,
	}
}

func normalizeExternalTemplateConfigURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return trimmed
	}
	var parts []string
	for _, seg := range strings.Split(u.Path, "/") {
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	if len(parts) < 5 || (parts[2] != "blob" && parts[2] != "raw") {
		return trimmed
	}
	owner, repoName, branch := parts[0], parts[1], parts[3]
	fileParts := parts[4:]
	if owner == "" || repoName == "" || branch == "" || len(fileParts) == 0 {
		return trimmed
	}
	rawURL := "https://raw.githubusercontent.com/" + owner + "/" + repoName + "/" + branch + "/" + strings.Join(fileParts, "/")
	if u.RawQuery != "" {
		rawURL += "?" + u.RawQuery
	}
	return rawURL
}

// NormalizeSubconverterBackend validates and normalizes an external subconverter backend URL to its /sub endpoint.
func NormalizeSubconverterBackend(raw string, allowPrivate bool) (*url.URL, error) {
	backend := strings.TrimSpace(raw)
	if backend == "" || strings.Contains(backend, "后端") || strings.Contains(backend, "参数") {
		backend = DefaultSubconverterBackend
	}
	backend = strings.Join(strings.Fields(backend), "")
	lower := strings.ToLower(backend)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		backend = "https://" + backend
	}
	var u *url.URL
	var err error
	if allowPrivate {
		u, err = url.Parse(backend)
		if err != nil || u.Hostname() == "" {
			return nil, fmt.Errorf("invalid subconverter backend URL")
		}
	} else {
		u, err = netutil.ValidatePublicNetworkURL(backend)
		if err != nil {
			return nil, err
		}
	}
	if u.Path != "/sub" {
		u.Path = "/sub"
	}
	u.Fragment = ""
	return u, nil
}

// BuildExternalSubconverterURL constructs the external subconverter 302 redirect URL.
func BuildExternalSubconverterURL(
	backend string,
	targetFormat string,
	requestURL string,
	templateURL string,
	flags TransformFlags,
	sort bool,
	tfo bool,
	list bool,
	userAgent string,
	searchParams map[string]string,
	subName string,
	allowPrivate bool,
) (string, error) {
	extURL, err := NormalizeSubconverterBackend(backend, allowPrivate)
	if err != nil {
		return "", err
	}
	q := extURL.Query()

	targetParts := strings.Split(targetFormat, "&")
	targetBase := strings.TrimSpace(targetParts[0])
	if targetBase == "" {
		targetBase = "clash"
	}
	q.Set("target", targetBase)
	for _, tp := range targetParts[1:] {
		kv := strings.SplitN(tp, "=", 2)
		if len(kv) == 2 && kv[0] != "" && kv[1] != "" {
			q.Set(kv[0], kv[1])
		}
	}

	if requestURL != "" {
		if dataSrc, parseErr := url.Parse(requestURL); parseErr == nil {
			dq := dataSrc.Query()
			for _, p := range []string{
				"target", "mode", "preset", "relay", "level", "engine", "builtin",
				"clash", "singbox", "sing-box", "surge", "loon", "quanx", "egern",
				"base64", "v2ray", "trojan", "nodes", "list", "backend",
				"refresh", "nocache", "debug",
			} {
				dq.Del(p)
			}
			dq.Set("base64", "")
			dq.Set("callback_token", "external")
			dataSrc.RawQuery = dq.Encode()
			q.Set("url", dataSrc.String())
		}
	}

	if IsMetaCore(userAgent, searchParams) {
		q.Set("meta", "true")
	}

	boolFlag := func(param string, def bool) string {
		if v, ok := searchParams[param]; ok {
			if strings.EqualFold(strings.TrimSpace(v), "true") || strings.TrimSpace(v) == "1" {
				return "true"
			}
			return "false"
		}
		if def {
			return "true"
		}
		return "false"
	}
	q.Set("udp", boolFlag("udp", flags.EnableUdp))
	q.Set("emoji", boolFlag("emoji", flags.EnableFlagEmoji))
	q.Set("scv", boolFlag("scv", flags.SkipCertVerify))
	q.Set("sort", boolFlag("sort", sort))
	q.Set("tfo", boolFlag("tfo", tfo))
	q.Set("list", boolFlag("list", list))

	if tpl := strings.TrimSpace(templateURL); tpl != "" {
		desc := ResolveTemplateSourceDescriptor(tpl)
		if desc.Kind == "remote" && desc.Value != "" {
			q.Set("config", normalizeExternalTemplateConfigURL(desc.Value))
		}
	}
	if subName != "" {
		q.Set("filename", subName)
	}
	extURL.RawQuery = q.Encode()
	return extURL.String(), nil
}

var (
	clashProxiesSectionRe = regexp.MustCompile(`(?is)(?:^|\n)proxies:\s*\n([\s\S]*?)(?:\n(?:listeners|proxy-groups|rule-providers|rules|profile|sniffer|dns|tun):|$)`)
	iniProxySectionRe     = regexp.MustCompile(`(?is)\[Proxy\]\s*\n([\s\S]*?)(?:\n\[|$)`)
	qxServerLocalRe       = regexp.MustCompile(`(?is)\[server_local\]\s*\n([\s\S]*?)(?:\n\[|$)`)
	directLineRe          = regexp.MustCompile(`(?i)^DIRECT\s*=\s*direct$`)
)

// ExtractProxySectionFromBuiltin extracts only the proxy node entries when ?list=true is requested.
func ExtractProxySectionFromBuiltin(content, targetFormat string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	norm := normalizeTargetFormat(targetFormat)
	switch {
	case norm == "clash":
		if m := clashProxiesSectionRe.FindStringSubmatch(content); m != nil {
			return strings.TrimSpace(m[1])
		}
	case norm == "surge" || norm == "loon" || norm == "shadowrocket":
		if m := iniProxySectionRe.FindStringSubmatch(content); m != nil {
			var lines []string
			for _, line := range strings.Split(m[1], "\n") {
				t := strings.TrimSpace(line)
				if t != "" && !directLineRe.MatchString(t) {
					lines = append(lines, t)
				}
			}
			return strings.Join(lines, "\n")
		}
	case norm == "quanx":
		if m := qxServerLocalRe.FindStringSubmatch(content); m != nil {
			var lines []string
			for _, line := range strings.Split(m[1], "\n") {
				t := strings.TrimSpace(line)
				if t != "" && !directLineRe.MatchString(t) {
					lines = append(lines, t)
				}
			}
			return strings.Join(lines, "\n")
		}
	case norm == "singbox":
		var doc map[string]any
		if json.Unmarshal([]byte(content), &doc) == nil && doc != nil {
			var proxies []any
			if outs, ok := doc["outbounds"].([]any); ok {
				for _, o := range outs {
					om, ok := o.(map[string]any)
					if !ok || om == nil {
						continue
					}
					typ, _ := om["type"].(string)
					if typ != "direct" && typ != "block" && typ != "dns" {
						proxies = append(proxies, om)
					}
				}
			}
			if eps, ok := doc["endpoints"].([]any); ok {
				for _, ep := range eps {
					if ep != nil {
						proxies = append(proxies, ep)
					}
				}
			}
			if len(proxies) > 0 {
				if b, err := json.MarshalIndent(proxies, "", "  "); err == nil {
					return string(b)
				}
			}
		}
	}
	return ""
}
