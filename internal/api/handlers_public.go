package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) buildPublicConfigPayload(r *http.Request, settingsMain map[string]any, callerPathOverride string) map[string]any {
	panelBase := auth.ResolvePanelBasePath(settingsMain)
	hasCustomPanelPath := auth.IsCustomPanelBasePath(panelBase)
	expectedLoginPath := auth.PanelLoginPath(panelBase)
	isLoginPath := !hasCustomPanelPath

	sourcePath := strings.TrimSpace(callerPathOverride)
	if sourcePath == "" {
		sourcePath = strings.TrimSpace(r.Header.Get("X-MiHub-Path"))
		if sourcePath == "" {
			if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
				if u, parseErr := url.Parse(ref); parseErr == nil {
					sourcePath = u.Path
				}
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
			"enabled":          toBoolFlag(customPageRaw["enabled"]),
			"useDefaultLayout": parseBoolOrDefault(customPageRaw, "useDefaultLayout", true),
			"hideBranding":     toBoolFlag(customPageRaw["hideBranding"]),
			"hideHeader":       toBoolFlag(customPageRaw["hideHeader"]),
			"hideFooter":       toBoolFlag(customPageRaw["hideFooter"]),
		},
	}
	if exposePanelBase {
		resp["panelBasePath"] = panelBase
	}
	return resp
}

func (rt *Router) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "获取公开配置失败")
		return
	}
	writeJSON(w, http.StatusOK, rt.buildPublicConfigPayload(r, settingsMain, ""))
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
	enrichedResources = attachManualNodesClientCompat(enrichedResources)
	configOut := rt.redactSettings(r.Context(), settingsMain, "data")
	enrichedProfiles := rt.enrichProfilesPayload(r.Context(), profiles)

	writeJSON(w, http.StatusOK, map[string]any{
		"resources": enrichedResources,
		"profiles":  enrichedProfiles,
		"config":    configOut,
	})
}

func (rt *Router) countSelfHostedNodesForProfile(ctx context.Context, profile map[string]any) int {
	if rt == nil || rt.master == nil || profile == nil {
		return 0
	}
	shUserIDs := dedupStringSlice(toStringSlice(profile["selfHostedUsers"]), true)
	if len(shUserIDs) == 0 {
		return 0
	}
	total := 0
	for _, uid := range shUserIDs {
		if res, err := rt.master.ResolveAgentUserNodes(ctx, uid); err == nil && res.Active {
			total += len(res.Nodes)
		}
	}
	return total
}

func (rt *Router) enrichProfilesPayload(ctx context.Context, profiles []map[string]any) []map[string]any {
	if len(profiles) == 0 {
		return []map[string]any{}
	}
	var userCounts map[string]int
	if rt != nil && rt.data != nil {
		userCounts, _ = rt.data.CountSubUsersByPlan(ctx)
	}
	enriched := make([]map[string]any, 0, len(profiles))
	for _, p := range profiles {
		if p == nil {
			continue
		}
		cp := cloneMap(p)
		pid := trimmedStr(p, "id")
		cp["userCount"] = userCounts[pid]
		cp["selfHostedUsers"] = dedupStringSlice(toStringSlice(cp["selfHostedUsers"]), true)
		if len(toStringSlice(cp["selfHostedUsers"])) > 0 {
			cp["selfHostedNodeCount"] = rt.countSelfHostedNodesForProfile(ctx, cp)
		} else {
			cp["selfHostedNodeCount"] = 0
		}
		enriched = append(enriched, cp)
	}
	return enriched
}

func (rt *Router) enrichProfilePayload(ctx context.Context, profile map[string]any) map[string]any {
	if profile == nil {
		return nil
	}
	list := rt.enrichProfilesPayload(ctx, []map[string]any{profile})
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func (rt *Router) buildPublicProfilesPayload(ctx context.Context, settingsMain map[string]any) (map[string]any, error) {
	profiles, err := rt.data.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	planByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			planByID[pid] = p
		}
	}

	publicList := make([]map[string]any, 0)
	allSubUsers, _ := rt.data.ListAllSubUsers(ctx, 0)
	for _, u := range allSubUsers {
		if u.Kind != repo.SubUserKindPublic || !u.Enabled || strings.TrimSpace(u.Token) == "" {
			continue
		}
		subCount := 0
		mnCount := 0
		shUserCount := 0
		if pid := strings.TrimSpace(u.PlanID); pid != "" {
			if plan := planByID[pid]; plan != nil && recordEnabledDefaultTrue(plan) {
				if subs, ok := plan["subscriptions"].([]any); ok {
					subCount += len(subs)
				} else if subs, ok := plan["subscriptions"].([]string); ok {
					subCount += len(subs)
				}
				if mns, ok := plan["manualNodes"].([]any); ok {
					mnCount += len(mns)
				} else if mns, ok := plan["manualNodes"].([]string); ok {
					mnCount += len(mns)
				}
				shUserCount = len(dedupStringSlice(toStringSlice(plan["selfHostedUsers"]), true))
			}
		}
		name := strings.TrimSpace(u.Name)
		if name == "" {
			name = u.ID
		}
		publicList = append(publicList, map[string]any{
			"id":                  u.Token,
			"userId":              u.ID,
			"name":                name,
			"description":         strings.TrimSpace(u.Description),
			"tags":                repo.NormalizeTagArray(u.Tags),
			"shortLink":           u.ShortLink,
			"updatedAt":           u.UpdatedAt,
			"subscriptionCount":   subCount,
			"manualNodeCount":     mnCount,
			"selfHostedUserCount": shUserCount,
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
	defaultLocale := trimmedStr(settingsMain, "defaultLocale")
	if defaultLocale == "" {
		defaultLocale = "zh-CN"
	}

	return map[string]any{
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
				"enabled":          rawCP != nil && toBoolFlag(rawCP["enabled"]),
				"type":             "html",
				"content":          strVal(rawCP, "content"),
				"css":              strVal(rawCP, "css"),
				"useDefaultLayout": parseBoolOrDefault(rawCP, "useDefaultLayout", true),
				"hideBranding":     rawCP != nil && toBoolFlag(rawCP["hideBranding"]),
				"hideHeader":       rawCP != nil && toBoolFlag(rawCP["hideHeader"]),
				"hideFooter":       rawCP != nil && toBoolFlag(rawCP["hideFooter"]),
			},
			"defaultLocale": defaultLocale,
		},
	}, nil
}

func (rt *Router) handlePublicProfiles(w http.ResponseWriter, r *http.Request) {
	settingsMain, allowed := rt.checkPublicAPIAccess(w, r)
	if !allowed {
		return
	}

	payload, err := rt.buildPublicProfilesPayload(r.Context(), settingsMain)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "public.profiles.list", err, "读取公开订阅组失败")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}
