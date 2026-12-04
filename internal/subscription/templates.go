package subscription

import (
	"embed"
	"net/url"
	"regexp"
	"strings"
)

//go:embed templates/builtin/*.ini
var builtinTemplatesFS embed.FS

// BuiltinTemplateEntry represents a built-in INI template entry.
type BuiltinTemplateEntry struct {
	ID          string
	Name        string
	Target      string
	Format      string
	Description string
	Content     string
}

var builtinTemplateRegistry map[string]BuiltinTemplateEntry

func init() {
	defs := []struct {
		id, name, target, format, desc string
	}{
		{"clash_mihub_minimal", "MiHub 极简默认分流", "clash", "ini", "更偏日常使用的极简模板，仅保留主选择、自动选择、常用媒体与兜底分组，适合作为统一模板主线默认配置。"},
		{"clash_acl4ssr_lite", "ACL4SSR 精简分流", "clash", "ini", "内置精简 ACL4SSR 分流模板，保留常用分组和核心规则，适合作为轻量默认预设。"},
		{"clash_mihub_media_ai", "MiHub 流媒体与 AI 分流", "clash", "ini", "面向常见流媒体和 AI 服务场景的内置模板，保留自动选择、地区组和核心服务分流。"},
		{"clash_acl4ssr_full", "ACL4SSR 完整分流", "clash", "ini", "内置完整 ACL4SSR 分流模板，适合作为 Clash 系列的高完整度规则预设。"},
		{"clash_exclusive_ai", "MiHub 深度 AI 开发者模板", "clash", "ini", "专为 AI 开发者优化，强化 OpenAI/Claude 路由，增加固定节点漂移保护与纯净度检测引导。"},
		{"clash_game_optimized", "MiHub 游戏加速竞技模板", "clash", "ini", "强化各平台游戏规则（Steam, Epic, Sony 等），优先选择低延迟线路。"},
	}
	builtinTemplateRegistry = make(map[string]BuiltinTemplateEntry, len(defs))
	for _, d := range defs {
		data, err := builtinTemplatesFS.ReadFile("templates/builtin/" + d.id + ".ini")
		if err != nil {
			panic("missing embedded builtin template " + d.id + ": " + err.Error())
		}
		builtinTemplateRegistry[d.id] = BuiltinTemplateEntry{
			ID:          d.id,
			Name:        d.name,
			Target:      d.target,
			Format:      d.format,
			Description: d.desc,
			Content:     string(data),
		}
	}
}

// GetBuiltinTemplate returns a built-in template entry by ID.
func GetBuiltinTemplate(id string) (*BuiltinTemplateEntry, bool) {
	resolvedID := strings.TrimSpace(id)
	entry, ok := builtinTemplateRegistry[resolvedID]
	if !ok {
		return nil, false
	}
	cp := entry
	return &cp, true
}

// Rule & GeoX upstream URLs and pinned commit revisions.
const (
	RevACL4SSR     = "054771ad40c0b40b5e54d98a5d959fbb911aae91"
	RevSingGeosite = "e15c5cbcfa72c589fada8dd3de60af9996119f95"
	RevSingGeoip   = "66c864fcfe1535549e0658569cb514dbd35756ba"
	RevBlackmatrix = "0b6897dc17e0c513d25449c935a9694818e32f0c"

	GhProxyBase              = "https://gh-proxy.org/"
	MetarulesBase            = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release"
	MetarulesMrsBase         = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo"
	MetarulesSingGeoipBase   = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/geo/geoip"
	SingGeositeBase          = "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set"
	SingGeoipBase            = "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set"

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

// AIServiceRule defines an AI service category with its domains.
type AIServiceRule struct {
	Name    string
	Domains []string
}

// AIServiceRules lists the 9 AI service policy groups injected when smart groups are enabled in templates.
var AIServiceRules = []AIServiceRule{
	{Name: "OpenAI", Domains: []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "auth0.openai.com"}},
	{Name: "Claude", Domains: []string{"anthropic.com", "claude.ai", "claude.com", "claudeusercontent.com", "anthropicusercontent.com"}},
	{Name: "Gemini", Domains: []string{"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com", "ai.google.dev", "makersuite.google.com"}},
	{Name: "Copilot", Domains: []string{"copilot.microsoft.com", "githubcopilot.com", "api.githubcopilot.com"}},
	{Name: "Grok", Domains: []string{"x.ai", "grok.com", "grok.x.com"}},
	{Name: "Perplexity", Domains: []string{"perplexity.ai", "pplx.ai"}},
	{Name: "Mistral", Domains: []string{"mistral.ai"}},
	{Name: "DeepSeek", Domains: []string{"deepseek.com", "chat.deepseek.com", "api.deepseek.com"}},
	{Name: "AI 平台", Domains: []string{"poe.com", "character.ai", "huggingface.co", "replicate.com", "openrouter.ai", "groq.com", "cohere.com"}},
}
