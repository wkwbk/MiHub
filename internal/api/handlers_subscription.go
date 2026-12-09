package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/telegram"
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

	// Canonical global subscription: /{subPath}/{myToken} or /{subPath}/{myToken}/{name}.conf
	if myToken != "" {
		if len(segs) == 2 && segs[0] == subPath && segs[1] == myToken {
			return subRouteMatch{matched: true, isProfile: false, identifier: myToken}
		}
		if len(segs) == 3 && segs[0] == subPath && segs[1] == myToken && strings.HasSuffix(strings.ToLower(segs[2]), ".conf") {
			return subRouteMatch{matched: true, isProfile: false, identifier: myToken, filename: segs[2]}
		}
	}

	// Profile subscription: /{subPath}/{identifier} or /{subPath}/{identifier}/{name}.conf
	if segs[0] == subPath {
		if len(segs) == 2 && segs[1] != "" {
			return subRouteMatch{matched: true, isProfile: true, identifier: segs[1]}
		}
		if len(segs) == 3 && segs[1] != "" && strings.HasSuffix(strings.ToLower(segs[2]), ".conf") {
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

func writeSubscriptionBlocked(w http.ResponseWriter, r *http.Request, disguise map[string]any, reason string) {
	setRequestRejectReason(w, reason)
	WriteDisguiseBlockedResponse(w, r, disguise)
}

func (rt *Router) serveSubscription(w http.ResponseWriter, r *http.Request, settingsMain map[string]any, match subRouteMatch) {
	ua := r.Header.Get("User-Agent")
	q := r.URL.Query()
	searchParams := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 {
			searchParams[strings.ToLower(k)] = vals[0]
		} else {
			searchParams[strings.ToLower(k)] = ""
		}
	}
	hasCallbackToken := strings.TrimSpace(searchParams["callback_token"]) != ""
	disguise, _ := settingsMain["disguise"].(map[string]any)
	allowBrowser := parseBoolOrDefault(settingsMain, "allowBrowserSubAccess", true)
	clientIP := clientIPSimple(r)

	runGlobalAccessGuards := func() bool {
		if parseBoolOrDefault(settingsMain, "blockCrawlerSubAccess", true) && subscription.IsCrawlerOrImAgent(ua) {
			writeSubscriptionBlocked(w, r, disguise, "crawler_blocked")
			return false
		}

		isBrowserUA := subscription.IsBrowserAgent(ua)
		if !allowBrowser && isBrowserUA {
			writeSubscriptionBlocked(w, r, disguise, "browser_blocked")
			return false
		}

		if parseBoolOrDefault(settingsMain, "subClientWhitelistOnly", false) {
			if !subscription.IsKnownProxyClientAgent(ua) && !(allowBrowser && isBrowserUA) {
				writeSubscriptionBlocked(w, r, disguise, "client_whitelist_blocked")
				return false
			}
		}

		if parseBoolOrDefault(settingsMain, "blockCnCloudSubAccess", false) && rt.isBlockedDomesticCloudIP(r.Context(), clientIP) {
			writeSubscriptionBlocked(w, r, disguise, "cn_cloud_ip_blocked")
			return false
		}
		return true
	}

	if !hasCallbackToken {
		if !runGlobalAccessGuards() {
			return
		}
	}

	var profile map[string]any
	var share *repo.ProfileShare
	verifiedShareCallback := false
	if match.isProfile {
		p, found, err := rt.data.GetProfileByLinkID(r.Context(), match.identifier)
		if err != nil {
			writeSubscriptionBlocked(w, r, disguise, "profile_lookup_error")
			return
		}
		if found && p != nil {
			if b, ok := p["enabled"].(bool); ok && !b {
				writeSubscriptionBlocked(w, r, disguise, "profile_disabled")
				return
			}
			profile = p
		} else {
			sh, shFound, shErr := rt.data.GetProfileShareByToken(r.Context(), match.identifier)
			if shErr != nil || !shFound || sh == nil {
				writeSubscriptionBlocked(w, r, disguise, "profile_not_found")
				return
			}
			share = sh
			if hasCallbackToken {
				if strings.EqualFold(strings.TrimSpace(searchParams["callback_token"]), "external") &&
					rt.consumeShareExtCallbackNonce(r.Context(), share.ID, searchParams["share_cb"]) {
					verifiedShareCallback = true
				} else {
					hasCallbackToken = false
					if !runGlobalAccessGuards() {
						return
					}
				}
			}
			parentProf, pFound, pErr := rt.data.GetProfileByID(r.Context(), share.ProfileID)
			if pErr != nil || !pFound || parentProf == nil {
				writeSubscriptionBlocked(w, r, disguise, "share_parent_not_found")
				return
			}
			if b, ok := parentProf["enabled"].(bool); ok && !b {
				writeSubscriptionBlocked(w, r, disguise, "share_parent_disabled")
				return
			}
			profile = parentProf
		}
	}

	isPortalCandidate := subscription.ShouldRouteToBrowserPortal(r.Header.Get("Accept"), ua, searchParams)

	targetFormat := resolveQueryTargetFormat(ua, profile, searchParams)
	if share != nil && share.LockedTarget != "" {
		if lt := normalizeShareLockedTarget(share.LockedTarget, ua, searchParams); lt != "" {
			targetFormat = lt
		}
	}

	subName := trimmedStr(settingsMain, "fileName")
	if subName == "" {
		subName = "MiHub"
	}
	if profile != nil && trimmedStr(profile, "name") != "" {
		subName = trimmedStr(profile, "name")
	}
	if share != nil && share.DisplayName != "" {
		subName = share.DisplayName
	}
	siteTitle := trimmedStr(settingsMain, "subPortalTitle")
	if siteTitle == "" {
		siteTitle = subName
	}

	var shareGraceKey string
	var shareGraceHit bool
	var cachedShareGrace *shareGraceCachedResp
	if share != nil && !verifiedShareCallback {
		nowMs := time.Now().UnixMilli()
		if share.ClientPolicy == "proxy_only" && !subscription.IsKnownProxyClientAgent(ua) {
			writeSubscriptionBlocked(w, r, disguise, "share_proxy_only")
			return
		}
		if len(share.AllowedClients) > 0 && !isPortalCandidate && !matchesAllowedShareClient(ua, share.AllowedClients) {
			writeSubscriptionBlocked(w, r, disguise, "share_client_not_allowed")
			return
		}
		if share.Passcode != "" {
			candidateKey := strings.TrimSpace(searchParams["key"])
			if candidateKey == "" {
				candidateKey = strings.TrimSpace(searchParams["passcode"])
			}
			if candidateKey == "" {
				candidateKey = strings.TrimSpace(r.Header.Get("X-Share-Key"))
			}
			if rt.isSharePasscodeLocked(r.Context(), share.ID, clientIP) {
				writeSubscriptionBlocked(w, r, disguise, "share_passcode_locked")
				return
			}
			if !checkSharePasscodeMatch(candidateKey, share.Passcode) {
				if candidateKey != "" {
					rt.bumpSharePasscodeFail(r.Context(), share.ID, clientIP)
				}
				if isPortalCandidate && allowBrowser {
					rt.writePortalPasscodeGateHTML(w, r, settingsMain, subName, siteTitle, candidateKey != "")
					return
				}
				rt.writeShareDeniedResponse(w, r, settingsMain, share, "passcode_invalid", targetFormat, subName, match.filename)
				return
			}
			if candidateKey != "" {
				rt.clearSharePasscodeFail(r.Context(), share.ID, clientIP)
			}
		}

		if share.GraceSeconds > 0 && rt.cache != nil {
			shareGraceKey = shareGraceCacheKey(share.ID, share.Token, clientIP, ua)
			var gc shareGraceCachedResp
			if foundGC, gcErr := rt.cache.GetJSON(r.Context(), shareGraceKey, &gc); gcErr == nil && foundGC &&
				strings.EqualFold(gc.Token, share.Token) && gc.UsedCount == share.UsedCount &&
				(gc.Content != "" || gc.External) {
				shareGraceHit = true
				cachedShareGrace = &gc
			}
		}

		denyReason := ""
		if !share.Enabled {
			denyReason = "disabled"
		} else if share.ExpiresAt != nil && nowMs >= *share.ExpiresAt {
			denyReason = "expired"
		} else if !shareGraceHit {
			if effMax := share.EffectiveMaxUses(); effMax > 0 && share.UsedCount >= effMax {
				if share.BurnAfterRead {
					denyReason = "burned"
				} else {
					denyReason = "exhausted"
				}
			} else if share.MaxUniqueIPs > 0 && strings.TrimSpace(clientIP) != "" {
				allowedIP, _, ipErr := rt.data.CheckShareIPWindowAllowed(r.Context(), share.ID, clientIP, share.MaxUniqueIPs, share.IPWindowHours, nowMs)
				if ipErr == nil && !allowedIP {
					denyReason = "ip_limit"
				}
			}
		}
		if denyReason != "" {
			if isPortalCandidate && allowBrowser {
				if share.FailAction == "notice_node" {
					rt.writePortalHTML(w, r, profile, settingsMain, searchParams, builtSubscriptionPipeline{IsExpired: true}, share, denyReason)
					return
				}
				writeSubscriptionBlocked(w, r, disguise, "share_denied:"+denyReason)
				return
			}
			rt.writeShareDeniedResponse(w, r, settingsMain, share, denyReason, targetFormat, subName, match.filename)
			return
		}
	}

	effectiveSettings := settingsMain
	if share != nil && share.HideTrafficInfo {
		effectiveSettings = cloneMap(settingsMain)
		effectiveSettings["enableTrafficNode"] = false
	}

	// Browser access policy & Portal resolution
	if isPortalCandidate {
		if !allowBrowser {
			writeSubscriptionBlocked(w, r, disguise, "portal_browser_blocked")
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
			portalMode = "portal"
		}

		if portalMode == "portal" {
			pipeline := rt.collectAndBuildSubscription(r.Context(), profile, effectiveSettings, searchParams, false)
			rt.writePortalHTML(w, r, profile, settingsMain, searchParams, pipeline, share, "")
			return
		}

		if share != nil && len(share.AllowedClients) > 0 && !matchesAllowedShareClient(ua, share.AllowedClients) {
			writeSubscriptionBlocked(w, r, disguise, "share_client_not_allowed")
			return
		}
	}

	plan := subscription.ResolveEffectiveTransformPlan(profile, settingsMain, searchParams, ua)
	multiSocks := resolveMultiSocksOptions(profile, settingsMain, searchParams)
	if multiSocks != nil && multiSocks.Enabled && multiSocks.ExplicitByQuery &&
		(targetFormat == "base64" || targetFormat == "nodes" || targetFormat == "v2rayn") {
		targetFormat = "clash"
	}

	headerHours, intervalSec, explicitZero := resolveEffectiveInterval(profile, settingsMain)

	var extRedirectWarn string
	if !rt.isProfileOrBoundUserExpired(profile) && plan.Mode == "external" && !hasCallbackToken && !isRawNodeTarget(targetFormat) {
		if share != nil && shareGraceHit && cachedShareGrace != nil && cachedShareGrace.External {
			cbReqURL := buildFullRequestURL(r)
			if nonce := rt.issueShareExtCallbackNonce(r.Context(), share.ID); nonce != "" {
				cbReqURL = appendQueryParamToURL(cbReqURL, "share_cb", nonce)
			}
			if extURL, err := subscription.BuildExternalSubconverterURL(
				plan.Backend,
				targetFormat,
				cbReqURL,
				plan.TemplateURL,
				plan.Flags,
				plan.Sort,
				plan.Tfo,
				plan.List,
				ua,
				searchParams,
				subName,
				rt.getOutboundPolicy().AllowPrivate,
			); err == nil {
				if !explicitZero {
					w.Header().Set("Profile-Update-Interval", strconv.Itoa(headerHours))
				}
				w.Header().Set("X-MiHub-Mode", "external-redirect-v2")
				w.Header().Set("X-MiHub-Share-Grace", "HIT")
				w.Header().Set("Cache-Control", "no-store, no-cache")
				w.Header().Set("CDN-Cache-Control", "no-store")
				w.Header().Set("Surrogate-Control", "no-store")
				http.Redirect(w, r, extURL, http.StatusFound)
				return
			}
		}

		cbReqURL := buildFullRequestURL(r)
		issuedNonce := ""
		if share != nil {
			issuedNonce = rt.issueShareExtCallbackNonce(r.Context(), share.ID)
			if issuedNonce != "" {
				cbReqURL = appendQueryParamToURL(cbReqURL, "share_cb", issuedNonce)
			}
		}
		extURL, err := subscription.BuildExternalSubconverterURL(
			plan.Backend,
			targetFormat,
			cbReqURL,
			plan.TemplateURL,
			plan.Flags,
			plan.Sort,
			plan.Tfo,
			plan.List,
			ua,
			searchParams,
			subName,
			rt.getOutboundPolicy().AllowPrivate,
		)
		if err == nil {
			if share != nil && r.Method != http.MethodHead && !verifiedShareCallback {
				consumeRes, cErr := rt.data.ConsumeProfileShareUse(r.Context(), repo.ConsumeShareInput{
					ShareID:   share.ID,
					ClientIP:  clientIP,
					UserAgent: ua,
					NowMs:     time.Now().UnixMilli(),
				})
				if cErr != nil || !consumeRes.Allowed {
					if issuedNonce != "" && rt.cache != nil {
						_ = rt.cache.Delete(r.Context(), shareExtCallbackCacheKey(share.ID, issuedNonce))
					}
					reason := consumeRes.Reason
					if reason == "" {
						reason = "disabled"
					}
					rt.writeShareDeniedResponse(w, r, settingsMain, share, reason, targetFormat, subName, match.filename)
					return
				}
				share = consumeRes.Share
				if share.GraceSeconds > 0 && rt.cache != nil && shareGraceKey != "" {
					expMs := time.Now().Add(time.Duration(share.GraceSeconds) * time.Second).UnixMilli()
					_ = rt.cache.PutJSON(r.Context(), shareGraceKey, shareGraceCachedResp{
						Token:     share.Token,
						UsedCount: share.UsedCount,
						External:  true,
					}, &expMs)
				}
			}
			if !explicitZero {
				w.Header().Set("Profile-Update-Interval", strconv.Itoa(headerHours))
			}
			w.Header().Set("X-MiHub-Mode", "external-redirect-v2")
			w.Header().Set("Cache-Control", "no-store, no-cache")
			w.Header().Set("CDN-Cache-Control", "no-store")
			w.Header().Set("Surrogate-Control", "no-store")
			if profile != nil {
				if id := trimmedStr(profile, "id"); id != "" {
					_, _ = rt.data.IncrementProfileDownloadCount(context.Background(), id)
				}
			}
			http.Redirect(w, r, extURL, http.StatusFound)
			return
		}
		if issuedNonce != "" && rt.cache != nil {
			_ = rt.cache.Delete(r.Context(), shareExtCallbackCacheKey(share.ID, issuedNonce))
		}
		extRedirectWarn = err.Error()
		plan.Mode = "smart"
		plan.TemplateSource = subscription.TemplateSourceDescriptor{Kind: "none"}
	}

	if share != nil && shareGraceHit && cachedShareGrace != nil && !cachedShareGrace.External && cachedShareGrace.Content != "" {
		for hk, hv := range cachedShareGrace.Headers {
			if hv != "" {
				w.Header().Set(hk, hv)
			}
		}
		w.Header().Set("Content-Type", cachedShareGrace.ContentType)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("X-MiHub-Share-Grace", "HIT")
		w.Header().Set("X-Cache-Status", "HIT")
		if etag := cachedShareGrace.Headers["ETag"]; etag != "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(cachedShareGrace.Content))
		}
		return
	}

	// Fetch cooldown guard (subFetchMinInterval / fetchMinInterval is in minutes)
	forceRefresh := searchParams["refresh"] == "1" || searchParams["refresh"] == "true" || searchParams["nocache"] == "1" || searchParams["debug"] == "1"
	minIntervalMinutes := resolveFetchMinIntervalMinutes(profile, settingsMain)
	limitMode := resolveFetchLimitMode(profile, settingsMain)
	cooldownHit := false
	respCacheKey := ""
	var cooldownDur time.Duration
	skipCooldownForLimitedShare := share != nil && (share.EffectiveMaxUses() > 0 ||
		share.MaxUniqueIPs > 0 ||
		(share.ExpireMode == "after_first_use" && share.FirstUsedAt == nil))
	if minIntervalMinutes > 0 && rt.cache != nil && !hasCallbackToken && !skipCooldownForLimitedShare {
		cacheScopeID := "global"
		if share != nil {
			cacheScopeID = "share:" + share.ID
		} else if profile != nil {
			cacheScopeID = "profile:" + trimmedStr(profile, "id")
		}
		ipHashBytes := sha256.Sum256([]byte(clientIPSimple(r)))
		guardKey := fmt.Sprintf("%s%s:%s:%s", repo.CachePrefixSubFetchGuard, cacheScopeID, hex.EncodeToString(ipHashBytes[:8]), targetFormat)
		uaVariant := buildSubCacheUAVariant(targetFormat, ua, searchParams, match.filename)
		reqFP := sha256.Sum256([]byte(r.Host + "|" + r.URL.Path + "|" + r.URL.RawQuery))
		respCacheKey = fmt.Sprintf("%s%s:%s:%s:%s", repo.CachePrefixSubResp, cacheScopeID, targetFormat, uaVariant, hex.EncodeToString(reqFP[:8]))
		cooldownDur = time.Duration(minIntervalMinutes) * time.Minute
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
					w.Header().Set("X-MiHub-Min-Interval-Minutes", strconv.Itoa(minIntervalMinutes))
					writeJSON(w, http.StatusTooManyRequests, map[string]any{
						"error":      "Too Many Requests",
						"retryAfter": retryAfterSec,
					})
					return
				}
				// Gentle cache mode: serve cached rendered output if available inside cooldown window.
				var cachedResp struct {
					Content     string            `json:"content"`
					ContentType string            `json:"contentType"`
					Headers     map[string]string `json:"headers"`
				}
				if foundResp, rErr := rt.cache.GetJSON(r.Context(), respCacheKey, &cachedResp); rErr == nil && foundResp && cachedResp.Content != "" {
					cooldownHit = true
					for hk, hv := range cachedResp.Headers {
						if hv != "" {
							w.Header().Set(hk, hv)
						}
					}
					w.Header().Set("Content-Type", cachedResp.ContentType)
					w.Header().Set("Cache-Control", "private, no-cache")
					w.Header().Set("X-MiHub-Rate-Limit", "cache")
					w.Header().Set("X-Cache-Status", "HIT")
					if etag := cachedResp.Headers["ETag"]; etag != "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
						w.WriteHeader(http.StatusNotModified)
						return
					}
					w.WriteHeader(http.StatusOK)
					if r.Method != http.MethodHead {
						_, _ = w.Write([]byte(cachedResp.Content))
					}
					return
				}
			}
		}
		if !cooldownHit {
			expMs := time.Now().Add(cooldownDur).UnixMilli()
			_ = rt.cache.PutJSON(r.Context(), guardKey, map[string]any{"ts": time.Now().UnixMilli()}, &expMs)
		}
	}

	start := time.Now()
	pipeline := rt.collectAndBuildSubscription(r.Context(), profile, effectiveSettings, searchParams, forceRefresh)

	if share != nil && !share.HideTrafficInfo {
		var shareExpSec int64
		if share.ExpiresAt != nil {
			shareExpSec = *share.ExpiresAt / 1000
		} else if share.ExpireMode == "after_first_use" && share.FirstUsedAt == nil && share.ExpireDurationSec > 0 {
			shareExpSec = (time.Now().UnixMilli() + share.ExpireDurationSec*1000) / 1000
		}
		if shareExpSec > 0 {
			if pipeline.AggregatedUserInfo == nil {
				pipeline.AggregatedUserInfo = make(map[string]int64)
			}
			if curExp := pipeline.AggregatedUserInfo["expire"]; curExp <= 0 || shareExpSec < curExp {
				pipeline.AggregatedUserInfo["expire"] = shareExpSec
			}
		}
	}

	userInfoHdr := ""
	if (share == nil || !share.HideTrafficInfo) && len(pipeline.AggregatedUserInfo) > 0 {
		userInfoHdr = subscription.FormatUserInfoHeader(pipeline.AggregatedUserInfo)
	}

	isChinaClient := resolveIsChinaClient(r, searchParams)
	tplSrc, tplText, tplHeaders := rt.resolveTemplateSource(r.Context(), plan, profile, settingsMain)
	bOpts := rt.buildGeneratorOptions(r.Context(), profile, settingsMain, targetFormat, ua, searchParams, subName, plan, multiSocks, pipeline, tplSrc, tplText, isChinaClient, intervalSec)

	combinedList := strings.Join(pipeline.Nodes, "\n")
	if (targetFormat == "base64" || targetFormat == "nodes") && strings.EqualFold(searchParams["node-order"], "manual-region") {
		compact := bOpts.CompactNames == nil || *bOpts.CompactNames
		combinedList = subscription.SortShadowrocketNodeList(combinedList, bOpts.PreferredProxyKeys, compact)
	}

	rendered := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat:     targetFormat,
		CombinedNodeList: combinedList,
		SubName:          subName,
		Config:           settingsMain,
		BuiltinOptions:   bOpts,
		TemplateSource:   tplSrc,
		TemplateText:     tplText,
		ManagedConfigUrl: buildFullRequestURL(r),
		UserInfoHeader:   userInfoHdr,
	})

	listRequested := plan.List
	if b, ok := parseOptionalBoolStr(searchParams["list"]); ok {
		listRequested = b
	}
	if listRequested && !isRawNodeTarget(targetFormat) {
		if extracted := subscription.ExtractProxySectionFromBuiltin(rendered.Content, targetFormat); extracted != "" {
			rendered.Content = extracted
			rendered.ContentType = "text/plain; charset=utf-8"
		}
	}

	if share != nil && r.Method != http.MethodHead && !verifiedShareCallback && !pipeline.IsExpired {
		failedSources := 0
		for _, sr := range pipeline.SourceResults {
			if !sr.Success {
				failedSources++
			}
		}
		totalUpstreamFail := len(pipeline.SourceResults) > 0 && failedSources == len(pipeline.SourceResults) && pipeline.RealNodeCount == 0
		if !totalUpstreamFail {
			consumeRes, cErr := rt.data.ConsumeProfileShareUse(r.Context(), repo.ConsumeShareInput{
				ShareID:   share.ID,
				ClientIP:  clientIP,
				UserAgent: ua,
				NowMs:     time.Now().UnixMilli(),
			})
			if cErr != nil || !consumeRes.Allowed {
				reason := consumeRes.Reason
				if reason == "" {
					reason = "disabled"
				}
				rt.writeShareDeniedResponse(w, r, settingsMain, share, reason, targetFormat, subName, match.filename)
				return
			}
			share = consumeRes.Share
		}
	}

	for hk, hv := range rendered.Headers {
		w.Header().Set(hk, hv)
	}
	for hk, hv := range tplHeaders {
		if hv != "" {
			w.Header().Set(hk, hv)
		}
	}
	if extRedirectWarn != "" {
		w.Header().Set("X-MiHub-Template-Warning", extRedirectWarn)
	}
	w.Header().Set("Content-Type", rendered.ContentType)
	if !explicitZero {
		w.Header().Set("Profile-Update-Interval", strconv.Itoa(headerHours))
	}
	if profTitle := encodeProfileTitleHeader(subName); profTitle != "" {
		w.Header().Set("Profile-Title", profTitle)
	}
	if webURL := resolveProfileWebPageURL(r); webURL != "" {
		w.Header().Set("Profile-Web-Page-Url", webURL)
	}
	w.Header().Set("Content-Disposition", buildContentDisposition(subName, targetFormat, match.filename))
	w.Header().Set("X-MiHub-Mode", "builtin-"+targetFormat)
	w.Header().Set("Cache-Control", "private, no-cache")
	if cooldownHit {
		w.Header().Set("X-MiHub-Rate-Limit", "cache")
	}
	if pipeline.ServedCache || cooldownHit {
		w.Header().Set("X-Cache-Status", "HIT")
	} else {
		w.Header().Set("X-Cache-Status", "MISS")
	}
	etag := computeSubscriptionETag(
		rendered.Content,
		w.Header().Get("Subscription-Userinfo"),
		w.Header().Get("Profile-Title"),
		w.Header().Get("Profile-Update-Interval"),
	)
	w.Header().Set("ETag", etag)
	savedHeaders := make(map[string]string)
	for _, k := range []string{
		"Subscription-Userinfo", "Profile-Update-Interval", "Profile-Title", "Profile-Web-Page-Url", "ETag",
		"Content-Disposition", "X-MiHub-Mode", "X-MiHub-Template-Cache", "X-MiHub-Template-Warning",
		"X-MiHub-Shadowrocket-Rules", "X-MiHub-Template-Mode",
	} {
		if hv := w.Header().Get(k); hv != "" {
			savedHeaders[k] = hv
		}
	}
	if share != nil && r.Method != http.MethodHead && share.GraceSeconds > 0 && rt.cache != nil && shareGraceKey != "" && !verifiedShareCallback && !pipeline.IsExpired {
		expMs := time.Now().Add(time.Duration(share.GraceSeconds) * time.Second).UnixMilli()
		_ = rt.cache.PutJSON(r.Context(), shareGraceKey, shareGraceCachedResp{
			Token:       share.Token,
			UsedCount:   share.UsedCount,
			Content:     rendered.Content,
			ContentType: rendered.ContentType,
			Headers:     savedHeaders,
		}, &expMs)
	}
	if !cooldownHit && respCacheKey != "" && limitMode == "cache" && rt.cache != nil && cooldownDur > 0 {
		expMs := time.Now().Add(cooldownDur).UnixMilli()
		_ = rt.cache.PutJSON(r.Context(), respCacheKey, map[string]any{
			"content":     rendered.Content,
			"contentType": rendered.ContentType,
			"headers":     savedHeaders,
		}, &expMs)
	}
	allowConditional304 := share == nil || shareGraceHit || share.EffectiveMaxUses() == 0
	if allowConditional304 && ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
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
	enableAccessLog := toBoolFlag(settingsMain["enableAccessLog"]) && rt.accessLogs != nil && !shouldSkipInternalAccessUA(ua)
	profileNotifyEnabled := true
	if profile != nil {
		if b, ok := profile["notifyOnAccess"].(bool); ok {
			profileNotifyEnabled = b
		}
	}
	shouldNotifyAccess := profileNotifyEnabled && r.Method != http.MethodHead && !hasCallbackToken && !shouldSkipInternalAccessUA(ua)
	if enableAccessLog || shouldNotifyAccess {
		rt.recordSubscriptionAccessAsync(r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, pipeline, time.Since(start).Milliseconds(), enableAccessLog, shouldNotifyAccess)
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

func shouldSkipInternalAccessUA(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	return strings.Contains(lower, "mihub-backend") ||
		strings.Contains(lower, "telegrambot")
}

func anonymizeLogToken(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	var h uint32 = 2166136261
	for i := 0; i < len(t); i++ {
		h ^= uint32(t[i])
		h *= 16777619
	}
	return fmt.Sprintf("tok_%08x", h)
}

type accessLogLightLimiter struct {
	mu      sync.Mutex
	seen    map[string]time.Time
	minHits []time.Time
}

func newAccessLogLightLimiter() *accessLogLightLimiter {
	return &accessLogLightLimiter{
		seen: make(map[string]time.Time),
	}
}

func (l *accessLogLightLimiter) Allow(mode, fingerprint string, isError bool) bool {
	if l == nil || strings.ToLower(strings.TrimSpace(mode)) == "full" {
		return true
	}
	now := time.Now()
	cooldown := 5 * time.Minute
	if isError {
		cooldown = 1 * time.Minute
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if prev, ok := l.seen[fingerprint]; ok && now.Sub(prev) < cooldown {
		return false
	}
	if len(l.seen) > 256 {
		for k, ts := range l.seen {
			if now.Sub(ts) >= 5*time.Minute {
				delete(l.seen, k)
			}
		}
		if len(l.seen) >= 4096 {
			clear(l.seen)
		}
	}
	cutoff := now.Add(-1 * time.Minute)
	kept := l.minHits[:0]
	for _, ts := range l.minHits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.minHits = kept
	if len(l.minHits) >= 12 {
		return false
	}
	l.seen[fingerprint] = now
	l.minHits = append(l.minHits, now)
	return true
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
	cfCountry := ""
	if r != nil && auth.IsTrustedProxyRequest(r) {
		cfCountry = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	}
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

	rt.submitAccessLogTask(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var geo geoip.Info
		var hasGeo bool
		if rt.probe != nil && rt.probe.geo != nil && clientIP != "N/A" {
			geoCtx, geoCancel := context.WithTimeout(ctx, 8*time.Second)
			geo, hasGeo = rt.probe.geo.LookupClient(geoCtx, clientIP, cfCountry)
			geoCancel()
		}
		if !hasGeo && cfCountry != "" {
			geo.CountryCode = cfCountry
			hasGeo = true
		}
		displayCity := geoip.FormatCityDisplay(geo)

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

				logType := "token"
				if shareID != "" {
					logType = "share"
				} else if profile != nil {
					logType = "profile"
				}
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
				_ = rt.accessLogs.Append(context.Background(), entry)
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

type builtSubscriptionPipeline struct {
	IsExpired          bool
	Nodes              []string
	RealNodeCount      int
	ManualSources      []subscription.ManualProxySourceItem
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

func agentNodeUserID(item map[string]any) string {
	if item == nil || !repo.IsManualNodeRecord(item) {
		return ""
	}
	if uid := trimmedStr(item, "agentUserId"); uid != "" {
		return uid
	}
	nid := trimmedStr(item, "id")
	if strings.HasPrefix(nid, "agent:") {
		parts := strings.Split(strings.TrimPrefix(nid, "agent:"), ":")
		if len(parts) >= 2 && parts[1] != "" {
			return parts[1]
		}
	}
	return ""
}

func isProfileAgentAutoSync(p map[string]any) bool {
	if p == nil {
		return false
	}
	if b, ok := p["agentAutoSync"].(bool); ok {
		return b
	}
	return true
}

func profileHasManualOrSubSources(p map[string]any) bool {
	if p == nil {
		return false
	}
	for _, key := range []string{"subscriptions", "manualNodes", "subProfiles"} {
		switch s := p[key].(type) {
		case []any:
			if len(s) > 0 {
				return true
			}
		case []string:
			if len(s) > 0 {
				return true
			}
		}
	}
	return false
}

func isBoundAgentUserInactive(u protocol.UserSpec, nowMs int64) (inactive bool, expiredOrExhausted bool) {
	expired := u.ExpiryTime > 0 && u.ExpiryTime <= nowMs
	exhausted := u.QuotaDisabled || (u.TotalGB > 0 && u.Up+u.Down >= u.TotalGB)
	return !u.Enable || expired || exhausted, expired || exhausted
}

func agentLinkDisplayName(u protocol.UserSpec, lnk protocol.UserInboundLink) string {
	email := strings.TrimSpace(u.Email)
	remark := strings.TrimSpace(lnk.Remark)
	if strings.TrimSpace(lnk.HostOverrideID) != "" {
		hostRemark := strings.TrimSpace(lnk.HostRemark)
		if hostRemark != "" && email != "" && hostRemark != email {
			return hostRemark + " · " + email
		}
		if hostRemark != "" {
			return hostRemark
		}
	}
	if remark != "" && email != "" && remark != email {
		return remark + " · " + email
	}
	if email != "" {
		return email
	}
	if remark != "" {
		return remark
	}
	return fmt.Sprintf("Agent-%d", lnk.Port)
}

func (rt *Router) isProfileOrBoundUserExpired(profile map[string]any) bool {
	if isProfileExpired(profile) {
		return true
	}
	if profile != nil && rt.master != nil && !profileHasManualOrSubSources(profile) && isProfileAgentAutoSync(profile) {
		if uid := trimmedStr(profile, "agentUserId"); uid != "" {
			u, ok := rt.master.GetUserSnapshot(uid)
			if !ok {
				return true
			}
			inactive, _ := isBoundAgentUserInactive(u, time.Now().UnixMilli())
			return inactive
		}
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
	nowMs := time.Now().UnixMilli()
	aggInfo := make(map[string]int64)
	hasAggInfo := false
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
		if u.Up > 0 || u.Down > 0 || u.TotalGB > 0 {
			hasAggInfo = true
			aggInfo["upload"] += u.Up
			aggInfo["download"] += u.Down
			aggInfo["total"] += u.TotalGB
		}
		if u.ExpiryTime > 0 {
			hasAggInfo = true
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

	if isProfileExpired(profile) {
		if profile != nil && rt.master != nil && isProfileAgentAutoSync(profile) {
			if uid := trimmedStr(profile, "agentUserId"); uid != "" {
				if u, ok := rt.master.GetUserSnapshot(uid); ok {
					mergeAgentUserInfo(u)
				}
			}
		}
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

	if profile != nil && rt.master != nil && isProfileAgentAutoSync(profile) {
		if uid := trimmedStr(profile, "agentUserId"); uid != "" {
			u, uFound := rt.master.GetHydratedUserSnapshot(uid)
			if uFound {
				mergeAgentUserInfo(u)
			}
			inactive := !uFound
			if uFound {
				inactive, _ = isBoundAgentUserInactive(u, nowMs)
			}
			if inactive && !profileHasManualOrSubSources(profile) {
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
		AllowPrivateForTest: policy.AllowPrivate,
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

		if len(res.UserInfo) > 0 {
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

			if uid := trimmedStr(p, "agentUserId"); uid != "" && isProfileAgentAutoSync(p) {
				var u protocol.UserSpec
				var uFound bool
				allowEmitAgentUser := true
				if rt.master != nil {
					u, uFound = rt.master.GetHydratedUserSnapshot(uid)
					if !uFound {
						allowEmitAgentUser = false
					} else {
						mergeAgentUserInfo(u)
						if inactive, _ := isBoundAgentUserInactive(u, nowMs); inactive {
							allowEmitAgentUser = false
						}
					}
				}
				if allowEmitAgentUser {
					matchedFromResources := 0
					for _, node := range allResources {
						if agentNodeUserID(node) != uid {
							continue
						}
						enabled := true
						if b, ok := node["enabled"].(bool); ok {
							enabled = b
						}
						if !enabled {
							continue
						}
						nid := trimmedStr(node, "id")
						if _, dup := emittedNode[nid]; dup {
							continue
						}
						emittedNode[nid] = struct{}{}
						if uStr, ok := buildManualNodeURL(node, isChild); ok {
							scopeNodes = append(scopeNodes, uStr)
							matchedFromResources++
						}
					}
					if matchedFromResources == 0 && uFound && len(u.Links) > 0 {
						for _, lnk := range u.Links {
							if !lnk.Enabled {
								continue
							}
							rawLink := strings.TrimSpace(lnk.ShareLink)
							if rawLink == "" {
								continue
							}
							synthKey := fmt.Sprintf("agentlink:%s:%s:%s:%s", u.ID, lnk.InboundID, lnk.HostOverrideID, rawLink)
							if _, dup := emittedNode[synthKey]; dup {
								continue
							}
							emittedNode[synthKey] = struct{}{}
							synthNode := map[string]any{
								"name":    agentLinkDisplayName(u, lnk),
								"url":     rawLink,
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
		Nodes:              combinedNodes,
		RealNodeCount:      realCount,
		ManualSources:      allManualSources,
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

func applyOperators(nodes []string, opsRaw any, ctx *core.OperatorContext) []string {
	if len(nodes) == 0 || opsRaw == nil {
		return nodes
	}
	var ops []core.OperatorRule
	if b, err := json.Marshal(opsRaw); err == nil && json.Unmarshal(b, &ops) == nil && len(ops) > 0 {
		return core.RunOperatorChain(nodes, ops, ctx)
	}
	return nodes
}

func buildSubCacheUAVariant(targetFormat, ua string, searchParams map[string]string, filename string) string {
	b2i := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	isMeta := subscription.IsMetaCore(ua, searchParams)
	isStash := strings.Contains(strings.ToLower(ua), "stash")
	isHiddify := subscription.IsHiddifyAgent(ua)
	isSB114 := subscription.IsSingbox114OrLater(ua, searchParams)
	isSBBefore114 := subscription.IsSingboxBefore114(ua, searchParams)
	fnSum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(filename))))
	return fmt.Sprintf("m%d_s%d_h%d_sb%d%d_f%s",
		b2i(isMeta), b2i(isStash), b2i(isHiddify), b2i(isSB114), b2i(isSBBefore114),
		hex.EncodeToString(fnSum[:4]),
	)
}

func (rt *Router) buildGeneratorOptions(
	ctx context.Context,
	profile map[string]any,
	settingsMain map[string]any,
	targetFormat string,
	ua string,
	searchParams map[string]string,
	subName string,
	plan subscription.TransformPlan,
	multiSocks *subscription.MultiSocksConfig,
	pipeline builtSubscriptionPipeline,
	tplSrc subscription.TemplateSourceDescriptor,
	tplText string,
	isChinaClient bool,
	intervalSec int,
) subscription.BuiltinGeneratorOptions {
	enableUdp := plan.Flags.EnableUdp
	skipCert := plan.Flags.SkipCertVerify
	addEmoji := plan.Flags.EnableFlagEmoji
	enableTfo := plan.Flags.EnableTfo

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

	isMeta := subscription.IsMetaCore(ua, searchParams) || (multiSocks != nil && multiSocks.Enabled)
	compactNames := strings.TrimSpace(searchParams["compact"]) != "0"
	preferMrs := isMeta
	if rawMrs, exists := settingsMain["preferMrsRules"]; exists {
		preferMrs = toBoolFlag(rawMrs)
	}
	if profile != nil {
		if b, ok := profile["preferMrsRules"].(bool); ok {
			preferMrs = b
		}
	}
	injectSmart := plan.Mode != "template"

	var ruleBundle []subscription.ShadowrocketRuleBundleEntry
	targetNorm := strings.ToLower(strings.TrimSpace(targetFormat))
	if targetNorm == "" {
		targetNorm = strings.ToLower(strings.TrimSpace(subscription.DetermineTargetFormat(ua, searchParams)))
	}
	if targetNorm == "" || (searchParams["target"] == "" && searchParams["flag"] == "" && searchParams["client"] != "") {
		if clientNorm := strings.ToLower(strings.TrimSpace(searchParams["client"])); clientNorm != "" && targetNorm == "" {
			targetNorm = clientNorm
		}
	}
	if targetNorm == "shadowrocket" && tplSrc.Kind == "custom" && subscription.UsesShadowrocketRuleBundle(tplText) {
		policy := rt.getOutboundPolicy()
		ruleBundle = subscription.LoadShadowrocketRuleBundle(ctx, rt.cache, isChinaClient, policy.AllowPrivate, policy.Transport, "")
	}

	var preferredProxyKeys []string
	if targetNorm == "shadowrocket" || strings.EqualFold(searchParams["node-order"], "manual-region") {
		preferredProxyKeys = subscription.ManualProxyKeys(pipeline.ManualSources)
	}

	return subscription.BuiltinGeneratorOptions{
		InjectSmartGroups:  &injectSmart,
		SmartPreset:        plan.SmartPreset,
		EnableRelay:        plan.EnableRelay,
		CustomVisualRules:  plan.CustomVisualRules,
		AdvancedBaseConfig: plan.AdvancedBaseConfig,
		UserAgent:          ua,
		HiddifyCompatible:  subscription.IsHiddifyAgent(ua),
		SearchParams:       searchParams,
		IsMeta:             &isMeta,
		CustomDnsOverride:  strVal(settingsMain, "customDnsOverride"),
		DnsMode:            dnsMode,
		Interval:           intervalSec,
		FileName:           subName,
		IsChinaClient:      isChinaClient,
		RegionOverrides:    resolveRegionOverrides(profile, settingsMain),
		PreferredProxyKeys: preferredProxyKeys,
		CompactNames:       &compactNames,
		RuleBundle:         ruleBundle,
		MultiSocks:         multiSocks,
		PreferMrsRules:     &preferMrs,
		AddFlagEmoji:       &addEmoji,
		EnableUdp:          &enableUdp,
		EnableTfo:          &enableTfo,
		SkipCertVerify:     &skipCert,
	}
}

func (rt *Router) resolveTemplateSource(ctx context.Context, plan subscription.TransformPlan, profile, settingsMain map[string]any) (subscription.TemplateSourceDescriptor, string, map[string]string) {
	headers := make(map[string]string)
	if plan.Mode != "template" {
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	}
	desc := plan.TemplateSource
	switch desc.Kind {
	case "", "none":
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	case "builtin":
		return desc, "", headers
	case "custom":
		if rt.settings != nil {
			var list []map[string]any
			if found, err := rt.settings.GetJSON(ctx, repo.SettingsKeyRuleTemplates, &list); err == nil && found {
				for _, item := range list {
					if trimmedStr(item, "id") == desc.Value || trimmedStr(item, "name") == desc.Value {
						return subscription.TemplateSourceDescriptor{Kind: "custom", Value: desc.Value}, strVal(item, "content"), headers
					}
				}
			}
		}
		headers["X-MiHub-Template-Warning"] = "custom template not found: " + desc.Value
		return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
	case "remote":
		policy := rt.getOutboundPolicy()
		res, err := subscription.FetchRemoteTemplateWithCache(ctx, rt.cache, desc.Value, policy.AllowPrivate, policy.Transport)
		if err != nil {
			headers["X-MiHub-Template-Warning"] = err.Error()
			return subscription.TemplateSourceDescriptor{Kind: "none"}, "", headers
		}
		if res.CacheStatus != "" {
			headers["X-MiHub-Template-Cache"] = res.CacheStatus
		}
		if res.Warning != "" {
			headers["X-MiHub-Template-Warning"] = res.Warning
		}
		return desc, res.Content, headers
	default:
		return subscription.TemplateSourceDescriptor{Kind: "builtin", Value: desc.Value}, "", headers
	}
}

func (rt *Router) writePortalHTML(
	w http.ResponseWriter,
	r *http.Request,
	profile, settingsMain map[string]any,
	searchParams map[string]string,
	pipeline builtSubscriptionPipeline,
	share *repo.ProfileShare,
	shareStatusReason string,
) {
	subName := trimmedStr(settingsMain, "fileName")
	if subName == "" {
		subName = "MiHub"
	}
	if profile != nil && trimmedStr(profile, "name") != "" {
		subName = trimmedStr(profile, "name")
	}
	if share != nil && share.DisplayName != "" {
		subName = share.DisplayName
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

	var up, down, total, rem int64
	if (share == nil || !share.HideTrafficInfo) && pipeline.AggregatedUserInfo != nil {
		up = pipeline.AggregatedUserInfo["upload"]
		down = pipeline.AggregatedUserInfo["download"]
		total = pipeline.AggregatedUserInfo["total"]
		if total > up+down {
			rem = total - (up + down)
		}
	}
	expireText := ""
	expireStatus := ""
	expTime, hasExp := parseProfileExpiresAt(profile)
	if share != nil && share.ExpiresAt != nil {
		shareExp := time.UnixMilli(*share.ExpiresAt)
		if !hasExp || shareExp.Before(expTime) {
			expTime = shareExp
			hasExp = true
		}
	} else if !hasExp && (share == nil || !share.HideTrafficInfo) && pipeline.AggregatedUserInfo != nil {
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

	multiSocksCfg := resolveMultiSocksOptions(profile, settingsMain, searchParams)
	multiSocksPayload := map[string]any{
		"enabled":        false,
		"lite":           false,
		"listen":         "127.0.0.1",
		"startPort":      42001,
		"maxPorts":       300,
		"hasAuth":        false,
		"totalRealNodes": pipeline.RealNodeCount,
		"bindings":       []any{},
	}
	if multiSocksCfg != nil && multiSocksCfg.Enabled && !pipeline.IsExpired {
		irs := core.ParseURLsToNodeIRs(pipeline.Nodes, core.BatchParseOptions{})
		bindings := subscription.BuildMultiSocksBindings(irs, multiSocksCfg)
		bMaps := make([]map[string]any, 0, len(bindings))
		for _, b := range bindings {
			bMaps = append(bMaps, map[string]any{
				"port":        b.Port,
				"listen":      b.Listen,
				"protocol":    b.Protocol,
				"proxy":       b.Proxy,
				"proxyName":   b.ProxyName,
				"region":      b.Region,
				"countryCode": b.CountryCode,
			})
		}
		multiSocksPayload = map[string]any{
			"enabled":        true,
			"lite":           multiSocksCfg.Lite,
			"listen":         multiSocksCfg.Listen,
			"startPort":      multiSocksCfg.StartPort,
			"maxPorts":       multiSocksCfg.MaxPorts,
			"hasAuth":        multiSocksCfg.Username != "" || multiSocksCfg.Password != "",
			"totalRealNodes": pipeline.RealNodeCount,
			"bindings":       bMaps,
		}
	}

	payload := map[string]any{
		"version":         agent.GetMasterVersion(),
		"title":           subName,
		"subName":         subName,
		"siteTitle":       siteTitle,
		"notice":          notice,
		"subscriptionUrl": sanitizePortalSubscriptionURL(buildFullRequestURL(r)),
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
		"multiSocks":    multiSocksPayload,
	}
	if share != nil {
		payload["shareInfo"] = buildSharePortalInfo(share, time.Now().UnixMilli(), shareStatusReason)
	}
	rt.renderInjectedPortalHTML(w, settingsMain, payload, siteTitle)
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

func encodeProfileTitleHeader(subName string) string {
	trimmed := strings.TrimSpace(subName)
	if trimmed == "" {
		return ""
	}
	return "base64:" + base64.StdEncoding.EncodeToString([]byte(trimmed))
}

func resolveProfileWebPageURL(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	orig := strings.TrimRight(requestOrigin(r), "/")
	if !strings.HasPrefix(orig, "http://") && !strings.HasPrefix(orig, "https://") {
		return ""
	}
	p := r.URL.Path
	if p == "" {
		p = "/"
	}
	return orig + p
}

func computeSubscriptionETag(content, userInfoHdr, profileTitle, updateInterval string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(content))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(userInfoHdr))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(profileTitle))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(updateInterval))
	sum := h.Sum(nil)
	return `W/"` + hex.EncodeToString(sum[:8]) + `"`
}

func ifNoneMatchMatches(rawHeader, currentETag string) bool {
	if strings.TrimSpace(rawHeader) == "" || strings.TrimSpace(currentETag) == "" {
		return false
	}
	curStrong := strings.TrimPrefix(strings.TrimSpace(currentETag), "W/")
	for _, part := range strings.Split(rawHeader, ",") {
		cand := strings.TrimSpace(part)
		if cand == "" {
			continue
		}
		if cand == "*" || cand == currentETag {
			return true
		}
		if strings.TrimPrefix(cand, "W/") == curStrong {
			return true
		}
	}
	return false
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
