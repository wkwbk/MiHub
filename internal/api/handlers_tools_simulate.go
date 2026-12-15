package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type subscriptionSimulateRequest struct {
	ProfileID       string            `json:"profileId,omitempty"`
	ShareID         string            `json:"shareId,omitempty"`
	MemberID        string            `json:"memberId,omitempty"`
	UserAgent       string            `json:"userAgent,omitempty"`
	Target          string            `json:"target,omitempty"`
	Accept          string            `json:"accept,omitempty"`
	QueryParams     map[string]string `json:"queryParams,omitempty"`
	MaxPreviewBytes int               `json:"maxPreviewBytes,omitempty"`
}

func truncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func (rt *Router) handleSubscriptionSimulate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	var req subscriptionSimulateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		settingsMain = map[string]any{}
	}

	var share *repo.ProfileShare
	if sid := strings.TrimSpace(req.ShareID); sid != "" {
		sh, ok, sErr := rt.data.GetProfileShareByID(r.Context(), sid)
		if sErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load share")
			return
		}
		if !ok || sh == nil {
			sh, ok, sErr = rt.data.GetProfileShareByToken(r.Context(), sid)
			if sErr != nil {
				writeError(w, http.StatusInternalServerError, "failed to load share")
				return
			}
		}
		if !ok || sh == nil {
			writeError(w, http.StatusNotFound, "share not found")
			return
		}
		share = sh
	}

	var profile map[string]any
	if pid := strings.TrimSpace(req.ProfileID); pid != "" {
		p, ok, pErr := rt.data.GetProfileByID(r.Context(), pid)
		if pErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load profile")
			return
		}
		if !ok || p == nil {
			p, ok, pErr = rt.data.GetProfileByLinkID(r.Context(), pid)
			if pErr != nil {
				writeError(w, http.StatusInternalServerError, "failed to load profile")
				return
			}
		}
		if !ok || p == nil {
			writeError(w, http.StatusNotFound, "profile not found")
			return
		}
		profile = p
	} else if share != nil {
		p, ok, pErr := rt.data.GetProfileByID(r.Context(), share.ProfileID)
		if pErr != nil || !ok || p == nil {
			writeError(w, http.StatusNotFound, "parent profile not found")
			return
		}
		profile = p
	}

	searchParams := make(map[string]string, len(req.QueryParams)+1)
	for k, v := range req.QueryParams {
		cleanKey := strings.TrimSpace(k)
		if cleanKey != "" {
			searchParams[cleanKey] = v
		}
	}
	if explicitTarget := strings.TrimSpace(req.Target); explicitTarget != "" && strings.TrimSpace(searchParams["target"]) == "" {
		searchParams["target"] = explicitTarget
	}

	ua := strings.TrimSpace(req.UserAgent)
	isPortalCandidate := subscription.ShouldRouteToBrowserPortal(strings.TrimSpace(req.Accept), ua, searchParams)
	targetFormat := resolveQueryTargetFormat(ua, profile, searchParams)
	if share != nil && share.LockedTarget != "" {
		if lt := normalizeShareLockedTarget(share.LockedTarget, ua, searchParams); lt != "" {
			targetFormat = lt
		}
	}

	isMetaCore := subscription.IsMetaCore(ua, searchParams)
	sbVer := subscription.ParseSingboxClientVersion(ua, searchParams)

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

	var sharePolicy map[string]any
	nowMs := time.Now().UnixMilli()
	if share != nil {
		status := repo.ComputeProfileShareStatus(share, nowMs)
		allowed := true
		reason := ""
		if !share.Enabled {
			allowed = false
			reason = "disabled"
		} else if share.ExpiresAt != nil && nowMs >= *share.ExpiresAt {
			allowed = false
			reason = "expired"
		} else if effMax := share.EffectiveMaxUses(); effMax > 0 && share.UsedCount >= effMax {
			allowed = false
			if share.BurnAfterRead {
				reason = "burned"
			} else {
				reason = "exhausted"
			}
		} else if share.ClientPolicy == "proxy_only" && !subscription.IsKnownProxyClientAgent(ua) {
			allowed = false
			reason = "share_proxy_only"
		} else if len(share.AllowedClients) > 0 && !isPortalCandidate && !matchesAllowedShareClient(ua, share.AllowedClients) {
			allowed = false
			reason = "share_client_not_allowed"
		}
		var remainingUses any
		if effMax := share.EffectiveMaxUses(); effMax > 0 {
			rem := effMax - share.UsedCount
			if rem < 0 {
				rem = 0
			}
			remainingUses = rem
		}
		sharePolicy = map[string]any{
			"isShare":        true,
			"status":         status,
			"allowed":        allowed,
			"reason":         reason,
			"lockedTarget":   share.LockedTarget,
			"allowedClients": append([]string(nil), share.AllowedClients...),
			"clientPolicy":   share.ClientPolicy,
			"remainingUses":  remainingUses,
		}
	}

	effectiveSettings := settingsMain
	if share != nil && share.HideTrafficInfo {
		effectiveSettings = cloneMap(settingsMain)
		effectiveSettings["enableTrafficNode"] = false
	}

	identity := resolveRequestIdentity(profile, share)
	if explicitMid := strings.TrimSpace(req.MemberID); explicitMid != "" {
		identity = subscriptionRequestIdentity{
			MemberID:      explicitMid,
			IsMemberShare: true,
			FromShare:     share != nil,
			ShareKind:     repo.ShareKindMember,
		}
	}
	displayName := ""
	if identity.MemberID != "" && rt.master != nil {
		if u, ok := rt.master.GetUserSnapshot(identity.MemberID); ok {
			displayName = strings.TrimSpace(u.Email)
			if displayName == "" {
				displayName = u.ID
			}
		} else {
			displayName = identity.MemberID
		}
	}

	pipeline := rt.collectAndBuildSubscriptionWithIdentity(r.Context(), profile, effectiveSettings, searchParams, false, identity)

	if share != nil && !share.HideTrafficInfo {
		var shareExpSec int64
		if share.ExpiresAt != nil {
			shareExpSec = *share.ExpiresAt / 1000
		} else if share.ExpireMode == "after_first_use" && share.FirstUsedAt == nil && share.ExpireDurationSec > 0 {
			shareExpSec = (nowMs + share.ExpireDurationSec*1000) / 1000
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

	plan := subscription.ResolveEffectiveTransformPlan(profile, settingsMain, searchParams, ua)
	multiSocks := resolveMultiSocksOptions(profile, settingsMain, searchParams)
	if multiSocks != nil && multiSocks.Enabled && multiSocks.ExplicitByQuery &&
		(targetFormat == "base64" || targetFormat == "nodes" || targetFormat == "v2rayn") {
		targetFormat = "clash"
	}

	headerHours, intervalSec, explicitZero := resolveEffectiveInterval(profile, settingsMain)
	isChinaClient := resolveIsChinaClient(r, searchParams)
	tplSrc, tplText, tplHeaders := rt.resolveTemplateSource(r.Context(), plan, profile, settingsMain)
	bOpts := rt.buildGeneratorOptions(r.Context(), profile, settingsMain, targetFormat, ua, searchParams, subName, plan, multiSocks, pipeline, tplSrc, tplText, isChinaClient, intervalSec)

	combinedList := strings.Join(pipeline.Nodes, "\n")
	if (targetFormat == "base64" || targetFormat == "nodes") && strings.EqualFold(searchParams["node-order"], "manual-region") {
		compact := bOpts.CompactNames == nil || *bOpts.CompactNames
		combinedList = subscription.SortShadowrocketNodeList(combinedList, bOpts.PreferredProxyKeys, compact)
	}

	origin := resolvePublicOrRequestOrigin(r, rt.publicURL)
	simSubURL := ""
	if origin != "" {
		if share != nil {
			subPathSeg := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
			simSubURL = origin + "/" + subPathSeg + "/" + share.Token
		} else if profile != nil {
			subPathSeg := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
			linkID := trimmedStr(profile, "linkId")
			if linkID == "" {
				linkID = trimmedStr(profile, "id")
			}
			simSubURL = origin + "/" + subPathSeg + "/" + linkID
		} else {
			myTok := trimmedStr(settingsMain, "myToken")
			if myTok != "" {
				simSubURL = origin + "/" + myTok
			}
		}
	}

	rendered := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat:     targetFormat,
		CombinedNodeList: combinedList,
		SubName:          subName,
		Config:           settingsMain,
		BuiltinOptions:   bOpts,
		TemplateSource:   tplSrc,
		TemplateText:     tplText,
		ManagedConfigUrl: simSubURL,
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

	headers := make(map[string]string)
	for hk, hv := range rendered.Headers {
		if hv != "" {
			headers[hk] = hv
		}
	}
	for hk, hv := range tplHeaders {
		if hv != "" {
			headers[hk] = hv
		}
	}
	headers["Content-Type"] = rendered.ContentType
	if !explicitZero {
		headers["Profile-Update-Interval"] = strconv.Itoa(headerHours)
	}
	if profTitle := encodeProfileTitleHeader(subName); profTitle != "" {
		headers["Profile-Title"] = profTitle
	}
	if simSubURL != "" {
		headers["Profile-Web-Page-Url"] = simSubURL
	}
	headers["Content-Disposition"] = buildContentDisposition(subName, targetFormat, "")
	headers["X-MiHub-Mode"] = "builtin-" + targetFormat
	headers["Cache-Control"] = "private, no-cache"
	headers["ETag"] = computeSubscriptionETag(
		rendered.Content,
		headers["Subscription-Userinfo"],
		headers["Profile-Title"],
		headers["Profile-Update-Interval"],
	)

	compat := subscription.EvaluateTargetCompatibility(pipeline.Nodes, targetFormat, ua, searchParams)

	maxBytes := req.MaxPreviewBytes
	if maxBytes <= 0 {
		maxBytes = 32768
	} else if maxBytes < 1024 {
		maxBytes = 1024
	} else if maxBytes > 262144 {
		maxBytes = 262144
	}
	preview, truncated := truncateUTF8Bytes(rendered.Content, maxBytes)

	selfHostedSkippedReason := ""
	if pipeline.SkippedAuthSelfHosted > 0 && identity.MemberID == "" {
		selfHostedSkippedReason = "no_user_selected"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":           true,
		"profileName":       subName,
		"detectedTarget":    targetFormat,
		"isMetaCore":        isMetaCore,
		"singboxVersion":    sbVer,
		"isPortalCandidate": isPortalCandidate,
		"resolvedIdentity": map[string]any{
			"memberId":      identity.MemberID,
			"displayName":   displayName,
			"anonymous":     identity.MemberID == "",
			"isMemberShare": identity.IsMemberShare,
			"shareKind":     identity.ShareKind,
		},
		"skippedAuthSelfHostedCount": pipeline.SkippedAuthSelfHosted,
		"selfHostedSkippedReason":    selfHostedSkippedReason,
		"sharePolicy":                sharePolicy,
		"headers":                    headers,
		"compatibility":              compat,
		"nodeCount":                  pipeline.RealNodeCount,
		"totalBytes":                 len(rendered.Content),
		"truncated":                  truncated,
		"preview":                    preview,
	})
}
