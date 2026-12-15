package api

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/telegram"
)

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
	cfg := telegram.ResolveNotificationSettings(settingsMain)
	hasTG := cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" && cfg.Telegram.ChatID != ""
	hasWH := cfg.Webhook.Enabled && cfg.Webhook.URL != ""
	shouldNotify := allowNotify && cfg.PanelEvents.Enabled && cfg.PanelEvents.SubscriptionAccess && (hasTG || hasWH)

	if !writeAccessLog && !shouldNotify {
		return
	}

	clientIP := strings.TrimSpace(clientIPSimple(r))
	if clientIP == "" {
		clientIP = "N/A"
	}
	cfGeo := extractTrustedCFGeo(r)
	cfCountry := cfGeo.CountryCode
	refererHost := ""
	acceptLang := ""
	if r != nil {
		refererHost = extractRefererHost(r.Header.Get("Referer"))
		acceptLang = extractPrimaryLanguage(r.Header.Get("Accept-Language"))
	}
	domain := strings.TrimSpace(r.Host)
	if domain == "" && r.URL != nil {
		domain = strings.TrimSpace(r.URL.Host)
	}
	if domain == "" {
		domain = "N/A"
	}
	clientUA := strings.TrimSpace(clampStr(ua, 200))
	if clientUA == "" {
		clientUA = "Unknown"
	}
	profileID := trimmedStr(profile, "id")
	nodeCount := len(pipeline.Nodes)
	if pipeline.IsExpired {
		nodeCount = 0
	}
	sourceCount := len(pipeline.SourceResults)
	failedSources := 0
	for _, sr := range pipeline.SourceResults {
		if !sr.Success {
			failedSources++
		}
	}
	if sourceCount == 0 && nodeCount > 0 {
		sourceCount = 1
	}
	accessStatus := "success"
	if pipeline.IsExpired || (len(pipeline.SourceResults) > 0 && failedSources == len(pipeline.SourceResults) && nodeCount == 0) {
		accessStatus = "error"
	} else if failedSources > 0 {
		accessStatus = "partial"
	}

	expireStatus, expireTime := formatSubNotifyExpire(profile, pipeline.AggregatedUserInfo, pipeline.IsExpired)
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
		if rt.probe != nil && clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 8*time.Second)
			geo, hasGeo = rt.probe.LookupClientGeo(geoCtx, clientIP, cfCountry)
			geoCancel()
		}
		geo = mergeGeoForAnalytics(geo, cfGeo)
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
			rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
				tsMs,
				profileID, subName, shareID, shareRemark, logType, outcome, "",
				http.StatusOK,
				clientIP, clientUA, domain, targetFormat, refererHost, acceptLang,
				geo, durationMs, nodeCount,
			))
		}

		if writeAccessLog && rt.accessLogs != nil {
			persistMode := strings.ToLower(trimmedStr(settingsCopy, "accessLogPersistenceMode"))
			if persistMode == "" {
				persistMode = "light"
			}
			fpKey := fmt.Sprintf("%s|%s|%s|%s", clientIP, profileID, targetFormat, accessStatus)
			if rt.accessLogLimiter.Allow(persistMode, fpKey, accessStatus == "error") {
				geoCountry := strings.TrimSpace(geo.CountryCode)
				if geoCountry == "" {
					geoCountry = strings.TrimSpace(geo.Country)
				}
				geoISP := strings.TrimSpace(geo.ISP)
				if geoISP == "" {
					geoISP = strings.TrimSpace(geo.Org)
				}
				geoASN := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(geo.ASN)), "AS")

				succSources := sourceCount - failedSources
				if succSources < 0 {
					succSources = 0
				}

				entry := map[string]any{
					"id":              randomUUID(),
					"timestamp":       tsMs,
					"status":          accessStatus,
					"type":            logType,
					"token":           anonymizeLogToken(routeToken),
					"domain":          domain,
					"persistenceMode": persistMode,
					"profileId":       profileID,
					"profileName":     subName,
					"target":          targetFormat,
					"format":          targetFormat,
					"nodeCount":       nodeCount,
					"durationMs":      durationMs,
					"userAgent":       clientUA,
					"clientIp":        clientIP,
					"ip":              clientIP,
					"details": map[string]any{
						"duration":     durationMs,
						"totalNodes":   nodeCount,
						"sourceCount":  sourceCount,
						"successCount": succSources,
						"failCount":    failedSources,
					},
				}
				if shareID != "" {
					entry["shareId"] = shareID
					if shareRemark != "" {
						entry["shareRemark"] = shareRemark
					}
				}
				if hasGeo {
					entry["geoInfo"] = map[string]any{
						"country": geoCountry,
						"city":    displayCity,
						"isp":     geoISP,
						"asn":     geoASN,
					}
				}
				maxRows, maxAge := repo.ResolveAccessLogRetention(settingsCopy)
				_ = rt.accessLogs.AppendWithRetention(ctx, entry, maxRows, maxAge)
			}
		}

		if !shouldNotify {
			return
		}

		cst := time.FixedZone("UTC+8", 8*3600)
		nowStr := time.Now().In(cst).Format("2006-01-02 15:04:05")

		var htmlBuf strings.Builder
		var plainBuf strings.Builder
		htmlBuf.WriteString("🛰️ <b>订阅被访问</b>\n\n")
		htmlBuf.WriteString("<b>IP 地址:</b> <code>" + html.EscapeString(clientIP) + "</code>")
		plainBuf.WriteString("IP 地址: " + clientIP)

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
			html.EscapeString(domain),
			html.EscapeString(targetFormat),
			html.EscapeString(clientUA),
			html.EscapeString(subName),
			nodeCount,
			html.EscapeString(expireStatus),
			html.EscapeString(expireTime),
		))
		plainBuf.WriteString(fmt.Sprintf(
			"\n域名: %s\n请求格式: %s\n客户端: %s\n订阅组: %s\n节点数: %d\n状态: %s\n到期时间: %s",
			domain, targetFormat, clientUA, subName, nodeCount, expireStatus, expireTime,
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

		_ = rt.DispatchPanelNotification(ctx, settingsCopy, "subscription_access", "订阅被访问", htmlBuf.String(), plainBuf.String())
	})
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
	if !toBoolFlag(settingsMain["enableAccessLog"]) || (rt.accessLogs == nil && rt.analytics == nil) || !parseBoolOrDefault(settingsMain, "recordBlockedSubAccess", true) {
		return
	}
	if shouldSkipInternalAccessUA(ua) {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "blocked"
	}

	clientIP := strings.TrimSpace(clientIPSimple(r))
	if clientIP == "" {
		clientIP = "N/A"
	}
	cfGeo := extractTrustedCFGeo(r)
	cfCountry := cfGeo.CountryCode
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

	settingsCopy := cloneMap(settingsMain)
	tsMs := time.Now().UnixMilli()

	rt.submitAsyncTask(func(ctx context.Context) {
		persistMode := strings.ToLower(trimmedStr(settingsCopy, "accessLogPersistenceMode"))
		if persistMode == "" {
			persistMode = "light"
		}
		fpKey := fmt.Sprintf("blocked|%s|%s|%s|%s", clientIP, profileID, shareID, reason)
		if rt.blockedLogLimiter != nil && !rt.blockedLogLimiter.Allow(persistMode, fpKey) {
			return
		}

		geoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		var geo geoip.Info
		var hasGeo bool
		if rt.probe != nil && clientIP != "N/A" {
			geo, hasGeo = rt.probe.LookupCachedClientGeo(geoCtx, clientIP, cfCountry)
		}
		geo = mergeGeoForAnalytics(geo, cfGeo)
		if !hasGeo && geo.HasData() {
			hasGeo = true
		}
		displayCity := geoip.FormatCityDisplay(geo)

		if rt.analytics != nil {
			rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
				tsMs,
				profileID, profileName, shareID, shareRemark, logType, "blocked", reason,
				httpStatus,
				clientIP, clientUA, domain, targetFormat, refererHost, acceptLang,
				geo, 0, 0,
			))
		}
		if rt.accessLogs == nil {
			return
		}

		entry := map[string]any{
			"id":              randomUUID(),
			"timestamp":       tsMs,
			"status":          "blocked",
			"rejectReason":    reason,
			"httpStatus":      httpStatus,
			"type":            logType,
			"token":           anonymizeLogToken(routeToken),
			"domain":          domain,
			"persistenceMode": persistMode,
			"profileId":       profileID,
			"profileName":     profileName,
			"target":          targetFormat,
			"format":          targetFormat,
			"userAgent":       clientUA,
			"clientIp":        clientIP,
			"ip":              clientIP,
			"details": map[string]any{
				"rejectReason": reason,
				"httpStatus":   httpStatus,
			},
		}
		if shareID != "" {
			entry["shareId"] = shareID
			if shareRemark != "" {
				entry["shareRemark"] = shareRemark
			}
		}
		if refererHost != "" {
			entry["refererHost"] = refererHost
		}
		if acceptLang != "" {
			entry["language"] = acceptLang
		}
		if hasGeo {
			geoCountry := strings.TrimSpace(geo.CountryCode)
			if geoCountry == "" {
				geoCountry = strings.TrimSpace(geo.Country)
			}
			geoISP := strings.TrimSpace(geo.ISP)
			if geoISP == "" {
				geoISP = strings.TrimSpace(geo.Org)
			}
			geoASN := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(geo.ASN)), "AS")
			entry["geoInfo"] = map[string]any{
				"country": geoCountry,
				"city":    displayCity,
				"isp":     geoISP,
				"asn":     geoASN,
			}
		}
		maxRows, maxAge := repo.ResolveAccessLogRetention(settingsCopy)
		_ = rt.accessLogs.AppendWithRetention(ctx, entry, maxRows, maxAge)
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
	clientIP := strings.TrimSpace(clientIPSimple(r))
	if clientIP == "" {
		clientIP = "N/A"
	}
	cfGeo := extractTrustedCFGeo(r)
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
		if rt.probe != nil && clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 6*time.Second)
			geo, _ = rt.probe.LookupClientGeo(geoCtx, clientIP, cfGeo.CountryCode)
			geoCancel()
		}
		geo = mergeGeoForAnalytics(geo, cfGeo)

		rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
			tsMs,
			profileID, profileName, shareID, shareRemark, "portal", "allowed", "",
			http.StatusOK,
			clientIP, clientUA, domain, "portal", refererHost, acceptLang,
			geo, durationMs, nodeCount,
		))
	})
}

type builtSubscriptionPipeline struct {
	IsExpired             bool
	Nodes                 []string
	RealNodeCount         int
	SkippedAuthSelfHosted int
	ManualSources         []subscription.ManualProxySourceItem
	AggregatedUserInfo    map[string]int64
	SourceResults         []subscription.FetchSubscriptionResult
	ServedCache           bool
}

func isProfileExpired(profile map[string]any) bool {
	if expTime, ok := parseProfileExpiresAt(profile); ok {
		return !expTime.After(time.Now())
	}
	return false
}

func isBoundAgentUserInactive(u protocol.UserSpec, nowMs int64) (inactive bool, expiredOrExhausted bool) {
	expired := u.ExpiryTime > 0 && u.ExpiryTime <= nowMs
	exhausted := u.QuotaDisabled || (u.TotalGB > 0 && u.Up+u.Down >= u.TotalGB)
	return !u.Enable || expired || exhausted, expired || exhausted
}

func (rt *Router) isProfileOrBoundUserExpired(profile map[string]any) bool {
	return isProfileExpired(profile)
}

type subscriptionRequestIdentity struct {
	MemberID      string
	IsMemberShare bool // true when scoped to a concrete user
	FromShare     bool
	ShareKind     string
}

func shareKindOrEmpty(share *repo.ProfileShare) string {
	if share == nil {
		return ""
	}
	return share.ShareKind
}

// resolveRequestIdentity determines the effective proxy identity for a subscription request.
// Priority:
//   1. share != nil && share.MemberID != "" -> user-scoped share
//   2. share != nil && share.MemberID == "" -> anonymous temporary share (never injects hidden user credentials)
//   3. share == nil && profile.legacyBoundMemberId != "" -> legacy single-user profile compatibility
//   4. otherwise -> anonymous bare profile link / global myToken
func resolveRequestIdentity(profile map[string]any, share *repo.ProfileShare) subscriptionRequestIdentity {
	if share != nil {
		if mid := strings.TrimSpace(share.MemberID); mid != "" {
			return subscriptionRequestIdentity{
				MemberID:      mid,
				IsMemberShare: true,
				FromShare:     true,
				ShareKind:     share.ShareKind,
			}
		}
		return subscriptionRequestIdentity{
			MemberID:      "",
			IsMemberShare: false,
			FromShare:     true,
			ShareKind:     share.ShareKind,
		}
	}
	if profile != nil {
		if legacyMid := strings.TrimSpace(strVal(profile, "legacyBoundMemberId")); legacyMid != "" {
			return subscriptionRequestIdentity{
				MemberID:      legacyMid,
				IsMemberShare: true,
				FromShare:     false,
				ShareKind:     "",
			}
		}
	}
	return subscriptionRequestIdentity{
		MemberID:      "",
		IsMemberShare: false,
		FromShare:     false,
		ShareKind:     "",
	}
}

func (rt *Router) isRequestMemberInactive(identity subscriptionRequestIdentity) bool {
	if !identity.IsMemberShare || rt == nil || rt.master == nil {
		return false
	}
	u, ok := rt.master.GetUserSnapshot(identity.MemberID)
	if !ok {
		return true
	}
	inactive, _ := isBoundAgentUserInactive(u, time.Now().UnixMilli())
	return inactive
}

func profileUsesSelfHostedSource(p map[string]any) (protocol.ProfileSelfHostedSource, bool) {
	if p == nil {
		return protocol.ProfileSelfHostedSource{}, false
	}
	raw, exists := p["selfHostedSource"]
	if !exists || raw == nil {
		return protocol.ProfileSelfHostedSource{}, false
	}
	src, ok, err := protocol.ParseProfileSelfHostedSource(raw)
	if err != nil || !ok || !src.Enabled {
		return protocol.ProfileSelfHostedSource{}, false
	}
	return src, true
}

func (rt *Router) collectAndBuildSubscription(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
) builtSubscriptionPipeline {
	return rt.collectAndBuildSubscriptionWithIdentity(
		ctx,
		profile,
		settingsMain,
		searchParams,
		forceRefresh,
		resolveRequestIdentity(profile, nil),
	)
}

func (rt *Router) collectAndBuildSubscriptionWithIdentity(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
	identity subscriptionRequestIdentity,
) builtSubscriptionPipeline {
	nowMs := time.Now().UnixMilli()
	var aggInfo = make(map[string]int64)
	hasAggInfo := false
	isolateMemberUserInfo := false
	sawSelfHostedSource := false
	skippedAuthSelfHosted := 0
	var unlimitedUserSnapshot *protocol.UserSpec
	mergeStrategy := strings.ToLower(trimmedStr(settingsMain, "mergeExpireStrategy"))
	countedAgentUsers := make(map[string]struct{})
	mergeAgentUserInfo := func(u protocol.UserSpec) {
		if u.ID == "" {
			return
		}
		if _, seen := countedAgentUsers[u.ID]; seen {
			return
		}
		countedAgentUsers[u.ID] = struct{}{}
		hasAggInfo = true
		aggInfo["upload"] += u.Up
		aggInfo["download"] += u.Down
		aggInfo["total"] += u.TotalGB
		if u.ExpiryTime > 0 {
			expSec := u.ExpiryTime / 1000
			if aggInfo["expire"] == 0 {
				aggInfo["expire"] = expSec
			} else if mergeStrategy == "min" {
				if expSec < aggInfo["expire"] {
					aggInfo["expire"] = expSec
				}
			} else if expSec > aggInfo["expire"] {
				aggInfo["expire"] = expSec
			}
		}
	}

	// Enforce user UserInfo isolation & full-subscription block when a concrete user is inactive.
	if identity.IsMemberShare && rt.master != nil {
		u, uFound := rt.master.GetUserSnapshot(identity.MemberID)
		if uFound {
			if u.TotalGB > 0 || u.ExpiryTime > 0 {
				isolateMemberUserInfo = true
				hasAggInfo = true
				countedAgentUsers[u.ID] = struct{}{}
				aggInfo["upload"] = u.Up
				aggInfo["download"] = u.Down
				if u.TotalGB > 0 {
					aggInfo["total"] = u.TotalGB
				}
				if u.ExpiryTime > 0 {
					aggInfo["expire"] = u.ExpiryTime / 1000
				}
			} else {
				uCopy := u
				unlimitedUserSnapshot = &uCopy
			}
		}
		inactive := !uFound
		if uFound {
			inactive, _ = isBoundAgentUserInactive(u, nowMs)
		}
		if inactive {
			if !hasAggInfo && uFound {
				mergeAgentUserInfo(u)
			}
			var inactiveInfo map[string]int64
			if hasAggInfo {
				inactiveInfo = aggInfo
			}
			return builtSubscriptionPipeline{
				IsExpired:          true,
				Nodes:              []string{expiredProfileNodeURL},
				RealNodeCount:      0,
				AggregatedUserInfo: inactiveInfo,
			}
		}
	}

	if isProfileExpired(profile) {
		var expiredInfo map[string]int64
		if hasAggInfo {
			expiredInfo = aggInfo
		}
		return builtSubscriptionPipeline{
			IsExpired:          true,
			Nodes:              []string{expiredProfileNodeURL},
			RealNodeCount:      0,
			AggregatedUserInfo: expiredInfo,
		}
	}

	allResources, _ := rt.data.ListResources(ctx)
	allProfiles, _ := rt.data.ListProfiles(ctx)
	resourceMap := indexByID(allResources)
	profMap := indexByID(allProfiles)

	var remoteSubs []map[string]any
	type subOverride struct {
		Exclude   string
		Include   string
		Operators any
	}
	subOverridesByKey := make(map[string]subOverride)

	if profile == nil {
		// Global myToken mode: all enabled items
		for _, item := range allResources {
			enabled := true
			if b, ok := item["enabled"].(bool); ok {
				enabled = b
			}
			if !enabled {
				continue
			}
			if repo.IsRemoteSubscriptionRecord(item) {
				remoteSubs = append(remoteSubs, item)
			}
		}
	} else {
		visitedCollect := make(map[string]struct{})
		seenSub := make(map[string]struct{})
		var collectSubs func(p map[string]any, depth int)
		collectSubs = func(p map[string]any, depth int) {
			if p == nil || depth > 3 {
				return
			}
			pid := trimmedStr(p, "id")
			if pid != "" {
				if _, seen := visitedCollect[pid]; seen {
					return
				}
				visitedCollect[pid] = struct{}{}
			}
			if refs, ok := p["subscriptions"].([]any); ok {
				for _, ref := range refs {
					subID := ""
					var ov subOverride
					switch v := ref.(type) {
					case string:
						subID = strings.TrimSpace(v)
					case map[string]any:
						subID = trimmedStr(v, "id")
						ov = subOverride{
							Exclude:   trimmedStr(v, "exclude"),
							Include:   trimmedStr(v, "include"),
							Operators: v["operators"],
						}
					}
					if subID == "" {
						continue
					}
					sub := resourceMap[subID]
					if sub == nil {
						continue
					}
					enabled := true
					if b, ok := sub["enabled"].(bool); ok {
						enabled = b
					}
					if !enabled {
						continue
					}
					if _, dup := seenSub[subID]; !dup {
						seenSub[subID] = struct{}{}
						remoteSubs = append(remoteSubs, sub)
					}
					ovKey := pid + "::" + subID
					if _, exists := subOverridesByKey[ovKey]; !exists {
						subOverridesByKey[ovKey] = ov
					}
				}
			}
			if depth < 3 {
				if subProfs, ok := p["subProfiles"].([]any); ok {
					for _, spRef := range subProfs {
						spID := strings.TrimSpace(fmt.Sprint(spRef))
						if spID == "" {
							continue
						}
						child := profMap[spID]
						if child == nil || isProfileExpired(child) {
							continue
						}
						childEnabled := true
						if b, ok := child["enabled"].(bool); ok {
							childEnabled = b
						}
						if !childEnabled {
							continue
						}
						collectSubs(child, depth+1)
					}
				}
			}
		}
		collectSubs(profile, 0)
	}

	prefixCfg := resolveEffectivePrefixSettings(settingsMain, profile)
	enableManualPrefix := prefixCfg.EnableManualNodes
	manualPrefix := prefixCfg.ManualNodePrefix
	enableSubPrefix := prefixCfg.EnableSubscriptions
	prependTagName := prefixCfg.PrependTagName
	plusAsSpace := toBoolFlag(settingsMain["plusAsSpace"])
	skipTransform := searchParams["__skipTransform"] == "1"

	cacheTTL := subscription.ShortCacheTTL
	if mins := resolveFetchMinIntervalMinutes(profile, settingsMain); mins > 0 {
		if d := time.Duration(mins) * time.Minute; d > cacheTTL {
			cacheTTL = d
		}
	}
	policy := rt.getOutboundPolicy()
	fetchResults := subscription.FetchSubscriptionsConcurrent(ctx, rt.cache, rt.data, remoteSubs, subscription.FetchSubscriptionOptions{
		CacheTTL:            cacheTTL,
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		ForceRefresh:        forceRefresh,
		PersistRuntime:      true,
		AllowPrivate: policy.AllowPrivate,
		Transport:           policy.Transport,
	})
	fetchBySubID := make(map[string]subscription.FetchSubscriptionResult, len(remoteSubs))
	for idx, sub := range remoteSubs {
		if idx < len(fetchResults) {
			fetchBySubID[trimmedStr(sub, "id")] = fetchResults[idx]
		}
	}

	servedCache := false
	var allManualSources []subscription.ManualProxySourceItem

	buildManualNodeURL := func(mn map[string]any, isFromChild bool) (string, bool) {
		rawURL := trimmedStr(mn, "url")
		if rawURL == "" {
			return "", false
		}
		if plusAsSpace {
			rawURL = applyPlusAsSpaceToManualURL(rawURL)
		}
		nodeName := trimmedStr(mn, "name")
		if nodeName != "" {
			rawURL = core.SetNodeName(rawURL, nodeName)
		}
		isManual := true
		enabled := true
		if b, ok := mn["enabled"].(bool); ok {
			enabled = b
		}
		allManualSources = append(allManualSources, subscription.ManualProxySourceItem{
			URL:              rawURL,
			Name:             nodeName,
			Enabled:          &enabled,
			IsFromSubProfile: isFromChild,
			IsManualNode:     &isManual,
		})
		if enableManualPrefix && manualPrefix != "" {
			rawURL = core.PrependNodeName(rawURL, manualPrefix)
		}
		if prependTagName {
			if tag := firstTag(mn); tag != "" {
				rawURL = core.PrependNodeName(rawURL, tag)
			}
		}
		return rawURL, true
	}

	processRemoteSub := func(sub map[string]any, ownerPID string) []string {
		subID := trimmedStr(sub, "id")
		res, ok := fetchBySubID[subID]
		if !ok || !res.Success {
			return nil
		}
		if res.FromCache {
			servedCache = true
		}
		subNodes := append([]string(nil), res.Nodes...)

		// 1. Disabled nodes filter (URL or extracted / parsed name)
		if disabledSet := toStringSet(sub["disabledNodes"]); len(disabledSet) > 0 {
			kept := make([]string, 0, len(subNodes))
			for _, u := range subNodes {
				if _, disabled := disabledSet[u]; disabled {
					continue
				}
				nameDisabled := false
				for _, nm := range extractNodeMatchNames(u) {
					if _, d := disabledSet[nm]; d {
						nameDisabled = true
						break
					}
				}
				if !nameDisabled {
					kept = append(kept, u)
				}
			}
			subNodes = kept
		}

		ov := subOverridesByKey[ownerPID+"::"+subID]
		subName := trimmedStr(sub, "name")
		if subName == "" {
			subName = res.DetectedName
		}

		// 2. Operators before per-sub exclude/include
		opsRaw := sub["operators"]
		if hasNonEmptyOperators(ov.Operators) {
			opsRaw = ov.Operators
		}
		if !skipTransform {
			subNodes = applyOperators(subNodes, opsRaw, &core.OperatorContext{
				SubName: subName,
			})
		}

		// 3. Per-sub exclude / include (respecting profile item overrides)
		excl := trimmedStr(sub, "exclude")
		if ov.Exclude != "" {
			excl = ov.Exclude
		}
		if excl != "" {
			subNodes = core.ApplyFilterRules(subNodes, excl)
		}
		incl := trimmedStr(sub, "include")
		if ov.Include != "" {
			incl = ov.Include
		}
		if incl != "" {
			rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
			subNodes = core.FilterNodes(subNodes, rs, true)
		}

		if enableSubPrefix && subName != "" {
			for i, u := range subNodes {
				subNodes[i] = core.PrependNodeName(u, subName)
			}
		}
		if prependTagName {
			if tag := firstTag(sub); tag != "" {
				for i, u := range subNodes {
					subNodes[i] = core.PrependNodeName(u, tag)
				}
			}
		}

		if !isolateMemberUserInfo && len(res.UserInfo) > 0 {
			if !toBoolFlag(sub["excludeTraffic"]) {
				hasAggInfo = true
				aggInfo["upload"] += res.UserInfo["upload"]
				aggInfo["download"] += res.UserInfo["download"]
				aggInfo["total"] += res.UserInfo["total"]
			}
			if exp := res.UserInfo["expire"]; exp > 0 {
				hasAggInfo = true
				if aggInfo["expire"] == 0 {
					aggInfo["expire"] = exp
				} else if mergeStrategy == "min" {
					if exp < aggInfo["expire"] {
						aggInfo["expire"] = exp
					}
				} else if exp > aggInfo["expire"] {
					aggInfo["expire"] = exp
				}
			}
		}
		return subNodes
	}

	var combinedNodes []string
	if profile == nil {
		for _, item := range allResources {
			enabled := true
			if b, ok := item["enabled"].(bool); ok {
				enabled = b
			}
			if !enabled {
				continue
			}
			if repo.IsManualNodeRecord(item) {
				if u, ok := buildManualNodeURL(item, false); ok {
					combinedNodes = append(combinedNodes, u)
				}
			}
		}
		for _, sub := range remoteSubs {
			combinedNodes = append(combinedNodes, processRemoteSub(sub, "")...)
		}
	} else {
		visitedWalk := make(map[string]struct{})
		emittedSub := make(map[string]struct{})
		emittedNode := make(map[string]struct{})

		var assembleProfile func(p map[string]any, depth int, isChild bool) []string
		assembleProfile = func(p map[string]any, depth int, isChild bool) []string {
			if p == nil || depth > 3 {
				return nil
			}
			pid := trimmedStr(p, "id")
			if pid != "" {
				if _, seen := visitedWalk[pid]; seen {
					return nil
				}
				visitedWalk[pid] = struct{}{}
			}
			var scopeNodes []string

			// Source 1: dynamic self-hosted source evaluated with request identity (anonymous emits clientless only).
			shSrc, hasSelfHosted := profileUsesSelfHostedSource(p)
			if hasSelfHosted && rt.master != nil {
				sawSelfHostedSource = true
				shRes, shErr := rt.master.ResolveProfileNodesForMember(ctx, shSrc, identity.MemberID)
				if shErr == nil {
					skippedAuthSelfHosted += shRes.SkippedAuthRequired
					if !shRes.MemberInactive {
						for _, shNode := range shRes.Nodes {
							if _, dup := emittedNode[shNode.Key]; dup {
								continue
							}
							emittedNode[shNode.Key] = struct{}{}
							synthNode := map[string]any{
								"name":    shNode.Name,
								"url":     shNode.URL,
								"enabled": true,
							}
							if uStr, ok := buildManualNodeURL(synthNode, isChild); ok {
								scopeNodes = append(scopeNodes, uStr)
							}
						}
					}
				}
			}

			if refs, ok := p["manualNodes"].([]any); ok {
				for _, ref := range refs {
					nid := strings.TrimSpace(fmt.Sprint(ref))
					if nid == "" {
						continue
					}
					if _, dup := emittedNode[nid]; dup {
						continue
					}
					node := resourceMap[nid]
					if node == nil {
						continue
					}
					enabled := true
					if b, ok := node["enabled"].(bool); ok {
						enabled = b
					}
					if !enabled {
						continue
					}
					emittedNode[nid] = struct{}{}
					if u, ok := buildManualNodeURL(node, isChild); ok {
						scopeNodes = append(scopeNodes, u)
					}
				}
			}

			if refs, ok := p["subscriptions"].([]any); ok {
				for _, ref := range refs {
					subID := ""
					switch v := ref.(type) {
					case string:
						subID = strings.TrimSpace(v)
					case map[string]any:
						subID = trimmedStr(v, "id")
					}
					if subID == "" {
						continue
					}
					if _, dup := emittedSub[subID]; dup {
						continue
					}
					sub := resourceMap[subID]
					if sub == nil {
						continue
					}
					enabled := true
					if b, ok := sub["enabled"].(bool); ok {
						enabled = b
					}
					if !enabled {
						continue
					}
					emittedSub[subID] = struct{}{}
					scopeNodes = append(scopeNodes, processRemoteSub(sub, pid)...)
				}
			}

			if depth < 3 {
				if subProfs, ok := p["subProfiles"].([]any); ok {
					for _, spRef := range subProfs {
						spID := strings.TrimSpace(fmt.Sprint(spRef))
						if spID == "" {
							continue
						}
						child := profMap[spID]
						if child == nil || isProfileExpired(child) {
							continue
						}
						childEnabled := true
						if b, ok := child["enabled"].(bool); ok {
							childEnabled = b
						}
						if !childEnabled {
							continue
						}
						scopeNodes = append(scopeNodes, assembleProfile(child, depth+1, true)...)
					}
				}
			}

			if isChild && len(scopeNodes) > 0 {
				scopeNodes = dedupStringSlice(scopeNodes, false)
				if !skipTransform {
					scopeNodes = applyOperators(scopeNodes, p["operators"], &core.OperatorContext{})
				}
				if excl := trimmedStr(p, "exclude"); excl != "" {
					scopeNodes = core.ApplyFilterRules(scopeNodes, excl)
				}
				if incl := trimmedStr(p, "include"); incl != "" {
					rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
					scopeNodes = core.FilterNodes(scopeNodes, rs, true)
				}
			}
			return scopeNodes
		}

		combinedNodes = assembleProfile(profile, 0, false)
	}

	combinedNodes = dedupStringSlice(combinedNodes, false)

	// Profile-level / global operators + ?rename=
	if !skipTransform {
		var opsRaw any
		if profile != nil {
			opsRaw = profile["operators"]
		}
		if !hasNonEmptyOperators(opsRaw) {
			opsRaw = settingsMain["defaultOperators"]
		}
		combinedNodes = applyOperators(combinedNodes, opsRaw, &core.OperatorContext{})
		if renameOp := parseRenameQueryToOperator(searchParams["rename"]); renameOp != nil {
			combinedNodes = core.RunOperatorChain(combinedNodes, []core.OperatorRule{*renameOp}, &core.OperatorContext{})
		}
	}

	// Profile and global exclude / include rules
	if profile != nil {
		if pExcl := trimmedStr(profile, "exclude"); pExcl != "" {
			combinedNodes = core.ApplyFilterRules(combinedNodes, pExcl)
		}
		if pIncl := trimmedStr(profile, "include"); pIncl != "" {
			rs := core.BuildRuleSet(strings.Split(pIncl, "\n"), false)
			combinedNodes = core.FilterNodes(combinedNodes, rs, true)
		}
	}
	if gExcl := trimmedStr(settingsMain, "exclude"); gExcl != "" {
		combinedNodes = core.ApplyFilterRules(combinedNodes, gExcl)
	}
	if gIncl := trimmedStr(settingsMain, "include"); gIncl != "" {
		rs := core.BuildRuleSet(strings.Split(gIncl, "\n"), false)
		combinedNodes = core.FilterNodes(combinedNodes, rs, true)
	}

	// Query param include / exclude overrides
	if qExcl := strings.TrimSpace(searchParams["exclude"]); qExcl != "" {
		combinedNodes = core.ApplyFilterRules(combinedNodes, qExcl)
	}
	if qIncl := strings.TrimSpace(searchParams["include"]); qIncl != "" {
		rs := core.BuildRuleSet(strings.Split(qIncl, "\n"), false)
		combinedNodes = core.FilterNodes(combinedNodes, rs, true)
	}

	realCount := 0
	for _, n := range combinedNodes {
		if subscription.IsRealProxyURL(n) {
			realCount++
		}
	}

	// For unlimited/non-expiring users on pure self-hosted profiles (no airport UserInfo aggregated),
	// emit the user's own traffic counters cleanly.
	if !isolateMemberUserInfo && !hasAggInfo && sawSelfHostedSource && unlimitedUserSnapshot != nil {
		mergeAgentUserInfo(*unlimitedUserSnapshot)
	}

	if expTime, ok := parseProfileExpiresAt(profile); ok {
		pExp := expTime.Unix()
		if aggInfo["expire"] == 0 || pExp < aggInfo["expire"] {
			aggInfo["expire"] = pExp
		}
		hasAggInfo = true
	}

	var finalInfo map[string]int64
	if hasAggInfo {
		finalInfo = aggInfo
	}
	if toBoolFlag(settingsMain["enableTrafficNode"]) && len(finalInfo) > 0 {
		if infoNodes := buildTrafficInfoNodes(finalInfo); len(infoNodes) > 0 {
			combinedNodes = append(infoNodes, combinedNodes...)
		}
	}
	return builtSubscriptionPipeline{
		Nodes:                 combinedNodes,
		RealNodeCount:         realCount,
		SkippedAuthSelfHosted: skippedAuthSelfHosted,
		ManualSources:         allManualSources,
		AggregatedUserInfo:    finalInfo,
		SourceResults:         fetchResults,
		ServedCache:           servedCache,
	}
}
