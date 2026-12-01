package subscription

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiSub-Go/internal/core"
	"gopkg.in/yaml.v3"
)

var suffixConfRe = regexp.MustCompile(`(?i)\.conf$`)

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

// IsIniTemplateSource returns true if the template source resolves to INI format.
func IsIniTemplateSource(src TemplateSourceDescriptor, builtinEntry *BuiltinTemplateEntry) bool {
	if builtinEntry != nil && builtinEntry.Format == "ini" {
		return true
	}
	if src.Kind == "custom" {
		return true
	}
	ext := ""
	raw := strings.TrimSpace(src.Value)
	if raw != "" {
		if u, err := url.Parse(raw); err == nil {
			segs := strings.Split(u.Path, "/")
			last := segs[len(segs)-1]
			if idx := strings.LastIndexByte(last, '.'); idx >= 0 {
				ext = strings.ToLower(last[idx+1:])
			}
		} else {
			clean := strings.SplitN(strings.SplitN(raw, "#", 2)[0], "?", 2)[0]
			segs := strings.Split(clean, "/")
			last := segs[len(segs)-1]
			if idx := strings.LastIndexByte(last, '.'); idx >= 0 {
				ext = strings.ToLower(last[idx+1:])
			}
		}
	}
	return ext == "ini"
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
	case "shadowrocket":
		return GenerateBuiltinShadowrocketConfig(nodeList, opts)
	case "surge":
		return GenerateBuiltinSurgeConfig(nodeList, opts)
	case "loon":
		return GenerateBuiltinLoonConfig(nodeList, opts)
	case "quanx":
		return GenerateBuiltinQuanxConfig(nodeList, opts)
	case "egern":
		return GenerateBuiltinEgernConfig(nodeList, opts)
	default:
		return core.UTF8ToBase64(nodeList)
	}
}

func contentTypeForFormat(norm string) string {
	switch norm {
	case "clash", "clash-proxies", "egern":
		return "application/x-yaml; charset=utf-8"
	case "singbox":
		return "application/json; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}

// RenderOutput renders subscription output matching ProcessorService.renderOutput semantics.
func RenderOutput(opts RenderOutputOptions) RenderOutputResult {
	headers := make(map[string]string)
	if opts.UserInfoHeader != "" {
		headers["Subscription-Userinfo"] = opts.UserInfoHeader
	}
	norm := normalizeTargetFormat(opts.TargetFormat)
	if norm == "base64" {
		return RenderOutputResult{
			Content:     core.UTF8ToBase64(opts.CombinedNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}
	if norm == "nodes" {
		return RenderOutputResult{
			Content:     core.CleanNodeURLsText(opts.CombinedNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}

	bOpts := opts.BuiltinOptions
	if opts.ManagedConfigUrl != "" {
		bOpts.ManagedConfigUrl = opts.ManagedConfigUrl
	}
	if bOpts.FileName == "" && opts.SubName != "" {
		bOpts.FileName = opts.SubName
	}

	known := norm == "clash" || norm == "clash-proxies" || norm == "singbox" || norm == "shadowrocket" || norm == "surge" || norm == "loon" || norm == "quanx" || norm == "egern"
	if !known {
		return RenderOutputResult{
			Content:     core.UTF8ToBase64(opts.CombinedNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}

	finalContent := TransformBuiltinSubscription(opts.CombinedNodeList, opts.TargetFormat, bOpts)
	contentType := "text/plain; charset=utf-8"

	shouldApplyTemplate := !bOpts.HiddifyCompatible
	var builtinEntry *BuiltinTemplateEntry
	if shouldApplyTemplate && opts.TemplateSource.Kind == "builtin" && opts.TemplateSource.Value != "" {
		if e, ok := GetBuiltinTemplate(opts.TemplateSource.Value); ok {
			builtinEntry = e
		}
	}
	templateText := opts.TemplateText
	if templateText == "" && builtinEntry != nil {
		templateText = builtinEntry.Content
	}

	if shouldApplyTemplate && templateText != "" {
		if IsIniTemplateSource(opts.TemplateSource, builtinEntry) || opts.TemplateFormat == "ini" {
			isCustomOrRemote := opts.TemplateSource.Kind == "custom" || opts.TemplateSource.Kind == "remote"
			renderOpts := bOpts
			if renderOpts.FileName == "" {
				renderOpts.FileName = opts.SubName
			}
			if renderOpts.InjectSmartGroups == nil {
				v := !isCustomOrRemote
				renderOpts.InjectSmartGroups = &v
			}
			if renderOpts.Interval <= 0 {
				iv := 86400
				if opts.Config != nil {
					if v, ok := opts.Config["profileUpdateInterval"]; ok {
						if n, err := strconv.Atoi(fmt.Sprintf("%v", v)); err == nil && n > 0 {
							iv = n * 3600
						}
					} else if v, ok := opts.Config["UpdateInterval"]; ok {
						if n, err := strconv.Atoi(fmt.Sprintf("%v", v)); err == nil && n > 0 {
							iv = n
						}
					}
				}
				renderOpts.Interval = iv
			}
			if renderOpts.DnsMode == "" {
				renderOpts.DnsMode = "clean"
			}

			switch norm {
			case "clash":
				finalContent = RenderClashFromIniTemplate(templateText, opts.CombinedNodeList, renderOpts)
				contentType = contentTypeForFormat(norm)
			case "singbox":
				finalContent = RenderSingboxFromIniTemplate(templateText, opts.CombinedNodeList, renderOpts)
				contentType = contentTypeForFormat(norm)
			case "shadowrocket":
				model := BuildOptimizedIniTemplateModel(templateText, opts.CombinedNodeList, norm, renderOpts)
				finalContent = RenderShadowrocketFromTemplateModel(model, renderOpts)
			case "surge":
				finalContent = RenderSurgeFromIniTemplate(templateText, opts.CombinedNodeList, renderOpts)
			case "loon":
				finalContent = RenderLoonFromIniTemplate(templateText, opts.CombinedNodeList, renderOpts)
			case "quanx":
				finalContent = RenderQuanxFromIniTemplate(templateText, opts.CombinedNodeList, renderOpts)
			case "egern":
				model := BuildOptimizedIniTemplateModel(templateText, opts.CombinedNodeList, norm, renderOpts)
				finalContent = RenderEgernFromTemplateModel(model, renderOpts)
				contentType = contentTypeForFormat(norm)
			}
		} else if (norm == "clash" || norm == "shadowrocket") && IsClashYamlProfileTemplate(templateText) {
			renderedYaml := RenderClashYamlProfileTemplate(templateText, opts.CombinedNodeList, bOpts)
			if norm == "clash" {
				finalContent = renderedYaml
				contentType = "application/x-yaml; charset=utf-8"
			}
			headers["X-MiSub-Template-Mode"] = "clash-yaml-profile"
		}
	}

	if contentType == "text/plain; charset=utf-8" {
		contentType = contentTypeForFormat(norm)
	}

	res := RenderOutputResult{
		Content:     finalContent,
		ContentType: contentType,
		Headers:     headers,
	}
	if norm == "shadowrocket" {
		sub := opts.SubName
		if sub == "" {
			sub = "MiSub-Shadowrocket"
		}
		res.FileName = suffixConfRe.ReplaceAllString(sub, "") + ".conf"
	}
	return res
}
