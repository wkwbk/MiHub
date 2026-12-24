package subscription

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/httpx"
	"gopkg.in/yaml.v3"
)

// TransformFlags holds resolved boolean transform switches.
type TransformFlags struct {
	EnableUdp       bool
	SkipCertVerify  bool
	EnableFlagEmoji bool
	EnableTfo       bool
}

// TransformPlan describes the resolved subscription transformation mode and parameters.
type TransformPlan struct {
	Mode               string // "smart" | "template"
	TemplateSource     TemplateSourceDescriptor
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
	if b, valid := httpx.ParseOptionalBoolStr(v); valid {
		return &b
	}
	return nil
}

func normalizeTransformModeStr(raw any) string {
	if raw == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw))) {
	case "smart", "template":
		return strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
	default:
		return ""
	}
}

func normalizeSmartPresetStr(raw any) string {
	if raw == nil {
		return ""
	}
	s := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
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
func ResolveAddFlagEmoji(settingsMain map[string]any) *bool {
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
	if strings.HasPrefix(tpl, "custom:") {
		return TemplateSourceDescriptor{Kind: "custom", Value: strings.TrimPrefix(tpl, "custom:")}
	}
	lower := strings.ToLower(tpl)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return TemplateSourceDescriptor{Kind: "remote", Value: tpl}
	}
	return TemplateSourceDescriptor{Kind: "custom", Value: tpl}
}

// ResolveEffectiveTransformPlan resolves URL query > profile > global settings into a TransformPlan.
func ResolveEffectiveTransformPlan(profile, settingsMain map[string]any, searchParams map[string]string, _ string) TransformPlan {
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
	if resolved := ResolveAddFlagEmoji(settingsMain); resolved != nil {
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

	mode := rawModeParam
	if mode == "" {
		mode = profileMode
	}
	if mode == "" {
		mode = globalMode
	}
	if mode == "" {
		mode = "smart"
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
	if qr := parseQueryBoolParam(searchParams, "relay"); qr != nil {
		enableRelay = *qr
	}

	var adv AdvancedBaseConfig
	if rawAdv := settingsMain["advancedBaseConfig"]; rawAdv != nil {
		if b, err := json.Marshal(rawAdv); err == nil {
			_ = json.Unmarshal(b, &adv)
		}
	}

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
	}
	var cvr CustomVisualRulesConfig
	if len(mergedCVRMap) > 0 {
		if b, err := json.Marshal(mergedCVRMap); err == nil {
			_ = json.Unmarshal(b, &cvr)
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

var (
	clashProxiesSectionRe = regexp.MustCompile(`(?is)(?:^|\n)proxies:\s*\n([\s\S]*?)(?:\n(?:listeners|proxy-providers|proxy-groups|rule-providers|rules|profile|sniffer|dns|tun):|$)`)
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
	case norm == "surge" || norm == "loon":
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
					if typ != "direct" && typ != "block" && typ != "dns" && typ != "selector" && typ != "urltest" && typ != "reject" {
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

func normalizeTargetFormat(targetFormat string) string {
	n := strings.ToLower(strings.TrimSpace(targetFormat))
	switch {
	case n == "":
		return ""
	case n == "singbox" || n == "sing-box":
		return "singbox"
	case n == "surge" || strings.HasPrefix(n, "surge&ver="):
		return "surge"
	case n == "quantumult" || n == "quantumultx" || n == "qx":
		return "quanx"
	case n == "v2ray" || n == "trojan":
		return "base64"
	case n == "clash-proxies" || n == "clashproxies":
		return "clash-proxies"
	default:
		return n
	}
}

// IsClashYamlProfileTemplate returns true if templateText parses as YAML containing both `proxy-groups` and `rules` arrays.
func IsClashYamlProfileTemplate(templateText string) bool {
	if strings.TrimSpace(templateText) == "" {
		return false
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(templateText), &m); err != nil || m == nil {
		return false
	}
	_, hasPG := m["proxy-groups"].([]any)
	_, hasRules := m["rules"].([]any)
	return hasPG && hasRules
}

// TransformBuiltinSubscription invokes the built-in generator matching targetFormat.
func TransformBuiltinSubscription(nodeList, targetFormat string, opts BuiltinGeneratorOptions) string {
	norm := normalizeTargetFormat(targetFormat)
	switch norm {
	case "base64":
		return core.UTF8ToBase64(nodeList)
	case "nodes":
		return core.CleanNodeURLsText(nodeList)
	case "clash":
		return GenerateBuiltinClashConfig(nodeList, opts)
	case "clash-proxies":
		return GenerateProxiesOnly(nodeList, opts)
	case "singbox":
		return GenerateBuiltinSingboxConfig(nodeList, opts)
	case "surge":
		return GenerateBuiltinSurgeConfig(nodeList, opts)
	case "loon":
		return GenerateBuiltinLoonConfig(nodeList, opts)
	case "quanx":
		return GenerateBuiltinQuanxConfig(nodeList, opts)
	default:
		return core.UTF8ToBase64(nodeList)
	}
}

func contentTypeForFormat(norm string) string {
	switch norm {
	case "clash", "clash-proxies":
		return "application/x-yaml; charset=utf-8"
	case "singbox":
		return "application/json; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}

// RenderOutput renders subscription output for all supported client targets.
func RenderOutput(opts RenderOutputOptions) RenderOutputResult {
	headers := make(map[string]string)
	if opts.UserInfoHeader != "" {
		headers["Subscription-Userinfo"] = opts.UserInfoHeader
	}
	norm := normalizeTargetFormat(opts.TargetFormat)
	effectiveNodeList := opts.CombinedNodeList
	if strings.TrimSpace(effectiveNodeList) == "" {
		sourceIRs := opts.NodeIRs
		if len(sourceIRs) == 0 {
			sourceIRs = opts.BuiltinOptions.NodeIRs
		}
		if len(sourceIRs) > 0 {
			effectiveNodeList = strings.Join(NodeIRsToURIs(sourceIRs), "\n")
		}
	}
	if norm == "base64" {
		return RenderOutputResult{
			Content:     core.UTF8ToBase64(effectiveNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}
	if norm == "nodes" {
		return RenderOutputResult{
			Content:     core.CleanNodeURLsText(effectiveNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}

	bOpts := opts.BuiltinOptions
	if len(opts.NodeIRs) > 0 && len(bOpts.NodeIRs) == 0 {
		bOpts.NodeIRs = opts.NodeIRs
	}
	if opts.ManagedConfigUrl != "" {
		bOpts.ManagedConfigUrl = opts.ManagedConfigUrl
	}
	if bOpts.FileName == "" && opts.SubName != "" {
		bOpts.FileName = opts.SubName
	}

	known := norm == "clash" || norm == "clash-proxies" || norm == "singbox" || norm == "surge" || norm == "loon" || norm == "quanx"
	if !known {
		return RenderOutputResult{
			Content:     core.UTF8ToBase64(effectiveNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}

	finalContent := ""
	contentType := "text/plain; charset=utf-8"

	shouldApplyTemplate := !bOpts.HiddifyCompatible
	templateText := opts.TemplateText

	if shouldApplyTemplate && templateText != "" && norm == "clash" && IsClashYamlProfileTemplate(templateText) {
		renderedYaml := RenderClashYamlProfileTemplate(templateText, effectiveNodeList, bOpts)
		if renderedYaml != "" {
			finalContent = renderedYaml
			contentType = "application/x-yaml; charset=utf-8"
			headers["X-MiHub-Template-Mode"] = "clash-yaml-profile"
		}
	}

	if finalContent == "" {
		finalContent = TransformBuiltinSubscription(effectiveNodeList, opts.TargetFormat, bOpts)
	}

	if contentType == "text/plain; charset=utf-8" {
		contentType = contentTypeForFormat(norm)
	}

	return RenderOutputResult{
		Content:     finalContent,
		ContentType: contentType,
		Headers:     headers,
	}
}
