package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type subscriptionSimulateRequest struct {
	UserID          string            `json:"userId,omitempty"`
	PlanID          string            `json:"planId,omitempty"`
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

	var (
		user        *protocol.UserSpec
		sub         *repo.UserSubscription
		primaryPlan map[string]any
	)

	uid := strings.TrimSpace(req.UserID)
	planIDReq := strings.TrimSpace(req.PlanID)

	if uid != "" {
		loadedSub, ok, sErr := rt.data.GetUserSubscriptionByUserID(r.Context(), uid)
		if sErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load user subscription")
			return
		}
		if !ok || loadedSub == nil {
			loadedSub, ok, sErr = rt.data.GetUserSubscriptionByToken(r.Context(), uid)
			if sErr != nil {
				writeError(w, http.StatusInternalServerError, "failed to load user subscription")
				return
			}
		}
		if !ok || loadedSub == nil {
			writeError(w, http.StatusNotFound, "user subscription not found")
			return
		}
		sub = loadedSub
		if rt.master != nil {
			if snap, uFound := rt.master.GetUserSnapshot(sub.UserID); uFound {
				userCopy := snap
				user = &userCopy
			}
		}
		if pid := strings.TrimSpace(sub.PlanID); pid != "" {
			if p, pFound, _ := rt.data.GetProfileByID(r.Context(), pid); pFound && p != nil && recordEnabledDefaultTrue(p) {
				primaryPlan = p
			}
		}
	} else if planIDReq != "" {
		p, ok, pErr := rt.data.GetProfileByID(r.Context(), planIDReq)
		if pErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load plan")
			return
		}
		if !ok || p == nil {
			writeError(w, http.StatusNotFound, "plan not found")
			return
		}
		primaryPlan = p
	}

	ua := strings.TrimSpace(req.UserAgent)
	isPortalCandidate := subscription.ShouldRouteToBrowserPortal(strings.TrimSpace(req.Accept), ua, searchParams)
	targetFormat := resolveQueryTargetFormat(ua, primaryPlan, searchParams)
	if sub != nil && sub.LockedTarget != "" {
		if lt := normalizeShareLockedTarget(sub.LockedTarget, ua, searchParams); lt != "" {
			targetFormat = lt
		}
	}

	isMetaCore := subscription.IsMetaCore(ua, searchParams)
	sbVer := subscription.ParseSingboxClientVersion(ua, searchParams)

	subName := resolveSubscriptionDisplayName(settingsMain, primaryPlan, user, sub)

	var sharePolicy map[string]any
	nowMs := time.Now().UnixMilli()
	if sub != nil {
		userEnabled := user == nil || user.Enable
		status := repo.ComputeUserSubStatus(sub, userEnabled, nowMs)
		allowed := true
		reason := ""
		if !userEnabled {
			allowed = false
			reason = "disabled"
		} else if sub.ExpiresAt != nil && nowMs >= *sub.ExpiresAt {
			allowed = false
			reason = "expired"
		} else if effMax := sub.EffectiveMaxUses(); effMax > 0 && sub.UsedCount >= effMax {
			allowed = false
			if sub.BurnAfterRead {
				reason = "burned"
			} else {
				reason = "exhausted"
			}
		} else if sub.ClientPolicy == "proxy_only" && !subscription.IsKnownProxyClientAgent(ua) {
			allowed = false
			reason = "user_sub_proxy_only"
		} else if len(sub.AllowedClients) > 0 && !isPortalCandidate && !matchesAllowedShareClient(ua, sub.AllowedClients) {
			allowed = false
			reason = "user_sub_client_not_allowed"
		}
		var remainingUses any
		if effMax := sub.EffectiveMaxUses(); effMax > 0 {
			rem := effMax - sub.UsedCount
			if rem < 0 {
				rem = 0
			}
			remainingUses = rem
		}
		sharePolicy = map[string]any{
			"isUserSub":      true,
			"status":         status,
			"allowed":        allowed,
			"reason":         reason,
			"lockedTarget":   sub.LockedTarget,
			"allowedClients": append([]string(nil), sub.AllowedClients...),
			"clientPolicy":   sub.ClientPolicy,
			"remainingUses":  remainingUses,
		}
	}

	effectiveSettings := settingsMain
	if sub != nil && sub.HideTrafficInfo {
		effectiveSettings = cloneMap(settingsMain)
		effectiveSettings["enableTrafficNode"] = false
	}

	identity := resolveRequestIdentity(user)
	identity.UserSub = sub
	displayName := ""
	if user != nil {
		displayName = strings.TrimSpace(user.Email)
		if displayName == "" {
			displayName = user.ID
		}
	} else if identity.UserID != "" {
		displayName = identity.UserID
	}

	pipeline := rt.subSvc.collectAndBuildForPlan(r.Context(), primaryPlan, false, effectiveSettings, searchParams, false, identity)

	userInfoHdr := applyUserSubExpiryToUserInfo(&pipeline, user, sub, nowMs)

	plan := subscription.ResolveEffectiveTransformPlan(primaryPlan, settingsMain, searchParams, ua)
	multiSocks := resolveMultiSocksOptions(primaryPlan, settingsMain, searchParams)
	if multiSocks != nil && multiSocks.Enabled && multiSocks.ExplicitByQuery &&
		(targetFormat == "base64" || targetFormat == "nodes" || targetFormat == "v2rayn") {
		targetFormat = "clash"
	}

	headerHours, intervalSec, explicitZero := resolveEffectiveInterval(primaryPlan, settingsMain)

	origin := resolvePublicOrRequestOrigin(r, rt.publicURL)
	simSubURL := ""
	if origin != "" {
		subPathSeg := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
		if sub != nil && sub.Token != "" {
			simSubURL = origin + "/" + subPathSeg + "/" + sub.Token
		}
	}

	rendered, tplHeaders := rt.renderPreparedSubscriptionOutput(r, primaryPlan, settingsMain, targetFormat, ua, searchParams, subName, plan, multiSocks, pipeline, intervalSec, simSubURL, userInfoHdr)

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

	compat := subscription.EvaluateTargetCompatibilityIR(pipeline.NodeIRs, pipeline.ClashProxyProviders, targetFormat, ua, searchParams)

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
	if pipeline.SkippedAuthSelfHosted > 0 && identity.UserID == "" {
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
			"userId":      identity.UserID,
			"displayName": displayName,
			"anonymous":   identity.UserID == "",
			"userKind":    identity.UserKind,
		},
		"skippedAuthSelfHostedCount": pipeline.SkippedAuthSelfHosted,
		"selfHostedSkippedReason":    selfHostedSkippedReason,
		"sharePolicy":                sharePolicy,
		"headers":                    headers,
		"compatibility":              compat,
		"nodeCount":                  pipeline.RealNodeCount,
		"proxyProviderCount":         len(pipeline.ClashProxyProviders),
		"totalBytes":                 len(rendered.Content),
		"truncated":                  truncated,
		"preview":                    preview,
	})
}
