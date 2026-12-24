package api

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
)

// DefaultSettings returns a fresh copy of the full MiHub default settings.
func DefaultSettings() map[string]any {
	return map[string]any{
		"fileName":      "MiHub",
		"myToken":       "",
		"profileToken":  "sub",
		"panelBasePath": "",
		"publicUrl":     "",
		"tokenAutoRotate": map[string]any{
			"enabled":       false,
			"intervalDays":  2,
			"lastRotatedAt": nil,
		},
		"defaultLocale": "zh-CN",
		"cronSecret":    "",
		"github": map[string]any{
			"token": "",
			"proxy": "",
		},
		"notifications": telegram.DefaultNotificationsMap(),
		"telegramPushConfig": map[string]any{
			"enabled":        false,
			"useSharedBot":   true,
			"botToken":       "",
			"webhookSecret":  "",
			"pollingMode":    false,
			"allowedUserIds": []any{},
			"allowAllUsers":  false,
		},
		"transformMode":  "smart",
		"smartPreset":    "balanced",
		"enableRelay":    false,
		"templateConfig": "",
		"customVisualRules": map[string]any{
			"customRules":       []any{},
			"groupByCountry":    true,
			"includeAutoSelect": true,
		},
		"advancedBaseConfig": map[string]any{
			"enableClashApi":        false,
			"externalController":    "0.0.0.0:9090",
			"externalUiDownloadUrl": "",
			"baseConfig": map[string]any{
				"singbox": "",
				"clash":   "",
				"surge":   "",
			},
		},
		"enableUdp":       true,
		"skipCertVerify":  false,
		"enableFlagEmoji": true,
		"enableAccessLog":        false,
		"accessLogRetentionDays": repo.DefaultAccessLogRetentionDays,
		"recordBlockedSubAccess": true,
		"notifyThresholdDays":        3,
		"notifyThresholdPercent":     90,
		"enableTrafficNode":          false,
		"enablePublicPage":           true,
		"allowBrowserSubAccess":      true,
		"blockCrawlerSubAccess":      true,
		"subClientWhitelistOnly":     false,
		"blockCnCloudSubAccess":      false,
		"subPortalMode":              "portal",
		"subPortalRedirectUrl":       "",
		"subPortalTitle":             "",
		"subPortalNotice":            "",
		"defaultMultiSocksEnabled":   false,
		"defaultMultiSocksLite":      false,
		"defaultMultiSocksStartPort": 42001,
		"defaultMultiSocksListen":    "127.0.0.1",
		"portalCustomPage": map[string]any{
			"enabled":          false,
			"type":             "html",
			"content":          "",
			"css":              "",
			"useDefaultLayout": true,
			"hideBranding":     false,
			"hideHeader":       false,
			"hideFooter":       false,
		},
		"mergeExpireStrategy": "max",
		"disguise": map[string]any{
			"pageType":    "default",
			"redirectUrl": "",
		},
		"autoUpdateInterval":    360,
		"profileUpdateInterval": 24,
		"subFetchMinInterval":   15,
		"subFetchLimitMode":     "cache",
		"defaultPrefixSettings": map[string]any{
			"enableManualNodes":   true,
			"enableSubscriptions": true,
			"manualNodePrefix":    "手动节点",
			"prependTagName":      false,
		},
		"defaultOperators":     []any{},
		"manualNodeTagOrder":   []any{},
		"subscriptionTagOrder": []any{},
		"profileTagOrder":      []any{},
		"dismissedHealthItems": []any{},
		"customDnsOverride":    "",
		"dnsMode":              "clean",
		"regionOverrides":      []any{},
		"guestbook": map[string]any{
			"enabled":        false,
			"allowAnonymous": true,
		},
		"webdavBackup": map[string]any{
			"enabled":             false,
			"endpoint":            "",
			"username":            "",
			"password":            "",
			"remotePath":          "/MiHub",
			"filenameTemplate":    "mihub-backup-{datetime}.json",
			"backupScope":         "dataOnly",
			"includeAgentState":   false,
			"includeSqliteBackup": false,
			"autoBackup":          false,
			"interval":            "daily",
			"retentionCount":      7,
			"lastCheckedAt":       nil,
			"lastBackupAt":        nil,
			"lastBackupStatus":    nil,
			"lastBackupMessage":   "",
			"lastBackupFile":      "",
		},
		"r2Backup": map[string]any{
			"enabled":             false,
			"accountId":           "",
			"endpoint":            "",
			"region":              "auto",
			"bucket":              "",
			"accessKeyId":         "",
			"secretAccessKey":     "",
			"prefix":              "MiHub",
			"filenameTemplate":    "mihub-backup-{datetime}.json",
			"backupScope":         "dataOnly",
			"includeAgentState":   false,
			"includeSqliteBackup": false,
			"autoBackup":          false,
			"interval":            "daily",
			"retentionCount":      7,
			"lastCheckedAt":       nil,
			"lastBackupAt":        nil,
			"lastBackupStatus":    nil,
			"lastBackupMessage":   "",
			"lastBackupFile":      "",
		},
		"externalApi": map[string]any{
			"enabled": false,
			"tokens":  []any{},
		},
		"shortLink": map[string]any{
			"enabled":  false,
			"provider": "sink",
			"apiUrl":   "",
			"apiToken": "",
		},
		"turnstile": map[string]any{
			"enabled":            false,
			"siteKey":            "",
			"secretKey":          "",
			"enableForGuestbook": true,
			"enableForLogin":     false,
		},
		"announcement": map[string]any{
			"enabled":     false,
			"title":       "",
			"content":     "",
			"type":        "info",
			"dismissible": true,
			"updatedAt":   nil,
		},
		"customPage": map[string]any{
			"enabled":          false,
			"type":             "html",
			"content":          "",
			"css":              "",
			"useDefaultLayout": true,
			"hideBranding":     false,
			"hideHeader":       false,
			"hideFooter":       false,
		},
		"nodeProbeConfig": map[string]any{
			"preset":           "standard",
			"engine":           "auto",
			"testUrl":          "https://www.gstatic.com/generate_204",
			"downloadUrl":      "https://speed.cloudflare.com/__down?bytes=25000000",
			"speedConcurrency": 2,
			"speedTimeoutSec":  10,
		},
	}
}

func (rt *Router) redactSettings(ctx context.Context, settings map[string]any, scope string) map[string]any {
	cleaned := DefaultSettings()
	for k, v := range settings {
		cleaned[k] = v
	}
	resolvedPanel := auth.ResolvePanelBasePath(settings)
	if auth.IsCustomPanelBasePath(resolvedPanel) {
		cleaned["panelBasePath"] = resolvedPanel
	} else {
		cleaned["panelBasePath"] = ""
	}

	defShortLink := DefaultSettings()["shortLink"].(map[string]any)
	rawSL, _ := cleaned["shortLink"].(map[string]any)
	slOut := cloneMap(defShortLink)
	for k, v := range rawSL {
		slOut[k] = v
	}
	hasSLToken := strings.TrimSpace(strVal(slOut, "apiToken")) != ""
	slOut["apiToken"] = ""
	slOut["hasToken"] = hasSLToken

	if scope == "data" {
		for _, omit := range dataScopeOmittedKeys {
			delete(cleaned, omit)
		}
		cleaned["shortLink"] = slOut
		return cleaned
	}

	cleaned["shortLink"] = slOut
	resolvedNotif := telegram.ResolveNotificationSettings(settings)
	cleaned["notifications"] = resolvedNotif.ToMap(true)
	hasCronSecret := strings.TrimSpace(strVal(cleaned, "cronSecret")) != ""
	cleaned["cronSecret"] = ""
	cleaned["hasCronSecret"] = hasCronSecret
	cleaned["hasEnvCronSecret"] = strings.TrimSpace(rt.cronSecret) != ""

	defGH := DefaultSettings()["github"].(map[string]any)
	rawGH, _ := cleaned["github"].(map[string]any)
	ghOut := cloneMap(defGH)
	for k, v := range rawGH {
		ghOut[k] = v
	}
	hasGHToken := strings.TrimSpace(strVal(ghOut, "token")) != ""
	ghOut["token"] = ""
	ghOut["proxy"] = strings.TrimSpace(strVal(ghOut, "proxy"))
	ghOut["hasToken"] = hasGHToken
	ghOut["hasEnvToken"] = rt.resolveEnvGitHubToken() != ""
	delete(ghOut, "clearToken")
	cleaned["github"] = ghOut

	if rawExtAPI, ok := cleaned["externalApi"].(map[string]any); ok && rawExtAPI != nil {
		extOut := cloneMap(rawExtAPI)
		if rawTokens, ok := extOut["tokens"].([]any); ok {
			redactedTokens := make([]any, 0, len(rawTokens))
			for _, item := range rawTokens {
				tm, ok := item.(map[string]any)
				if !ok || tm == nil {
					continue
				}
				rawTok := strings.TrimSpace(strVal(tm, "token"))
				rawHash := strings.TrimSpace(strVal(tm, "tokenHash"))
				if rawTok == "" && rawHash == "" {
					continue
				}
				preview := strings.TrimSpace(strVal(tm, "tokenPreview"))
				if preview == "" && rawTok != "" {
					preview = maskSecretPreview(rawTok)
				}
				tCopy := cloneMap(tm)
				tCopy["name"] = strings.TrimSpace(strVal(tCopy, "name"))
				tCopy["hasToken"] = true
				if preview != "" {
					tCopy["tokenPreview"] = preview
				}
				tCopy["token"] = ""
				delete(tCopy, "tokenHash")
				redactedTokens = append(redactedTokens, tCopy)
			}
			extOut["tokens"] = redactedTokens
		}
		cleaned["externalApi"] = extOut
	}

	var turnstileEnv auth.TurnstileEnv
	if rt.auth != nil {
		turnstileEnv = rt.auth.TurnstileEnv()
	}
	hasEnvTurnstileKeys := strings.TrimSpace(turnstileEnv.SiteKey) != "" && strings.TrimSpace(turnstileEnv.SecretKey) != ""
	defTurnstile := DefaultSettings()["turnstile"].(map[string]any)
	rawTS, _ := cleaned["turnstile"].(map[string]any)
	tsOut := cloneMap(defTurnstile)
	for k, v := range rawTS {
		tsOut[k] = v
	}
	hasTSSecret := strings.TrimSpace(strVal(tsOut, "secretKey")) != ""
	tsOut["secretKey"] = ""
	tsOut["hasSecretKey"] = hasTSSecret
	tsOut["hasEnvKeys"] = hasEnvTurnstileKeys
	tsOut["loginDisabledByEnv"] = turnstileEnv.DisableLoginTurnstile
	cleaned["turnstile"] = tsOut

	if rawWD, ok := cleaned["webdavBackup"].(map[string]any); ok && rawWD != nil {
		wdOut := cloneMap(DefaultSettings()["webdavBackup"].(map[string]any))
		for k, v := range rawWD {
			wdOut[k] = v
		}
		hasWDPass := strings.TrimSpace(strVal(wdOut, "password")) != ""
		wdOut["password"] = ""
		wdOut["hasPassword"] = hasWDPass
		cleaned["webdavBackup"] = wdOut
	}

	if rawR2, ok := cleaned["r2Backup"].(map[string]any); ok && rawR2 != nil {
		r2Out := cloneMap(DefaultSettings()["r2Backup"].(map[string]any))
		for k, v := range rawR2 {
			r2Out[k] = v
		}
		hasR2Secret := strings.TrimSpace(strVal(r2Out, "secretAccessKey")) != ""
		r2Out["secretAccessKey"] = ""
		r2Out["hasSecretAccessKey"] = hasR2Secret
		cleaned["r2Backup"] = r2Out
	}

	defTG, _ := DefaultSettings()["telegramPushConfig"].(map[string]any)
	rawTG, _ := settings["telegramPushConfig"].(map[string]any)
	tgOut := cloneMap(defTG)
	for k, v := range rawTG {
		tgOut[k] = v
	}
	rawTGBot := strings.TrimSpace(strVal(tgOut, "botToken"))
	rawTGSecret := strings.TrimSpace(strVal(tgOut, "webhookSecret"))
	if rawTG == nil || rawTG["useSharedBot"] == nil {
		tgOut["useSharedBot"] = true
	} else {
		tgOut["useSharedBot"] = toBoolFlag(rawTG["useSharedBot"])
	}
	tgOut["enabled"] = toBoolFlag(tgOut["enabled"])
	tgOut["pollingMode"] = toBoolFlag(tgOut["pollingMode"])
	tgOut["botToken"] = ""
	tgOut["webhookSecret"] = ""
	tgOut["hasBotToken"] = rawTGBot != ""
	tgOut["hasWebhookSecret"] = rawTGSecret != ""
	delete(tgOut, "clearBotToken")
	delete(tgOut, "clearWebhookSecret")
	cleaned["telegramPushConfig"] = tgOut

	if rt.auth != nil {
		cfg := auth.ExtractTwoFactorConfig(settings)
		cleaned["twoFactor"] = map[string]any{
			"enabled":                cfg.Enabled,
			"enabledAt":              cfg.EnabledAt,
			"recoveryCodesRemaining": len(cfg.RecoveryCodeHashes),
			"disabledByEnv":          rt.auth.IsTwoFactorDisabledByEnv(),
		}
	}
	return cleaned
}

func maskSecretPreview(secret string) string {
	return httpx.MaskSecret(secret, 4, 4, "****")
}

func (rt *Router) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		settingsMain, settingsVer, _, err := rt.settings.GetMapWithVersion(r.Context(), repo.SettingsKeyMain)
		if err != nil {
			fallback := rt.redactSettings(r.Context(), map[string]any{}, "settings")
			fallback["configVersion"] = int64(1)
			writeJSON(w, http.StatusOK, fallback)
			return
		}
		if rt.cache != nil {
			var lastChecked string
			if found, err := rt.cache.GetJSON(r.Context(), repo.CacheKeyWebdavLastChecked, &lastChecked); err == nil && found && lastChecked != "" {
				wd, _ := settingsMain["webdavBackup"].(map[string]any)
				if wd == nil {
					wd = cloneMap(DefaultSettings()["webdavBackup"].(map[string]any))
				} else {
					wd = cloneMap(wd)
				}
				if prev, _ := wd["lastCheckedAt"].(string); lastChecked > prev {
					wd["lastCheckedAt"] = lastChecked
				}
				settingsMain["webdavBackup"] = wd
			}
			var r2LastChecked string
			if found, err := rt.cache.GetJSON(r.Context(), repo.CacheKeyR2LastChecked, &r2LastChecked); err == nil && found && r2LastChecked != "" {
				r2Cfg, _ := settingsMain["r2Backup"].(map[string]any)
				if r2Cfg == nil {
					r2Cfg = cloneMap(DefaultSettings()["r2Backup"].(map[string]any))
				} else {
					r2Cfg = cloneMap(r2Cfg)
				}
				if prev, _ := r2Cfg["lastCheckedAt"].(string); r2LastChecked > prev {
					r2Cfg["lastCheckedAt"] = r2LastChecked
				}
				settingsMain["r2Backup"] = r2Cfg
			}
		}
		out := rt.redactSettings(r.Context(), settingsMain, "settings")
		out["configVersion"] = settingsVer
		writeJSON(w, http.StatusOK, out)

	case http.MethodPost, http.MethodPatch:
		rt.handleSettingsSave(w, r)

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}

func (rt *Router) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	if err := validateSettingsRouteInputs(body); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	hasExpectedVer, expectedVer, forceSave, validExpectedVer := parseExpectedConfigVersion(body)
	if !validExpectedVer {
		writeFailMessage(w, http.StatusBadRequest, "无效的 configVersion 参数")
		return
	}

	oldSettings, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "settings.save.read", err, "读取系统设置失败")
		return
	}

	incoming := cloneMap(body)
	for _, roKey := range []string{"hasCronSecret", "hasEnvCronSecret", "twoFactor", "configVersion", "force"} {
		delete(incoming, roKey)
	}

	if err := normalizeBasicSettingsFields(incoming); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	if v, exists := incoming["nodeProbeConfig"]; exists {
		nextNPC, err := normalizeNodeProbeSettings(v, oldSettings)
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
		incoming["nodeProbeConfig"] = nextNPC
	}
	preferencesOnly := r.Header.Get("X-MiHub-Save-Scope") == "preferences"
	oldNotif := telegram.ResolveNotificationSettings(oldSettings)
	shouldSyncAgentNotify := false

	if rawNotif, hasIncomingNotif := incoming["notifications"].(map[string]any); hasIncomingNotif && rawNotif != nil {
		incoming["notifications"] = normalizeNotificationSettings(rawNotif, oldNotif)
		shouldSyncAgentNotify = true
	}
	var envTurnstile auth.TurnstileEnv
	if rt.auth != nil {
		envTurnstile = rt.auth.TurnstileEnv()
	}
	if err := normalizeIntegrationSettings(incoming, oldSettings, envTurnstile); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	finalSettings := cloneMap(oldSettings)
	for k, v := range incoming {
		finalSettings[k] = v
	}

	effectivePanel := auth.ResolvePanelBasePath(finalSettings)
	effectiveSub := normalizeSubPathSegment(finalSettings["profileToken"], "sub")
	if strings.EqualFold(repo.GetPathRootSegment(effectivePanel), repo.GetPathRootSegment(effectiveSub)) {
		writeFailMessage(w, http.StatusBadRequest, "后台路径与订阅路径前缀不能相同")
		return
	}

	var nextSettingsVer int64
	if hasExpectedVer && !forceSave {
		updated, curVer, casErr := rt.settings.CompareAndSwapJSON(r.Context(), repo.SettingsKeyMain, expectedVer, finalSettings)
		if casErr != nil {
			rt.writeInternalFailMessage(w, r, "settings.save.cas", casErr, "保存系统设置失败")
			return
		}
		if !updated {
			latestMap, latestVer, _, _ := rt.settings.GetMapWithVersion(r.Context(), repo.SettingsKeyMain)
			latestRedacted := rt.redactSettings(r.Context(), latestMap, "settings")
			latestRedacted["configVersion"] = latestVer
			writeJSON(w, http.StatusConflict, map[string]any{
				"success":       false,
				"code":          "VERSION_CONFLICT",
				"error":         "系统设置已被其他会话修改，请刷新后重试",
				"configVersion": curVer,
				"data":          latestRedacted,
			})
			return
		}
		nextSettingsVer = curVer
	} else {
		if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, finalSettings); err != nil {
			rt.writeInternalFailMessage(w, r, "settings.save.write", err, "保存系统设置失败")
			return
		}
		_, nextSettingsVer, _, _ = rt.settings.GetMapWithVersion(r.Context(), repo.SettingsKeyMain)
	}

	var shortLinkSync *shortLinkSyncSummary
	if !preferencesOnly {
		if shouldSyncAgentNotify && rt.master != nil {
			syncedNotif := telegram.ResolveNotificationSettings(finalSettings)
			if err := rt.master.SyncNotifyConfig(syncedNotif.ToAgentNotifyConfig()); err != nil {
				rt.writeInternalFailMessage(w, r, "settings.save.sync_agent_notify", err, "同步 Agent 告警配置失败")
				return
			}
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		shortLinkSync = rt.syncSinkOnSettingsUpdated(r.Context(), oldSettings, finalSettings)
	}
	rt.bus.Publish(r.Context(), events.TopicSettingsUpdated, events.SettingsUpdatedEvent{
		OldSettings:     oldSettings,
		NewSettings:     finalSettings,
		PreferencesOnly: preferencesOnly,
	})

	changedKeys := make([]string, 0, len(incoming))
	for k := range incoming {
		changedKeys = append(changedKeys, k)
	}
	slices.Sort(changedKeys)
	rt.recordAudit(r, "settings", "settings.update", "main", "success", map[string]any{
		"keys":            changedKeys,
		"preferencesOnly": preferencesOnly,
	})

	redactedOut := rt.redactSettings(r.Context(), finalSettings, "settings")
	redactedOut["configVersion"] = nextSettingsVer
	resp := map[string]any{
		"success":       true,
		"message":       "设置已保存",
		"configVersion": nextSettingsVer,
		"data":          redactedOut,
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleSettingsReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	oldSettings, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "settings.reset.read", err, "读取系统设置失败")
		return
	}
	twoFactor := auth.ExtractTwoFactorConfig(oldSettings)

	resetMain := DefaultSettings()
	if twoFactor.Enabled || twoFactor.Secret != "" || twoFactor.PendingSecret != "" || len(twoFactor.RecoveryCodeHashes) > 0 {
		if rawTF, ok := oldSettings["twoFactor"].(map[string]any); ok && rawTF != nil {
			resetMain["twoFactor"] = cloneMap(rawTF)
		} else {
			resetMain["twoFactor"] = twoFactor
		}
	}
	if err := rt.settings.ResetAllWithMain(r.Context(), resetMain); err != nil {
		rt.writeInternalFailMessage(w, r, "settings.reset.clear", err, "重置系统设置失败")
		return
	}

	if rt.master != nil {
		_ = rt.master.SyncNotifyConfig(telegram.DefaultNotificationSettings().ToAgentNotifyConfig())
	}

	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	rt.recordAudit(r, "settings", "settings.reset", "main", "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "设置已恢复出厂状态",
		"data":    rt.redactSettings(r.Context(), resetMain, "settings"),
	})
}

func (rt *Router) handleSettingsRotateToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	res, status := rt.RotateSubscriptionToken(r.Context(), requestOrigin(r), true, "admin-ui")
	writeJSON(w, status, res)
}

// RotateSubscriptionToken generates a fresh random myToken, updates settings, and collects stats.
func (rt *Router) RotateSubscriptionToken(ctx context.Context, baseOrigin string, force bool, source string) (map[string]any, int) {
	var (
		settingsMain  map[string]any
		newToken      string
		rotatedAt     string
		disabled      bool
		configVersion int64
	)
	configVersion, err := rt.settings.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		oldToken := trimmedStr(cur, "myToken")
		if !force {
			autoCfg, _ := cur["tokenAutoRotate"].(map[string]any)
			if autoCfg == nil || !toBoolFlag(autoCfg["enabled"]) {
				disabled = true
				return false, nil
			}
		}

		candidate := randomUUID()
		for strings.EqualFold(candidate, oldToken) {
			candidate = randomUUID()
		}
		now := nowISO()
		cur["myToken"] = candidate

		autoCfg, _ := cur["tokenAutoRotate"].(map[string]any)
		if autoCfg == nil {
			autoCfg = map[string]any{"enabled": false, "intervalDays": 2}
		} else {
			autoCfg = cloneMap(autoCfg)
		}
		autoCfg["lastRotatedAt"] = now
		cur["tokenAutoRotate"] = autoCfg

		newToken = candidate
		rotatedAt = now
		settingsMain = cloneMap(cur)
		return true, nil
	})
	if err != nil {
		rt.logInternalErrorCtx(ctx, "settings.rotate_token", err)
		return map[string]any{
			"success": false,
			"data":    map[string]any{"rotated": false, "skipped": true, "reason": "save_failed"},
		}, http.StatusInternalServerError
	}
	if disabled {
		return map[string]any{
			"success": true,
			"data":    map[string]any{"rotated": false, "skipped": true, "reason": "disabled"},
		}, http.StatusOK
	}

	base := strings.TrimRight(baseOrigin, "/")
	if base == "" {
		base = strings.TrimRight(trimmedStr(settingsMain, "publicUrl"), "/")
	}
	if base == "" {
		base = strings.TrimRight(rt.publicURL, "/")
	}
	if base != "" && !strings.Contains(base, "://") {
		base = "https://" + base
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	subURL := "/" + subPath + "/" + newToken
	if base != "" {
		subURL = base + "/" + subPath + "/" + newToken
	}

	var remoteSubs, remoteNodes, manualNodes int
	if all, err := rt.data.ListResources(ctx); err == nil {
		for _, item := range all {
			enabled := true
			if b, ok := item["enabled"].(bool); ok {
				enabled = b
			}
			if !enabled {
				continue
			}
			if repo.IsManualNodeRecord(item) {
				manualNodes++
			} else if repo.IsRemoteSubscriptionRecord(item) {
				remoteSubs++
				if nc, ok := repo.ToInt64(item["nodeCount"]); ok && nc > 0 {
					remoteNodes += int(nc)
				}
			}
		}
	}

	clashURL := subURL + "?target=clash"
	singboxURL := subURL + "?target=singbox"
	htmlMsg := fmt.Sprintf(
		"<b>🔑 MiHub 订阅 Token 已轮换</b>\n来源: <code>%s</code>\n新 Token: <code>%s</code>\n通用订阅: <code>%s</code>\nClash: <code>%s</code>\nSing-box: <code>%s</code>\n资源统计: 远程订阅 %d (%d 节点) / 手动节点 %d",
		html.EscapeString(source), html.EscapeString(newToken), html.EscapeString(subURL),
		html.EscapeString(clashURL), html.EscapeString(singboxURL),
		remoteSubs, remoteNodes, manualNodes,
	)
	plainMsg := fmt.Sprintf(
		"来源: %s\n新 Token: %s\n新订阅地址: %s\nClash: %s\nSing-box: %s\n资源统计: 远程订阅 %d (%d 节点) / 手动节点 %d",
		source, newToken, subURL, clashURL, singboxURL, remoteSubs, remoteNodes, manualNodes,
	)
	// Deliver notifications asynchronously so slow/unreachable channels (e.g. Telegram without
	// network access) never block the rotation response. The token is already persisted.
	notifyQueued := rt.notifier != nil && rt.notifier.WillDispatchPanelNotification(settingsMain, "token_rotate")
	if notifyQueued {
		rt.bus.PublishAsync(events.TopicPanelNotify, events.PanelNotificationEvent{
			SettingsMain: cloneMap(settingsMain),
			EventType:    "token_rotate",
			Title:        "MiHub 订阅 Token 已轮换",
			HTMLBody:     htmlMsg,
			PlainBody:    plainMsg,
			OnUndelivered: func(dctx context.Context) {
				rt.logInternalErrorCtx(dctx, "settings.rotate_token.notify", errors.New("token rotation notification was not delivered to any channel"))
			},
		})
	}
	rt.recordAuditCtx(ctx, source, "", "settings", "token.rotate", "myToken", "success", map[string]any{"source": source})

	return map[string]any{
		"success": true,
		"data": map[string]any{
			"rotated":       true,
			"myToken":       newToken,
			"subUrl":        subURL,
			"baseUrl":       base,
			"rotatedAt":     rotatedAt,
			"notifyQueued":  notifyQueued,
			"source":        source,
			"configVersion": configVersion,
			"stats": map[string]any{
				"remoteSubscriptions": remoteSubs,
				"remoteNodes":         remoteNodes,
				"manualNodes":         manualNodes,
				"totalNodes":          remoteNodes + manualNodes,
			},
		},
	}, http.StatusOK
}

func (rt *Router) resolveSavedGitHubConfig(ctx context.Context) (token, proxy string) {
	if rt == nil || rt.settings == nil {
		return "", ""
	}
	settingsMap, _, err := rt.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil || settingsMap == nil {
		return "", ""
	}
	rawGH, _ := settingsMap["github"].(map[string]any)
	if rawGH == nil {
		return "", ""
	}
	return strings.TrimSpace(strVal(rawGH, "token")), strings.TrimSpace(strVal(rawGH, "proxy"))
}

func (rt *Router) resolveEnvGitHubToken() string {
	if rt != nil && strings.TrimSpace(rt.githubToken) != "" {
		return strings.TrimSpace(rt.githubToken)
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

func (rt *Router) resolveGitHubToken(ctx context.Context) string {
	if tok, _ := rt.resolveSavedGitHubConfig(ctx); tok != "" {
		return tok
	}
	return rt.resolveEnvGitHubToken()
}

func (rt *Router) notifySettingsUpdatedAsync(finalSettings map[string]any) {
	rt.bus.PublishAsync(events.TopicPanelNotify, events.PanelNotificationEvent{
		SettingsMain: cloneMap(finalSettings),
		EventType:    "settings_update",
		Title:        "MiHub 设置更新",
		HTMLBody:     "<b>⚙️ MiHub 设置更新</b>\n系统设置已保存并生效。",
		PlainBody:    "系统设置已保存并生效。",
	})
}
