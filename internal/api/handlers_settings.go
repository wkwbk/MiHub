package api

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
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
		"externalBackend": map[string]any{
			"url":         "subapi.cmliussss.net",
			"templateUrl": "",
			"sort":        false,
			"tfo":         false,
			"list":        false,
		},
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
				if rawTok == "" {
					continue
				}
				tCopy := cloneMap(tm)
				tCopy["name"] = strings.TrimSpace(strVal(tCopy, "name"))
				tCopy["hasToken"] = true
				tCopy["tokenPreview"] = maskSecretPreview(rawTok)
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
		writeJSON(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (rt *Router) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	if pbp, exists := body["panelBasePath"]; exists {
		s, _ := pbp.(string)
		if strings.TrimSpace(s) == "" {
			body["panelBasePath"] = ""
		} else {
			normalizedPanelPath, ppErr := auth.ValidateCustomPanelPath(s)
			if ppErr != nil {
				writeFailMessage(w, http.StatusBadRequest, ppErr.Error())
				return
			}
			if normalizedPanelPath == auth.DefaultPanelBasePath {
				body["panelBasePath"] = ""
			} else {
				body["panelBasePath"] = normalizedPanelPath
			}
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
	for _, bk := range []string{"defaultMultiSocksEnabled", "defaultMultiSocksLite", "enableUdp", "skipCertVerify", "enableRelay", "enableFlagEmoji", "enableAccessLog", "recordBlockedSubAccess", "allowBrowserSubAccess", "blockCrawlerSubAccess", "subClientWhitelistOnly", "blockCnCloudSubAccess"} {
		if v, exists := incoming[bk]; exists {
			incoming[bk] = toBoolFlag(v)
		}
	}
	delete(incoming, "accessLogPersistenceMode")
	delete(incoming, "accessLogMaxEntries")
	if v, exists := incoming["accessLogRetentionDays"]; exists {
		n, ok := repo.ToInt64(v)
		if !ok || n < repo.MinAccessLogRetentionDays || n > repo.MaxAccessLogRetentionDays {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("访问日志保留天数必须为 %d 到 %d 之间的整数", repo.MinAccessLogRetentionDays, repo.MaxAccessLogRetentionDays))
			return
		}
		incoming["accessLogRetentionDays"] = n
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
	if v, exists := incoming["customPage"]; exists {
		rawCP, _ := v.(map[string]any)
		useDefault := true
		if rawCP != nil && rawCP["useDefaultLayout"] != nil {
			useDefault = toBoolFlag(rawCP["useDefaultLayout"])
		}
		incoming["customPage"] = map[string]any{
			"enabled":          rawCP != nil && toBoolFlag(rawCP["enabled"]),
			"type":             "html",
			"content":          strVal(rawCP, "content"),
			"css":              strVal(rawCP, "css"),
			"useDefaultLayout": useDefault,
			"hideBranding":     rawCP != nil && toBoolFlag(rawCP["hideBranding"]),
			"hideHeader":       rawCP != nil && toBoolFlag(rawCP["hideHeader"]),
			"hideFooter":       rawCP != nil && toBoolFlag(rawCP["hideFooter"]),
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
	if v, exists := incoming["nodeProbeConfig"]; exists {
		rawNPC, _ := v.(map[string]any)
		defNPC := DefaultSettings()["nodeProbeConfig"].(map[string]any)
		prevNPC, _ := oldSettings["nodeProbeConfig"].(map[string]any)
		nextNPC := cloneMap(defNPC)
		for k, pv := range prevNPC {
			nextNPC[k] = pv
		}
		if rawNPC != nil {
			if pRaw, ok := rawNPC["preset"]; ok && pRaw != nil {
				preset := strings.ToLower(strings.TrimSpace(fmt.Sprint(pRaw)))
				if preset != "inspect" && preset != "tcping" && preset != "standard" && preset != "speed" {
					writeFailMessage(w, http.StatusBadRequest, "节点检测方案仅支持 inspect、tcping、standard 或 speed")
					return
				}
				nextNPC["preset"] = preset
			}
			if eRaw, ok := rawNPC["engine"]; ok && eRaw != nil {
				engine := strings.ToLower(strings.TrimSpace(fmt.Sprint(eRaw)))
				switch engine {
				case "", "auto":
					nextNPC["engine"] = "auto"
				case "sing-box", "xray", "mihomo":
					nextNPC["engine"] = engine
				default:
					writeFailMessage(w, http.StatusBadRequest, "探测内核仅支持 auto、sing-box、xray 或 mihomo")
					return
				}
			}
			for _, urlField := range []string{"testUrl", "downloadUrl"} {
				if uRaw, ok := rawNPC[urlField]; ok && uRaw != nil {
					trimmed := strings.TrimSpace(fmt.Sprint(uRaw))
					if trimmed == "" {
						nextNPC[urlField] = defNPC[urlField]
					} else {
						u, err := url.Parse(trimmed)
						if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
							writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("%s 必须为有效的 HTTP/HTTPS 地址", urlField))
							return
						}
						nextNPC[urlField] = trimmed
					}
				}
			}
			if cRaw, ok := rawNPC["speedConcurrency"]; ok && cRaw != nil {
				n, okNum := repo.ToInt64(cRaw)
				if !okNum || n < 1 || n > 10 {
					writeFailMessage(w, http.StatusBadRequest, "下载测速并发数必须为 1 到 10 之间的整数")
					return
				}
				nextNPC["speedConcurrency"] = n
			}
			if tRaw, ok := rawNPC["speedTimeoutSec"]; ok && tRaw != nil {
				n, okNum := repo.ToInt64(tRaw)
				if !okNum || n < 3 || n > 30 {
					writeFailMessage(w, http.StatusBadRequest, "单节点测速超时必须为 3 到 30 秒之间的整数")
					return
				}
				nextNPC["speedTimeoutSec"] = n
			}
		}
		incoming["nodeProbeConfig"] = nextNPC
	}
	preferencesOnly := r.Header.Get("X-MiHub-Save-Scope") == "preferences"
	oldNotif := telegram.ResolveNotificationSettings(oldSettings)
	shouldSyncAgentNotify := false

	if rawNotif, hasIncomingNotif := incoming["notifications"].(map[string]any); hasIncomingNotif && rawNotif != nil {
		nextNotif := oldNotif
		if rawTG, ok := rawNotif["telegram"].(map[string]any); ok && rawTG != nil {
			nextNotif.Telegram.Enabled = parseBoolOrDefault(rawTG, "enabled", nextNotif.Telegram.Enabled)
			if rawTG["chatId"] != nil {
				nextNotif.Telegram.ChatID = telegram.AnyIDToString(rawTG["chatId"])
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
				nextNotif.AgentAlerts.TelegramChatIDOverride = telegram.AnyIDToString(rawAA["telegramChatIdOverride"])
			}
			if rawEv, ok := rawAA["events"].(map[string]any); ok && rawEv != nil {
				nextNotif.AgentAlerts.Events.WorkerOffline = parseBoolOrDefault(rawEv, "workerOffline", nextNotif.AgentAlerts.Events.WorkerOffline)
				nextNotif.AgentAlerts.Events.CoreError = parseBoolOrDefault(rawEv, "coreError", nextNotif.AgentAlerts.Events.CoreError)
				nextNotif.AgentAlerts.Events.CertExpiring = parseBoolOrDefault(rawEv, "certExpiring", nextNotif.AgentAlerts.Events.CertExpiring)
				nextNotif.AgentAlerts.Events.QuotaWarning = parseBoolOrDefault(rawEv, "quotaWarning", nextNotif.AgentAlerts.Events.QuotaWarning)
				nextNotif.AgentAlerts.Events.MaxIPAlert = parseBoolOrDefault(rawEv, "maxIpAlert", nextNotif.AgentAlerts.Events.MaxIPAlert)
			}
		}
		incoming["notifications"] = nextNotif.ToMap(false)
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
		var oldTokensList []map[string]any
		if oldTokens, ok := oldExtAPI["tokens"].([]any); ok {
			for _, item := range oldTokens {
				if om, ok := item.(map[string]any); ok && om != nil {
					oldTokensList = append(oldTokensList, om)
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
			for idx, item := range rawTokens {
				tm, ok := item.(map[string]any)
				if !ok || tm == nil {
					continue
				}
				tClean := cloneMap(tm)
				clearTok := toBoolFlag(tClean["clearToken"])
				delete(tClean, "hasToken")
				delete(tClean, "tokenPreview")
				delete(tClean, "clearToken")
				if clearTok {
					continue
				}
				tClean["name"] = strings.TrimSpace(strVal(tClean, "name"))
				if strings.TrimSpace(strVal(tClean, "id")) == "" {
					if len(oldTokensList) == 1 && len(rawTokens) == 1 {
						if oldID := strings.TrimSpace(strVal(oldTokensList[0], "id")); oldID != "" {
							tClean["id"] = oldID
						}
					}
					if strings.TrimSpace(strVal(tClean, "id")) == "" {
						tClean["id"] = "tok_" + randomHex(6)
					}
				}
				tok := strings.TrimSpace(strVal(tClean, "token"))
				if tok == "" {
					if id := strings.TrimSpace(strVal(tClean, "id")); id != "" && oldByID[id] != "" {
						tok = oldByID[id]
					} else if name := strings.TrimSpace(strVal(tClean, "name")); name != "" && oldByName[name] != "" {
						tok = oldByName[name]
					} else if len(oldTokensList) == 1 && len(rawTokens) == 1 && idx == 0 {
						tok = strings.TrimSpace(strVal(oldTokensList[0], "token"))
					}
				}
				if tok == "" {
					continue
				}
				tClean["token"] = tok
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
		tgClean["pollingMode"] = toBoolFlag(tgClean["pollingMode"])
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
		clearWDPass := toBoolFlag(wdClean["clearPassword"])
		delete(wdClean, "hasPassword")
		delete(wdClean, "clearPassword")
		if clearWDPass {
			wdClean["password"] = ""
		} else if strings.TrimSpace(strVal(wdClean, "password")) == "" && oldSettings["webdavBackup"] != nil {
			if oldWD, ok := oldSettings["webdavBackup"].(map[string]any); ok {
				wdClean["password"] = strVal(oldWD, "password")
			}
		}
		incoming["webdavBackup"] = wdClean
	}
	if rawR2, ok := incoming["r2Backup"].(map[string]any); ok && rawR2 != nil {
		r2Clean := cloneMap(rawR2)
		clearR2Secret := toBoolFlag(r2Clean["clearSecretAccessKey"])
		delete(r2Clean, "hasSecretAccessKey")
		delete(r2Clean, "clearSecretAccessKey")
		if clearR2Secret {
			r2Clean["secretAccessKey"] = ""
		} else if strings.TrimSpace(strVal(r2Clean, "secretAccessKey")) == "" && oldSettings["r2Backup"] != nil {
			if oldR2, ok := oldSettings["r2Backup"].(map[string]any); ok {
				r2Clean["secretAccessKey"] = strVal(oldR2, "secretAccessKey")
			}
		}
		incoming["r2Backup"] = r2Clean
	}
	if rawGH, ok := incoming["github"].(map[string]any); ok && rawGH != nil {
		oldGH, _ := oldSettings["github"].(map[string]any)
		proxyVal := strings.TrimSpace(strVal(rawGH, "proxy"))
		if proxyVal != "" {
			u, err := url.Parse(proxyVal)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				writeFailMessage(w, http.StatusBadRequest, "GitHub 下载代理前缀必须是有效的 http:// 或 https:// 地址")
				return
			}
		}
		tok := strings.TrimSpace(strVal(rawGH, "token"))
		if toBoolFlag(rawGH["clearToken"]) {
			tok = ""
		} else if tok == "" {
			tok = strings.TrimSpace(strVal(oldGH, "token"))
		}
		incoming["github"] = map[string]any{
			"token": tok,
			"proxy": proxyVal,
		}
	}
	if rawSL, ok := incoming["shortLink"].(map[string]any); ok && rawSL != nil {
		slClean := cloneMap(DefaultSettings()["shortLink"].(map[string]any))
		for k, v := range rawSL {
			if k != "hasToken" && k != "clearApiToken" {
				slClean[k] = v
			}
		}
		oldSL, _ := oldSettings["shortLink"].(map[string]any)
		tok := strings.TrimSpace(strVal(slClean, "apiToken"))
		if toBoolFlag(rawSL["clearApiToken"]) {
			tok = ""
		} else if tok == "" {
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
		if toBoolFlag(rawTS["clearSecretKey"]) {
			secretKey = ""
		} else if secretKey == "" {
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
		rt.notifySettingsUpdatedAsync(finalSettings)
		shortLinkSync = rt.syncSinkOnSettingsUpdated(r.Context(), oldSettings, finalSettings)
	}
	if rt.analytics != nil {
		oldMax, oldAge := repo.ResolveAnalyticsRetention(oldSettings)
		newMax, newAge := repo.ResolveAnalyticsRetention(finalSettings)
		if newMax < oldMax || newAge < oldAge {
			rt.submitAsyncTask(func(ctx context.Context) {
				pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				_, _ = rt.analytics.Prune(pruneCtx, newMax, newAge)
			})
		}
	}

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
	notifyQueued := rt.WillDispatchPanelNotification(settingsMain, "token_rotate")
	if notifyQueued {
		notifyCtx := context.WithoutCancel(ctx)
		go func() {
			dctx, cancel := context.WithTimeout(notifyCtx, 30*time.Second)
			defer cancel()
			if !rt.DispatchPanelNotification(dctx, settingsMain, "token_rotate", "MiHub 订阅 Token 已轮换", htmlMsg, plainMsg) {
				rt.logInternalErrorCtx(dctx, "settings.rotate_token.notify", errors.New("token rotation notification was not delivered to any channel"))
			}
		}()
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
	settingsCopy := cloneMap(finalSettings)
	rt.submitAsyncTask(func(ctx context.Context) {
		_ = rt.DispatchPanelNotification(
			ctx,
			settingsCopy,
			"settings_update",
			"MiHub 设置更新",
			"<b>⚙️ MiHub 设置更新</b>\n系统设置已保存并生效。",
			"系统设置已保存并生效。",
		)
	})
}
