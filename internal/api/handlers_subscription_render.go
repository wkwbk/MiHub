package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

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

func applyOperatorsIR(irs []*core.NodeIR, opsRaw any, ctx *core.OperatorContext) []*core.NodeIR {
	if len(irs) == 0 || opsRaw == nil {
		return irs
	}
	var ops []core.OperatorRule
	if b, err := json.Marshal(opsRaw); err == nil && json.Unmarshal(b, &ops) == nil && len(ops) > 0 {
		return core.RunOperatorChainIR(irs, ops, ctx)
	}
	return irs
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

func resolveSubscriptionDisplayName(settingsMain, primaryPlan map[string]any, user *protocol.UserSpec, sub *repo.UserSubscription) string {
	subName := trimmedStr(settingsMain, "fileName")
	if subName == "" {
		subName = "MiHub"
	}
	if primaryPlan != nil && trimmedStr(primaryPlan, "name") != "" {
		subName = trimmedStr(primaryPlan, "name")
	}
	if sub != nil && strings.TrimSpace(sub.DisplayName) != "" {
		subName = strings.TrimSpace(sub.DisplayName)
	} else if user != nil && strings.TrimSpace(user.Email) != "" && primaryPlan == nil {
		subName = strings.TrimSpace(user.Email)
	}
	return subName
}

func applyUserSubExpiryToUserInfo(pipeline *builtSubscriptionPipeline, user *protocol.UserSpec, sub *repo.UserSubscription, nowMs int64) string {
	if sub != nil && sub.HideTrafficInfo {
		return ""
	}
	var effExpSec int64
	if user != nil && user.ExpiryTime > 0 {
		effExpSec = user.ExpiryTime / 1000
	}
	if sub != nil {
		var subExpSec int64
		if sub.ExpiresAt != nil && *sub.ExpiresAt > 0 {
			subExpSec = *sub.ExpiresAt / 1000
		} else if sub.ExpireMode == "after_first_use" && sub.FirstUsedAt == nil && sub.ExpireDurationSec > 0 {
			subExpSec = (nowMs + sub.ExpireDurationSec*1000) / 1000
		}
		if subExpSec > 0 && (effExpSec <= 0 || subExpSec < effExpSec) {
			effExpSec = subExpSec
		}
	}
	if effExpSec > 0 {
		if pipeline.AggregatedUserInfo == nil {
			pipeline.AggregatedUserInfo = make(map[string]int64)
		}
		if curExp := pipeline.AggregatedUserInfo["expire"]; curExp <= 0 || effExpSec < curExp {
			pipeline.AggregatedUserInfo["expire"] = effExpSec
		}
	}
	if len(pipeline.AggregatedUserInfo) > 0 {
		return subscription.FormatUserInfoHeader(pipeline.AggregatedUserInfo)
	}
	return ""
}

func (rt *Router) renderPreparedSubscriptionOutput(
	r *http.Request,
	profile, settingsMain map[string]any,
	targetFormat string,
	ua string,
	searchParams map[string]string,
	subName string,
	plan subscription.TransformPlan,
	multiSocks *subscription.MultiSocksConfig,
	pipeline builtSubscriptionPipeline,
	intervalSec int,
	managedConfigURL string,
	userInfoHdr string,
) (subscription.RenderOutputResult, map[string]string) {
	return rt.subSvc.renderPreparedOutput(
		r, profile, settingsMain, targetFormat, ua, searchParams,
		subName, plan, multiSocks, pipeline, intervalSec, managedConfigURL, userInfoHdr,
	)
}

func (rt *Router) writePortalHTML(
	w http.ResponseWriter,
	r *http.Request,
	primaryPlan, settingsMain map[string]any,
	searchParams map[string]string,
	pipeline builtSubscriptionPipeline,
	user *protocol.UserSpec,
	sub *repo.UserSubscription,
	statusReason string,
) {
	subName := resolveSubscriptionDisplayName(settingsMain, primaryPlan, user, sub)
	siteTitle := trimmedStr(settingsMain, "subPortalTitle")
	if siteTitle == "" {
		siteTitle = subName
	}
	notice := ""
	if sub != nil {
		notice = strings.TrimSpace(sub.PortalNotice)
	}
	if notice == "" {
		notice = trimmedStr(settingsMain, "subPortalNotice")
	}
	locale := trimmedStr(settingsMain, "defaultLocale")
	if locale == "" {
		locale = "zh-CN"
	}

	var up, down, total, rem int64
	if (sub == nil || !sub.HideTrafficInfo) && pipeline.AggregatedUserInfo != nil {
		up = pipeline.AggregatedUserInfo["upload"]
		down = pipeline.AggregatedUserInfo["download"]
		total = pipeline.AggregatedUserInfo["total"]
		if total > up+down {
			rem = total - (up + down)
		}
	}
	expireText := ""
	expireStatus := ""
	expireState := "active"
	var expTime time.Time
	hasExp := false
	if user != nil && user.ExpiryTime > 0 {
		expTime = time.UnixMilli(user.ExpiryTime)
		hasExp = true
	}
	if sub != nil && sub.ExpiresAt != nil && *sub.ExpiresAt > 0 {
		subExp := time.UnixMilli(*sub.ExpiresAt)
		if !hasExp || subExp.Before(expTime) {
			expTime = subExp
			hasExp = true
		}
	} else if !hasExp && (sub == nil || !sub.HideTrafficInfo) && pipeline.AggregatedUserInfo != nil {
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
			expireState = "expired"
		} else if time.Until(expTime) <= 7*24*time.Hour {
			expireStatus = "即将到期"
			expireState = "expiring_soon"
		}
	} else if pipeline.IsExpired {
		expireStatus = "已到期"
		expireState = "expired"
	}

	multiSocksCfg := resolveMultiSocksOptions(primaryPlan, settingsMain, searchParams)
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
		irs := pipeline.NodeIRs
		if len(irs) == 0 && len(pipeline.Nodes) > 0 {
			irs = core.ParseURLsToNodeIRs(pipeline.Nodes, core.BatchParseOptions{})
		}
		bindings := subscription.BuildMultiSocksBindings(irs, multiSocksCfg)
		bMaps := make([]map[string]any, 0, len(bindings))
		for _, b := range bindings {
			bMaps = append(bMaps, map[string]any{
				"port":        b.Port,
				"listen":      b.Listen,
				"protocol":    b.Protocol,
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
		"expireState":   expireState,
		"nodeCount":     pipeline.RealNodeCount,
		"defaultLocale": locale,
		"multiSocks":    multiSocksPayload,
	}
	if shareInfo := buildUserSubPortalInfo(user, sub, time.Now().UnixMilli(), statusReason); shareInfo != nil {
		payload["shareInfo"] = shareInfo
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
		case "clash", "clash-proxies":
			ext = "yaml"
		case "singbox":
			ext = "json"
		case "surge", "loon", "quanx":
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
