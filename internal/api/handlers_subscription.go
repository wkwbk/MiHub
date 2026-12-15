package api

import (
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

	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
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
	settingsMain, profile map[string]any,
	share *repo.ProfileShare,
	routeToken, subName, targetFormat, ua, reason string,
) {
	disguise, _ := settingsMain["disguise"].(map[string]any)
	writeSubscriptionBlocked(w, r, disguise, reason)
	rt.recordBlockedSubscriptionAccessAsync(
		r, settingsMain, profile, share,
		routeToken, subName, targetFormat, ua, reason,
		resolveDisguiseHTTPStatus(r, disguise),
	)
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
	allowBrowser := parseBoolOrDefault(settingsMain, "allowBrowserSubAccess", true)
	clientIP := clientIPSimple(r)

	runGlobalAccessGuards := func() bool {
		if parseBoolOrDefault(settingsMain, "blockCrawlerSubAccess", true) && subscription.IsCrawlerOrImAgent(ua) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "crawler_blocked")
			return false
		}

		isBrowserUA := subscription.IsBrowserAgent(ua)
		if !allowBrowser && isBrowserUA {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "browser_blocked")
			return false
		}

		if parseBoolOrDefault(settingsMain, "subClientWhitelistOnly", false) {
			if !subscription.IsKnownProxyClientAgent(ua) && !(allowBrowser && isBrowserUA) {
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "client_whitelist_blocked")
				return false
			}
		}

		if parseBoolOrDefault(settingsMain, "blockCnCloudSubAccess", false) && rt.isBlockedDomesticCloudIP(r.Context(), clientIP) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "cn_cloud_ip_blocked")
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
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "profile_lookup_error")
			return
		}
		if found && p != nil {
			if b, ok := p["enabled"].(bool); ok && !b {
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, p, nil, match.identifier, trimmedStr(p, "name"), "", ua, "profile_disabled")
				return
			}
			profile = p
		} else {
			sh, shFound, shErr := rt.data.GetProfileShareByToken(r.Context(), match.identifier)
			if shErr != nil || !shFound || sh == nil {
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, nil, match.identifier, "", "", ua, "profile_not_found")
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
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, nil, share, match.identifier, share.DisplayName, "", ua, "share_parent_not_found")
				return
			}
			if b, ok := parentProf["enabled"].(bool); ok && !b {
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, parentProf, share, match.identifier, share.DisplayName, "", ua, "share_parent_disabled")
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

	identity := resolveRequestIdentity(profile, share)
	memberInactive := rt.isRequestMemberInactive(identity)

	var shareGraceKey string
	var shareGraceHit bool
	var cachedShareGrace *shareGraceCachedResp
	if share != nil && !verifiedShareCallback {
		nowMs := time.Now().UnixMilli()
		if share.ClientPolicy == "proxy_only" && !subscription.IsKnownProxyClientAgent(ua) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_proxy_only")
			return
		}
		if len(share.AllowedClients) > 0 && !isPortalCandidate && !matchesAllowedShareClient(ua, share.AllowedClients) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_client_not_allowed")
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
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_passcode_locked")
				return
			}
			if !checkSharePasscodeMatch(candidateKey, share.Passcode) {
				if candidateKey != "" {
					rt.bumpSharePasscodeFail(r.Context(), share.ID, clientIP)
				}
				if isPortalCandidate && allowBrowser {
					if candidateKey != "" {
						rt.recordBlockedSubscriptionAccessAsync(r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_denied:passcode_invalid", http.StatusOK)
					}
					rt.writePortalPasscodeGateHTML(w, r, settingsMain, subName, siteTitle, candidateKey != "")
					return
				}
				rt.writeShareDeniedResponse(w, r, settingsMain, profile, share, "passcode_invalid", targetFormat, subName, match.filename, match.identifier, ua)
				return
			}
			if candidateKey != "" {
				rt.clearSharePasscodeFail(r.Context(), share.ID, clientIP)
			}
		}

		// Always validate member liveness BEFORE consulting share_grace cache so disabled/expired/exhausted members bypass stale cache immediately.
		if share.GraceSeconds > 0 && rt.cache != nil {
			shareGraceKey = shareGraceCacheKey(share.ID, share.Token, clientIP, ua)
			if memberInactive {
				_ = rt.cache.Delete(r.Context(), shareGraceKey)
			} else {
				var gc shareGraceCachedResp
				if foundGC, gcErr := rt.cache.GetJSON(r.Context(), shareGraceKey, &gc); gcErr == nil && foundGC &&
					strings.EqualFold(gc.Token, share.Token) && gc.UsedCount == share.UsedCount &&
					(gc.Content != "" || gc.External) {
					shareGraceHit = true
					cachedShareGrace = &gc
				}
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
				rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_denied:"+denyReason)
				return
			}
			rt.writeShareDeniedResponse(w, r, settingsMain, profile, share, denyReason, targetFormat, subName, match.filename, match.identifier, ua)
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
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "portal_browser_blocked")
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
			portalStart := time.Now()
			pipeline := rt.collectAndBuildSubscriptionWithIdentity(r.Context(), profile, effectiveSettings, searchParams, false, identity)
			rt.writePortalHTML(w, r, profile, settingsMain, searchParams, pipeline, share, "")
			rt.recordPortalAccessAsync(r, settingsMain, profile, share, match.identifier, subName, ua, len(pipeline.Nodes), time.Since(portalStart).Milliseconds())
			return
		}

		if share != nil && len(share.AllowedClients) > 0 && !matchesAllowedShareClient(ua, share.AllowedClients) {
			rt.writeSubscriptionBlockedAndLog(w, r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "share_client_not_allowed")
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
	if !memberInactive && !rt.isProfileOrBoundUserExpired(profile) && plan.Mode == "external" && !hasCallbackToken && !isRawNodeTarget(targetFormat) {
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
					rt.writeShareDeniedResponse(w, r, settingsMain, profile, share, reason, targetFormat, subName, match.filename, match.identifier, ua)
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

	if share != nil && !memberInactive && shareGraceHit && cachedShareGrace != nil && !cachedShareGrace.External && cachedShareGrace.Content != "" {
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
	if minIntervalMinutes > 0 && rt.cache != nil && !hasCallbackToken && !skipCooldownForLimitedShare && !memberInactive {
		idScope := ":anonymous"
		if identity.MemberID != "" {
			idScope = ":" + identity.MemberID
		}
		cacheScopeID := "global" + idScope
		if share != nil {
			cacheScopeID = "share:" + share.ID + idScope
		} else if profile != nil {
			cacheScopeID = "profile:" + trimmedStr(profile, "id") + idScope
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
					setRequestRejectReason(w, "rate_limited")
					writeJSON(w, http.StatusTooManyRequests, map[string]any{
						"error":      "Too Many Requests",
						"retryAfter": retryAfterSec,
					})
					rt.recordBlockedSubscriptionAccessAsync(r, settingsMain, profile, share, match.identifier, subName, targetFormat, ua, "rate_limited", http.StatusTooManyRequests)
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
	pipeline := rt.collectAndBuildSubscriptionWithIdentity(r.Context(), profile, effectiveSettings, searchParams, forceRefresh, identity)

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
				rt.writeShareDeniedResponse(w, r, settingsMain, profile, share, reason, targetFormat, subName, match.filename, match.identifier, ua)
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
	if !cooldownHit && !memberInactive && !pipeline.IsExpired && respCacheKey != "" && limitMode == "cache" && rt.cache != nil && cooldownDur > 0 {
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
	enableAccessLog := toBoolFlag(settingsMain["enableAccessLog"]) && (rt.accessLogs != nil || rt.analytics != nil) && !shouldSkipInternalAccessUA(ua)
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

type blockedAccessLogLimiter struct {
	mu      sync.Mutex
	seen    map[string]time.Time
	minHits []time.Time
}

func newBlockedAccessLogLimiter() *blockedAccessLogLimiter {
	return &blockedAccessLogLimiter{
		seen: make(map[string]time.Time),
	}
}

func (l *blockedAccessLogLimiter) Allow(mode, fingerprint string) bool {
	if l == nil {
		return true
	}
	now := time.Now()
	cooldown := 2 * time.Minute
	maxPerMin := 12
	if strings.EqualFold(strings.TrimSpace(mode), "full") {
		cooldown = 10 * time.Second
		maxPerMin = 30
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if prev, ok := l.seen[fingerprint]; ok && now.Sub(prev) < cooldown {
		return false
	}
	if len(l.seen) > 256 {
		for k, ts := range l.seen {
			if now.Sub(ts) >= 2*time.Minute {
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
	if len(l.minHits) >= maxPerMin {
		return false
	}
	l.seen[fingerprint] = now
	l.minHits = append(l.minHits, now)
	return true
}
