package api

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
)

type accessLogClientMeta struct {
	clientIP    string
	cfGeo       trustedCFGeo
	refererHost string
	acceptLang  string
	domain      string
	clientUA    string
}

func extractAccessLogClientMeta(r *http.Request, ua string) accessLogClientMeta {
	clientIP := strings.TrimSpace(clientIPSimple(r))
	if clientIP == "" {
		clientIP = "N/A"
	}
	var refererHost, acceptLang, domain string
	if r != nil {
		refererHost = extractRefererHost(r.Header.Get("Referer"))
		acceptLang = extractPrimaryLanguage(r.Header.Get("Accept-Language"))
		domain = strings.TrimSpace(r.Host)
		if domain == "" && r.URL != nil {
			domain = strings.TrimSpace(r.URL.Host)
		}
	}
	if domain == "" {
		domain = "N/A"
	}
	clientUA := strings.TrimSpace(clampStr(ua, 200))
	if clientUA == "" {
		clientUA = "Unknown"
	}
	return accessLogClientMeta{
		clientIP:    clientIP,
		cfGeo:       extractTrustedCFGeo(r),
		refererHost: refererHost,
		acceptLang:  acceptLang,
		domain:      domain,
		clientUA:    clientUA,
	}
}

func (rt *Router) recordSubscriptionAccessAsync(
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	share *repo.ProfileShare,
	routeToken string,
	subName, targetFormat, ua string,
	pipeline builtSubscriptionPipeline,
	durationMs int64,
	writeAccessLog bool,
	allowNotify bool,
) {
	nodeCount := len(pipeline.Nodes)
	sourceCount := len(pipeline.SourceResults)
	failedSources := 0
	for _, sr := range pipeline.SourceResults {
		if !sr.Success {
			failedSources++
		}
	}
	rt.recordSubscriptionAccessWithMetricsAsync(
		r, settingsMain, profile, share, routeToken, subName, targetFormat, ua,
		nodeCount, sourceCount, failedSources, pipeline.AggregatedUserInfo, pipeline.IsExpired,
		durationMs, writeAccessLog, allowNotify,
	)
}

func (rt *Router) recordSubscriptionAccessWithMetricsAsync(
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	share *repo.ProfileShare,
	routeToken string,
	subName, targetFormat, ua string,
	nodeCount, sourceCount, failedSources int,
	aggUserInfo map[string]int64,
	isExpired bool,
	durationMs int64,
	writeAccessLog bool,
	allowNotify bool,
) {
	cfg := telegram.ResolveNotificationSettings(settingsMain)
	hasTG := cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != ""
	hasWH := cfg.Webhook.Enabled && cfg.Webhook.URL != ""
	shouldNotify := allowNotify && cfg.PanelEvents.Enabled && cfg.PanelEvents.SubscriptionAccess && (hasTG || hasWH)

	if !writeAccessLog && !shouldNotify {
		return
	}

	meta := extractAccessLogClientMeta(r, ua)
	profileID := trimmedStr(profile, "id")
	if isExpired {
		nodeCount = 0
	}
	if sourceCount == 0 && nodeCount > 0 {
		sourceCount = 1
	}
	accessStatus := "success"
	if isExpired || (sourceCount > 0 && failedSources == sourceCount && nodeCount == 0) {
		accessStatus = "error"
	} else if failedSources > 0 {
		accessStatus = "partial"
	}

	expireStatus, expireTime := formatSubNotifyExpire(profile, aggUserInfo, isExpired)
	if share != nil && share.ExpiresAt != nil {
		cst := time.FixedZone("UTC+8", 8*3600)
		expT := time.UnixMilli(*share.ExpiresAt)
		expireTime = expT.In(cst).Format("2006-01-02 15:04:05")
		if !expT.After(time.Now()) {
			expireStatus = "已到期"
		} else if days := int(time.Until(expT).Hours() / 24); days <= 0 {
			expireStatus = "即将到期 (<1天)"
		} else {
			expireStatus = fmt.Sprintf("正常 (剩余 %d 天)", days)
		}
	}
	var shareID, shareRemark, shareUsageText string
	if share != nil {
		shareID = share.ID
		shareRemark = share.Remark
		effMax := share.EffectiveMaxUses()
		if effMax > 0 {
			shareUsageText = fmt.Sprintf("%d/%d", share.UsedCount, effMax)
		} else {
			shareUsageText = fmt.Sprintf("%d/不限", share.UsedCount)
		}
	}
	settingsCopy := cloneMap(settingsMain)
	tsMs := time.Now().UnixMilli()

	rt.submitAsyncTask(func(ctx context.Context) {
		var geo geoip.Info
		var hasGeo bool
		if rt.probe != nil && meta.clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 8*time.Second)
			geo, hasGeo = rt.probe.LookupClientGeo(geoCtx, meta.clientIP, meta.cfGeo.CountryCode)
			geoCancel()
		}
		geo = mergeGeoForAnalytics(geo, meta.cfGeo)
		if !hasGeo && geo.HasData() {
			hasGeo = true
		}
		displayCity := geoip.FormatCityDisplay(geo)

		logType := "token"
		if shareID != "" {
			logType = "share"
		} else if profile != nil {
			logType = "profile"
		}

		if writeAccessLog && rt.analytics != nil {
			outcome := "allowed"
			if accessStatus == "error" {
				outcome = "error"
			}
			succSources := sourceCount - failedSources
			if succSources < 0 {
				succSources = 0
			}
			rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
				tsMs,
				profileID, subName, shareID, shareRemark, logType, outcome, "",
				http.StatusOK,
				meta.clientIP, meta.clientUA, meta.domain, targetFormat, meta.refererHost, meta.acceptLang,
				geo, durationMs, nodeCount, sourceCount, succSources, failedSources,
			))
		}
		_ = routeToken

		if !shouldNotify {
			return
		}

		htmlText, plainText := buildSubAccessNotifyBodies(
			meta, geo, hasGeo, displayCity,
			targetFormat, subName, nodeCount, expireStatus, expireTime,
			shareID, shareRemark, shareUsageText,
		)
		_ = rt.DispatchPanelNotification(ctx, settingsCopy, "subscription_access", "订阅被访问", htmlText, plainText)
	})
}

func buildSubAccessNotifyBodies(
	meta accessLogClientMeta,
	geo geoip.Info,
	hasGeo bool,
	displayCity, targetFormat, subName string,
	nodeCount int,
	expireStatus, expireTime string,
	shareID, shareRemark, shareUsageText string,
) (string, string) {
	cst := time.FixedZone("UTC+8", 8*3600)
	nowStr := time.Now().In(cst).Format("2006-01-02 15:04:05")

	var htmlBuf strings.Builder
	var plainBuf strings.Builder
	htmlBuf.WriteString("🛰️ <b>订阅被访问</b>\n\n")
	htmlBuf.WriteString("<b>IP 地址:</b> <code>" + html.EscapeString(meta.clientIP) + "</code>")
	plainBuf.WriteString("IP 地址: " + meta.clientIP)

	if hasGeo {
		country := strings.TrimSpace(geo.Country)
		if country == "" {
			country = strings.TrimSpace(geo.CountryCode)
		}
		if country != "" {
			htmlBuf.WriteString("\n<b>国家:</b> <code>" + html.EscapeString(country) + "</code>")
			plainBuf.WriteString("\n国家: " + country)
		}
		if displayCity != "" {
			htmlBuf.WriteString("\n<b>城市:</b> <code>" + html.EscapeString(displayCity) + "</code>")
			plainBuf.WriteString("\n城市: " + displayCity)
		}
		isp := strings.TrimSpace(geo.ISP)
		if isp == "" {
			isp = strings.TrimSpace(geo.Org)
		}
		if isp != "" {
			htmlBuf.WriteString("\n<b>ISP:</b> <code>" + html.EscapeString(isp) + "</code>")
			plainBuf.WriteString("\nISP: " + isp)
		}
		if asn := strings.TrimSpace(geo.ASN); asn != "" {
			htmlBuf.WriteString("\n<b>ASN:</b> <code>" + html.EscapeString(asn) + "</code>")
			plainBuf.WriteString("\nASN: " + asn)
		}
	}

	htmlBuf.WriteString(fmt.Sprintf(
		"\n\n<b>域名:</b> <code>%s</code>\n<b>请求格式:</b> <code>%s</code>\n<b>客户端:</b> <code>%s</code>\n<b>订阅组:</b> <code>%s</code>\n<b>节点数:</b> <code>%d</code>\n<b>状态:</b> <code>%s</code>\n<b>到期时间:</b> <code>%s</code>",
		html.EscapeString(meta.domain),
		html.EscapeString(targetFormat),
		html.EscapeString(meta.clientUA),
		html.EscapeString(subName),
		nodeCount,
		html.EscapeString(expireStatus),
		html.EscapeString(expireTime),
	))
	plainBuf.WriteString(fmt.Sprintf(
		"\n域名: %s\n请求格式: %s\n客户端: %s\n订阅组: %s\n节点数: %d\n状态: %s\n到期时间: %s",
		meta.domain, targetFormat, meta.clientUA, subName, nodeCount, expireStatus, expireTime,
	))
	if shareID != "" {
		if shareRemark != "" {
			htmlBuf.WriteString("\n<b>分享备注:</b> <code>" + html.EscapeString(shareRemark) + "</code>")
			plainBuf.WriteString("\n分享备注: " + shareRemark)
		}
		htmlBuf.WriteString("\n<b>分享次数:</b> <code>" + html.EscapeString(shareUsageText) + "</code>")
		plainBuf.WriteString("\n分享次数: " + shareUsageText)
	}
	htmlBuf.WriteString("\n\n<b>时间:</b> <code>" + html.EscapeString(nowStr) + " (UTC+8)</code>")
	plainBuf.WriteString("\n时间: " + nowStr + " (UTC+8)")
	return htmlBuf.String(), plainBuf.String()
}

func extractRefererHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return clampStr(strings.TrimSpace(u.Host), 120)
}

func extractPrimaryLanguage(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	first := strings.SplitN(trimmed, ",", 2)[0]
	first = strings.SplitN(first, ";", 2)[0]
	return clampStr(strings.TrimSpace(first), 32)
}

func (rt *Router) recordBlockedSubscriptionAccessAsync(
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	share *repo.ProfileShare,
	routeToken, subName, targetFormat, ua, reason string,
	httpStatus int,
) {
	if !toBoolFlag(settingsMain["enableAccessLog"]) || rt.analytics == nil || !parseBoolOrDefault(settingsMain, "recordBlockedSubAccess", true) {
		return
	}
	if shouldSkipInternalAccessUA(ua) {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "blocked"
	}

	meta := extractAccessLogClientMeta(r, ua)
	profileID := trimmedStr(profile, "id")
	profileName := strings.TrimSpace(subName)
	if profileName == "" && profile != nil {
		profileName = trimmedStr(profile, "name")
	}

	var shareID, shareRemark string
	if share != nil {
		shareID = share.ID
		shareRemark = share.Remark
	}

	logType := "unknown"
	switch {
	case shareID != "":
		logType = "share"
	case profile != nil:
		logType = "profile"
	case routeToken != "" && reason != "profile_not_found":
		logType = "token"
	}

	tsMs := time.Now().UnixMilli()

	rt.submitAsyncTask(func(ctx context.Context) {
		fpKey := fmt.Sprintf("blocked|%s|%s|%s|%s", meta.clientIP, profileID, shareID, reason)
		if rt.blockedLogLimiter != nil && !allowBlockedAccessLog(rt.blockedLogLimiter, fpKey) {
			return
		}

		geoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		var geo geoip.Info
		if rt.probe != nil && meta.clientIP != "N/A" {
			geo, _ = rt.probe.LookupCachedClientGeo(geoCtx, meta.clientIP, meta.cfGeo.CountryCode)
		}
		geo = mergeGeoForAnalytics(geo, meta.cfGeo)

		rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
			tsMs,
			profileID, profileName, shareID, shareRemark, logType, "blocked", reason,
			httpStatus,
			meta.clientIP, meta.clientUA, meta.domain, targetFormat, meta.refererHost, meta.acceptLang,
			geo, 0, 0, 0, 0, 0,
		))
	})
}

func (rt *Router) recordPortalAccessAsync(
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	share *repo.ProfileShare,
	routeToken, subName, ua string,
	nodeCount int,
	durationMs int64,
) {
	if rt.analytics == nil || !toBoolFlag(settingsMain["enableAccessLog"]) || shouldSkipInternalAccessUA(ua) {
		return
	}
	if r != nil && r.Method == http.MethodHead {
		return
	}
	meta := extractAccessLogClientMeta(r, ua)
	profileID := trimmedStr(profile, "id")
	profileName := strings.TrimSpace(subName)
	if profileName == "" && profile != nil {
		profileName = trimmedStr(profile, "name")
	}
	var shareID, shareRemark string
	if share != nil {
		shareID = share.ID
		shareRemark = share.Remark
	}
	tsMs := time.Now().UnixMilli()
	_ = routeToken

	rt.submitAsyncTask(func(ctx context.Context) {
		var geo geoip.Info
		if rt.probe != nil && meta.clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 6*time.Second)
			geo, _ = rt.probe.LookupClientGeo(geoCtx, meta.clientIP, meta.cfGeo.CountryCode)
			geoCancel()
		}
		geo = mergeGeoForAnalytics(geo, meta.cfGeo)

		rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
			tsMs,
			profileID, profileName, shareID, shareRemark, "portal", "allowed", "",
			http.StatusOK,
			meta.clientIP, meta.clientUA, meta.domain, "portal", meta.refererHost, meta.acceptLang,
			geo, durationMs, nodeCount, 0, 0, 0,
		))
	})
}
