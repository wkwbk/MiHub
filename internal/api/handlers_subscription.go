package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const (
	virtualInfoNodeBase   = "trojan://00000000-0000-0000-0000-000000000000@127.0.0.1:443#"
	expiredProfileNodeURL = virtualInfoNodeBase + "%E6%82%A8%E7%9A%84%E8%AE%A2%E9%98%85%E5%B7%B2%E5%88%B0%E6%9C%9F"
	defaultRenderCacheTTL = 60 * time.Second
	minGzipBytes          = 2048
)

type renderedSubEntry struct {
	Content            string
	GzipContent        []byte
	ContentType        string
	Headers            map[string]string
	ETag               string
	NodeCount          int
	SourceCount        int
	FailedSources      int
	RealNodeCount      int
	AggregatedUserInfo map[string]int64
	IsExpired          bool
	ServedCache        bool
	ServedStale        bool
}

func gzipCompressBytes(raw string) []byte {
	if len(raw) < minGzipBytes {
		return nil
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil
	}
	if _, err := gw.Write([]byte(raw)); err != nil {
		_ = gw.Close()
		return nil
	}
	if err := gw.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}

func clientAcceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	ae := strings.ToLower(r.Header.Get("Accept-Encoding"))
	if ae == "" || !strings.Contains(ae, "gzip") {
		return false
	}
	for _, part := range strings.Split(ae, ",") {
		tok := strings.TrimSpace(part)
		name, params, hasParams := strings.Cut(tok, ";")
		if strings.TrimSpace(name) != "gzip" {
			continue
		}
		if !hasParams {
			return true
		}
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.TrimSpace(k) == "q" {
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q <= 0 {
					return false
				}
			}
		}
		return true
	}
	return false
}

func writeSubscriptionResponse(
	w http.ResponseWriter,
	r *http.Request,
	content string,
	gzipBytes []byte,
	contentType string,
	headers map[string]string,
	extraHeaders map[string]string,
	etag string,
	allowConditional304 bool,
) {
	for hk, hv := range headers {
		if hv != "" {
			w.Header().Set(hk, hv)
		}
	}
	for hk, hv := range extraHeaders {
		if hv != "" {
			w.Header().Set(hk, hv)
		}
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Add("Vary", "Accept-Encoding")
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if allowConditional304 && etag != "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method != http.MethodHead && len(gzipBytes) > 0 && clientAcceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gzipBytes)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(content))
	}
}

type subRouteMatch struct {
	matched    bool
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
	if segs[0] == subPath {
		if len(segs) == 2 && segs[1] != "" {
			return subRouteMatch{matched: true, identifier: segs[1]}
		}
		if len(segs) == 3 && segs[1] != "" && strings.HasSuffix(strings.ToLower(segs[2]), ".conf") {
			return subRouteMatch{matched: true, identifier: segs[1], filename: segs[2]}
		}
	}
	return subRouteMatch{}
}

func (rt *Router) tryHandleSubscriptionRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		return false
	}
	settingsMain, settingsGen, err := rt.settings.GetMainSnapshot(r.Context())
	if err != nil {
		settingsMain = map[string]any{}
	}
	match := matchSubscriptionRoute(r.URL.Path, settingsMain)
	if !match.matched {
		return false
	}
	rt.serveSubscription(w, r, settingsMain, settingsGen, match)
	return true
}

func resolveDisguiseHTTPStatus(r *http.Request, disguise map[string]any) int {
	if disguise != nil && strVal(disguise, "pageType") == "redirect" {
		if target := resolveDisguiseRedirectTarget(r, disguise); target != "" && !isSameRedirectURL(r, target) {
			return http.StatusFound
		}
	}
	return http.StatusNotFound
}

func writeSubscriptionBlocked(w http.ResponseWriter, r *http.Request, disguise map[string]any, reason string) {
	setRequestRejectReason(w, reason)
	WriteDisguiseBlockedResponse(w, r, disguise)
}

func (rt *Router) writeSubscriptionBlockedAndLog(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain, primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	routeToken, subName, targetFormat, ua, reason string,
) {
	disguise, _ := settingsMain["disguise"].(map[string]any)
	writeSubscriptionBlocked(w, r, disguise, reason)
	rt.recordBlockedSubscriptionAccessAsync(
		r, settingsMain, primaryPlan, user, sub,
		routeToken, subName, targetFormat, ua, reason,
		resolveDisguiseHTTPStatus(r, disguise),
	)
}

func normalizeSubscriptionSearchParams(r *http.Request) map[string]string {
	q := r.URL.Query()
	searchParams := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 {
			searchParams[strings.ToLower(k)] = vals[0]
		} else {
			searchParams[strings.ToLower(k)] = ""
		}
	}
	return searchParams
}

func (rt *Router) checkSubscriptionGlobalGuards(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain map[string]any,
	match subRouteMatch,
	ua, clientIP string,
	allowBrowser bool,
) bool {
	if parseBoolOrDefault(settingsMain, "blockCrawlerSubAccess", true) && subscription.IsCrawlerOrImAgent(ua) {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "crawler_blocked")
		return false
	}
	isBrowserUA := subscription.IsBrowserAgent(ua)
	if !allowBrowser && isBrowserUA {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "browser_blocked")
		return false
	}
	if parseBoolOrDefault(settingsMain, "subClientWhitelistOnly", false) {
		if !subscription.IsKnownProxyClientAgent(ua) && !(allowBrowser && isBrowserUA) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "client_whitelist_blocked")
			return false
		}
	}
	if parseBoolOrDefault(settingsMain, "blockCnCloudSubAccess", false) && rt.isBlockedDomesticCloudIP(r.Context(), clientIP) {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "cn_cloud_ip_blocked")
		return false
	}
	return true
}

type resolvedSubTarget struct {
	User *protocol.UserSpec
	Sub  *repo.UserSubscription
	Plan map[string]any
}

func (rt *Router) resolveSubscriptionTarget(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain map[string]any,
	match subRouteMatch,
	_ map[string]string,
	ua string,
) (resolvedSubTarget, bool) {
	ctx := r.Context()
	sub, found, err := rt.data.GetUserSubscriptionByToken(ctx, match.identifier)
	if err != nil {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "user_lookup_error")
		return resolvedSubTarget{}, false
	}
	if !found || sub == nil {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, nil, match.identifier, "", "", ua, "user_not_found")
		return resolvedSubTarget{}, false
	}

	if rt.master == nil {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, sub, match.identifier, sub.DisplayName, "", ua, "user_not_found")
		return resolvedSubTarget{}, false
	}
	uSnap, uFound := rt.master.GetUserSnapshot(sub.UserID)
	if !uFound {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, sub, match.identifier, sub.DisplayName, "", ua, "user_not_found")
		return resolvedSubTarget{}, false
	}
	user := uSnap

	var boundPlan map[string]any
	if pid := strings.TrimSpace(sub.PlanID); pid != "" {
		var p map[string]any
		if catalog, cErr := rt.data.GetSubscriptionCatalog(ctx); cErr == nil && catalog != nil {
			p = catalog.ProfileByID[pid]
		} else if loaded, pFound, _ := rt.data.GetProfileByID(ctx, pid); pFound {
			p = loaded
		}
		if p != nil && recordEnabledDefaultTrue(p) {
			boundPlan = p
		}
	}

	return resolvedSubTarget{
		User: &user,
		Sub:  sub,
		Plan: boundPlan,
	}, true
}

type shareGraceEvaluation struct {
	key        string
	hit        bool
	cachedResp *shareGraceCachedResp
}

func (rt *Router) evaluateUserSubAccessAndGrace(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain, primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	match subRouteMatch,
	searchParams map[string]string,
	ua, clientIP, targetFormat, subName, siteTitle string,
	allowBrowser, isPortalCandidate, memberInactive bool,
) (shareGraceEvaluation, bool) {
	if sub == nil {
		return shareGraceEvaluation{}, true
	}
	nowMs := time.Now().UnixMilli()
	if sub.ClientPolicy == "proxy_only" && !subscription.IsKnownProxyClientAgent(ua) {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_proxy_only")
		return shareGraceEvaluation{}, false
	}
	if len(sub.AllowedClients) > 0 && !isPortalCandidate && !matchesAllowedShareClient(ua, sub.AllowedClients) {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_client_not_allowed")
		return shareGraceEvaluation{}, false
	}
	if sub.Passcode != "" {
		candidateKey := strings.TrimSpace(searchParams["key"])
		if candidateKey == "" {
			candidateKey = strings.TrimSpace(searchParams["passcode"])
		}
		if candidateKey == "" {
			candidateKey = strings.TrimSpace(r.Header.Get("X-Share-Key"))
		}
		if rt.isSharePasscodeLocked(r.Context(), sub.UserID, clientIP) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_passcode_locked")
			return shareGraceEvaluation{}, false
		}
		if !checkSharePasscodeMatch(candidateKey, sub.Passcode) {
			if candidateKey != "" {
				rt.bumpSharePasscodeFail(r.Context(), sub.UserID, clientIP)
			}
			if isPortalCandidate && allowBrowser {
				if candidateKey != "" {
					rt.recordBlockedSubscriptionAccessAsync(r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_denied:passcode_invalid", http.StatusOK)
				}
				rt.writePortalPasscodeGateHTML(w, r, settingsMain, subName, siteTitle, candidateKey != "")
				return shareGraceEvaluation{}, false
			}
			rt.writeUserSubDeniedResponse(w, r, settingsMain, primaryPlan, user, sub, "passcode_invalid", targetFormat, subName, match.filename, match.identifier, ua)
			return shareGraceEvaluation{}, false
		}
		if candidateKey != "" {
			rt.clearSharePasscodeFail(r.Context(), sub.UserID, clientIP)
		}
	}

	var eval shareGraceEvaluation
	// Validate user liveness BEFORE consulting grace cache so disabled/expired/exhausted users bypass stale cache immediately.
	if sub.GraceSeconds > 0 && rt.cache != nil {
		eval.key = shareGraceCacheKey(sub.UserID, sub.Token, clientIP, ua, targetFormat, r.URL.RawQuery)
		if memberInactive || (user != nil && !user.Enable) {
			rt.cache.RuntimeDelete(eval.key)
		} else if rawGC, foundGC := rt.cache.RuntimeGet(eval.key); foundGC {
			if gc, ok := rawGC.(shareGraceCachedResp); ok &&
				strings.EqualFold(gc.Token, sub.Token) && gc.UsedCount == sub.UsedCount &&
				gc.Content != "" {
				eval.hit = true
				eval.cachedResp = &gc
			} else if gcPtr, ok := rawGC.(*shareGraceCachedResp); ok && gcPtr != nil &&
				strings.EqualFold(gcPtr.Token, sub.Token) && gcPtr.UsedCount == sub.UsedCount &&
				gcPtr.Content != "" {
				eval.hit = true
				eval.cachedResp = gcPtr
			}
		}
	}

	denyReason := ""
	if user != nil && !user.Enable {
		denyReason = "disabled"
	} else if sub.ExpiresAt != nil && nowMs >= *sub.ExpiresAt {
		denyReason = "expired"
	} else if !eval.hit {
		if effMax := sub.EffectiveMaxUses(); effMax > 0 && sub.UsedCount >= effMax {
			if sub.BurnAfterRead {
				denyReason = "burned"
			} else {
				denyReason = "exhausted"
			}
		} else if sub.MaxUniqueIPs > 0 && strings.TrimSpace(clientIP) != "" {
			allowedIP, _, ipErr := rt.data.CheckUserSubIPWindowAllowed(r.Context(), sub.UserID, clientIP, sub.MaxUniqueIPs, sub.IPWindowHours, nowMs)
			if ipErr == nil && !allowedIP {
				denyReason = "ip_limit"
			}
		}
	}
	if denyReason != "" {
		if isPortalCandidate && allowBrowser {
			if sub.FailAction == "notice_node" {
				rt.writePortalHTML(w, r, primaryPlan, settingsMain, searchParams, builtSubscriptionPipeline{IsExpired: true}, user, sub, denyReason)
				return eval, false
			}
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_denied:"+denyReason)
			return eval, false
		}
		rt.writeUserSubDeniedResponse(w, r, settingsMain, primaryPlan, user, sub, denyReason, targetFormat, subName, match.filename, match.identifier, ua)
		return eval, false
	}
	return eval, true
}

// handleSubscriptionPortalRequest renders or redirects browser portal requests. Returns true if the response was handled.
func (rt *Router) handleSubscriptionPortalRequest(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain, effectiveSettings map[string]any,
	primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	match subRouteMatch,
	searchParams map[string]string,
	identity subscriptionRequestIdentity,
	ua, targetFormat, subName string,
	allowBrowser bool,
) bool {
	if !allowBrowser {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "portal_browser_blocked")
		return true
	}

	portalMode := strings.ToLower(trimmedStr(settingsMain, "subPortalMode"))
	if sub != nil {
		if pm := strings.ToLower(strings.TrimSpace(sub.PortalMode)); pm != "" && pm != "inherit" {
			portalMode = pm
		}
	}
	if portalMode == "" {
		portalMode = "portal"
	}

	if portalMode == "redirect" {
		redir := ""
		if sub != nil {
			redir = strings.TrimSpace(sub.PortalRedirectURL)
		}
		if redir == "" {
			redir = trimmedStr(settingsMain, "subPortalRedirectUrl")
		}
		if repo.IsValidHTTPURL(redir) {
			w.Header().Set("Cache-Control", "no-store, no-cache")
			w.Header().Set("X-MiHub-Mode", "subscription-portal-redirect")
			http.Redirect(w, r, redir, http.StatusFound)
			return true
		}
		portalMode = "portal"
	}

	if portalMode == "portal" {
		portalStart := time.Now()
		pipeline := rt.subSvc.collectAndBuildForPlan(r.Context(), primaryPlan, false, effectiveSettings, searchParams, false, identity)
		rt.writePortalHTML(w, r, primaryPlan, settingsMain, searchParams, pipeline, user, sub, "")
		rt.recordPortalAccessAsync(r, settingsMain, primaryPlan, user, sub, match.identifier, subName, ua, len(pipeline.Nodes), time.Since(portalStart).Milliseconds())
		return true
	}

	if sub != nil && len(sub.AllowedClients) > 0 && !matchesAllowedShareClient(ua, sub.AllowedClients) {
		rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "share_client_not_allowed")
		return true
	}
	return false
}

func (rt *Router) buildRenderedSubscriptionEntry(
	buildCtx context.Context,
	r *http.Request,
	settingsMain, effectiveSettings map[string]any,
	primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	match subRouteMatch,
	searchParams map[string]string,
	identity subscriptionRequestIdentity,
	tPlan subscription.TransformPlan,
	multiSocks *subscription.MultiSocksConfig,
	ua, targetFormat, subName string,
	headerHours, intervalSec int,
	explicitZero, forceRefresh bool,
) renderedSubEntry {
	pipeline := rt.subSvc.collectAndBuildForPlan(buildCtx, primaryPlan, false, effectiveSettings, searchParams, forceRefresh, identity)
	userInfoHdr := applyUserSubExpiryToUserInfo(&pipeline, user, sub, time.Now().UnixMilli())
	rendered, tplHeaders := rt.renderPreparedSubscriptionOutput(r, primaryPlan, settingsMain, targetFormat, ua, searchParams, subName, tPlan, multiSocks, pipeline, intervalSec, buildFullRequestURL(r), userInfoHdr)

	hdrs := make(map[string]string)
	for hk, hv := range rendered.Headers {
		if hv != "" {
			hdrs[hk] = hv
		}
	}
	for hk, hv := range tplHeaders {
		if hv != "" {
			hdrs[hk] = hv
		}
	}
	if !explicitZero {
		hdrs["Profile-Update-Interval"] = strconv.Itoa(headerHours)
	}
	if profTitle := encodeProfileTitleHeader(subName); profTitle != "" {
		hdrs["Profile-Title"] = profTitle
	}
	if webURL := resolveProfileWebPageURL(r); webURL != "" {
		hdrs["Profile-Web-Page-Url"] = webURL
	}
	hdrs["Content-Disposition"] = buildContentDisposition(subName, targetFormat, match.filename)
	hdrs["X-MiHub-Mode"] = "builtin-" + targetFormat

	etag := computeSubscriptionETag(
		rendered.Content,
		hdrs["Subscription-Userinfo"],
		hdrs["Profile-Title"],
		hdrs["Profile-Update-Interval"],
	)
	hdrs["ETag"] = etag

	failedSources := 0
	for _, sr := range pipeline.SourceResults {
		if !sr.Success {
			failedSources++
		}
	}

	return renderedSubEntry{
		Content:            rendered.Content,
		GzipContent:        gzipCompressBytes(rendered.Content),
		ContentType:        rendered.ContentType,
		Headers:            hdrs,
		ETag:               etag,
		NodeCount:          len(pipeline.Nodes),
		SourceCount:        len(pipeline.SourceResults),
		FailedSources:      failedSources,
		RealNodeCount:      pipeline.RealNodeCount,
		AggregatedUserInfo: pipeline.AggregatedUserInfo,
		IsExpired:          pipeline.IsExpired,
		ServedCache:        pipeline.ServedCache,
		ServedStale:        pipeline.ServedStale,
	}
}

func (rt *Router) consumeUserSubAndPersistRenderState(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain, primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	match subRouteMatch,
	ua, clientIP, targetFormat, subName string,
	entry renderedSubEntry,
	needsSyncConsume, cooldownEnabled bool,
	guardKey string,
	cooldownDur time.Duration,
	graceKey string,
) (*repo.UserSubscription, bool) {
	var effUsed int64
	if sub != nil {
		effUsed = sub.UsedCount
	}
	totalUpstreamFail := entry.SourceCount > 0 && entry.FailedSources == entry.SourceCount && entry.RealNodeCount == 0
	if sub != nil && r.Method != http.MethodHead && !entry.IsExpired && !totalUpstreamFail {
		in := repo.ConsumeUserSubInput{
			UserID:    sub.UserID,
			ClientIP:  clientIP,
			UserAgent: ua,
			NowMs:     time.Now().UnixMilli(),
		}
		if needsSyncConsume {
			consumeRes, cErr := rt.data.ConsumeUserSubscriptionUse(r.Context(), in)
			if cErr != nil || !consumeRes.Allowed {
				reason := consumeRes.Reason
				if reason == "" {
					reason = "disabled"
				}
				rt.writeUserSubDeniedResponse(w, r, settingsMain, primaryPlan, user, sub, reason, targetFormat, subName, match.filename, match.identifier, ua)
				return sub, false
			}
			sub = consumeRes.Subscription
			effUsed = sub.UsedCount
			if consumeRes.FirstUsedNow && sub.ExpireMode == "after_first_use" && sub.ExpiresAt != nil &&
				rt.master != nil && user != nil && protocol.NormalizeUserKind(user.Kind) != protocol.UserKindPublic {
				_, _ = rt.master.SyncTemporaryUserExpiry(r.Context(), user.ID, *sub.ExpiresAt)
			}
		} else {
			rt.recordUnlimitedUserSubUseAsync(in)
			effUsed++
		}
	}

	if cooldownEnabled && guardKey != "" {
		rt.cache.RuntimeSet(guardKey, true, cooldownDur)
	}
	if sub != nil && r.Method != http.MethodHead && sub.GraceSeconds > 0 && rt.cache != nil && graceKey != "" && !entry.IsExpired {
		rt.cache.RuntimeSet(graceKey, shareGraceCachedResp{
			Token:       sub.Token,
			UsedCount:   effUsed,
			Content:     entry.Content,
			GzipContent: entry.GzipContent,
			ContentType: entry.ContentType,
			Headers:     entry.Headers,
		}, time.Duration(sub.GraceSeconds)*time.Second)
	}
	return sub, true
}

func (rt *Router) emitSubscriptionSuccessResponse(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain, primaryPlan map[string]any,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	match subRouteMatch,
	ua, targetFormat, subName string,
	entry renderedSubEntry,
	extraHdrs map[string]string,
	graceHit, enableAccessLog, shouldNotifyAccess bool,
	durationMs int64,
) {
	allowConditional304 := sub == nil || graceHit || sub.EffectiveMaxUses() == 0
	writeSubscriptionResponse(
		w, r,
		entry.Content,
		entry.GzipContent,
		entry.ContentType,
		entry.Headers,
		extraHdrs,
		entry.ETag,
		allowConditional304,
	)
	if enableAccessLog || shouldNotifyAccess {
		rt.recordSubscriptionAccessWithMetricsAsync(
			r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua,
			entry.NodeCount, entry.SourceCount, entry.FailedSources, entry.AggregatedUserInfo, entry.IsExpired,
			durationMs, enableAccessLog, shouldNotifyAccess,
		)
	}
}

func (rt *Router) serveSubscription(w http.ResponseWriter, r *http.Request, settingsMain map[string]any, settingsGen uint64, match subRouteMatch) {
	ua := r.Header.Get("User-Agent")
	searchParams := normalizeSubscriptionSearchParams(r)
	allowBrowser := parseBoolOrDefault(settingsMain, "allowBrowserSubAccess", true)
	clientIP := clientIPSimple(r)

	if !rt.checkSubscriptionGlobalGuards(w, r, settingsMain, match, ua, clientIP, allowBrowser) {
		return
	}

	resolved, ok := rt.resolveSubscriptionTarget(w, r, settingsMain, match, searchParams, ua)
	if !ok {
		return
	}
	user := resolved.User
	sub := resolved.Sub
	primaryPlan := resolved.Plan

	isPortalCandidate := subscription.ShouldRouteToBrowserPortal(r.Header.Get("Accept"), ua, searchParams)
	targetFormat := resolveQueryTargetFormat(ua, primaryPlan, searchParams)
	if sub != nil && sub.LockedTarget != "" {
		if lt := normalizeShareLockedTarget(sub.LockedTarget, ua, searchParams); lt != "" {
			targetFormat = lt
		}
	}

	subName := resolveSubscriptionDisplayName(settingsMain, primaryPlan, user, sub)
	siteTitle := trimmedStr(settingsMain, "subPortalTitle")
	if siteTitle == "" {
		siteTitle = subName
	}

	identity := resolveRequestIdentity(user)
	identity.UserSub = sub
	memberInactive := rt.isRequestMemberInactive(identity)

	shareGrace, ok := rt.evaluateUserSubAccessAndGrace(
		w, r, settingsMain, primaryPlan, user, sub, match, searchParams,
		ua, clientIP, targetFormat, subName, siteTitle,
		allowBrowser, isPortalCandidate, memberInactive,
	)
	if !ok {
		return
	}

	effectiveSettings := settingsMain
	if sub != nil && sub.HideTrafficInfo {
		effectiveSettings = cloneMap(settingsMain)
		effectiveSettings["enableTrafficNode"] = false
	}

	if isPortalCandidate && rt.handleSubscriptionPortalRequest(
		w, r, settingsMain, effectiveSettings, primaryPlan, user, sub, match, searchParams,
		identity, ua, targetFormat, subName, allowBrowser,
	) {
		return
	}

	tPlan := subscription.ResolveEffectiveTransformPlan(primaryPlan, settingsMain, searchParams, ua)
	multiSocks := resolveMultiSocksOptions(primaryPlan, settingsMain, searchParams)
	if multiSocks != nil && multiSocks.Enabled && multiSocks.ExplicitByQuery &&
		(targetFormat == "base64" || targetFormat == "nodes" || targetFormat == "v2rayn") {
		targetFormat = "clash"
	}

	headerHours, intervalSec, explicitZero := resolveEffectiveInterval(primaryPlan, settingsMain)

	if sub != nil && !memberInactive && shareGrace.hit && shareGrace.cachedResp != nil && shareGrace.cachedResp.Content != "" {
		writeSubscriptionResponse(
			w, r,
			shareGrace.cachedResp.Content,
			shareGrace.cachedResp.GzipContent,
			shareGrace.cachedResp.ContentType,
			shareGrace.cachedResp.Headers,
			map[string]string{
				"X-MiHub-Share-Grace": "HIT",
				"X-Cache-Status":      "HIT",
			},
			shareGrace.cachedResp.Headers["ETag"],
			true,
		)
		return
	}

	// Fetch cooldown guard (subFetchMinInterval / fetchMinInterval is in minutes) + always-on L1 render cache.
	forceRefresh := searchParams["refresh"] == "1" || searchParams["refresh"] == "true" || searchParams["nocache"] == "1" || searchParams["debug"] == "1"
	minIntervalMinutes := resolveFetchMinIntervalMinutes(sub, settingsMain)
	limitMode := resolveFetchLimitMode(sub, settingsMain)
	cooldownDur := time.Duration(minIntervalMinutes) * time.Minute
	needsSyncConsume := sub != nil && (sub.EffectiveMaxUses() > 0 ||
		sub.MaxUniqueIPs > 0 ||
		(sub.ExpireMode == "after_first_use" && sub.FirstUsedAt == nil))

	idScope := ":anonymous"
	if identity.UserID != "" {
		idScope = ":" + identity.UserID
	}
	cacheScopeID := "user:" + sub.UserID + idScope
	if primaryPlan != nil {
		cacheScopeID += ":p:" + trimmedStr(primaryPlan, "id")
	}

	ipHashBytes := sha256.Sum256([]byte(clientIPSimple(r)))
	guardKey := ""
	cooldownEnabled := minIntervalMinutes > 0 && rt.cache != nil && !needsSyncConsume && !memberInactive
	if cooldownEnabled {
		guardKey = fmt.Sprintf("%s%s:%s:%s", repo.RuntimePrefixSubGuard, cacheScopeID, hex.EncodeToString(ipHashBytes[:8]), targetFormat)
	}

	isChinaClient := resolveIsChinaClient(r, searchParams)
	cnFlag := 0
	if isChinaClient {
		cnFlag = 1
	}
	uaVariant := buildSubCacheUAVariant(targetFormat, ua, searchParams, match.filename)
	reqFP := sha256.Sum256([]byte(r.Host + "|" + r.URL.Path + "|" + r.URL.RawQuery))
	var memberTag string
	if identity.IsConcreteUser && rt.master != nil {
		if u, ok := rt.master.GetUserSnapshot(identity.UserID); ok {
			memberTag = fmt.Sprintf("%d_%d_%d_%d_%t_%t", u.Up, u.Down, u.TotalGB, u.ExpiryTime, u.Enable, u.QuotaDisabled)
		} else {
			memberTag = "missing"
		}
	}
	buildRenderCacheKey := func() string {
		var catalogGen, runtimeEpoch, topoRev uint64
		if rt.data != nil {
			catalogGen = rt.data.CatalogGen()
		}
		if rt.cache != nil {
			runtimeEpoch = rt.cache.RuntimeEpoch()
		}
		if rt.master != nil {
			topoRev = rt.master.TopologyRevision()
		}
		epochTag := fmt.Sprintf("%d_%d_%d_%d", settingsGen, catalogGen, runtimeEpoch, topoRev)
		subTag := "none"
		if sub != nil {
			dnSum := sha256.Sum256([]byte(sub.DisplayName))
			var expVal int64
			if sub.ExpiresAt != nil {
				expVal = *sub.ExpiresAt
			}
			subTag = fmt.Sprintf("%d_%t_%d_%s_%s", sub.UpdatedAt, sub.HideTrafficInfo, expVal, sub.LockedTarget, hex.EncodeToString(dnSum[:4]))
		}
		return fmt.Sprintf("%s%s:%s:%s:cn%d:%s:e%s:m%s:s%s", repo.RuntimePrefixSubResp, cacheScopeID, targetFormat, uaVariant, cnFlag, hex.EncodeToString(reqFP[:8]), epochTag, memberTag, subTag)
	}
	renderCacheKey := buildRenderCacheKey()

	if cooldownEnabled {
		if _, remTTL, active := rt.cache.RuntimeGetWithTTL(guardKey); active {
			if limitMode == "strict" {
				retryAfterSec := int(cooldownDur.Seconds())
				if remTTL > 0 {
					if rem := int((remTTL + time.Second - 1) / time.Second); rem > 0 {
						retryAfterSec = rem
					}
				}
				if retryAfterSec < 1 {
					retryAfterSec = 1
				}
				w.Header().Set("Cache-Control", "no-store, no-cache")
				w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
				w.Header().Set("X-MiHub-Rate-Limit", "strict")
				w.Header().Set("X-MiHub-Min-Interval-Minutes", strconv.Itoa(minIntervalMinutes))
				setRequestRejectReason(w, "rate_limited")
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error":      "Too Many Requests",
					"retryAfter": retryAfterSec,
				})
				rt.recordBlockedSubscriptionAccessAsync(r, settingsMain, primaryPlan, user, sub, match.identifier, subName, targetFormat, ua, "rate_limited", http.StatusTooManyRequests)
				return
			}
			// Gentle cache mode: serve cached rendered output inside cooldown window without bumping counters/logs.
			if !forceRefresh {
				if rawEntry, ok := rt.cache.RuntimeGet(renderCacheKey); ok {
					if entry, ok2 := rawEntry.(renderedSubEntry); ok2 && entry.Content != "" {
						writeSubscriptionResponse(
							w, r,
							entry.Content,
							entry.GzipContent,
							entry.ContentType,
							entry.Headers,
							map[string]string{
								"X-MiHub-Rate-Limit": "cache",
								"X-Cache-Status":     "HIT",
							},
							entry.ETag,
							true,
						)
						return
					}
				}
			}
		}
	}

	enableAccessLog := toBoolFlag(settingsMain["enableAccessLog"]) && rt.analytics != nil && !shouldSkipInternalAccessUA(ua)
	userNotifyEnabled := sub == nil || sub.NotifyOnAccess
	shouldNotifyAccess := userNotifyEnabled && r.Method != http.MethodHead && !shouldSkipInternalAccessUA(ua)
	renderEligible := rt.cache != nil && !forceRefresh && !memberInactive
	renderCacheTTL := defaultRenderCacheTTL
	if cooldownDur > renderCacheTTL {
		renderCacheTTL = cooldownDur
	}

	start := time.Now()
	if renderEligible {
		if rawEntry, ok := rt.cache.RuntimeGet(renderCacheKey); ok {
			if entry, ok2 := rawEntry.(renderedSubEntry); ok2 && entry.Content != "" {
				updatedSub, allowed := rt.consumeUserSubAndPersistRenderState(
					w, r, settingsMain, primaryPlan, user, sub, match,
					ua, clientIP, targetFormat, subName, entry,
					needsSyncConsume, cooldownEnabled, guardKey, cooldownDur, shareGrace.key,
				)
				if !allowed {
					return
				}
				sub = updatedSub
				cacheStatus := "HIT"
				if entry.ServedStale {
					cacheStatus = "STALE"
				}
				extraHdrs := map[string]string{"X-Cache-Status": cacheStatus}
				if entry.Headers["X-MiHub-Template-Cache"] == "MISS" {
					extraHdrs["X-MiHub-Template-Cache"] = "HIT"
				}
				rt.emitSubscriptionSuccessResponse(
					w, r, settingsMain, primaryPlan, user, sub, match, ua, targetFormat, subName,
					entry, extraHdrs, shareGrace.hit, enableAccessLog, shouldNotifyAccess,
					time.Since(start).Milliseconds(),
				)
				return
			}
		}
	}

	buildEntry := func(buildCtx context.Context) (renderedSubEntry, error) {
		return rt.buildRenderedSubscriptionEntry(
			buildCtx, r, settingsMain, effectiveSettings, primaryPlan, user, sub, match, searchParams,
			identity, tPlan, multiSocks, ua, targetFormat, subName, headerHours, intervalSec,
			explicitZero, forceRefresh,
		), nil
	}

	flightKey := renderCacheKey
	if forceRefresh {
		flightKey = renderCacheKey + ":refresh"
	}
	entry, _, buildErr := rt.subSvc.renderFlight.Do(r.Context(), flightKey, 30*time.Second, buildEntry)
	if buildErr != nil {
		writeStandardError(w, http.StatusGatewayTimeout, buildErr.Error(), "INTERNAL_ERROR")
		return
	}

	updatedSub, allowed := rt.consumeUserSubAndPersistRenderState(
		w, r, settingsMain, primaryPlan, user, sub, match,
		ua, clientIP, targetFormat, subName, entry,
		needsSyncConsume, cooldownEnabled, guardKey, cooldownDur, shareGrace.key,
	)
	if !allowed {
		return
	}
	sub = updatedSub

	totalUpstreamFail := entry.SourceCount > 0 && entry.FailedSources == entry.SourceCount && entry.RealNodeCount == 0
	if renderEligible && !entry.IsExpired && !totalUpstreamFail {
		rt.cache.RuntimeSet(buildRenderCacheKey(), entry, renderCacheTTL)
	}

	cacheStatus := "MISS"
	if entry.ServedStale {
		cacheStatus = "STALE"
	} else if entry.ServedCache {
		cacheStatus = "HIT"
	}
	rt.emitSubscriptionSuccessResponse(
		w, r, settingsMain, primaryPlan, user, sub, match, ua, targetFormat, subName,
		entry, map[string]string{"X-Cache-Status": cacheStatus}, shareGrace.hit, enableAccessLog, shouldNotifyAccess,
		time.Since(start).Milliseconds(),
	)
}

func resolveFetchMinIntervalMinutes(sub *repo.UserSubscription, settingsMain map[string]any) int {
	if sub != nil && sub.FetchMinInterval != nil && *sub.FetchMinInterval >= 0 {
		return int(*sub.FetchMinInterval)
	}
	if n, ok := repo.ToInt64(settingsMain["subFetchMinInterval"]); ok && n > 0 {
		return int(n)
	}
	return 0
}

func resolveFetchLimitMode(sub *repo.UserSubscription, settingsMain map[string]any) string {
	mode := ""
	if sub != nil {
		mode = strings.ToLower(strings.TrimSpace(sub.FetchLimitMode))
	}
	if mode == "" {
		mode = strings.ToLower(trimmedStr(settingsMain, "subFetchLimitMode"))
	}
	if mode == "strict" {
		return "strict"
	}
	return "cache"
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

func formatSubNotifyExpire(user *protocol.UserSpec, sub *repo.UserSubscription, aggUserInfo map[string]int64, expired bool) (status string, expireTime string) {
	var expTime time.Time
	if user != nil && user.ExpiryTime > 0 {
		expTime = time.UnixMilli(user.ExpiryTime)
	}
	if sub != nil && sub.ExpiresAt != nil && *sub.ExpiresAt > 0 {
		subExp := time.UnixMilli(*sub.ExpiresAt)
		if expTime.IsZero() || subExp.Before(expTime) {
			expTime = subExp
		}
	}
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

func shouldSkipInternalAccessUA(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	return strings.Contains(lower, "mihub-backend") ||
		strings.Contains(lower, "telegrambot")
}

type slidingFingerprintLimiter struct {
	mu      sync.Mutex
	seen    map[string]time.Time
	minHits []time.Time
}

func newSlidingFingerprintLimiter() *slidingFingerprintLimiter {
	return &slidingFingerprintLimiter{seen: make(map[string]time.Time)}
}

func (l *slidingFingerprintLimiter) AllowAt(fp string, cooldown time.Duration, maxPerMin int, now time.Time) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.seen) > 256 {
		for k, exp := range l.seen {
			if !now.Before(exp) {
				delete(l.seen, k)
			}
		}
		if len(l.seen) >= 4096 {
			clear(l.seen)
		}
	}
	if exp, ok := l.seen[fp]; ok && now.Before(exp) {
		return false
	}
	cutoff := now.Add(-1 * time.Minute)
	kept := l.minHits[:0]
	for _, ts := range l.minHits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.minHits = kept
	if maxPerMin > 0 && len(l.minHits) >= maxPerMin {
		return false
	}
	l.seen[fp] = now.Add(cooldown)
	l.minHits = append(l.minHits, now)
	return true
}

func allowBlockedAccessLog(l *slidingFingerprintLimiter, fp string) bool {
	return l.AllowAt(fp, 10*time.Second, 30, time.Now())
}
