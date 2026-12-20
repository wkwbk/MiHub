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
			succSources := sourceCount - failedSources
			if succSources < 0 {
				succSources = 0
			}
			rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
				tsMs,
				profileID, subName, shareID, shareRemark, logType, outcome, "",
				http.StatusOK,
				clientIP, clientUA, domain, targetFormat, refererHost, acceptLang,
				geo, durationMs, nodeCount, sourceCount, succSources, failedSources,
			))
		}
		_ = routeToken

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

	tsMs := time.Now().UnixMilli()

	rt.submitAsyncTask(func(ctx context.Context) {
		fpKey := fmt.Sprintf("blocked|%s|%s|%s|%s", clientIP, profileID, shareID, reason)
		if rt.blockedLogLimiter != nil && !allowBlockedAccessLog(rt.blockedLogLimiter, fpKey) {
			return
		}

		geoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		var geo geoip.Info
		if rt.probe != nil && clientIP != "N/A" {
			geo, _ = rt.probe.LookupCachedClientGeo(geoCtx, clientIP, cfCountry)
		}
		geo = mergeGeoForAnalytics(geo, cfGeo)

		rt.submitAnalyticsEvent(buildAnalyticsEventFromContext(
			tsMs,
			profileID, profileName, shareID, shareRemark, logType, "blocked", reason,
			httpStatus,
			clientIP, clientUA, domain, targetFormat, refererHost, acceptLang,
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
			geo, durationMs, nodeCount, 0, 0, 0,
		))
	})
}

type builtSubscriptionPipeline struct {
	IsExpired             bool
	Nodes                 []string
	NodeIRs               []*core.NodeIR
	ClashProxyProviders   []subscription.ClashProxyProviderSpec
	RealNodeCount         int
	SkippedAuthSelfHosted int
	ManualSources         []subscription.ManualProxySourceItem
	AggregatedUserInfo    map[string]int64
	SourceResults         []subscription.FetchSubscriptionResult
	ServedCache           bool
	ServedStale           bool
}

func isClashProxyProviderSub(sub map[string]any) bool {
	return sub != nil && toBoolFlag(sub["clashProxyProvider"]) && !repo.IsLocalSubscriptionRecord(sub) && trimmedStr(sub, "url") != ""
}

func buildClashProxyProviderSpec(sub map[string]any, prefixCfg effectivePrefixSettings) subscription.ClashProxyProviderSpec {
	subID := trimmedStr(sub, "id")
	subName := trimmedStr(sub, "name")
	if subName == "" {
		subName = trimmedStr(sub, "detectedName")
	}
	if subName == "" {
		subName = subID
	}
	var prefixParts []string
	if prefixCfg.PrependTagName {
		if tag := firstTag(sub); tag != "" {
			prefixParts = append(prefixParts, tag)
		}
	}
	if prefixCfg.EnableSubscriptions && subName != "" {
		prefixParts = append(prefixParts, subName)
	}
	prefix := ""
	if len(prefixParts) > 0 {
		prefix = strings.Join(prefixParts, " | ") + " | "
	}
	return subscription.ClashProxyProviderSpec{
		ID:            subID,
		Name:          subName,
		URL:           trimmedStr(sub, "url"),
		UserAgent:     trimmedStr(sub, "customUserAgent"),
		CustomHeaders: repo.SanitizeCustomHeaders(sub["customHeaders"]),
		Prefix:        prefix,
	}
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

type subscriptionRequestIdentity struct {
	MemberID      string
	IsMemberShare bool // true when scoped to a concrete user
	FromShare     bool
	ShareKind     string
}

// resolveRequestIdentity determines the effective proxy identity for a subscription request.
// Priority:
//  1. share != nil && share.MemberID != "" -> user-scoped share
//  2. share != nil && share.MemberID == "" -> anonymous temporary share (never injects hidden user credentials)
//  3. otherwise -> anonymous bare profile link / global myToken
func resolveRequestIdentity(share *repo.ProfileShare) subscriptionRequestIdentity {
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

func (rt *Router) newOperatorContext(ctx context.Context, subName string) *core.OperatorContext {
	opCtx := &core.OperatorContext{
		SubName: subName,
	}
	if rt != nil && rt.probe != nil {
		opCtx.ResolveDomains = func(domains []string, provider string, ipType string) map[string]string {
			return rt.probe.ResolveDomainsBatch(ctx, domains, provider, ipType)
		}
	}
	return opCtx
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
		resolveRequestIdentity(nil),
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
				NodeIRs:            core.ExtractNodeIRs(expiredProfileNodeURL),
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
			NodeIRs:            core.ExtractNodeIRs(expiredProfileNodeURL),
			RealNodeCount:      0,
			AggregatedUserInfo: expiredInfo,
		}
	}

	var allResources []map[string]any
	var resourceMap map[string]map[string]any
	var profMap map[string]map[string]any
	if catalog, err := rt.data.GetSubscriptionCatalog(ctx); err == nil && catalog != nil {
		allResources = catalog.Resources
		resourceMap = catalog.ResourceByID
		profMap = catalog.ProfileByID
	} else {
		resourceMap = map[string]map[string]any{}
		profMap = map[string]map[string]any{}
	}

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
			if repo.IsSubscriptionRecord(item) && !isClashProxyProviderSub(item) {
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
						if !isClashProxyProviderSub(sub) {
							remoteSubs = append(remoteSubs, sub)
						}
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
		CacheTTL:           cacheTTL,
		InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
		ForceRefresh:       forceRefresh,
		PersistRuntime:     true,
		AllowPrivate:       policy.AllowPrivate,
		Transport:          policy.Transport,
	})
	fetchBySubID := make(map[string]subscription.FetchSubscriptionResult, len(remoteSubs))
	for idx, sub := range remoteSubs {
		if idx < len(fetchResults) {
			fetchBySubID[trimmedStr(sub, "id")] = fetchResults[idx]
		}
	}

	servedCache := false
	servedStale := false
	var allManualSources []subscription.ManualProxySourceItem

	buildManualNodeIR := func(mn map[string]any, isFromChild bool) (*core.NodeIR, bool) {
		var ir *core.NodeIR
		nodeName := trimmedStr(mn, "name")
		isManual := true
		enabled := true
		if b, ok := mn["enabled"].(bool); ok {
			enabled = b
		}

		if repo.IsRawConfigManualNode(mn) {
			rawFmt := strings.ToLower(trimmedStr(mn, "rawFormat"))
			rawCfg, _ := mn["rawConfig"].(map[string]any)
			switch rawFmt {
			case "clash":
				ir = core.ClashProxyToNodeIR(rawCfg, core.ParseNodeIROptions{ExtractMetadata: true})
			case "singbox-endpoint":
				ir = core.SingboxObjectToNodeIR(rawCfg, true)
			case "singbox-outbound":
				ir = core.SingboxObjectToNodeIR(rawCfg, false)
			}
			if ir == nil {
				return nil, false
			}
			if nodeName != "" {
				ir = core.SetNodeIRName(ir, nodeName)
			}
			if ir.SourceURL != "" && plusAsSpace {
				ir.SourceURL = applyPlusAsSpaceToManualURL(ir.SourceURL)
			}
		} else {
			rawURL := trimmedStr(mn, "url")
			if rawURL == "" {
				return nil, false
			}
			if plusAsSpace {
				rawURL = applyPlusAsSpaceToManualURL(rawURL)
			}
			if nodeName != "" {
				rawURL = core.SetNodeName(rawURL, nodeName)
			}
			ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{ExtractMetadata: true, Validate: core.BoolPtr(false)})
			if ir == nil {
				return nil, false
			}
			ir.SourceURL = rawURL
		}

		if ir.SourceURL != "" {
			allManualSources = append(allManualSources, subscription.ManualProxySourceItem{
				URL:              ir.SourceURL,
				Name:             ir.Name,
				Enabled:          &enabled,
				IsFromSubProfile: isFromChild,
				IsManualNode:     &isManual,
			})
		}
		if enableManualPrefix && manualPrefix != "" {
			ir = core.PrependNodeIRName(ir, manualPrefix)
		}
		if prependTagName {
			if tag := firstTag(mn); tag != "" {
				ir = core.PrependNodeIRName(ir, tag)
			}
		}
		return ir, true
	}

	processSubNodes := func(sub map[string]any, ownerPID string) []*core.NodeIR {
		subID := trimmedStr(sub, "id")
		res, ok := fetchBySubID[subID]
		if !ok || !res.Success {
			return nil
		}
		if res.FromCache {
			servedCache = true
		}
		if res.StaleRevalidating {
			servedStale = true
		}
		subNodes := make([]*core.NodeIR, 0, len(res.NodeIRs))
		for _, ir := range res.NodeIRs {
			if ir != nil {
				subNodes = append(subNodes, core.CloneNodeIR(ir))
			}
		}

		// 1. Disabled nodes filter (SourceURL, Name, or extracted match names)
		if disabledSet := toStringSet(sub["disabledNodes"]); len(disabledSet) > 0 {
			kept := make([]*core.NodeIR, 0, len(subNodes))
			for _, ir := range subNodes {
				if ir.SourceURL != "" {
					if _, disabled := disabledSet[ir.SourceURL]; disabled {
						continue
					}
				}
				if _, disabled := disabledSet[ir.Name]; disabled {
					continue
				}
				nameDisabled := false
				if ir.SourceURL != "" {
					for _, nm := range extractNodeMatchNames(ir.SourceURL) {
						if _, d := disabledSet[nm]; d {
							nameDisabled = true
							break
						}
					}
				}
				if !nameDisabled {
					kept = append(kept, ir)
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
			subNodes = applyOperatorsIR(subNodes, opsRaw, rt.newOperatorContext(ctx, subName))
		}

		// 3. Per-sub exclude / include (respecting profile item overrides)
		excl := trimmedStr(sub, "exclude")
		if ov.Exclude != "" {
			excl = ov.Exclude
		}
		if excl != "" {
			subNodes = core.ApplyFilterRulesIR(subNodes, excl)
		}
		incl := trimmedStr(sub, "include")
		if ov.Include != "" {
			incl = ov.Include
		}
		if incl != "" {
			rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
			subNodes = core.FilterNodesIR(subNodes, rs, true)
		}

		if enableSubPrefix && subName != "" {
			for i, ir := range subNodes {
				subNodes[i] = core.PrependNodeIRName(ir, subName)
			}
		}
		if prependTagName {
			if tag := firstTag(sub); tag != "" {
				for i, ir := range subNodes {
					subNodes[i] = core.PrependNodeIRName(ir, tag)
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

	var combinedIRs []*core.NodeIR
	var clashProviders []subscription.ClashProxyProviderSpec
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
				if ir, ok := buildManualNodeIR(item, false); ok {
					combinedIRs = append(combinedIRs, ir)
				}
			} else if repo.IsSubscriptionRecord(item) && isClashProxyProviderSub(item) {
				clashProviders = append(clashProviders, buildClashProxyProviderSpec(item, prefixCfg))
			}
		}
		for _, sub := range remoteSubs {
			combinedIRs = append(combinedIRs, processSubNodes(sub, "")...)
		}
	} else {
		visitedWalk := make(map[string]struct{})
		emittedSub := make(map[string]struct{})
		emittedNode := make(map[string]struct{})

		var assembleProfile func(p map[string]any, depth int, isChild bool) []*core.NodeIR
		assembleProfile = func(p map[string]any, depth int, isChild bool) []*core.NodeIR {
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
			var scopeNodes []*core.NodeIR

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
							if ir, ok := buildManualNodeIR(synthNode, isChild); ok {
								scopeNodes = append(scopeNodes, ir)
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
					if ir, ok := buildManualNodeIR(node, isChild); ok {
						scopeNodes = append(scopeNodes, ir)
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
					if isClashProxyProviderSub(sub) {
						clashProviders = append(clashProviders, buildClashProxyProviderSpec(sub, prefixCfg))
					} else {
						scopeNodes = append(scopeNodes, processSubNodes(sub, pid)...)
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
						scopeNodes = append(scopeNodes, assembleProfile(child, depth+1, true)...)
					}
				}
			}

			if isChild && len(scopeNodes) > 0 {
				scopeNodes = core.DedupNodeIRs(scopeNodes)
				if !skipTransform {
					scopeNodes = applyOperatorsIR(scopeNodes, p["operators"], rt.newOperatorContext(ctx, ""))
				}
				if excl := trimmedStr(p, "exclude"); excl != "" {
					scopeNodes = core.ApplyFilterRulesIR(scopeNodes, excl)
				}
				if incl := trimmedStr(p, "include"); incl != "" {
					rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
					scopeNodes = core.FilterNodesIR(scopeNodes, rs, true)
				}
			}
			return scopeNodes
		}

		combinedIRs = assembleProfile(profile, 0, false)
	}

	combinedIRs = core.DedupNodeIRs(combinedIRs)

	// Profile-level / global operators + ?rename=
	if !skipTransform {
		var opsRaw any
		if profile != nil {
			opsRaw = profile["operators"]
		}
		if !hasNonEmptyOperators(opsRaw) {
			opsRaw = settingsMain["defaultOperators"]
		}
		combinedIRs = applyOperatorsIR(combinedIRs, opsRaw, rt.newOperatorContext(ctx, ""))
		if renameOp := parseRenameQueryToOperator(searchParams["rename"]); renameOp != nil {
			combinedIRs = core.RunOperatorChainIR(combinedIRs, []core.OperatorRule{*renameOp}, &core.OperatorContext{})
		}
	}

	// Profile and global exclude / include rules
	if profile != nil {
		if pExcl := trimmedStr(profile, "exclude"); pExcl != "" {
			combinedIRs = core.ApplyFilterRulesIR(combinedIRs, pExcl)
		}
		if pIncl := trimmedStr(profile, "include"); pIncl != "" {
			rs := core.BuildRuleSet(strings.Split(pIncl, "\n"), false)
			combinedIRs = core.FilterNodesIR(combinedIRs, rs, true)
		}
	}
	if gExcl := trimmedStr(settingsMain, "exclude"); gExcl != "" {
		combinedIRs = core.ApplyFilterRulesIR(combinedIRs, gExcl)
	}
	if gIncl := trimmedStr(settingsMain, "include"); gIncl != "" {
		rs := core.BuildRuleSet(strings.Split(gIncl, "\n"), false)
		combinedIRs = core.FilterNodesIR(combinedIRs, rs, true)
	}

	// Query param include / exclude overrides
	if qExcl := strings.TrimSpace(searchParams["exclude"]); qExcl != "" {
		combinedIRs = core.ApplyFilterRulesIR(combinedIRs, qExcl)
	}
	if qIncl := strings.TrimSpace(searchParams["include"]); qIncl != "" {
		rs := core.BuildRuleSet(strings.Split(qIncl, "\n"), false)
		combinedIRs = core.FilterNodesIR(combinedIRs, rs, true)
	}

	realCount := 0
	for _, ir := range combinedIRs {
		if subscription.IsRealProxyNodeIR(ir) {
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
			infoIRs := make([]*core.NodeIR, 0, len(infoNodes))
			for _, u := range infoNodes {
				if ir := core.ParseURLToNodeIRRaw(u); ir != nil {
					ir.SourceURL = u
					infoIRs = append(infoIRs, ir)
				}
			}
			combinedIRs = append(infoIRs, combinedIRs...)
		}
	}
	combinedNodes := subscription.NodeIRsToURIs(combinedIRs)
	return builtSubscriptionPipeline{
		Nodes:                 combinedNodes,
		NodeIRs:               combinedIRs,
		ClashProxyProviders:   clashProviders,
		RealNodeCount:         realCount,
		SkippedAuthSelfHosted: skippedAuthSelfHosted,
		ManualSources:         allManualSources,
		AggregatedUserInfo:    finalInfo,
		SourceResults:         fetchResults,
		ServedCache:           servedCache,
		ServedStale:           servedStale,
	}
}
