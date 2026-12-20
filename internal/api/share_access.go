package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/webui"
)

type shareGraceCachedResp struct {
	Token       string            `json:"token"`
	UsedCount   int64             `json:"usedCount"`
	External    bool              `json:"external,omitempty"`
	Content     string            `json:"content,omitempty"`
	GzipContent []byte            `json:"-"`
	ContentType string            `json:"contentType,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

func matchesAllowedShareClient(ua string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return false
	}
	for _, item := range allowed {
		switch strings.ToLower(strings.TrimSpace(item)) {
		case "clash":
			if containsAny(lower, "clash", "mihomo", "verge", "flclash", "flyclash", "butterfly", "stash", "sparkle", "nyanpasu", "karing", "surfboard", "yuetu", "月兔", "cfw", "meta", "nekobox", "nekoray", "nikki", "openclash", "shellcrash") {
				return true
			}
		case "singbox", "sing-box":
			if containsAny(lower, "sing-box", "singbox", "sfa/", "sfa ", "sfi/", "sfi ", "sfm/", "sfm ", "sft/", "sft ", "sfl/", "sfl ", "sfra", "hiddify", "exclave", "sagernet", "husi") {
				return true
			}
		case "shadowrocket":
			if strings.Contains(lower, "shadowrocket") {
				return true
			}
		case "surge":
			if strings.Contains(lower, "surge") {
				return true
			}
		case "loon":
			if strings.Contains(lower, "loon") {
				return true
			}
		case "quanx":
			if strings.Contains(lower, "quantumult") {
				return true
			}
		case "egern":
			if strings.Contains(lower, "egern") {
				return true
			}
		case "v2ray":
			if containsAny(lower, "v2ray", "v2raytun", "v2box", "streisand", "nekobox", "nekoray", "passwall", "kitsunebi", "potatso", "exclave", "sagernet", "husi", "matsuri", "happ", "foxray", "throne") {
				return true
			}
		}
	}
	return false
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func shareGracePrefix(shareID string) string {
	return repo.RuntimePrefixShareGrace + strings.TrimSpace(shareID) + ":"
}

func shareGraceCacheKey(shareID, token, clientIP, ua string) string {
	tokSum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(token))))
	fpSum := sha256.Sum256([]byte(strings.TrimSpace(clientIP) + "|" + strings.TrimSpace(ua)))
	return fmt.Sprintf("%s%s:%s:%s", repo.RuntimePrefixShareGrace, shareID, hex.EncodeToString(tokSum[:4]), hex.EncodeToString(fpSum[:8]))
}

func sharePasscodeFailCacheKey(shareID, clientIP string) string {
	ipSum := sha256.Sum256([]byte(strings.TrimSpace(clientIP)))
	return fmt.Sprintf("share_passcode_fail:%s:%s", shareID, hex.EncodeToString(ipSum[:8]))
}

func (rt *Router) isSharePasscodeLocked(ctx context.Context, shareID, clientIP string) bool {
	if rt.cache == nil {
		return false
	}
	var state struct {
		Count int `json:"count"`
	}
	if ok, err := rt.cache.GetJSON(ctx, sharePasscodeFailCacheKey(shareID, clientIP), &state); err == nil && ok {
		return state.Count >= 10
	}
	return false
}

func (rt *Router) bumpSharePasscodeFail(ctx context.Context, shareID, clientIP string) {
	if rt.cache == nil {
		return
	}
	key := sharePasscodeFailCacheKey(shareID, clientIP)
	_ = rt.cache.UpdateJSONAtomic(ctx, key, func(raw []byte, found bool) (any, *int64, bool, error) {
		var state struct {
			Count int `json:"count"`
		}
		if found && len(raw) > 0 {
			_ = json.Unmarshal(raw, &state)
		}
		state.Count++
		expMs := time.Now().Add(10 * time.Minute).UnixMilli()
		return state, &expMs, true, nil
	})
}

func (rt *Router) clearSharePasscodeFail(ctx context.Context, shareID, clientIP string) {
	if rt.cache == nil {
		return
	}
	_ = rt.cache.Delete(ctx, sharePasscodeFailCacheKey(shareID, clientIP))
}

func shareExtCallbackCacheKey(shareID, nonce string) string {
	return "share_ext_cb:" + shareID + ":" + nonce
}

func (rt *Router) issueShareExtCallbackNonce(ctx context.Context, shareID string) string {
	if rt.cache == nil {
		return ""
	}
	nonce := "shcb_" + randomHex(12)
	expMs := time.Now().Add(60 * time.Second).UnixMilli()
	_ = rt.cache.PutJSON(ctx, shareExtCallbackCacheKey(shareID, nonce), map[string]any{"ts": time.Now().UnixMilli()}, &expMs)
	return nonce
}

func (rt *Router) consumeShareExtCallbackNonce(ctx context.Context, shareID, nonce string) bool {
	if rt.cache == nil || strings.TrimSpace(nonce) == "" {
		return false
	}
	key := shareExtCallbackCacheKey(shareID, strings.TrimSpace(nonce))
	consumed, err := rt.cache.ConsumeKey(ctx, key)
	return err == nil && consumed
}

func checkSharePasscodeMatch(candidate, expected string) bool {
	if expected == "" {
		return true
	}
	if len(candidate) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(expected)) == 1
}

func appendQueryParamToURL(rawURL, key, value string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func normalizeShareLockedTarget(lockedTarget, ua string, searchParams map[string]string) string {
	lt := strings.ToLower(strings.TrimSpace(lockedTarget))
	if lt == "" {
		return ""
	}
	if lt == "surge" {
		return subscription.DetermineTargetFormat(ua, mergeParamTarget(searchParams, "surge"))
	}
	if lt == "sing-box" {
		return "singbox"
	}
	return lt
}

func shareDeniedNoticeNodeURL(reason string) string {
	msg := "此分享链接已失效"
	switch reason {
	case "disabled":
		msg = "此分享链接已停用"
	case "expired":
		msg = "此分享链接已到期"
	case "burned":
		msg = "此分享链接阅后即焚已失效"
	case "exhausted":
		msg = "此分享链接访问次数已用尽"
	case "ip_limit":
		msg = "此分享链接已达设备 IP 上限"
	case "passcode_invalid":
		msg = "此分享链接提取码错误或未提供"
	}
	return virtualInfoNodeBase + url.PathEscape(msg)
}

func (rt *Router) writeShareDeniedResponse(
	w http.ResponseWriter,
	r *http.Request,
	settingsMain map[string]any,
	profile map[string]any,
	share *repo.ProfileShare,
	reason, targetFormat, subName, matchFilename, routeToken, ua string,
) {
	rejectReason := "share_denied:" + strings.TrimSpace(reason)
	if strings.TrimSpace(reason) == "" {
		rejectReason = "share_denied"
	}
	if share == nil || share.FailAction != "notice_node" {
		setRequestRejectReason(w, rejectReason)
		disguise, _ := settingsMain["disguise"].(map[string]any)
		WriteDisguiseBlockedResponse(w, r, disguise)
		rt.recordBlockedSubscriptionAccessAsync(
			r, settingsMain, profile, share,
			routeToken, subName, targetFormat, ua, rejectReason,
			resolveDisguiseHTTPStatus(r, disguise),
		)
		return
	}
	if strings.TrimSpace(targetFormat) == "" {
		targetFormat = "base64"
	}
	if strings.TrimSpace(subName) == "" {
		subName = "MiHub"
	}
	rendered := subscription.RenderOutput(subscription.RenderOutputOptions{
		TargetFormat:     targetFormat,
		CombinedNodeList: shareDeniedNoticeNodeURL(reason),
		SubName:          subName,
		Config:           settingsMain,
		BuiltinOptions:   subscription.BuiltinGeneratorOptions{FileName: subName},
		TemplateSource:   subscription.TemplateSourceDescriptor{Kind: "none"},
		ManagedConfigUrl: buildFullRequestURL(r),
	})
	for hk, hv := range rendered.Headers {
		w.Header().Set(hk, hv)
	}
	w.Header().Set("Content-Type", rendered.ContentType)
	w.Header().Set("Content-Disposition", buildContentDisposition(subName, targetFormat, matchFilename))
	w.Header().Set("Cache-Control", "no-store, no-cache")
	w.Header().Set("X-MiHub-Share-Denied", reason)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(rendered.Content))
	}
	rt.recordBlockedSubscriptionAccessAsync(
		r, settingsMain, profile, share,
		routeToken, subName, targetFormat, ua, rejectReason,
		http.StatusOK,
	)
}

func buildSharePortalInfo(share *repo.ProfileShare, nowMs int64, statusReason string) map[string]any {
	if share == nil {
		return nil
	}
	effMax := share.EffectiveMaxUses()
	var remaining any = nil
	if effMax > 0 {
		rem := effMax - share.UsedCount
		if rem < 0 {
			rem = 0
		}
		remaining = rem
	}
	status := repo.ComputeProfileShareStatus(share, nowMs)
	if statusReason != "" {
		status = statusReason
	}
	return map[string]any{
		"isShare":           true,
		"burnAfterRead":     share.BurnAfterRead,
		"maxUses":           effMax,
		"usedCount":         share.UsedCount,
		"remainingUses":     remaining,
		"expireMode":        share.ExpireMode,
		"expireDurationSec": share.ExpireDurationSec,
		"pendingActivation": share.ExpireMode == "after_first_use" && share.FirstUsedAt == nil,
		"status":            status,
		"statusReason":      statusReason,
		"hideTrafficInfo":   share.HideTrafficInfo,
		"lockedTarget":      share.LockedTarget,
		"allowedClients":    append([]string(nil), share.AllowedClients...),
		"graceSeconds":      share.GraceSeconds,
	}
}

func (rt *Router) renderInjectedPortalHTML(w http.ResponseWriter, settingsMain map[string]any, payload map[string]any, siteTitle string) {
	var portalCustomPage map[string]any
	if rawPP, ok := settingsMain["portalCustomPage"].(map[string]any); ok && rawPP != nil {
		portalCustomPage = rawPP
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
	if portalCustomPage != nil {
		htmlStr = rewritePortalTitleHTML(htmlStr, portalCustomPage, siteTitle)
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

func (rt *Router) writePortalPasscodeGateHTML(w http.ResponseWriter, r *http.Request, settingsMain map[string]any, title, siteTitle string, passcodeError bool) {
	locale := trimmedStr(settingsMain, "defaultLocale")
	if locale == "" {
		locale = "zh-CN"
	}
	payload := map[string]any{
		"version":          agent.GetMasterVersion(),
		"title":            title,
		"subName":          title,
		"siteTitle":        siteTitle,
		"notice":           "",
		"subscriptionUrl":  "",
		"pathname":         r.URL.Path,
		"isExpired":        false,
		"passcodeRequired": true,
		"passcodeError":    passcodeError,
		"traffic": map[string]int64{
			"upload":    0,
			"download":  0,
			"total":     0,
			"remaining": 0,
		},
		"expireText":    "",
		"expireStatus":  "",
		"nodeCount":     0,
		"defaultLocale": locale,
		"multiSocks": map[string]any{
			"enabled":        false,
			"lite":           false,
			"listen":         "127.0.0.1",
			"startPort":      42001,
			"maxPorts":       300,
			"hasAuth":        false,
			"totalRealNodes": 0,
			"bindings":       []any{},
		},
	}
	rt.renderInjectedPortalHTML(w, settingsMain, payload, siteTitle)
}
