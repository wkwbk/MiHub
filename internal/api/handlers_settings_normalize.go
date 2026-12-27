package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
)

func validateSettingsRouteInputs(body map[string]any) error {
	if pbp, exists := body["panelBasePath"]; exists {
		s, _ := pbp.(string)
		if strings.TrimSpace(s) == "" {
			body["panelBasePath"] = ""
		} else {
			normalizedPanelPath, ppErr := auth.ValidateCustomPanelPath(s)
			if ppErr != nil {
				return errors.New(ppErr.Error())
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
			return errors.New("订阅 Token 不能包含斜杠、问号、井号或空白字符")
		}
	}
	if pt, exists := body["profileToken"]; exists {
		s, _ := pt.(string)
		if strings.ContainsAny(s, " \t\r\n/?#") {
			return errors.New("订阅 URL 路径不能包含斜杠、问号、井号或空白字符")
		}
		if repo.IsReservedSubPath(s) {
			root := repo.GetPathRootSegment(s)
			return fmt.Errorf("/%s 是系统保留路径，不可用作订阅 URL 路径", root)
		}
	}
	return nil
}

func normalizeCustomPageSettings(raw any) map[string]any {
	rawPage, _ := raw.(map[string]any)
	useDefault := true
	if rawPage != nil && rawPage["useDefaultLayout"] != nil {
		useDefault = toBoolFlag(rawPage["useDefaultLayout"])
	}
	return map[string]any{
		"enabled":          rawPage != nil && toBoolFlag(rawPage["enabled"]),
		"type":             "html",
		"content":          strVal(rawPage, "content"),
		"css":              strVal(rawPage, "css"),
		"useDefaultLayout": useDefault,
		"hideBranding":     rawPage != nil && toBoolFlag(rawPage["hideBranding"]),
		"hideHeader":       rawPage != nil && toBoolFlag(rawPage["hideHeader"]),
		"hideFooter":       rawPage != nil && toBoolFlag(rawPage["hideFooter"]),
	}
}

func normalizeBasicSettingsFields(incoming map[string]any) error {
	if _, exists := incoming["subPortalMode"]; exists {
		s := strVal(incoming, "subPortalMode")
		if s != "portal" && s != "redirect" && s != "raw" {
			return errors.New("浏览器门户默认行为配置无效")
		}
	}
	if v, exists := incoming["subPortalRedirectUrl"]; exists {
		s := strings.TrimSpace(fmt.Sprint(v))
		if v == nil {
			s = ""
		}
		if s != "" && !repo.IsValidHTTPURL(s) {
			return errors.New("门户跳转链接必须是有效的 http:// 或 https:// 地址")
		}
		incoming["subPortalRedirectUrl"] = s
	}
	if _, exists := incoming["subPortalTitle"]; exists {
		incoming["subPortalTitle"] = strings.TrimSpace(strVal(incoming, "subPortalTitle"))
	}
	if _, exists := incoming["subPortalNotice"]; exists {
		incoming["subPortalNotice"] = strings.TrimSpace(strVal(incoming, "subPortalNotice"))
	}
	for _, bk := range []string{
		"defaultMultiSocksEnabled",
		"defaultMultiSocksLite",
		"enableUdp",
		"skipCertVerify",
		"enableRelay",
		"enableFlagEmoji",
		"enableAccessLog",
		"recordBlockedSubAccess",
		"allowBrowserSubAccess",
		"blockCrawlerSubAccess",
		"subClientWhitelistOnly",
		"blockCnCloudSubAccess",
	} {
		if v, exists := incoming[bk]; exists {
			incoming[bk] = toBoolFlag(v)
		}
	}
	delete(incoming, "accessLogPersistenceMode")
	delete(incoming, "accessLogMaxEntries")
	if v, exists := incoming["accessLogRetentionDays"]; exists {
		n, ok := repo.ToInt64(v)
		if !ok || n < repo.MinAccessLogRetentionDays || n > repo.MaxAccessLogRetentionDays {
			return fmt.Errorf("访问日志保留天数必须为 %d 到 %d 之间的整数", repo.MinAccessLogRetentionDays, repo.MaxAccessLogRetentionDays)
		}
		incoming["accessLogRetentionDays"] = n
	}
	if v, exists := incoming["dnsMode"]; exists {
		if v != "clean" && v != "polluted" {
			return errors.New("DNS 模式仅支持 clean 或 polluted")
		}
	}
	if v, exists := incoming["transformMode"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if s != "smart" && s != "template" {
			return errors.New("转换模式仅支持 smart 或 template")
		}
		incoming["transformMode"] = s
	}
	if v, exists := incoming["smartPreset"]; exists {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if s != "minimal" && s != "balanced" && s != "full" {
			return errors.New("智能分流预设仅支持 minimal、balanced 或 full")
		}
		incoming["smartPreset"] = s
	}
	if _, exists := incoming["templateConfig"]; exists {
		incoming["templateConfig"] = strings.TrimSpace(strVal(incoming, "templateConfig"))
	}
	if v, exists := incoming["defaultMultiSocksStartPort"]; exists {
		n, ok := repo.ToInt64(v)
		if !ok || n < 1024 || n > 60000 {
			return errors.New("默认多端口起始端口必须为 1024 到 60000 之间的整数")
		}
		incoming["defaultMultiSocksStartPort"] = n
	}
	if v, exists := incoming["defaultMultiSocksListen"]; exists {
		if v != "127.0.0.1" && v != "0.0.0.0" {
			return errors.New("默认监听地址仅支持 127.0.0.1 或 0.0.0.0")
		}
	}
	if v, exists := incoming["customPage"]; exists {
		incoming["customPage"] = normalizeCustomPageSettings(v)
	}
	if v, exists := incoming["portalCustomPage"]; exists {
		incoming["portalCustomPage"] = normalizeCustomPageSettings(v)
	}
	return nil
}

func normalizeNodeProbeSettings(raw any, oldSettings map[string]any) (map[string]any, error) {
	rawNPC, _ := raw.(map[string]any)
	defNPC := DefaultSettings()["nodeProbeConfig"].(map[string]any)
	prevNPC, _ := oldSettings["nodeProbeConfig"].(map[string]any)
	nextNPC := cloneMap(defNPC)
	for k, pv := range prevNPC {
		nextNPC[k] = pv
	}
	if rawNPC == nil {
		return nextNPC, nil
	}
	if pRaw, ok := rawNPC["preset"]; ok && pRaw != nil {
		preset := strings.ToLower(strings.TrimSpace(fmt.Sprint(pRaw)))
		if preset != "inspect" && preset != "tcping" && preset != "standard" && preset != "speed" {
			return nil, errors.New("节点检测方案仅支持 inspect、tcping、standard 或 speed")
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
			return nil, errors.New("探测内核仅支持 auto、sing-box、xray 或 mihomo")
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
					return nil, fmt.Errorf("%s 必须为有效的 HTTP/HTTPS 地址", urlField)
				}
				nextNPC[urlField] = trimmed
			}
		}
	}
	if cRaw, ok := rawNPC["speedConcurrency"]; ok && cRaw != nil {
		n, okNum := repo.ToInt64(cRaw)
		if !okNum || n < 1 || n > 10 {
			return nil, errors.New("下载测速并发数必须为 1 到 10 之间的整数")
		}
		nextNPC["speedConcurrency"] = n
	}
	if tRaw, ok := rawNPC["speedTimeoutSec"]; ok && tRaw != nil {
		n, okNum := repo.ToInt64(tRaw)
		if !okNum || n < 3 || n > 30 {
			return nil, errors.New("单节点测速超时必须为 3 到 30 秒之间的整数")
		}
		nextNPC["speedTimeoutSec"] = n
	}
	return nextNPC, nil
}

func normalizeNotificationSettings(rawNotif map[string]any, oldNotif telegram.NotificationSettings) map[string]any {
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
	return nextNotif.ToMap(false)
}

func hashExternalAPIToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func normalizeExternalAPITokens(rawExtAPI, oldSettings map[string]any) map[string]any {
	type savedTokenMeta struct {
		id      string
		hash    string
		preview string
	}
	extractMeta := func(m map[string]any) savedTokenMeta {
		if m == nil {
			return savedTokenMeta{}
		}
		id := strings.TrimSpace(strVal(m, "id"))
		hash := strings.ToLower(strings.TrimSpace(strVal(m, "tokenHash")))
		preview := strings.TrimSpace(strVal(m, "tokenPreview"))
		if rawTok := strings.TrimSpace(strVal(m, "token")); rawTok != "" {
			if hash == "" {
				hash = hashExternalAPIToken(rawTok)
			}
			if preview == "" {
				preview = maskSecretPreview(rawTok)
			}
		}
		return savedTokenMeta{id: id, hash: hash, preview: preview}
	}

	extClean := cloneMap(rawExtAPI)
	oldExtAPI, _ := oldSettings["externalApi"].(map[string]any)
	oldByID := make(map[string]savedTokenMeta)
	oldByName := make(map[string]savedTokenMeta)
	var oldTokensList []savedTokenMeta
	if oldTokens, ok := oldExtAPI["tokens"].([]any); ok {
		for _, item := range oldTokens {
			if om, ok := item.(map[string]any); ok && om != nil {
				meta := extractMeta(om)
				if meta.hash == "" {
					continue
				}
				oldTokensList = append(oldTokensList, meta)
				if meta.id != "" {
					oldByID[meta.id] = meta
				}
				if name := strings.TrimSpace(strVal(om, "name")); name != "" {
					oldByName[name] = meta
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
			if rawExp, ok := tClean["expiresAt"].(string); ok && strings.TrimSpace(rawExp) == "" {
				delete(tClean, "expiresAt")
			}
			tClean["name"] = strings.TrimSpace(strVal(tClean, "name"))
			if strings.TrimSpace(strVal(tClean, "id")) == "" {
				if len(oldTokensList) == 1 && len(rawTokens) == 1 && oldTokensList[0].id != "" {
					tClean["id"] = oldTokensList[0].id
				}
				if strings.TrimSpace(strVal(tClean, "id")) == "" {
					tClean["id"] = "tok_" + randomHex(6)
				}
			}

			var meta savedTokenMeta
			if rawTok := strings.TrimSpace(strVal(tClean, "token")); rawTok != "" {
				meta.hash = hashExternalAPIToken(rawTok)
				meta.preview = maskSecretPreview(rawTok)
			} else if incomingHash := strings.ToLower(strings.TrimSpace(strVal(tClean, "tokenHash"))); len(incomingHash) == 64 {
				if _, err := hex.DecodeString(incomingHash); err == nil {
					meta.hash = incomingHash
					meta.preview = strings.TrimSpace(strVal(tm, "tokenPreview"))
				}
			}
			if meta.hash == "" {
				if id := strings.TrimSpace(strVal(tClean, "id")); id != "" && oldByID[id].hash != "" {
					meta = oldByID[id]
				} else if name := strings.TrimSpace(strVal(tClean, "name")); name != "" && oldByName[name].hash != "" {
					meta = oldByName[name]
				} else if len(oldTokensList) == 1 && len(rawTokens) == 1 && idx == 0 {
					meta = oldTokensList[0]
				}
			}
			delete(tClean, "token")
			if meta.hash == "" {
				continue
			}
			tClean["tokenHash"] = meta.hash
			if meta.preview != "" {
				tClean["tokenPreview"] = meta.preview
			}
			merged = append(merged, tClean)
		}
		extClean["tokens"] = merged
	}
	return extClean
}

func preserveOrClearSecret(raw, old map[string]any, field, clearField string, trimOld bool) string {
	if clearField != "" && toBoolFlag(raw[clearField]) {
		return ""
	}
	cur := strVal(raw, field)
	if strings.TrimSpace(cur) != "" {
		return cur
	}
	if old == nil {
		return ""
	}
	oldVal := strVal(old, field)
	if trimOld {
		return strings.TrimSpace(oldVal)
	}
	return oldVal
}

func normalizeIntegrationSettings(incoming, oldSettings map[string]any, envTurnstile auth.TurnstileEnv) error {
	if _, exists := incoming["cronSecret"]; exists {
		cs := strings.TrimSpace(strVal(incoming, "cronSecret"))
		if cs == "" && !toBoolFlag(incoming["clearCronSecret"]) {
			cs = strings.TrimSpace(strVal(oldSettings, "cronSecret"))
		}
		incoming["cronSecret"] = cs
	}
	delete(incoming, "clearCronSecret")

	if rawExtAPI, ok := incoming["externalApi"].(map[string]any); ok && rawExtAPI != nil {
		incoming["externalApi"] = normalizeExternalAPITokens(rawExtAPI, oldSettings)
	}

	oldTG, _ := oldSettings["telegramPushConfig"].(map[string]any)
	if rawTG, ok := incoming["telegramPushConfig"].(map[string]any); ok && rawTG != nil {
		tgClean := cloneMap(rawTG)
		delete(tgClean, "hasBotToken")
		delete(tgClean, "hasWebhookSecret")
		tgClean["botToken"] = preserveOrClearSecret(tgClean, oldTG, "botToken", "clearBotToken", true)
		tgClean["webhookSecret"] = preserveOrClearSecret(tgClean, oldTG, "webhookSecret", "clearWebhookSecret", true)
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
		oldWD, _ := oldSettings["webdavBackup"].(map[string]any)
		wdClean["password"] = preserveOrClearSecret(wdClean, oldWD, "password", "clearPassword", false)
		wdClean["encryptionPassword"] = preserveOrClearSecret(wdClean, oldWD, "encryptionPassword", "clearEncryptionPassword", false)
		delete(wdClean, "hasPassword")
		delete(wdClean, "clearPassword")
		delete(wdClean, "hasEncryptionPassword")
		delete(wdClean, "clearEncryptionPassword")
		incoming["webdavBackup"] = wdClean
	}

	if rawR2, ok := incoming["r2Backup"].(map[string]any); ok && rawR2 != nil {
		r2Clean := cloneMap(rawR2)
		oldR2, _ := oldSettings["r2Backup"].(map[string]any)
		r2Clean["secretAccessKey"] = preserveOrClearSecret(r2Clean, oldR2, "secretAccessKey", "clearSecretAccessKey", false)
		r2Clean["encryptionPassword"] = preserveOrClearSecret(r2Clean, oldR2, "encryptionPassword", "clearEncryptionPassword", false)
		delete(r2Clean, "hasSecretAccessKey")
		delete(r2Clean, "clearSecretAccessKey")
		delete(r2Clean, "hasEncryptionPassword")
		delete(r2Clean, "clearEncryptionPassword")
		incoming["r2Backup"] = r2Clean
	}

	if rawGH, ok := incoming["github"].(map[string]any); ok && rawGH != nil {
		oldGH, _ := oldSettings["github"].(map[string]any)
		proxyVal := strings.TrimSpace(strVal(rawGH, "proxy"))
		if proxyVal != "" {
			u, err := url.Parse(proxyVal)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return errors.New("GitHub 下载代理前缀必须是有效的 http:// 或 https:// 地址")
			}
		}
		tok := strings.TrimSpace(preserveOrClearSecret(rawGH, oldGH, "token", "clearToken", true))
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
		tok := strings.TrimSpace(preserveOrClearSecret(rawSL, oldSL, "apiToken", "clearApiToken", true))
		slClean["apiUrl"] = strings.TrimSpace(strVal(slClean, "apiUrl"))
		slClean["apiToken"] = tok
		incoming["shortLink"] = slClean
	}

	if rawTS, ok := incoming["turnstile"].(map[string]any); ok && rawTS != nil {
		oldTS, _ := oldSettings["turnstile"].(map[string]any)
		siteKey := strings.TrimSpace(strVal(rawTS, "siteKey"))
		secretKey := strings.TrimSpace(preserveOrClearSecret(rawTS, oldTS, "secretKey", "clearSecretKey", true))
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
			return errors.New("启用 Cloudflare Turnstile 需要先填写 Site Key 和 Secret Key（或通过环境变量配置）")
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

	return nil
}
