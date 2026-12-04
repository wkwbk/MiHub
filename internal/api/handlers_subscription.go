package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/webui"
)

const (
	virtualInfoNodeBase   = "trojan://00000000-0000-0000-0000-000000000000@127.0.0.1:443#"
	expiredProfileNodeURL = virtualInfoNodeBase + "%E6%82%A8%E7%9A%84%E8%AE%A2%E9%98%85%E5%B7%B2%E5%88%B0%E6%9C%9F"
)

type subRouteMatch struct {
	matched    bool
	isProfile  bool
	identifier string
	filename   string
}

func normalizeSubPathSegment(raw any, fallback string) string {
	s, _ := raw.(string)
	trimmed := strings.Trim(strings.TrimSpace(s), "/")
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func matchSubscriptionRoute(reqPath string, settingsMain map[string]any) subRouteMatch {
	rawTrim := strings.Trim(reqPath, "/")
	if rawTrim == "" {
		return subRouteMatch{}
	}
	segs := strings.Split(rawTrim, "/")
	for i := range segs {
		if dec, err := url.PathUnescape(segs[i]); err == nil {
			segs[i] = dec
		}
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	myToken := trimmedStr(settingsMain, "myToken")

	// Global subscription: /{myToken} or /{myToken}/{name}.conf
	if myToken != "" && myToken != "auto" {
		if len(segs) == 1 && segs[0] == myToken {
			return subRouteMatch{matched: true, isProfile: false, identifier: myToken}
		}
		if len(segs) == 2 && segs[0] == myToken && strings.HasSuffix(strings.ToLower(segs[1]), ".conf") {
			return subRouteMatch{matched: true, isProfile: false, identifier: myToken, filename: segs[1]}
		}
	}

	// Profile subscription: /{subPath}/{identifier} or /{subPath}/{identifier}/{name}.conf
	if segs[0] == subPath || segs[0] == "sub" {
		if len(segs) == 2 && segs[1] != "" {
			return subRouteMatch{matched: true, isProfile: true, identifier: segs[1]}
		}
		if len(segs) == 3 && segs[1] != "" && segs[1] != "profiles" && strings.HasSuffix(strings.ToLower(segs[2]), ".conf") {
			return subRouteMatch{matched: true, isProfile: true, identifier: segs[1], filename: segs[2]}
		}
	}

	return subRouteMatch{}
}

func (rt *Router) tryHandleSubscriptionRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		return false
	}
	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		settingsMain = map[string]any{}
	}
	match := matchSubscriptionRoute(r.URL.Path, settingsMain)
	if !match.matched {
		return false
	}
	rt.serveSubscription(w, r, settingsMain, match)
	return true
}

func (rt *Router) serveSubscription(w http.ResponseWriter, r *http.Request, settingsMain map[string]any, match subRouteMatch) {
	ua := r.Header.Get("User-Agent")
	blockCrawlers := boolDefaultTrue(settingsMain, "blockCrawlerSubAccess")
	if blockCrawlers && subscription.IsCrawlerOrImAgent(ua) {
		disguise, _ := settingsMain["disguise"].(map[string]any)
		WriteDisguiseBlockedResponse(w, r, disguise)
		return
	}

	var profile map[string]any
	if match.isProfile {
		p, found, err := rt.data.GetPublicProfileByIdentifier(r.Context(), match.identifier)
		if err != nil || !found || p == nil {
			disguise, _ := settingsMain["disguise"].(map[string]any)
			WriteDisguiseBlockedResponse(w, r, disguise)
			return
		}
		if b, ok := p["enabled"].(bool); ok && !b {
			disguise, _ := settingsMain["disguise"].(map[string]any)
			WriteDisguiseBlockedResponse(w, r, disguise)
			return
		}
		profile = p
	}

	q := r.URL.Query()
	searchParams := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 {
			searchParams[strings.ToLower(k)] = vals[0]
		} else {
			searchParams[strings.ToLower(k)] = ""
		}
	}

	forceRaw := searchParams["raw"] == "1" || searchParams["raw"] == "true" ||
		searchParams["target"] != "" || searchParams["flag"] != ""
	if !forceRaw {
		for _, k := range []string{"clash", "singbox", "surge", "loon", "base64", "v2ray", "trojan", "quanx", "egern", "shadowrocket", "nodes"} {
			if _, ok := searchParams[k]; ok {
				forceRaw = true
				break
			}
		}
	}

	// Browser access policy & Portal resolution
	if subscription.IsBrowserAgent(ua) && !forceRaw {
		allowBrowser := boolDefaultTrue(settingsMain, "allowBrowserSubAccess")
		if !allowBrowser {
			disguise, _ := settingsMain["disguise"].(map[string]any)
			WriteDisguiseBlockedResponse(w, r, disguise)
			return
		}

		portalMode := strings.ToLower(trimmedStr(settingsMain, "subPortalMode"))
		if profile != nil {
			if pm := strings.ToLower(trimmedStr(profile, "portalMode")); pm != "" && pm != "inherit" {
				portalMode = pm
			}
		}
		if portalMode == "" {
			portalMode = "portal"
		}

		if portalMode == "redirect" {
			redir := trimmedStr(profile, "portalRedirectUrl")
			if redir == "" {
				redir = trimmedStr(settingsMain, "subPortalRedirectUrl")
			}
			if repo.IsValidHTTPURL(redir) {
				w.Header().Set("Cache-Control", "no-store, no-cache")
				w.Header().Set("X-MiHub-Mode", "subscription-portal-redirect")
				http.Redirect(w, r, redir, http.StatusFound)
				return
			}
		}

		if portalMode == "portal" {
			pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, searchParams, false)
			rt.writePortalHTML(w, r, profile, settingsMain, pipeline)
			return
		}
	}

	targetFormat := subscription.DetermineTargetFormat(ua, searchParams)
	if profile != nil {
		if t := trimmedStr(profile, "target"); t != "" && searchParams["target"] == "" && searchParams["flag"] == "" {
			targetFormat = subscription.DetermineTargetFormat(ua, mergeParamTarget(searchParams, t))
		}
	}

	// Fetch cooldown guard (subFetchMinInterval / fetchMinInterval is in minutes)
	forceRefresh := searchParams["refresh"] == "1" || searchParams["refresh"] == "true" || searchParams["nocache"] == "1"
	minIntervalMinutes := resolveFetchMinIntervalMinutes(profile, settingsMain)
	limitMode := resolveFetchLimitMode(profile, settingsMain)
	cooldownHit := false
	if minIntervalMinutes > 0 && rt.cache != nil {
		scopeID := "global"
		if profile != nil {
			scopeID = trimmedStr(profile, "id")
		}
		ipHashBytes := sha256.Sum256([]byte(clientIPSimple(r)))
		guardKey := fmt.Sprintf("sub_fetch_guard:%s:%s:%s", scopeID, hex.EncodeToString(ipHashBytes[:8]), targetFormat)
		cooldownDur := time.Duration(minIntervalMinutes) * time.Minute
		if !forceRefresh {
			if entry, active, err := rt.cache.GetEntry(r.Context(), guardKey); err == nil && active {
				if limitMode == "strict" {
					retryAfterSec := int(cooldownDur.Seconds())
					if entry != nil && entry.ExpiresAt != nil {
						if rem := (*entry.ExpiresAt - time.Now().UnixMilli() + 999) / 1000; rem > 0 {
							retryAfterSec = int(rem)
						}
					}
					w.Header().Set("Cache-Control", "no-store, no-cache")
					w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
					w.Header().Set("X-MiHub-Rate-Limit", "strict")
					writeJSON(w, http.StatusTooManyRequests, map[string]any{
						"error":      "Too Many Requests",
						"retryAfter": retryAfterSec,
					})
					return
				}
				// Gentle cache mode: stay inside the existing cooldown window without resetting it.
				cooldownHit = true
			}
		}
		if !cooldownHit {
			expMs := time.Now().Add(cooldownDur).UnixMilli()
			_ = rt.cache.PutJSON(r.Context(), guardKey, map[string]any{"ts": time.Now().UnixMilli()}, &expMs)
		}
	}

	start := time.Now()
	pipeline := rt.collectAndBuildSubscription(r.Context(), profile, settingsMain, searchParams, forceRefresh)

	subName := trimmedStr(settingsMain, "fileName")
	if subName == "" {
		subName = "MiHub"
	}
	if profile != nil && trimmedStr(profile, "name") != "" {
		subName = trimmedStr(profile, "name")
	}

	userInfoHdr := ""
	if len(pipeline.AggregatedUserInfo) > 0 {
		userInfoHdr = subscription.FormatUserInfoHeader(pipeline.AggregatedUserInfo)
	}

	bOpts := rt.buildGeneratorOptions(profile, settingsMain, ua, searchParams, subName)
	tplSrc, tplText := rt.resolveTemplateSource(r.Context(), profile, settingsMain)

	rendered := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat:     targetFormat,
		CombinedNodeList: strings.Join(pipeline.Nodes, "\n"),
		SubName:          subName,
		Config:           settingsMain,
		BuiltinOptions:   bOpts,
		TemplateSource:   tplSrc,
		TemplateText:     tplText,
		ManagedConfigUrl: buildFullRequestURL(r),
		UserInfoHeader:   userInfoHdr,
	})

	for hk, hv := range rendered.Headers {
		w.Header().Set(hk, hv)
	}
	updateInterval := 24
	if n, ok := repo.ToInt64(settingsMain["profileUpdateInterval"]); ok && n > 0 {
		updateInterval = int(n)
	}
	w.Header().Set("Content-Type", rendered.ContentType)
	w.Header().Set("Profile-Update-Interval", strconv.Itoa(updateInterval))
	w.Header().Set("Content-Disposition", buildContentDisposition(subName, targetFormat, match.filename))
	w.Header().Set("X-MiHub-Mode", "builtin-"+targetFormat)
	w.Header().Set("Cache-Control", "no-store, no-cache")
	if cooldownHit {
		w.Header().Set("X-MiHub-Rate-Limit", "cache")
	}
	if pipeline.ServedCache || cooldownHit {
		w.Header().Set("X-Cache-Status", "HIT")
	} else {
		w.Header().Set("X-Cache-Status", "MISS")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(rendered.Content))
	}

	// Suppress duplicate DB writes, access logs, and Telegram/Webhook notifications during cooldown.
	if cooldownHit {
		return
	}

	// Best-effort download counter (never increments config_version).
	if profile != nil {
		if id := trimmedStr(profile, "id"); id != "" {
			_, _ = rt.data.IncrementProfileDownloadCount(context.Background(), id)
		}
	}
	enableAccessLog := toBoolFlag(settingsMain["enableAccessLog"]) && rt.accessLogs != nil
	shouldNotifyAccess := r.Method != http.MethodHead && searchParams["callback_token"] == ""
	if enableAccessLog || shouldNotifyAccess {
		rt.recordSubscriptionAccessAsync(r, settingsMain, profile, subName, targetFormat, ua, pipeline, time.Since(start).Milliseconds(), enableAccessLog, shouldNotifyAccess)
	}
}

func resolveFetchMinIntervalMinutes(profile, settingsMain map[string]any) int {
	if profile != nil {
		if raw, exists := profile["fetchMinInterval"]; exists && raw != nil {
			if s, ok := raw.(string); !ok || strings.TrimSpace(s) != "" {
				if n, ok := repo.ToInt64(raw); ok && n >= 0 {
					return int(n)
				}
			}
		}
	}
	if n, ok := repo.ToInt64(settingsMain["subFetchMinInterval"]); ok && n > 0 {
		return int(n)
	}
	return 0
}

func resolveFetchLimitMode(profile, settingsMain map[string]any) string {
	mode := strings.ToLower(trimmedStr(profile, "fetchLimitMode"))
	if mode == "" {
		mode = strings.ToLower(trimmedStr(settingsMain, "subFetchLimitMode"))
	}
	if mode == "strict" {
		return "strict"
	}
	return "cache"
}

func parseProfileExpiresAt(profile map[string]any) (time.Time, bool) {
	if profile == nil {
		return time.Time{}, false
	}
	raw, exists := profile["expiresAt"]
	if !exists || raw == nil {
		return time.Time{}, false
	}
	if n, ok := repo.ToInt64(raw); ok && n > 0 {
		if n < 1e12 {
			n *= 1000
		}
		return time.UnixMilli(n), true
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
		s = strings.TrimSpace(s)
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

func formatTrafficBytes(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	const unit = 1024.0
	v := float64(bytes)
	units := []string{"B", "KB", "MB", "GB", "TB"}
	idx := 0
	for v >= unit && idx < len(units)-1 {
		v /= unit
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.2f %s", v, units[idx])
}

func buildTrafficInfoNodes(info map[string]int64) []string {
	if len(info) == 0 {
		return nil
	}
	var out []string
	if total := info["total"]; total > 0 {
		used := info["upload"] + info["download"]
		rem := total - used
		if rem < 0 {
			rem = 0
		}
		name := fmt.Sprintf("流量剩余 %s", formatTrafficBytes(rem))
		out = append(out, virtualInfoNodeBase+url.PathEscape(name))
	}
	if exp := info["expire"]; exp > 0 {
		cst := time.FixedZone("UTC+8", 8*3600)
		dateStr := time.Unix(exp, 0).In(cst).Format("2006-01-02")
		name := fmt.Sprintf("到期时间 %s", dateStr)
		out = append(out, virtualInfoNodeBase+url.PathEscape(name))
	}
	return out
}

func formatSubNotifyExpire(profile map[string]any, aggUserInfo map[string]int64, expired bool) (status string, expireTime string) {
	expTime, _ := parseProfileExpiresAt(profile)
	if expTime.IsZero() && aggUserInfo != nil {
		if sec := aggUserInfo["expire"]; sec > 0 {
			expTime = time.Unix(sec, 0)
		}
	}
	if expTime.IsZero() {
		if expired {
			return "已到期", "已到期"
		}
		return "正常", "永久有效"
	}
	cst := time.FixedZone("UTC+8", 8*3600)
	expireTime = expTime.In(cst).Format("2006-01-02 15:04:05")
	if expired || !expTime.After(time.Now()) {
		return "已到期", expireTime
	}
	days := int(time.Until(expTime).Hours() / 24)
	if days <= 0 {
		return "即将到期 (<1天)", expireTime
	}
	return fmt.Sprintf("正常 (剩余 %d 天)", days), expireTime
}

func (rt *Router) recordSubscriptionAccessAsync(
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	subName, targetFormat, ua string,
	pipeline builtSubscriptionPipeline,
	durationMs int64,
	writeAccessLog bool,
	allowNotify bool,
) {
	cfg := resolveNotificationSettings(settingsMain)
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
	cfCountry := strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	if strings.EqualFold(cfCountry, "XX") || strings.EqualFold(cfCountry, "T1") {
		cfCountry = ""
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
	settingsCopy := cloneMap(settingsMain)
	tsMs := time.Now().UnixMilli()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var geo ipGeoInfo
		var hasGeo bool
		if rt.probe != nil && clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 3*time.Second)
			geoMap := rt.probe.lookupIPGeoBatch(geoCtx, map[string]struct{}{clientIP: {}}, false)
			geoCancel()
			if g, ok := geoMap[clientIP]; ok && (g.Country != "" || g.CountryCode != "" || g.City != "" || g.ISP != "" || g.Org != "" || g.ASN != "") {
				geo = g
				hasGeo = true
			}
		}
		if !hasGeo && cfCountry != "" {
			geo.CountryCode = cfCountry
			hasGeo = true
		}

		if writeAccessLog && rt.accessLogs != nil {
			geoCountry := strings.TrimSpace(geo.CountryCode)
			if geoCountry == "" {
				geoCountry = strings.TrimSpace(geo.Country)
			}
			geoISP := strings.TrimSpace(geo.ISP)
			if geoISP == "" {
				geoISP = strings.TrimSpace(geo.Org)
			}
			geoASN := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(geo.ASN)), "AS")

			entry := map[string]any{
				"id":          randomUUID(),
				"timestamp":   tsMs,
				"status":      accessStatus,
				"profileId":   profileID,
				"profileName": subName,
				"target":      targetFormat,
				"nodeCount":   nodeCount,
				"durationMs":  durationMs,
				"userAgent":   clientUA,
				"clientIp":    clientIP,
				"ip":          clientIP,
				"details": map[string]any{
					"duration":     durationMs,
					"totalNodes":   nodeCount,
					"sourceCount":  sourceCount,
					"successCount": nodeCount,
				},
			}
			if hasGeo {
				entry["geoInfo"] = map[string]any{
					"country": geoCountry,
					"city":    strings.TrimSpace(geo.City),
					"isp":     geoISP,
					"asn":     geoASN,
				}
			}
			_ = rt.accessLogs.Append(context.Background(), entry)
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
			if city := strings.TrimSpace(geo.City); city != "" {
				htmlBuf.WriteString("\n<b>城市:</b> <code>" + html.EscapeString(city) + "</code>")
				plainBuf.WriteString("\n城市: " + city)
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
			"\n\n<b>域名:</b> <code>%s</code>\n<b>请求格式:</b> <code>%s</code>\n<b>客户端:</b> <code>%s</code>\n<b>订阅组:</b> <code>%s</code>\n<b>节点数:</b> <code>%d</code>\n<b>状态:</b> <code>%s</code>\n<b>到期时间:</b> <code>%s</code>\n\n<b>时间:</b> <code>%s (UTC+8)</code>",
			html.EscapeString(domain),
			html.EscapeString(targetFormat),
			html.EscapeString(clientUA),
			html.EscapeString(subName),
			nodeCount,
			html.EscapeString(expireStatus),
			html.EscapeString(expireTime),
			html.EscapeString(nowStr),
		))
		plainBuf.WriteString(fmt.Sprintf(
			"\n域名: %s\n请求格式: %s\n客户端: %s\n订阅组: %s\n节点数: %d\n状态: %s\n到期时间: %s\n时间: %s (UTC+8)",
			domain, targetFormat, clientUA, subName, nodeCount, expireStatus, expireTime, nowStr,
		))

		_ = rt.DispatchPanelNotification(ctx, settingsCopy, "subscription_access", "订阅被访问", htmlBuf.String(), plainBuf.String())
	}()
}

type builtSubscriptionPipeline struct {
	IsExpired          bool
	Nodes              []string
	RealNodeCount      int
	AggregatedUserInfo map[string]int64
	SourceResults      []subscription.FetchSubscriptionResult
	ServedCache        bool
}

func isProfileExpired(profile map[string]any) bool {
	if expTime, ok := parseProfileExpiresAt(profile); ok {
		return !expTime.After(time.Now())
	}
	return false
}

func (rt *Router) collectAndBuildSubscription(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	searchParams map[string]string,
	forceRefresh bool,
) builtSubscriptionPipeline {
	if isProfileExpired(profile) {
		return builtSubscriptionPipeline{
			IsExpired:     true,
			Nodes:         []string{expiredProfileNodeURL},
			RealNodeCount: 0,
		}
	}

	allResources, _ := rt.data.ListResources(ctx)
	allProfiles, _ := rt.data.ListProfiles(ctx)
	resourceMap := indexByID(allResources)
	profMap := indexByID(allProfiles)

	var remoteSubs []map[string]any
	var manualNodes []map[string]any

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
			if repo.IsManualNodeRecord(item) {
				manualNodes = append(manualNodes, item)
			} else if repo.IsRemoteSubscriptionRecord(item) {
				remoteSubs = append(remoteSubs, item)
			}
		}
	} else {
		visited := make(map[string]struct{})
		seenSub := make(map[string]struct{})
		seenNode := make(map[string]struct{})
		var walkProfile func(p map[string]any)
		walkProfile = func(p map[string]any) {
			if p == nil {
				return
			}
			pid := trimmedStr(p, "id")
			if pid != "" {
				if _, seen := visited[pid]; seen {
					return
				}
				visited[pid] = struct{}{}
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
					if _, dup := seenSub[subID]; dup {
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
					seenSub[subID] = struct{}{}
					remoteSubs = append(remoteSubs, sub)
				}
			}
			if refs, ok := p["manualNodes"].([]any); ok {
				for _, ref := range refs {
					nid := strings.TrimSpace(fmt.Sprint(ref))
					if nid == "" {
						continue
					}
					if _, dup := seenNode[nid]; dup {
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
					seenNode[nid] = struct{}{}
					manualNodes = append(manualNodes, node)
				}
			}
			if subProfs, ok := p["subProfiles"].([]any); ok {
				for _, spRef := range subProfs {
					spID := strings.TrimSpace(fmt.Sprint(spRef))
					if spID == "" {
						continue
					}
					child := profMap[spID]
					if child == nil {
						for _, candidate := range allProfiles {
							if strings.EqualFold(trimmedStr(candidate, "customId"), spID) ||
								strings.EqualFold(trimmedStr(candidate, "linkId"), spID) {
								child = candidate
								break
							}
						}
					}
					if child != nil {
						walkProfile(child)
					}
				}
			}
		}
		walkProfile(profile)
	}

	prefixCfg := resolveEffectivePrefixSettings(settingsMain, profile)
	enableManualPrefix := prefixCfg.EnableManualNodes
	manualPrefix := prefixCfg.ManualNodePrefix
	enableSubPrefix := prefixCfg.EnableSubscriptions
	prependTagName := prefixCfg.PrependTagName

	cacheTTL := subscription.ShortCacheTTL
	if mins := resolveFetchMinIntervalMinutes(profile, settingsMain); mins > 0 {
		if d := time.Duration(mins) * time.Minute; d > cacheTTL {
			cacheTTL = d
		}
	}
	fetchResults := subscription.FetchSubscriptionsConcurrent(ctx, rt.cache, rt.data, remoteSubs, subscription.FetchSubscriptionOptions{
		CacheTTL:            cacheTTL,
		InsecureSkipVerify:  toBoolFlag(settingsMain["skipCertVerify"]),
		ForceRefresh:        forceRefresh,
		PersistRuntime:      true,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})

	combinedNodes := make([]string, 0)
	servedCache := false
	aggInfo := make(map[string]int64)
	hasAggInfo := false
	mergeStrategy := strings.ToLower(trimmedStr(settingsMain, "mergeExpireStrategy"))

	// Manual nodes first
	for _, mn := range manualNodes {
		rawURL := trimmedStr(mn, "url")
		if rawURL == "" {
			continue
		}
		if name := trimmedStr(mn, "name"); name != "" {
			rawURL = core.SetNodeName(rawURL, name)
		}
		if enableManualPrefix && manualPrefix != "" {
			rawURL = core.PrependNodeName(rawURL, manualPrefix)
		}
		if prependTagName {
			if tag := firstTag(mn); tag != "" {
				rawURL = core.PrependNodeName(rawURL, tag)
			}
		}
		combinedNodes = append(combinedNodes, rawURL)
	}

	// Remote subscriptions next
	for idx, sub := range remoteSubs {
		res := fetchResults[idx]
		if !res.Success {
			continue
		}
		if res.FromCache {
			servedCache = true
		}
		subNodes := append([]string(nil), res.Nodes...)

		// Disabled nodes filter
		if disabledSet := toStringSet(sub["disabledNodes"]); len(disabledSet) > 0 {
			kept := make([]string, 0, len(subNodes))
			for _, u := range subNodes {
				if _, disabled := disabledSet[u]; !disabled {
					if _, disabledName := disabledSet[core.ExtractName(u)]; !disabledName {
						kept = append(kept, u)
					}
				}
			}
			subNodes = kept
		}

		if excl := trimmedStr(sub, "exclude"); excl != "" {
			subNodes = core.ApplyFilterRules(subNodes, excl)
		}
		if incl := trimmedStr(sub, "include"); incl != "" {
			rs := core.BuildRuleSet(strings.Split(incl, "\n"), false)
			subNodes = core.FilterNodes(subNodes, rs, true)
		}

		subName := trimmedStr(sub, "name")
		if subName == "" {
			subName = res.DetectedName
		}
		subNodes = applyOperatorsAndTransform(subNodes, sub["operators"], sub["nodeTransform"], &core.OperatorContext{
			SubName: subName,
		})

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
		combinedNodes = append(combinedNodes, subNodes...)

		if !toBoolFlag(sub["excludeTraffic"]) && len(res.UserInfo) > 0 {
			hasAggInfo = true
			aggInfo["upload"] += res.UserInfo["upload"]
			aggInfo["download"] += res.UserInfo["download"]
			aggInfo["total"] += res.UserInfo["total"]
			if exp := res.UserInfo["expire"]; exp > 0 {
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
	}

	// Profile-level operators / nodeTransform
	if searchParams["__skipTransform"] != "1" {
		var opsRaw, ntRaw any
		if profile != nil {
			opsRaw = profile["operators"]
			ntRaw = profile["nodeTransform"]
		}
		if !hasNonEmptyOperators(opsRaw) {
			opsRaw = settingsMain["defaultOperators"]
		}
		combinedNodes = applyOperatorsAndTransform(combinedNodes, opsRaw, ntRaw, &core.OperatorContext{})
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

	if expTime, ok := parseProfileExpiresAt(profile); ok {
		aggInfo["expire"] = expTime.Unix()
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
		Nodes:              combinedNodes,
		RealNodeCount:      realCount,
		AggregatedUserInfo: finalInfo,
		SourceResults:      fetchResults,
		ServedCache:        servedCache,
	}
}

type effectivePrefixSettings struct {
	EnableManualNodes   bool
	EnableSubscriptions bool
	ManualNodePrefix    string
	PrependTagName      bool
}

// resolveEffectivePrefixSettings merges profile-level prefixSettings over
// global defaultPrefixSettings field by field so null / empty ("follow global")
// profile values inherit the global configuration instead of falling back to
// hardcoded defaults.
func resolveEffectivePrefixSettings(settingsMain, profile map[string]any) effectivePrefixSettings {
	globalCfg, _ := settingsMain["defaultPrefixSettings"].(map[string]any)
	var profileCfg map[string]any
	if profile != nil {
		profileCfg, _ = profile["prefixSettings"].(map[string]any)
	}

	resolveBool := func(key string, defaultVal bool) bool {
		if profileCfg != nil {
			if b, ok := profileCfg[key].(bool); ok {
				return b
			}
		}
		if globalCfg != nil {
			if b, ok := globalCfg[key].(bool); ok {
				return b
			}
		}
		return defaultVal
	}

	manualPrefix := ""
	if profileCfg != nil {
		manualPrefix = trimmedStr(profileCfg, "manualNodePrefix")
	}
	if manualPrefix == "" && globalCfg != nil {
		manualPrefix = trimmedStr(globalCfg, "manualNodePrefix")
	}
	if manualPrefix == "" {
		manualPrefix = "手动节点"
	}

	return effectivePrefixSettings{
		EnableManualNodes:   resolveBool("enableManualNodes", true),
		EnableSubscriptions: resolveBool("enableSubscriptions", true),
		ManualNodePrefix:    manualPrefix,
		PrependTagName:      resolveBool("prependTagName", false),
	}
}

func firstTag(item map[string]any) string {
	if item == nil {
		return ""
	}
	for _, tag := range repo.NormalizeTagArray(item["tags"]) {
		if t := strings.TrimSpace(tag); t != "" {
			return t
		}
	}
	return ""
}

func hasNonEmptyOperators(v any) bool {
	if v == nil {
		return false
	}
	switch s := v.(type) {
	case []any:
		return len(s) > 0
	case []map[string]any:
		return len(s) > 0
	case []core.OperatorRule:
		return len(s) > 0
	default:
		return true
	}
}

func applyOperatorsAndTransform(nodes []string, opsRaw, ntRaw any, ctx *core.OperatorContext) []string {
	if len(nodes) == 0 {
		return nodes
	}
	if opsRaw != nil {
		var ops []core.OperatorRule
		if b, err := json.Marshal(opsRaw); err == nil && json.Unmarshal(b, &ops) == nil && len(ops) > 0 {
			nodes = core.RunOperatorChain(nodes, ops, ctx)
		}
	}
	if ntMap, ok := ntRaw.(map[string]any); ok && len(ntMap) > 0 {
		if toBoolFlag(ntMap["enabled"]) || ntMap["rename"] != nil || ntMap["filter"] != nil || ntMap["sort"] != nil {
			nodes = core.ApplyNodeTransformPipeline(nodes, ntMap, ctx)
		}
	}
	return nodes
}

func (rt *Router) buildGeneratorOptions(
	profile map[string]any,
	settingsMain map[string]any,
	ua string,
	searchParams map[string]string,
	subName string,
) subscription.BuiltinGeneratorOptions {
	enableUdp := boolDefaultTrue(settingsMain, "enableUdp")
	skipCert := toBoolFlag(settingsMain["skipCertVerify"])
	enableRelay := toBoolFlag(settingsMain["enableRelay"])
	addEmoji := boolDefaultTrue(settingsMain, "enableFlagEmoji")
	if profile != nil {
		if b, ok := profile["enableUdp"].(bool); ok {
			enableUdp = b
		}
		if b, ok := profile["skipCertVerify"].(bool); ok {
			skipCert = b
		}
		if b, ok := profile["enableRelay"].(bool); ok {
			enableRelay = b
		}
	}
	smartPreset := trimmedStr(profile, "smartPreset")
	if smartPreset == "" {
		smartPreset = trimmedStr(settingsMain, "smartPreset")
	}
	if smartPreset == "" {
		smartPreset = "balanced"
	}
	dnsMode := strings.TrimSpace(searchParams["dns-mode"])
	if dnsMode == "" {
		dnsMode = strings.TrimSpace(searchParams["dnsmode"])
	}
	if dnsMode == "" {
		dnsMode = trimmedStr(settingsMain, "dnsMode")
	}
	if dnsMode == "" {
		dnsMode = "clean"
	}

	var cvr subscription.CustomVisualRulesConfig
	rawCVR := settingsMain["customVisualRules"]
	if profile != nil && profile["customVisualRules"] != nil {
		rawCVR = profile["customVisualRules"]
	}
	if b, err := json.Marshal(rawCVR); err == nil {
		_ = json.Unmarshal(b, &cvr)
	}

	var adv subscription.AdvancedBaseConfig
	if rawAdv := settingsMain["advancedBaseConfig"]; rawAdv != nil {
		if b, err := json.Marshal(rawAdv); err == nil {
			_ = json.Unmarshal(b, &adv)
		}
	}

	isMeta := subscription.IsMetaCore(ua, searchParams)
	return subscription.BuiltinGeneratorOptions{
		SmartPreset:        smartPreset,
		EnableRelay:        enableRelay,
		CustomVisualRules:  &cvr,
		AdvancedBaseConfig: &adv,
		UserAgent:          ua,
		SearchParams:       searchParams,
		IsMeta:             &isMeta,
		CustomDnsOverride:  strVal(settingsMain, "customDnsOverride"),
		DnsMode:            dnsMode,
		FileName:           subName,
		AddFlagEmoji:       &addEmoji,
		EnableUdp:          &enableUdp,
		SkipCertVerify:     &skipCert,
	}
}

func (rt *Router) resolveTemplateSource(ctx context.Context, profile, settingsMain map[string]any) (subscription.TemplateSourceDescriptor, string) {
	mode := strings.ToLower(trimmedStr(profile, "transformMode"))
	if mode == "" {
		mode = strings.ToLower(trimmedStr(settingsMain, "transformMode"))
	}
	if mode != "template" {
		return subscription.TemplateSourceDescriptor{Kind: "none"}, ""
	}
	tpl := trimmedStr(profile, "templateConfig")
	if tpl == "" {
		tpl = trimmedStr(settingsMain, "templateConfig")
	}
	if tpl == "" {
		return subscription.TemplateSourceDescriptor{Kind: "none"}, ""
	}
	if strings.HasPrefix(tpl, "builtin:") {
		key := strings.TrimPrefix(tpl, "builtin:")
		return subscription.TemplateSourceDescriptor{Kind: "builtin", Value: key}, ""
	}
	if strings.HasPrefix(tpl, "custom:") && rt.settings != nil {
		cid := strings.TrimPrefix(tpl, "custom:")
		var list []map[string]any
		if found, err := rt.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &list); err == nil && found {
			for _, item := range list {
				if trimmedStr(item, "id") == cid {
					return subscription.TemplateSourceDescriptor{Kind: "custom", Value: cid}, strVal(item, "content")
				}
			}
		}
	}
	if repo.IsValidHTTPURL(tpl) {
		return subscription.TemplateSourceDescriptor{Kind: "remote", Value: tpl}, ""
	}
	return subscription.TemplateSourceDescriptor{Kind: "builtin", Value: tpl}, ""
}

func (rt *Router) writePortalHTML(w http.ResponseWriter, r *http.Request, profile, settingsMain map[string]any, pipeline builtSubscriptionPipeline) {
	subName := trimmedStr(settingsMain, "fileName")
	if subName == "" {
		subName = "MiHub"
	}
	if profile != nil && trimmedStr(profile, "name") != "" {
		subName = trimmedStr(profile, "name")
	}
	siteTitle := trimmedStr(settingsMain, "subPortalTitle")
	if siteTitle == "" {
		siteTitle = subName
	}
	notice := trimmedStr(profile, "portalNotice")
	if notice == "" {
		notice = trimmedStr(settingsMain, "subPortalNotice")
	}
	locale := trimmedStr(settingsMain, "defaultLocale")
	if locale == "" {
		locale = "zh-CN"
	}

	var up, down, total int64
	if pipeline.AggregatedUserInfo != nil {
		up = pipeline.AggregatedUserInfo["upload"]
		down = pipeline.AggregatedUserInfo["download"]
		total = pipeline.AggregatedUserInfo["total"]
	}
	rem := int64(0)
	if total > up+down {
		rem = total - (up + down)
	}
	expireText := ""
	expireStatus := ""
	expTime, hasExp := parseProfileExpiresAt(profile)
	if !hasExp && pipeline.AggregatedUserInfo != nil {
		if exp := pipeline.AggregatedUserInfo["expire"]; exp > 0 {
			expTime = time.Unix(exp, 0)
			hasExp = true
		}
	}
	if hasExp {
		cst := time.FixedZone("UTC+8", 8*3600)
		expireText = expTime.In(cst).Format("2006-01-02")
		if pipeline.IsExpired || !expTime.After(time.Now()) {
			expireStatus = "已到期"
		} else if time.Until(expTime) <= 7*24*time.Hour {
			expireStatus = "即将到期"
		}
	} else if pipeline.IsExpired {
		expireStatus = "已到期"
	}

	payload := map[string]any{
		"version":         agent.GetMasterVersion(),
		"title":           subName,
		"subName":         subName,
		"siteTitle":       siteTitle,
		"notice":          notice,
		"subscriptionUrl": buildFullRequestURL(r),
		"pathname":        r.URL.Path,
		"isExpired":       pipeline.IsExpired,
		"traffic": map[string]int64{
			"upload":    up,
			"download":  down,
			"total":     total,
			"remaining": rem,
		},
		"expireText":    expireText,
		"expireStatus":  expireStatus,
		"nodeCount":     pipeline.RealNodeCount,
		"defaultLocale": locale,
		"multiSocks": map[string]any{
			"enabled":        false,
			"listen":         "127.0.0.1",
			"startPort":      42001,
			"maxPorts":       300,
			"hasAuth":        false,
			"totalRealNodes": pipeline.RealNodeCount,
			"bindings":       []any{},
		},
	}
	if rawPP, ok := settingsMain["portalCustomPage"].(map[string]any); ok && rawPP != nil {
		payload["portalCustomPage"] = rawPP
	}

	rawJSON, _ := json.Marshal(payload)
	escapedJSON := strings.ReplaceAll(string(rawJSON), "<", `\u003c`)
	escapedJSON = strings.ReplaceAll(escapedJSON, "-->", `--\u003e`)

	injection := `<meta name="referrer" content="no-referrer" />` + "\n" +
		`<script id="__MIHUB_PORTAL_DATA__" type="application/json">` + escapedJSON + `</script>`

	staticFS := rt.staticFS
	if staticFS == nil {
		staticFS = webui.DistFS()
	}
	htmlStr := ""
	if b, err := fs.ReadFile(staticFS, "index.html"); err == nil {
		htmlStr = string(b)
	}
	if strings.Contains(strings.ToLower(htmlStr), "</head>") {
		idx := strings.Index(strings.ToLower(htmlStr), "</head>")
		htmlStr = htmlStr[:idx] + injection + "\n" + htmlStr[idx:]
	} else {
		htmlStr = `<!DOCTYPE html><html><head><meta charset="UTF-8">` + injection + `</head><body><div id="app"></div></body></html>`
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.Header().Set("X-MiHub-Mode", "subscription-portal")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(htmlStr))
}

func mergeParamTarget(src map[string]string, target string) map[string]string {
	out := make(map[string]string, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	out["target"] = target
	return out
}

func buildFullRequestURL(r *http.Request) string {
	orig := requestOrigin(r)
	if orig == "" {
		return r.URL.RequestURI()
	}
	return orig + r.URL.RequestURI()
}

func buildContentDisposition(subName, targetFormat, explicitFilename string) string {
	name := strings.TrimSpace(explicitFilename)
	if name == "" {
		ext := "txt"
		switch targetFormat {
		case "clash", "clash-proxies", "egern":
			ext = "yaml"
		case "singbox":
			ext = "json"
		case "surge", "loon", "quanx", "shadowrocket":
			ext = "conf"
		}
		name = subName + "." + ext
	}
	asciiFallback := strings.Map(func(r rune) rune {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' {
			return r
		}
		return '_'
	}, name)
	if asciiFallback == "" {
		asciiFallback = "subscription.txt"
	}
	encoded := url.PathEscape(name)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=utf-8''%s`, asciiFallback, encoded)
}
