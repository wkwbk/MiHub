package api

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "获取公开配置失败")
		return
	}

	panelBase := auth.ResolvePanelBasePath(settingsMain)
	hasCustomPanelPath := auth.IsCustomPanelBasePath(panelBase)
	expectedLoginPath := auth.PanelLoginPath(panelBase)
	isLoginPath := !hasCustomPanelPath

	clientPath := strings.TrimSpace(r.Header.Get("X-MiHub-Path"))
	sourcePath := clientPath
	if sourcePath == "" {
		if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
			if u, parseErr := url.Parse(ref); parseErr == nil {
				sourcePath = u.Path
			}
		}
	}
	callerPath := ""
	if sourcePath != "" {
		if u, parseErr := url.Parse(sourcePath); parseErr == nil {
			callerPath = normalizeRequestPathname(u.Path)
			isLoginPath = callerPath == expectedLoginPath
		}
	}

	authenticated := rt.auth != nil && authenticateRequestCached(rt.auth, r).Authenticated
	exposePanelBase := !hasCustomPanelPath || authenticated || (callerPath != "" && isWithinPanelBasePath(callerPath, panelBase))

	customPageRaw, _ := settingsMain["customPage"].(map[string]any)
	if customPageRaw == nil {
		customPageRaw = map[string]any{}
	}

	resp := map[string]any{
		"enablePublicPage":   parseBoolOrDefault(settingsMain, "enablePublicPage", true),
		"isLoginPath":        isLoginPath,
		"hasCustomPanelPath": hasCustomPanelPath,
		"turnstile":          auth.PublicTurnstile(settingsMain, rt.auth.TurnstileEnv()),
		"customPage": map[string]any{
			"enabled":                  toBoolFlag(customPageRaw["enabled"]),
			"useDefaultLayout":         parseBoolOrDefault(customPageRaw, "useDefaultLayout", true),
			"allowExternalStylesheets": toBoolFlag(customPageRaw["allowExternalStylesheets"]),
			"allowScripts":             toBoolFlag(customPageRaw["allowScripts"]),
			"hideBranding":             toBoolFlag(customPageRaw["hideBranding"]),
			"hideHeader":               toBoolFlag(customPageRaw["hideHeader"]),
			"hideFooter":               toBoolFlag(customPageRaw["hideFooter"]),
		},
	}
	if exposePanelBase {
		resp["panelBasePath"] = panelBase
	}
	writeJSON(w, http.StatusOK, resp)
}

var dataScopeOmittedKeys = []string{
	"customPage",
	"portalCustomPage",
	"announcement",
	"webdavBackup",
	"r2Backup",
	"turnstile",
	"notifications",
	"telegramPushConfig",
	"externalApi",
	"disguise",
	"guestbook",
	"cronSecret",
	"hasCronSecret",
	"hasEnvCronSecret",
	"github",
	"customDnsOverride",
	"advancedBaseConfig",
	"regionOverrides",
	"defaultOperators",
	"tokenAutoRotate",
	"twoFactor",
}

func (rt *Router) handleData(w http.ResponseWriter, r *http.Request) {
	authRes := authenticateRequestCached(rt.auth, r)
	if !authRes.Authenticated {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": false,
			"message":       "Not logged in",
		})
		return
	}

	resources, err := rt.data.ListResources(r.Context())
	if err != nil {
		rt.writeInternalError(w, r, "public.data.resources", err, "读取资源数据失败")
		return
	}
	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalError(w, r, "public.data.profiles", err, "读取订阅组失败")
		return
	}
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalError(w, r, "public.data.settings", err, "读取系统设置失败")
		return
	}

	enrichedResources := attachProtectiveCacheMeta(r.Context(), rt.cache, resources)
	for i, item := range enrichedResources {
		if netMap, ok := item["network"].(map[string]any); ok && mapStr(netMap, "exitIp") != "" {
			cp := cloneMap(item)
			cp["network"] = classifyNodeNetwork(netMap)
			enrichedResources[i] = cp
		}
	}
	configOut := rt.redactSettings(r.Context(), settingsMain, "data")
	shareCounts, _ := rt.data.CountProfileSharesByProfile(r.Context())

	agentNodeCounts := make(map[string]int)
	for _, res := range enrichedResources {
		if uid := agentNodeUserID(res); uid != "" {
			enabled := true
			if b, ok := res["enabled"].(bool); ok {
				enabled = b
			}
			if enabled {
				agentNodeCounts[uid]++
			}
		}
	}
	agentUsersByID := make(map[string]protocol.UserSpec)
	if rt.master != nil {
		for _, u := range rt.master.ListUserSnapshots() {
			agentUsersByID[u.ID] = u
		}
	}

	enrichedProfiles := make([]map[string]any, 0, len(profiles))
	for _, p := range profiles {
		cp := cloneMap(p)
		cp["shareCount"] = shareCounts[trimmedStr(p, "id")]
		if uid := trimmedStr(cp, "agentUserId"); uid != "" {
			count := agentNodeCounts[uid]
			if u, ok := agentUsersByID[uid]; ok {
				cp["agentUserEmail"] = u.Email
				cp["agentUserEnabled"] = u.Enable
				if count == 0 && !u.SubSync && rt.master != nil {
					if hydrated, hOk := rt.master.GetHydratedUserSnapshot(uid); hOk {
						for _, lnk := range hydrated.Links {
							if lnk.Enabled && strings.TrimSpace(lnk.ShareLink) != "" {
								count++
							}
						}
					}
				}
			}
			cp["agentUserNodeCount"] = count
		}
		enrichedProfiles = append(enrichedProfiles, cp)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"resources": enrichedResources,
		"profiles":  enrichedProfiles,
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
		rt.writeInternalFailMessage(w, r, "public.profiles.list", err, "读取公开订阅组失败")
		return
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
		linkID := repo.ProfileLinkID(p)
		publicList = append(publicList, map[string]any{
			"id":                linkID,
			"linkId":            linkID,
			"name":              p["name"],
			"description":       desc,
			"tags":              repo.NormalizeTagArray(p["tags"]),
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
				"iframeUrl":                strVal(rawCP, "iframeUrl"),
				"iframeHeight":             strVal(rawCP, "iframeHeight"),
				"iframeFullWidth":          rawCP != nil && toBoolFlag(rawCP["iframeFullWidth"]),
				"iframeAllowFullscreen":    rawCP != nil && toBoolFlag(rawCP["iframeAllowFullscreen"]),
				"iframePaddingY":           strVal(rawCP, "iframePaddingY"),
				"iframeRadius":             strVal(rawCP, "iframeRadius"),
				"iframeShadow":             rawCP != nil && toBoolFlag(rawCP["iframeShadow"]),
				"useDefaultLayout":         parseBoolOrDefault(rawCP, "useDefaultLayout", true),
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
