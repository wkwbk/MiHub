package subscription

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"gopkg.in/yaml.v3"
)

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

	known := norm == "clash" || norm == "clash-proxies" || norm == "singbox" || norm == "shadowrocket" || norm == "surge" || norm == "loon" || norm == "quanx" || norm == "egern"
	if !known {
		return RenderOutputResult{
			Content:     core.UTF8ToBase64(opts.CombinedNodeList),
			ContentType: "text/plain; charset=utf-8",
			Headers:     headers,
		}
	}

	finalContent := ""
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
		if (norm == "clash" || norm == "shadowrocket") && IsClashYamlProfileTemplate(templateText) {
			renderedYaml := RenderClashYamlProfileTemplate(templateText, opts.CombinedNodeList, bOpts)
			if renderedYaml != "" {
				if norm == "shadowrocket" {
					if sr := RenderShadowrocketFromClashYAML(renderedYaml, opts.CombinedNodeList, bOpts); sr != "" {
						finalContent = sr
						contentType = "text/plain; charset=utf-8"
						headers["X-MiHub-Shadowrocket-Rules"] = "clash-yaml-template"
					}
				} else {
					finalContent = renderedYaml
					contentType = "application/x-yaml; charset=utf-8"
				}
				headers["X-MiHub-Template-Mode"] = "clash-yaml-profile"
			}
		} else if IsIniTemplateSource(opts.TemplateSource, builtinEntry) && !IsClashYamlProfileTemplate(templateText) {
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
				if len(renderOpts.RuleBundle) > 0 {
					if strings.Contains(finalContent, "\n# Shadowrocket-Rule-Sets v1\n") {
						headers["X-MiHub-Shadowrocket-Rules"] = "aggregated"
					} else {
						headers["X-MiHub-Shadowrocket-Rules"] = "local-fallback"
					}
				}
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
		}
	}

	if finalContent == "" {
		finalContent = TransformBuiltinSubscription(opts.CombinedNodeList, opts.TargetFormat, bOpts)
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
