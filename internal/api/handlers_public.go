package api

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func normalizeLoginPath(raw any) string {
	s, _ := raw.(string)
	trimmed := strings.TrimSpace(s)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "/login"
	}
	return "/" + trimmed
}

func boolDefaultTrue(m map[string]any, key string) bool {
	if v, exists := m[key]; exists {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return true
}

func boolVal(m map[string]any, key string) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

func (rt *Router) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "获取公开配置失败")
		return
	}

	configuredLoginPath := normalizeLoginPath(settingsMain["customLoginPath"])
	isLoginPath := configuredLoginPath == "/login"

	clientPath := strings.TrimSpace(r.Header.Get("X-MiHub-Path"))
	sourcePath := clientPath
	if sourcePath == "" {
		if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
			if u, parseErr := url.Parse(ref); parseErr == nil {
				sourcePath = u.Path
			}
		}
	}
	if sourcePath != "" {
		if u, parseErr := url.Parse(sourcePath); parseErr == nil {
			p := u.Path
			if p == "" {
				p = "/"
			}
			isLoginPath = p == configuredLoginPath
		}
	}

	customPageRaw, _ := settingsMain["customPage"].(map[string]any)
	if customPageRaw == nil {
		customPageRaw = map[string]any{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"enablePublicPage":   boolDefaultTrue(settingsMain, "enablePublicPage"),
		"isLoginPath":        isLoginPath,
		"hasCustomLoginPath": configuredLoginPath != "/login",
		"turnstile":          auth.PublicTurnstile(settingsMain, rt.auth.TurnstileEnv()),
		"customPage": map[string]any{
			"enabled":                  boolVal(customPageRaw, "enabled"),
			"useDefaultLayout":         boolDefaultTrue(customPageRaw, "useDefaultLayout"),
			"allowExternalStylesheets": boolVal(customPageRaw, "allowExternalStylesheets"),
			"allowScripts":             boolVal(customPageRaw, "allowScripts"),
			"hideBranding":             boolVal(customPageRaw, "hideBranding"),
			"hideHeader":               boolVal(customPageRaw, "hideHeader"),
			"hideFooter":               boolVal(customPageRaw, "hideFooter"),
		},
	})
}

var dataScopeOmittedKeys = []string{
	"customPage",
	"portalCustomPage",
	"announcement",
	"webdavBackup",
	"turnstile",
	"telegramPushConfig",
	"externalApi",
	"disguise",
	"guestbook",
	"botToken",
	"hasBotToken",
	"chatId",
	"cronSecret",
	"hasCronSecret",
	"hasEnvCronSecret",
	"customDnsOverride",
	"advancedBaseConfig",
	"regionOverrides",
	"nodeTransformPresets",
	"defaultOperators",
	"tokenAutoRotate",
	"twoFactor",
	"publicLinks",
	"publicCores",
	"transformConfigMode",
	"transformConfig",
	"ruleLevel",
	"builtinTransform",
	"builtinEnableUdp",
	"builtinSkipCertVerify",
	"subconverter",
	"clashRuleLevel",
}

func (rt *Router) handleData(w http.ResponseWriter, r *http.Request) {
	authRes := rt.auth.AuthenticateRequest(r.Context(), r)
	if !authRes.Authenticated {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": false,
			"message":       "Not logged in",
		})
		return
	}

	resources, err := rt.data.ListResources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	migratedProfiles := make([]map[string]any, 0)
	for _, p := range profiles {
		if _, changed := repo.EnsureProfileLinkID(p); changed {
			migratedProfiles = append(migratedProfiles, p)
		}
	}
	if len(migratedProfiles) > 0 {
		_ = rt.data.PutManyProfiles(r.Context(), migratedProfiles)
	}

	enrichedResources := attachProtectiveCacheMeta(r.Context(), rt.cache, resources)
	configOut := rt.redactSettings(r.Context(), settingsMain, "data")

	writeJSON(w, http.StatusOK, map[string]any{
		"resources": enrichedResources,
		"profiles":  profiles,
		"config":    configOut,
	})
}

func (rt *Router) handlePublicProfiles(w http.ResponseWriter, r *http.Request) {
	settingsMain, allowed := rt.checkPublicAPIAccess(w, r)
	if !allowed {
		return
	}

	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		writeFailMessage(w, http.StatusInternalServerError, err.Error())
		return
	}
	migrated := make([]map[string]any, 0)
	for _, p := range profiles {
		if _, changed := repo.EnsureProfileLinkID(p); changed {
			migrated = append(migrated, p)
		}
	}
	if len(migrated) > 0 {
		_ = rt.data.PutManyProfiles(r.Context(), migrated)
	}

	publicList := make([]map[string]any, 0)
	for _, p := range profiles {
		isPub, _ := p["isPublic"].(bool)
		enabled := true
		if b, ok := p["enabled"].(bool); ok {
			enabled = b
		}
		if !isPub || !enabled {
			continue
		}
		subs, _ := p["subscriptions"].([]any)
		manualNodes, _ := p["manualNodes"].([]any)
		desc := strVal(p, "description")
		if desc == "" {
			desc = strVal(p, "desc")
		}
		publicList = append(publicList, map[string]any{
			"id":                p["id"],
			"name":              p["name"],
			"description":       desc,
			"tags":              repo.NormalizeTagArray(p["tags"]),
			"customId":          strVal(p, "customId"),
			"linkId":            strVal(p, "linkId"),
			"shareId":           repo.ProfilePublicIdentifier(p),
			"shortLink":         strVal(p, "shortLink"),
			"updatedAt":         p["updatedAt"],
			"subscriptionCount": len(subs),
			"manualNodeCount":   len(manualNodes),
		})
	}

	profileToken := trimmedStr(settingsMain, "profileToken")
	if profileToken == "" {
		profileToken = "sub"
	}

	var annOut any = nil
	if rawAnn, ok := settingsMain["announcement"].(map[string]any); ok && rawAnn != nil && toBoolFlag(rawAnn["enabled"]) {
		dismissible := true
		if rawAnn["dismissible"] != nil {
			dismissible = toBoolFlag(rawAnn["dismissible"])
		}
		annType := trimmedStr(rawAnn, "type")
		if annType == "" {
			annType = "info"
		}
		annOut = map[string]any{
			"enabled":     true,
			"title":       strVal(rawAnn, "title"),
			"content":     strVal(rawAnn, "content"),
			"type":        annType,
			"dismissible": dismissible,
			"updatedAt":   rawAnn["updatedAt"],
		}
	}

	hero1 := trimmedStr(settingsMain, "heroTitle1")
	if hero1 == "" {
		hero1 = "发现优质"
	}
	hero2 := trimmedStr(settingsMain, "heroTitle2")
	if hero2 == "" {
		hero2 = "订阅资源"
	}
	heroDesc := strVal(settingsMain, "heroDescription")

	rawGB, _ := settingsMain["guestbook"].(map[string]any)
	gbAllowAnon := true
	if rawGB != nil && rawGB["allowAnonymous"] != nil {
		gbAllowAnon = toBoolFlag(rawGB["allowAnonymous"])
	}
	tsCfg := auth.PublicTurnstile(settingsMain, rt.auth.TurnstileEnv())

	rawCP, _ := settingsMain["customPage"].(map[string]any)
	cpType := trimmedStr(rawCP, "type")
	if cpType == "" {
		cpType = "html"
	}
	defaultLocale := trimmedStr(settingsMain, "defaultLocale")
	if defaultLocale == "" {
		defaultLocale = "zh-CN"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    publicList,
		"config": map[string]any{
			"profileToken": profileToken,
			"announcement": annOut,
			"hero": map[string]any{
				"title1":      hero1,
				"title2":      hero2,
				"description": heroDesc,
			},
			"guestbook": map[string]any{
				"enabled":        rawGB != nil && toBoolFlag(rawGB["enabled"]),
				"requireAudit":   rawGB != nil && toBoolFlag(rawGB["requireAudit"]),
				"allowAnonymous": gbAllowAnon,
				"turnstile":      tsCfg,
			},
			"customPage": map[string]any{
				"enabled":                  rawCP != nil && toBoolFlag(rawCP["enabled"]),
				"type":                     cpType,
				"content":                  strVal(rawCP, "content"),
				"css":                      strVal(rawCP, "css"),
				"useDefaultLayout":         boolDefaultTrue(rawCP, "useDefaultLayout"),
				"allowExternalStylesheets": rawCP != nil && toBoolFlag(rawCP["allowExternalStylesheets"]),
				"allowScripts":             rawCP != nil && toBoolFlag(rawCP["allowScripts"]),
				"hideBranding":             rawCP != nil && toBoolFlag(rawCP["hideBranding"]),
				"hideHeader":               rawCP != nil && toBoolFlag(rawCP["hideHeader"]),
				"hideFooter":               rawCP != nil && toBoolFlag(rawCP["hideFooter"]),
			},
			"defaultLocale": defaultLocale,
		},
	})
}
