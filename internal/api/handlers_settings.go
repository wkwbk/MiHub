package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	webdavLastCheckedCacheKey = "mihub_webdav_backup_last_checked"
	r2LastCheckedCacheKey     = "mihub_r2_backup_last_checked"
)

// DefaultSettings returns a fresh copy of the full MiHub default settings.
func DefaultSettings() map[string]any {
	return map[string]any{
		"fileName":     "MiHub",
		"myToken":      "",
		"profileToken": "sub",
		"publicUrl":    "",
		"tokenAutoRotate": map[string]any{
			"enabled":       false,
			"intervalDays":  2,
			"lastRotatedAt": nil,
		},
		"defaultLocale": "zh-CN",
		"cronSecret":    "",
		"notifications": defaultNotificationsMap(),
		"telegramPushConfig": map[string]any{
			"enabled":        false,
			"useSharedBot":   true,
			"botToken":       "",
			"webhookSecret":  "",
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
			"enabled": false,
			"baseConfig": map[string]any{
				"clash":   map[string]any{},
				"singbox": map[string]any{},
				"surge":   map[string]any{},
			},
		},
		"enableUdp":       true,
		"skipCertVerify":  false,
		"enableFlagEmoji": true,
		"externalBackend": map[string]any{
			"url":         "subapi.cmliussss.net",
			"templateUrl": "",
			"sort":        false,
			"tfo":         false,
			"list":        false,
		},
		"enableAccessLog":          false,
		"accessLogPersistenceMode": "light",
		"enableTrafficNode":        false,
		"enablePublicPage":         true,
		"allowBrowserSubAccess":    true,
		"blockCrawlerSubAccess":    true,
		"subPortalMode":            "portal",
		"subPortalRedirectUrl":     "",
		"subPortalTitle":           "",
		"subPortalNotice":          "",
		"defaultMultiSocksEnabled": false,
		"defaultMultiSocksLite":    false,
		"defaultMultiSocksStartPort": 42001,
		"defaultMultiSocksListen":  "127.0.0.1",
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
		"storageType":           "sqlite",
		"autoUpdateInterval":    0,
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
		"nodeTransformPresets": []any{},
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
			"enabled":                  false,
			"type":                     "html",
			"content":                  "",
			"css":                      "",
			"useDefaultLayout":         true,
			"allowExternalStylesheets": false,
			"allowScripts":             false,
			"hideBranding":             false,
			"hideHeader":               false,
			"hideFooter":               false,
		},
	}
}

func (rt *Router) redactSettings(ctx context.Context, settings map[string]any, scope string) map[string]any {
	cleaned := DefaultSettings()
	for k, v := range settings {
		cleaned[k] = v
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
	resolvedNotif := resolveNotificationSettings(settings)
	cleaned["notifications"] = resolvedNotif.toMap(true)
	hasCronSecret := strings.TrimSpace(strVal(cleaned, "cronSecret")) != ""
	cleaned["cronSecret"] = ""
	cleaned["hasCronSecret"] = hasCronSecret
	cleaned["hasEnvCronSecret"] = strings.TrimSpace(rt.cronSecret) != ""

	if rawExtAPI, ok := cleaned["externalApi"].(map[string]any); ok && rawExtAPI != nil {
		extOut := cloneMap(rawExtAPI)
		if rawTokens, ok := extOut["tokens"].([]any); ok {
			redactedTokens := make([]any, 0, len(rawTokens))
			for _, item := range rawTokens {
				tm, ok := item.(map[string]any)
				if !ok || tm == nil {
					continue
				}
				tCopy := cloneMap(tm)
				rawTok := strings.TrimSpace(strVal(tCopy, "token"))
				if rawTok != "" {
					tCopy["hasToken"] = true
					tCopy["tokenPreview"] = maskSecretPreview(rawTok)
				}
				tCopy["token"] = ""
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
	if len(secret) >= 10 {
		return secret[:4] + "****" + secret[len(secret)-4:]
	}
	if len(secret) > 0 {
		return "****"
	}
	return ""
}

func (rt *Router) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		if err != nil {
			fallback := rt.redactSettings(r.Context(), map[string]any{}, "settings")
			fallback["storageUnavailable"] = true
			writeJSON(w, http.StatusOK, fallback)
			return
		}
		if rt.cache != nil {
			var lastChecked string
			if found, err := rt.cache.GetJSON(r.Context(), webdavLastCheckedCacheKey, &lastChecked); err == nil && found && lastChecked != "" {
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
			if found, err := rt.cache.GetJSON(r.Context(), r2LastCheckedCacheKey, &r2LastChecked); err == nil && found && r2LastChecked != "" {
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
		writeJSON(w, http.StatusOK, rt.redactSettings(r.Context(), settingsMain, "settings"))

	case http.MethodPost, http.MethodPatch:
		rt.handleSettingsSave(w, r)

	default:
		writeJSON(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func toBoolFlag(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok {
		return strings.EqualFold(strings.TrimSpace(s), "true")
	}
	return false
}

func (rt *Router) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	if clp, exists := body["customLoginPath"]; exists {
		s, _ := clp.(string)
		if repo.IsReservedPathRoot(s) {
			root := repo.GetPathRootSegment(s)
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("/%s 是系统保留路径，不可用作自定义登录路径", root))
			return
		}
	}
	if mt, exists := body["myToken"]; exists {
		s, _ := mt.(string)
		if strings.ContainsAny(s, " \t\r\n/?#") {
			writeFailMessage(w, http.StatusBadRequest, "订阅 Token 不能包含斜杠、问号、井号或空白字符")
			return
		}
	}
	if pt, exists := body["profileToken"]; exists {
		s, _ := pt.(string)
		if strings.ContainsAny(s, " \t\r\n/?#") {
			writeFailMessage(w, http.StatusBadRequest, "订阅 URL 路径不能包含斜杠、问号、井号或空白字符")
			return
		}
		if repo.IsReservedSubPath(s) {
			root := repo.GetPathRootSegment(s)
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("/%s 是系统保留路径，不可用作订阅 URL 路径", root))
			return
		}
	}

	oldSettings, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		rt.writeInternalFailMessage(w, "settings.save.read", err, "读取系统设置失败")
		return
	}

	incoming := cloneMap(body)
	for _, roKey := range []string{"hasCronSecret", "hasEnvCronSecret", "twoFactor"} {
		delete(incoming, roKey)
	}

	if v, exists := incoming["subPortalMode"]; exists {
		s := strVal(incoming, "subPortalMode")
		if s != "portal" && s != "redirect" && s != "raw" {
			writeFailMessage(w, http.StatusBadRequest, "浏览器门户默认行为配置无效")
			return
		}
		_ = v
	}
	if v, exists := incoming["subPortalRedirectUrl"]; exists {
		s := strings.TrimSpace(fmt.Sprint(v))
		if v == nil {
			s = ""
		}
		if s != "" && !repo.IsValidHTTPURL(s) {
			writeFailMessage(w, http.StatusBadRequest, "门户跳转链接必须是有效的 http:// 或 https:// 地址")
			return
		}
		incoming["subPortalRedirectUrl"] = s
	}
	if _, exists := incoming["subPortalTitle"]; exists {
		incoming["subPortalTitle"] = strings.TrimSpace(strVal(incoming, "subPortalTitle"))
	}
	if _, exists := incoming["subPortalNotice"]; exists {
		incoming["subPortalNotice"] = strings.TrimSpace(strVal(incoming, "subPortalNotice"))
	}
	for _, bk := range []string{"defaultMultiSocksEnabled", "defaultMultiSocksLite", "enableUdp", "skipCertVerify", "enableRelay", "enableFlagEmoji"} {
		if v, exists := incoming[bk]; exists {
			incoming[bk] = toBoolFlag(v)
		}
	}
	if v, exists := incoming["dnsMode"]; exists {
		if v != "clean" && v != "polluted" {
			writeFailMessage(w, http.StatusBadRequest, "DNS 模式仅支持 clean 或 polluted")
			return
		}
	}
	if v, exists := incoming["transformMode"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if s != "smart" && s != "template" && s != "external" {
			writeFailMessage(w, http.StatusBadRequest, "转换模式仅支持 smart、template 或 external")
			return
		}
		incoming["transformMode"] = s
	}
	if v, exists := incoming["smartPreset"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if s != "minimal" && s != "balanced" && s != "full" {
			writeFailMessage(w, http.StatusBadRequest, "智能分流预设仅支持 minimal、balanced 或 full")
			return
		}
		incoming["smartPreset"] = s
	}
	if _, exists := incoming["templateConfig"]; exists {
		incoming["templateConfig"] = strings.TrimSpace(strVal(incoming, "templateConfig"))
	}
	if v, exists := incoming["defaultMultiSocksStartPort"]; exists {
		n, ok := repo.ToInt64(v)
		if !ok || n < 1024 || n > 60000 {
			writeFailMessage(w, http.StatusBadRequest, "默认多端口起始端口必须为 1024 到 60000 之间的整数")
			return
		}
		incoming["defaultMultiSocksStartPort"] = n
	}
	if v, exists := incoming["defaultMultiSocksListen"]; exists {
		if v != "127.0.0.1" && v != "0.0.0.0" {
			writeFailMessage(w, http.StatusBadRequest, "默认监听地址仅支持 127.0.0.1 或 0.0.0.0")
			return
		}
	}
	if v, exists := incoming["externalBackend"]; exists {
		rawExt, _ := v.(map[string]any)
		urlStr := strings.TrimSpace(strVal(rawExt, "url"))
		if urlStr == "" {
			urlStr = "subapi.cmliussss.net"
		}
		incoming["externalBackend"] = map[string]any{
			"url":         urlStr,
			"templateUrl": strings.TrimSpace(strVal(rawExt, "templateUrl")),
			"sort":        toBoolFlag(rawExt["sort"]),
			"tfo":         toBoolFlag(rawExt["tfo"]),
			"list":        toBoolFlag(rawExt["list"]),
		}
	}
	if v, exists := incoming["portalCustomPage"]; exists {
		rawPP, _ := v.(map[string]any)
		useDefault := true
		if rawPP != nil && rawPP["useDefaultLayout"] != nil {
			useDefault = toBoolFlag(rawPP["useDefaultLayout"])
		}
		incoming["portalCustomPage"] = map[string]any{
			"enabled":          rawPP != nil && toBoolFlag(rawPP["enabled"]),
			"type":             "html",
			"content":          strVal(rawPP, "content"),
			"css":              strVal(rawPP, "css"),
			"useDefaultLayout": useDefault,
			"hideBranding":     rawPP != nil && toBoolFlag(rawPP["hideBranding"]),
			"hideHeader":       rawPP != nil && toBoolFlag(rawPP["hideHeader"]),
			"hideFooter":       rawPP != nil && toBoolFlag(rawPP["hideFooter"]),
		}
	}
	preferencesOnly := r.Header.Get("X-MiHub-Save-Scope") == "preferences"
	oldNotif := resolveNotificationSettings(oldSettings)
	shouldSyncAgentNotify := false

	if rawNotif, hasIncomingNotif := incoming["notifications"].(map[string]any); hasIncomingNotif && rawNotif != nil {
		nextNotif := oldNotif
		if rawTG, ok := rawNotif["telegram"].(map[string]any); ok && rawTG != nil {
			nextNotif.Telegram.Enabled = parseBoolOrDefault(rawTG, "enabled", nextNotif.Telegram.Enabled)
			if rawTG["chatId"] != nil {
				nextNotif.Telegram.ChatID = anyIDToString(rawTG["chatId"])
			}
			if toBoolFlag(rawTG["clearBotToken"]) {
				nextNotif.Telegram.BotToken = ""
			} else if tok := trimmedStr(rawTG, "botToken"); tok != "" {
				nextNotif.Telegram.BotToken = tok
			} else {
				nextNotif.Telegram.BotToken = oldNotif.Telegram.BotToken
			}
		}
		if rawWH, ok := rawNotif["webhook"].(map[string]any); ok && rawWH != nil {
			nextNotif.Webhook.Enabled = parseBoolOrDefault(rawWH, "enabled", nextNotif.Webhook.Enabled)
			if rawWH["url"] != nil {
				nextNotif.Webhook.URL = trimmedStr(rawWH, "url")
			}
			if toBoolFlag(rawWH["clearSecret"]) {
				nextNotif.Webhook.Secret = ""
			} else if sec := trimmedStr(rawWH, "secret"); sec != "" {
				nextNotif.Webhook.Secret = sec
			} else {
				nextNotif.Webhook.Secret = oldNotif.Webhook.Secret
			}
		}
		if rawPE, ok := rawNotif["panelEvents"].(map[string]any); ok && rawPE != nil {
			nextNotif.PanelEvents.Enabled = parseBoolOrDefault(rawPE, "enabled", nextNotif.PanelEvents.Enabled)
			nextNotif.PanelEvents.SubscriptionAccess = parseBoolOrDefault(rawPE, "subscriptionAccess", nextNotif.PanelEvents.SubscriptionAccess)
			nextNotif.PanelEvents.SubscriptionSync = parseBoolOrDefault(rawPE, "subscriptionSync", nextNotif.PanelEvents.SubscriptionSync)
			nextNotif.PanelEvents.TokenRotate = parseBoolOrDefault(rawPE, "tokenRotate", nextNotif.PanelEvents.TokenRotate)
			nextNotif.PanelEvents.Guestbook = parseBoolOrDefault(rawPE, "guestbook", nextNotif.PanelEvents.Guestbook)
			nextNotif.PanelEvents.SettingsUpdate = parseBoolOrDefault(rawPE, "settingsUpdate", nextNotif.PanelEvents.SettingsUpdate)
		}
		if rawAA, ok := rawNotif["agentAlerts"].(map[string]any); ok && rawAA != nil {
			nextNotif.AgentAlerts.Enabled = parseBoolOrDefault(rawAA, "enabled", nextNotif.AgentAlerts.Enabled)
			if rawAA["telegramChatIdOverride"] != nil {
				nextNotif.AgentAlerts.TelegramChatIDOverride = anyIDToString(rawAA["telegramChatIdOverride"])
			}
			if rawEv, ok := rawAA["events"].(map[string]any); ok && rawEv != nil {
				nextNotif.AgentAlerts.Events.WorkerOffline = parseBoolOrDefault(rawEv, "workerOffline", nextNotif.AgentAlerts.Events.WorkerOffline)
				nextNotif.AgentAlerts.Events.CoreError = parseBoolOrDefault(rawEv, "coreError", nextNotif.AgentAlerts.Events.CoreError)
				nextNotif.AgentAlerts.Events.CertExpiring = parseBoolOrDefault(rawEv, "certExpiring", nextNotif.AgentAlerts.Events.CertExpiring)
				nextNotif.AgentAlerts.Events.QuotaWarning = parseBoolOrDefault(rawEv, "quotaWarning", nextNotif.AgentAlerts.Events.QuotaWarning)
				nextNotif.AgentAlerts.Events.MaxIPAlert = parseBoolOrDefault(rawEv, "maxIpAlert", nextNotif.AgentAlerts.Events.MaxIPAlert)
			}
		}
		incoming["notifications"] = nextNotif.toMap(false)
		shouldSyncAgentNotify = true
	}
	if _, exists := incoming["cronSecret"]; exists {
		cs := strings.TrimSpace(strVal(incoming, "cronSecret"))
		if cs == "" && !toBoolFlag(incoming["clearCronSecret"]) {
			cs = strings.TrimSpace(strVal(oldSettings, "cronSecret"))
		}
		incoming["cronSecret"] = cs
	}
	delete(incoming, "clearCronSecret")
	if rawExtAPI, ok := incoming["externalApi"].(map[string]any); ok && rawExtAPI != nil {
		extClean := cloneMap(rawExtAPI)
		oldExtAPI, _ := oldSettings["externalApi"].(map[string]any)
		oldByID := make(map[string]string)
		oldByName := make(map[string]string)
		if oldTokens, ok := oldExtAPI["tokens"].([]any); ok {
			for _, item := range oldTokens {
				if om, ok := item.(map[string]any); ok && om != nil {
					if tok := strings.TrimSpace(strVal(om, "token")); tok != "" {
						if id := strings.TrimSpace(strVal(om, "id")); id != "" {
							oldByID[id] = tok
						}
						if name := strings.TrimSpace(strVal(om, "name")); name != "" {
							oldByName[name] = tok
						}
					}
				}
			}
		}
		if rawTokens, ok := extClean["tokens"].([]any); ok {
			merged := make([]any, 0, len(rawTokens))
			for _, item := range rawTokens {
				tm, ok := item.(map[string]any)
				if !ok || tm == nil {
					continue
				}
				tClean := cloneMap(tm)
				delete(tClean, "hasToken")
				delete(tClean, "tokenPreview")
				if strings.TrimSpace(strVal(tClean, "token")) == "" {
					if id := strings.TrimSpace(strVal(tClean, "id")); id != "" && oldByID[id] != "" {
						tClean["token"] = oldByID[id]
					} else if name := strings.TrimSpace(strVal(tClean, "name")); name != "" && oldByName[name] != "" {
						tClean["token"] = oldByName[name]
					}
				}
				merged = append(merged, tClean)
			}
			extClean["tokens"] = merged
		}
		incoming["externalApi"] = extClean
	}
	oldTG, _ := oldSettings["telegramPushConfig"].(map[string]any)
	if rawTG, ok := incoming["telegramPushConfig"].(map[string]any); ok && rawTG != nil {
		tgClean := cloneMap(rawTG)
		delete(tgClean, "hasBotToken")
		delete(tgClean, "hasWebhookSecret")
		if toBoolFlag(tgClean["clearBotToken"]) {
			tgClean["botToken"] = ""
		} else if strings.TrimSpace(strVal(tgClean, "botToken")) == "" {
			tgClean["botToken"] = strings.TrimSpace(strVal(oldTG, "botToken"))
		}
		if toBoolFlag(tgClean["clearWebhookSecret"]) {
			tgClean["webhookSecret"] = ""
		} else if strings.TrimSpace(strVal(tgClean, "webhookSecret")) == "" {
			tgClean["webhookSecret"] = strings.TrimSpace(strVal(oldTG, "webhookSecret"))
		}
		delete(tgClean, "clearBotToken")
		delete(tgClean, "clearWebhookSecret")
		tgClean["enabled"] = toBoolFlag(tgClean["enabled"])
		switch {
		case rawTG["useSharedBot"] != nil:
			tgClean["useSharedBot"] = toBoolFlag(rawTG["useSharedBot"])
		case oldTG != nil && oldTG["useSharedBot"] != nil:
			tgClean["useSharedBot"] = toBoolFlag(oldTG["useSharedBot"])
		default:
			tgClean["useSharedBot"] = true
		}
		incoming["telegramPushConfig"] = tgClean
	}
	if rawWD, ok := incoming["webdavBackup"].(map[string]any); ok && rawWD != nil {
		wdClean := cloneMap(rawWD)
		delete(wdClean, "hasPassword")
		if strings.TrimSpace(strVal(wdClean, "password")) == "" && oldSettings["webdavBackup"] != nil {
			if oldWD, ok := oldSettings["webdavBackup"].(map[string]any); ok {
				wdClean["password"] = strVal(oldWD, "password")
			}
		}
		incoming["webdavBackup"] = wdClean
	}
	if rawR2, ok := incoming["r2Backup"].(map[string]any); ok && rawR2 != nil {
		r2Clean := cloneMap(rawR2)
		delete(r2Clean, "hasSecretAccessKey")
		if strings.TrimSpace(strVal(r2Clean, "secretAccessKey")) == "" && oldSettings["r2Backup"] != nil {
			if oldR2, ok := oldSettings["r2Backup"].(map[string]any); ok {
				r2Clean["secretAccessKey"] = strVal(oldR2, "secretAccessKey")
			}
		}
		incoming["r2Backup"] = r2Clean
	}
	if rawSL, ok := incoming["shortLink"].(map[string]any); ok && rawSL != nil {
		slClean := cloneMap(DefaultSettings()["shortLink"].(map[string]any))
		for k, v := range rawSL {
			if k != "hasToken" {
				slClean[k] = v
			}
		}
		oldSL, _ := oldSettings["shortLink"].(map[string]any)
		tok := strings.TrimSpace(strVal(slClean, "apiToken"))
		if tok == "" {
			tok = strings.TrimSpace(strVal(oldSL, "apiToken"))
		}
		slClean["apiUrl"] = strings.TrimSpace(strVal(slClean, "apiUrl"))
		slClean["apiToken"] = tok
		incoming["shortLink"] = slClean
	}
	if rawTS, ok := incoming["turnstile"].(map[string]any); ok && rawTS != nil {
		oldTS, _ := oldSettings["turnstile"].(map[string]any)
		siteKey := strings.TrimSpace(strVal(rawTS, "siteKey"))
		secretKey := strings.TrimSpace(strVal(rawTS, "secretKey"))
		if secretKey == "" {
			secretKey = strings.TrimSpace(strVal(oldTS, "secretKey"))
		}
		var envTurnstile auth.TurnstileEnv
		if rt.auth != nil {
			envTurnstile = rt.auth.TurnstileEnv()
		}
		effSite := siteKey
		if effSite == "" {
			effSite = strings.TrimSpace(envTurnstile.SiteKey)
		}
		effSecret := secretKey
		if effSecret == "" {
			effSecret = strings.TrimSpace(envTurnstile.SecretKey)
		}
		enabled := toBoolFlag(rawTS["enabled"])
		if enabled && (effSite == "" || effSecret == "") {
			writeFailMessage(w, http.StatusBadRequest, "启用 Cloudflare Turnstile 需要先填写 Site Key 和 Secret Key（或通过环境变量配置）")
			return
		}
		enableGB := true
		if rawTS["enableForGuestbook"] != nil {
			enableGB = toBoolFlag(rawTS["enableForGuestbook"])
		}
		incoming["turnstile"] = map[string]any{
			"enabled":            enabled,
			"siteKey":            siteKey,
			"secretKey":          secretKey,
			"enableForGuestbook": enableGB,
			"enableForLogin":     toBoolFlag(rawTS["enableForLogin"]),
		}
	}

	finalSettings := cloneMap(oldSettings)
	for k, v := range incoming {
		finalSettings[k] = v
	}

	if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, finalSettings); err != nil {
		rt.writeInternalFailMessage(w, "settings.save.write", err, "保存系统设置失败")
		return
	}

	if !preferencesOnly {
		if shouldSyncAgentNotify && rt.master != nil {
			syncedNotif := resolveNotificationSettings(finalSettings)
			if err := rt.master.SyncNotifyConfig(syncedNotif.toAgentNotifyConfig()); err != nil {
				rt.writeInternalFailMessage(w, "settings.save.sync_agent_notify", err, "同步 Agent 告警配置失败")
				return
			}
		}
		invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		rt.notifySettingsUpdatedAsync(r, oldSettings, finalSettings)
	}

	resp := map[string]any{
		"success": true,
		"message": "设置已保存",
		"data":    rt.redactSettings(r.Context(), finalSettings, "settings"),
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
		rt.writeInternalFailMessage(w, "settings.reset.read", err, "读取系统设置失败")
		return
	}
	twoFactor := auth.ExtractTwoFactorConfig(oldSettings)

	if err := rt.settings.ResetAll(r.Context()); err != nil {
		rt.writeInternalFailMessage(w, "settings.reset.clear", err, "重置系统设置失败")
		return
	}

	resetMain := DefaultSettings()
	if twoFactor.Enabled || twoFactor.Secret != "" || twoFactor.PendingSecret != "" || len(twoFactor.RecoveryCodeHashes) > 0 {
		if rawTF, ok := oldSettings["twoFactor"].(map[string]any); ok && rawTF != nil {
			resetMain["twoFactor"] = cloneMap(rawTF)
		} else {
			resetMain["twoFactor"] = twoFactor
		}
		if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, resetMain); err != nil {
			rt.writeInternalFailMessage(w, "settings.reset.preserve_2fa", err, "保存两步验证配置失败")
			return
		}
	}

	if rt.master != nil {
		_ = rt.master.SyncNotifyConfig(DefaultNotificationSettings().toAgentNotifyConfig())
	}

	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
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
	settingsMain, _, err := rt.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return map[string]any{
			"success": false,
			"data":    map[string]any{"rotated": false, "skipped": true, "reason": "storage_unavailable"},
		}, http.StatusServiceUnavailable
	}

	oldToken := trimmedStr(settingsMain, "myToken")
	if !force {
		autoCfg, _ := settingsMain["tokenAutoRotate"].(map[string]any)
		if autoCfg == nil || !toBoolFlag(autoCfg["enabled"]) {
			return map[string]any{
				"success": true,
				"data":    map[string]any{"rotated": false, "skipped": true, "reason": "disabled"},
			}, http.StatusOK
		}
	}

	newToken := randomHex(16)
	for strings.EqualFold(newToken, oldToken) {
		newToken = randomHex(16)
	}
	rotatedAt := nowISO()
	settingsMain["myToken"] = newToken

	autoCfg, _ := settingsMain["tokenAutoRotate"].(map[string]any)
	if autoCfg == nil {
		autoCfg = map[string]any{"enabled": false, "intervalDays": 2}
	} else {
		autoCfg = cloneMap(autoCfg)
	}
	autoCfg["lastRotatedAt"] = rotatedAt
	settingsMain["tokenAutoRotate"] = autoCfg

	if err := rt.settings.PutJSON(ctx, repo.SettingsKeyMain, settingsMain); err != nil {
		rt.logInternalError("settings.rotate_token", err)
		return map[string]any{
			"success": false,
			"data":    map[string]any{"rotated": false, "skipped": true, "reason": "save_failed"},
		}, http.StatusInternalServerError
	}

	base := strings.TrimRight(baseOrigin, "/")
	if base == "" {
		base = strings.TrimRight(trimmedStr(settingsMain, "publicUrl"), "/")
	}
	if base == "" {
		base = strings.TrimRight(rt.publicURL, "/")
	}
	subURL := "/" + newToken
	if base != "" {
		subURL = base + "/" + newToken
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

	htmlMsg := fmt.Sprintf("<b>🔑 MiHub 订阅 Token 已轮换</b>\n来源: <code>%s</code>\n新订阅地址: <code>%s</code>", source, subURL)
	plainMsg := fmt.Sprintf("来源: %s\n新订阅地址: %s", source, subURL)
	notified := rt.DispatchPanelNotification(ctx, settingsMain, "token_rotate", "MiHub 订阅 Token 已轮换", htmlMsg, plainMsg)

	return map[string]any{
		"success": true,
		"data": map[string]any{
			"rotated":   true,
			"myToken":   newToken,
			"subUrl":    subURL,
			"baseUrl":   base,
			"rotatedAt": rotatedAt,
			"notified":  notified,
			"source":    source,
			"stats": map[string]any{
				"remoteSubscriptions": remoteSubs,
				"remoteNodes":         remoteNodes,
				"manualNodes":         manualNodes,
				"totalNodes":          remoteNodes + manualNodes,
			},
		},
	}, http.StatusOK
}

func (rt *Router) notifySettingsUpdatedAsync(_ *http.Request, _ map[string]any, finalSettings map[string]any) {
	go func() {
		_ = rt.DispatchPanelNotification(
			context.Background(),
			finalSettings,
			"settings_update",
			"MiHub 设置更新",
			"<b>⚙️ MiHub 设置更新</b>\n系统设置已保存并生效。",
			"系统设置已保存并生效。",
		)
	}()
}
