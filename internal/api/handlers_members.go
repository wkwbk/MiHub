package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

var (
	userSubTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	reservedUserTokens  = map[string]struct{}{
		"profiles": {}, "profile": {}, "all": {}, "auto": {}, "default": {},
		"admin": {}, "login": {}, "api": {}, "sub": {}, "s": {},
		"share": {}, "shares": {}, "panel": {}, "cron": {}, "token": {},
		"users": {}, "members": {},
	}
	validLockedTargets = map[string]struct{}{
		"clash": {}, "singbox": {}, "surge": {}, "loon": {}, "quanx": {},
		"base64": {}, "nodes": {},
	}
	validSubClients = map[string]string{
		"clash":        "clash",
		"singbox":      "singbox",
		"sing-box":     "singbox",
		"shadowrocket": "shadowrocket",
		"surge":        "surge",
		"loon":         "loon",
		"quanx":        "quanx",
		"quantumult":   "quanx",
		"v2ray":        "v2ray",
		"v2rayn":       "v2ray",
	}
)

func parseSinglePlanID(body map[string]any) (string, bool, error) {
	if body == nil {
		return "", false, nil
	}
	raw, ok := body["planId"]
	if !ok {
		if subObj, hasSub := body["subscription"].(map[string]any); hasSub && subObj != nil {
			raw, ok = subObj["planId"]
		}
	}
	if !ok {
		return "", false, nil
	}
	if raw == nil {
		return "", true, nil
	}
	s, isStr := raw.(string)
	if !isStr {
		return "", true, fmt.Errorf("planId 必须为字符串")
	}
	return strings.TrimSpace(s), true, nil
}

func (rt *Router) generateUniqueUserSubToken(ctx context.Context) (string, error) {
	for range 12 {
		cand := repo.GenerateUserSubToken()
		exists, err := rt.data.UserSubTokenExists(ctx, cand, "")
		if err != nil {
			return "", err
		}
		if !exists {
			return cand, nil
		}
	}
	return repo.GenerateUserSubToken(), nil
}

func parseMemberUpsertRequestFromMap(body map[string]any, existing *protocol.UserSpec) (protocol.UpsertUserRequest, error) {
	var req protocol.UpsertUserRequest
	if existing != nil {
		req.Kind = protocol.NormalizeUserKind(existing.Kind)
		req.Email = existing.Email
		req.Note = existing.Note
		req.UUID = existing.UUID
		req.Password = existing.Password
		req.Flow = existing.Flow
		en := existing.Enable
		req.Enable = &en
		req.ExpiryTime = existing.ExpiryTime
		req.TotalGB = existing.TotalGB
		req.ResetDay = existing.ResetDay
		req.MaxOnlineIPs = existing.MaxOnlineIPs
		req.MaxIPAction = existing.MaxIPAction
	}
	if v, ok := body["kind"]; ok && v != nil {
		req.Kind = protocol.NormalizeUserKind(fmt.Sprint(v))
	}
	if v, ok := body["email"]; ok && v != nil {
		req.Email = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["note"]; ok && v != nil {
		req.Note = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["uuid"]; ok && v != nil {
		req.UUID = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["password"]; ok && v != nil {
		req.Password = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["flow"]; ok && v != nil {
		req.Flow = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["enable"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return req, fmt.Errorf("enable 必须为布尔值")
		}
		req.Enable = &b
	}
	if v, ok := body["totalGB"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return req, fmt.Errorf("totalGB 必须为非负整数（字节）")
		}
		req.TotalGB = n
	}
	if v, ok := body["expiryTime"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return req, fmt.Errorf("expiryTime 必须为非负整数（毫秒时间戳）")
		}
		req.ExpiryTime = n
	}
	if v, ok := body["resetDay"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 || n > 28 {
			return req, fmt.Errorf("resetDay 必须为 0 到 28 之间的整数")
		}
		req.ResetDay = int(n)
	}
	if v, ok := body["maxOnlineIps"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return req, fmt.Errorf("maxOnlineIps 必须为非负整数")
		}
		req.MaxOnlineIPs = int(n)
	}
	if v, ok := body["maxIpAction"]; ok && v != nil {
		req.MaxIPAction = strings.TrimSpace(fmt.Sprint(v))
	}
	return req, nil
}

func (rt *Router) validateUserSubTokenAvailable(ctx context.Context, token, excludeUserID string) error {
	tok := strings.TrimSpace(token)
	if !userSubTokenPattern.MatchString(tok) {
		return fmt.Errorf("订阅令牌仅支持 4-64 位字母、数字、下划线或连字符")
	}
	if _, reserved := reservedUserTokens[strings.ToLower(tok)]; reserved {
		return fmt.Errorf("令牌 %q 为系统保留关键字，请更换", tok)
	}
	exists, err := rt.data.UserSubTokenExists(ctx, tok, excludeUserID)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("订阅令牌 %q 已被其他用户占用", tok)
	}
	return nil
}

func extractUserSubPatchMap(body map[string]any) map[string]any {
	if rawSub, ok := body["subscription"].(map[string]any); ok && rawSub != nil {
		return rawSub
	}
	subKeys := []string{
		"token", "displayName", "description", "tags", "burnAfterRead", "maxUses",
		"graceSeconds", "expireMode", "expireDurationSec", "expiresAt", "passcode",
		"lockedTarget", "hideTrafficInfo", "clientPolicy", "allowedClients",
		"maxUniqueIps", "ipWindowHours", "failAction", "shortLink",
		"notifyOnAccess", "fetchMinInterval", "fetchLimitMode",
		"portalMode", "portalRedirectUrl", "portalNotice",
	}
	out := make(map[string]any)
	for _, k := range subKeys {
		if v, has := body[k]; has {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func applyAndValidateUserSubPayload(sub *repo.UserSubscription, body map[string]any, isCreate bool, nowMs int64) error {
	if body == nil {
		return nil
	}
	if v, ok := body["token"]; ok && v != nil {
		sub.Token = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["displayName"]; ok && v != nil {
		dn := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(dn) > 120 {
			return fmt.Errorf("显示名称最多 120 个字符")
		}
		sub.DisplayName = dn
	}
	if v, ok := body["description"]; ok && v != nil {
		desc := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(desc) > 500 {
			return fmt.Errorf("描述最多 500 个字符")
		}
		sub.Description = desc
	}
	if v, ok := body["tags"]; ok {
		sub.Tags = repo.NormalizeTagArray(v)
	}
	if v, ok := body["burnAfterRead"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("burnAfterRead 必须为布尔值")
		}
		sub.BurnAfterRead = b
	}
	if v, ok := body["maxUses"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return fmt.Errorf("maxUses 必须为非负整数")
		}
		sub.MaxUses = n
	}
	if v, ok := body["graceSeconds"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 || n > 86400 {
			return fmt.Errorf("graceSeconds 必须为 0 到 86400 之间的整数")
		}
		sub.GraceSeconds = n
	}
	if v, ok := body["passcode"]; ok && v != nil {
		pc := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(pc) > 64 {
			return fmt.Errorf("访问口令最多 64 个字符")
		}
		sub.Passcode = pc
	}
	if v, ok := body["lockedTarget"]; ok && v != nil {
		lt := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if lt == "sing-box" {
			lt = "singbox"
		}
		if lt != "" {
			if _, okLT := validLockedTargets[lt]; !okLT {
				return fmt.Errorf("lockedTarget 格式不受支持: %s", lt)
			}
		}
		sub.LockedTarget = lt
	}
	if v, ok := body["hideTrafficInfo"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("hideTrafficInfo 必须为布尔值")
		}
		sub.HideTrafficInfo = b
	}
	if v, ok := body["clientPolicy"]; ok && v != nil {
		cp := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if cp != "inherit" && cp != "proxy_only" {
			return fmt.Errorf("clientPolicy 仅支持 inherit 或 proxy_only")
		}
		sub.ClientPolicy = cp
	}
	if v, ok := body["allowedClients"]; ok {
		if v == nil {
			sub.AllowedClients = []string{}
		} else {
			var rawList []string
			switch arr := v.(type) {
			case []string:
				rawList = arr
			case []any:
				for _, el := range arr {
					if el != nil {
						rawList = append(rawList, fmt.Sprint(el))
					}
				}
			default:
				return fmt.Errorf("allowedClients 必须为字符串数组")
			}
			norm := make([]string, 0, len(rawList))
			seen := make(map[string]struct{}, len(rawList))
			for _, c := range rawList {
				mapped, okC := validSubClients[strings.ToLower(strings.TrimSpace(c))]
				if !okC {
					return fmt.Errorf("allowedClients 包含不支持的客户端类型: %s", c)
				}
				if _, dup := seen[mapped]; !dup {
					seen[mapped] = struct{}{}
					norm = append(norm, mapped)
				}
			}
			sub.AllowedClients = norm
		}
	}
	if v, ok := body["maxUniqueIps"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return fmt.Errorf("maxUniqueIps 必须为非负整数")
		}
		sub.MaxUniqueIPs = n
	}
	if v, ok := body["ipWindowHours"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 1 || n > 720 {
			return fmt.Errorf("ipWindowHours 必须为 1 到 720 之间的整数")
		}
		sub.IPWindowHours = n
	}
	if v, ok := body["failAction"]; ok && v != nil {
		fa := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if fa != "disguise" && fa != "notice_node" {
			return fmt.Errorf("failAction 仅支持 disguise 或 notice_node")
		}
		sub.FailAction = fa
	}
	if v, ok := body["notifyOnAccess"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("notifyOnAccess 必须为布尔值")
		}
		sub.NotifyOnAccess = b
	}
	if v, exists := body["fetchMinInterval"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			sub.FetchMinInterval = nil
		} else if n, okNum := repo.ToInt64(v); !okNum || n < 0 || n > 1440 {
			return fmt.Errorf("fetchMinInterval 必须为 0 到 1440 之间的整数")
		} else {
			sub.FetchMinInterval = &n
		}
	}
	if v, exists := body["fetchLimitMode"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			sub.FetchLimitMode = ""
		} else {
			mode := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if mode != "cache" && mode != "strict" {
				return fmt.Errorf("fetchLimitMode 仅支持 cache、strict 或留空继承全局")
			}
			sub.FetchLimitMode = mode
		}
	}
	if v, exists := body["portalMode"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			sub.PortalMode = "inherit"
		} else {
			pm := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if pm != "inherit" && pm != "portal" && pm != "redirect" && pm != "raw" {
				return fmt.Errorf("portalMode 仅支持 inherit、portal、redirect 或 raw")
			}
			sub.PortalMode = pm
		}
	}
	if v, exists := body["portalRedirectUrl"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			sub.PortalRedirectURL = ""
		} else {
			u := strings.TrimSpace(fmt.Sprint(v))
			if !repo.IsValidHTTPURL(u) {
				return fmt.Errorf("门户跳转链接必须是有效的 http:// 或 https:// 地址")
			}
			sub.PortalRedirectURL = u
		}
	}
	if v, exists := body["portalNotice"]; exists {
		if v == nil {
			sub.PortalNotice = ""
		} else {
			notice := strings.TrimSpace(fmt.Sprint(v))
			if utf8.RuneCountInString(notice) > 2000 {
				return fmt.Errorf("门户公告最多 2000 个字符")
			}
			sub.PortalNotice = notice
		}
	}

	_, hasExpireMode := body["expireMode"]
	_, hasDurationSec := body["expireDurationSec"]
	_, hasExpiresAt := body["expiresAt"]
	if hasExpireMode {
		mode := strings.ToLower(strings.TrimSpace(fmt.Sprint(body["expireMode"])))
		switch mode {
		case "never", "duration", "after_first_use", "fixed":
			sub.ExpireMode = mode
		default:
			return fmt.Errorf("expireMode 仅支持 never、duration、after_first_use 或 fixed")
		}
	}
	if hasDurationSec {
		if body["expireDurationSec"] == nil || body["expireDurationSec"] == "" {
			sub.ExpireDurationSec = 0
		} else {
			n, okNum := repo.ToInt64(body["expireDurationSec"])
			if !okNum || n < 0 {
				return fmt.Errorf("expireDurationSec 必须为非负整数")
			}
			sub.ExpireDurationSec = n
		}
	}

	if !hasExpireMode && hasExpiresAt && body["expiresAt"] != nil && body["expiresAt"] != "" {
		sub.ExpireMode = "fixed"
	}

	switch sub.ExpireMode {
	case "never":
		sub.ExpireDurationSec = 0
		sub.ExpiresAt = nil
	case "duration":
		if sub.ExpireDurationSec <= 0 {
			return fmt.Errorf("固定时长模式需要大于 0 的 expireDurationSec")
		}
		if isCreate || hasExpireMode || hasDurationSec {
			exp := nowMs + sub.ExpireDurationSec*1000
			sub.ExpiresAt = &exp
		}
	case "after_first_use":
		if sub.ExpireDurationSec <= 0 {
			return fmt.Errorf("首次拉取后过期模式需要大于 0 的 expireDurationSec")
		}
		if sub.FirstUsedAt == nil {
			sub.ExpiresAt = nil
		} else if hasExpireMode || hasDurationSec {
			exp := *sub.FirstUsedAt + sub.ExpireDurationSec*1000
			sub.ExpiresAt = &exp
		}
	case "fixed":
		if hasExpiresAt {
			rawExp := body["expiresAt"]
			if rawExp == nil || rawExp == "" {
				sub.ExpiresAt = nil
			} else if n, okNum := repo.ToInt64(rawExp); okNum && n > 0 {
				if n < 1e12 {
					n *= 1000
				}
				sub.ExpiresAt = &n
			} else {
				return fmt.Errorf("expiresAt 必须为合法毫秒时间戳")
			}
		}
		if sub.ExpiresAt == nil || *sub.ExpiresAt <= 0 {
			return fmt.Errorf("固定截止时间模式需要有效的 expiresAt")
		}
	}

	if sub.BurnAfterRead && sub.MaxUses == 0 {
		sub.MaxUses = 1
	}
	return nil
}

// =========================================================================
// Global Unified User APIs: /api/members[/{id}[/{action}]]
// =========================================================================

func (rt *Router) buildUserOutletPayload(
	ctx context.Context,
	u protocol.UserSpec,
	sub *repo.UserSubscription,
	planByID map[string]map[string]any,
	shortLinks []repo.UserShortLinkRecord,
	nowMs int64,
) map[string]any {
	var boundPlan map[string]any
	if sub != nil {
		if pid := strings.TrimSpace(sub.PlanID); pid != "" {
			p := planByID[pid]
			pName := ""
			pEnabled := true
			if p != nil {
				pName = trimmedStr(p, "name")
				pEnabled = recordEnabledDefaultTrue(p)
			}
			boundPlan = map[string]any{
				"planId":   pid,
				"planName": pName,
				"enabled":  pEnabled,
			}
		}
		cp := *sub
		cp.Status = repo.ComputeUserSubStatus(&cp, u.Enable, nowMs)
		sub = &cp
	}
	if shortLinks == nil {
		shortLinks = []repo.UserShortLinkRecord{}
	}
	return map[string]any{
		"member":       u,
		"subscription": sub,
		"plan":         boundPlan,
		"shortLinks":   shortLinks,
	}
}

func (rt *Router) loadSingleUserOutletPayload(ctx context.Context, u protocol.UserSpec) map[string]any {
	nowMs := time.Now().UnixMilli()
	sub, _, _ := rt.data.GetUserSubscriptionByUserID(ctx, u.ID)
	profiles, _ := rt.data.ListProfiles(ctx)
	planByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			planByID[pid] = p
		}
	}
	shortLinks, _ := rt.data.ListUserShortLinksByUserIDs(ctx, []string{u.ID})
	return rt.buildUserOutletPayload(ctx, u, sub, planByID, shortLinks, nowMs)
}

func (rt *Router) handleGlobalMembersList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nowMs := time.Now().UnixMilli()
	kindFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	planFilter := strings.TrimSpace(r.URL.Query().Get("planId"))

	users := rt.master.ListHydratedMemberSnapshots()
	profiles, _ := rt.data.ListProfiles(ctx)
	planByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			planByID[pid] = p
		}
	}
	allSubs, _ := rt.data.ListAllUserSubscriptions(ctx, nowMs)
	allShortLinks, _ := rt.data.ListAllUserShortLinks(ctx)

	subByUser := make(map[string]*repo.UserSubscription, len(allSubs))
	for i := range allSubs {
		cp := allSubs[i]
		subByUser[cp.UserID] = &cp
	}
	linksByUser := make(map[string][]repo.UserShortLinkRecord)
	for _, sl := range allShortLinks {
		linksByUser[sl.UserID] = append(linksByUser[sl.UserID], sl)
	}

	slices.SortStableFunc(users, func(a, b protocol.UserSpec) int {
		return cmp.Compare(b.CreatedAt, a.CreatedAt)
	})

	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		uKind := protocol.NormalizeUserKind(u.Kind)
		if kindFilter != "" && kindFilter != "all" && uKind != kindFilter {
			continue
		}
		userSub := subByUser[u.ID]
		if planFilter != "" {
			if userSub == nil || userSub.PlanID != planFilter {
				continue
			}
		}
		out = append(out, rt.buildUserOutletPayload(
			ctx, u, userSub, planByID,
			linksByUser[u.ID], nowMs,
		))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    out,
	})
}

func (rt *Router) handleGlobalMemberCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	upsertReq, parseErr := parseMemberUpsertRequestFromMap(body, nil)
	if parseErr != nil {
		writeFailMessage(w, http.StatusBadRequest, parseErr.Error())
		return
	}
	planID, _, pErr := parseSinglePlanID(body)
	if pErr != nil {
		writeFailMessage(w, http.StatusBadRequest, pErr.Error())
		return
	}

	if planID != "" {
		prof, ok, profErr := rt.data.GetProfileByID(ctx, planID)
		if profErr != nil {
			rt.writeInternalFailMessage(w, r, "members.get_plan", profErr, "读取方案失败")
			return
		}
		if !ok || prof == nil {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选方案 %s 不存在", planID))
			return
		}
	}

	nowMs := time.Now().UnixMilli()
	sub := repo.UserSubscription{
		GraceSeconds:   0,
		ExpireMode:     "never",
		ClientPolicy:   "inherit",
		IPWindowHours:  24,
		FailAction:     "notice_node",
		NotifyOnAccess: true,
		PortalMode:     "inherit",
		AllowedClients: []string{},
		Tags:           []string{},
		CreatedAt:      nowMs,
		UpdatedAt:      nowMs,
	}
	switch protocol.NormalizeUserKind(upsertReq.Kind) {
	case protocol.UserKindPublic:
		sub.HideTrafficInfo = true
		sub.FailAction = "disguise"
	case protocol.UserKindTemporary:
		sub.GraceSeconds = 60
		sub.FailAction = "disguise"
	}
	if subBody := extractUserSubPatchMap(body); subBody != nil {
		if valErr := applyAndValidateUserSubPayload(&sub, subBody, true, nowMs); valErr != nil {
			writeFailMessage(w, http.StatusBadRequest, valErr.Error())
			return
		}
	}
	if strings.TrimSpace(sub.Token) == "" {
		tok, genErr := rt.generateUniqueUserSubToken(ctx)
		if genErr != nil {
			rt.writeInternalFailMessage(w, r, "members.generate_token", genErr, "生成订阅令牌失败")
			return
		}
		sub.Token = tok
	} else if valErr := rt.validateUserSubTokenAvailable(ctx, sub.Token, ""); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}
	if sub.ExpiresAt != nil && *sub.ExpiresAt > 0 && upsertReq.ExpiryTime == 0 {
		upsertReq.ExpiryTime = *sub.ExpiresAt
	}

	created, createErr := rt.master.CreateMemberUser(ctx, upsertReq)
	if createErr != nil {
		writeFailMessage(w, http.StatusBadRequest, createErr.Error())
		return
	}
	sub.UserID = created.ID
	sub.PlanID = planID
	if _, subErr := rt.data.UpsertUserSubscription(ctx, sub); subErr != nil {
		_, _ = rt.master.DeleteMemberUser(ctx, created.ID)
		rt.writeInternalFailMessage(w, r, "members.create_sub", subErr, "保存用户订阅配置失败")
		return
	}
	_, _ = rt.SyncMasterProfileBindings(ctx)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	payload := rt.loadSingleUserOutletPayload(ctx, created)
	rt.recordAudit(r, "members", "create", created.ID, "success", map[string]any{
		"memberId": created.ID,
		"kind":     created.Kind,
		"planId":   planID,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    payload,
	})
}

func (rt *Router) handleGlobalMemberPatch(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	existing, exists := rt.master.GetUserSnapshot(memberID)
	if !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	upsertReq, parseErr := parseMemberUpsertRequestFromMap(body, &existing)
	if parseErr != nil {
		writeFailMessage(w, http.StatusBadRequest, parseErr.Error())
		return
	}

	targetPlanID, hasPlanID, pErr := parseSinglePlanID(body)
	if pErr != nil {
		writeFailMessage(w, http.StatusBadRequest, pErr.Error())
		return
	}
	if hasPlanID && targetPlanID != "" {
		prof, ok, profErr := rt.data.GetProfileByID(ctx, targetPlanID)
		if profErr != nil {
			rt.writeInternalFailMessage(w, r, "members.get_plan", profErr, "读取方案失败")
			return
		}
		if !ok || prof == nil {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选方案 %s 不存在", targetPlanID))
			return
		}
	}

	nowMs := time.Now().UnixMilli()
	curSub, subFound, _ := rt.data.GetUserSubscriptionByUserID(ctx, memberID)
	oldPlanID := ""
	if subFound && curSub != nil {
		oldPlanID = strings.TrimSpace(curSub.PlanID)
	}
	var nextSub *repo.UserSubscription
	var oldToken string
	if subBody := extractUserSubPatchMap(body); subBody != nil {
		var baseSub repo.UserSubscription
		if subFound && curSub != nil {
			baseSub = *curSub
			baseSub.AllowedClients = append([]string(nil), curSub.AllowedClients...)
			baseSub.Tags = append([]string(nil), curSub.Tags...)
			oldToken = curSub.Token
		} else {
			tok, _ := rt.generateUniqueUserSubToken(ctx)
			baseSub = repo.UserSubscription{
				UserID:         memberID,
				Token:          tok,
				GraceSeconds:   60,
				ExpireMode:     "never",
				ClientPolicy:   "inherit",
				IPWindowHours:  24,
				FailAction:     "notice_node",
				NotifyOnAccess: true,
				PortalMode:     "inherit",
				CreatedAt:      nowMs,
			}
		}
		baseSub.UpdatedAt = nowMs
		if valErr := applyAndValidateUserSubPayload(&baseSub, subBody, !subFound, nowMs); valErr != nil {
			writeFailMessage(w, http.StatusBadRequest, valErr.Error())
			return
		}
		if strings.TrimSpace(baseSub.Token) == "" {
			writeFailMessage(w, http.StatusBadRequest, "订阅令牌不能为空")
			return
		}
		if valErr := rt.validateUserSubTokenAvailable(ctx, baseSub.Token, memberID); valErr != nil {
			writeFailMessage(w, http.StatusBadRequest, valErr.Error())
			return
		}
		if baseSub.ExpiresAt != nil && *baseSub.ExpiresAt > 0 {
			upsertReq.ExpiryTime = *baseSub.ExpiresAt
		} else if _, hasExpMode := subBody["expireMode"]; hasExpMode && (baseSub.ExpireMode == "never" || baseSub.ExpireMode == "after_first_use") {
			if _, hasUserExp := body["expiryTime"]; !hasUserExp {
				upsertReq.ExpiryTime = 0
			}
		}
		nextSub = &baseSub
	}

	updated, found, updErr := rt.master.UpdateMemberUser(ctx, memberID, upsertReq)
	if !found {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	if updErr != nil {
		writeFailMessage(w, http.StatusBadRequest, updErr.Error())
		return
	}

	if hasPlanID {
		if nextSub == nil {
			var baseSub repo.UserSubscription
			if subFound && curSub != nil {
				baseSub = *curSub
				baseSub.AllowedClients = append([]string(nil), curSub.AllowedClients...)
				baseSub.Tags = append([]string(nil), curSub.Tags...)
			} else {
				tok, _ := rt.generateUniqueUserSubToken(ctx)
				baseSub = repo.UserSubscription{
					UserID:         memberID,
					Token:          tok,
					GraceSeconds:   60,
					ExpireMode:     "never",
					ClientPolicy:   "inherit",
					IPWindowHours:  24,
					FailAction:     "notice_node",
					NotifyOnAccess: true,
					PortalMode:     "inherit",
					CreatedAt:      nowMs,
				}
			}
			baseSub.UpdatedAt = nowMs
			nextSub = &baseSub
		}
		nextSub.PlanID = targetPlanID
	}

	var shortLinkSync *shortLinkSyncSummary
	if nextSub != nil {
		if _, subErr := rt.data.UpsertUserSubscription(ctx, *nextSub); subErr != nil {
			rt.writeInternalFailMessage(w, r, "members.update_sub", subErr, "更新订阅策略失败")
			return
		}
		if oldToken != "" && !strings.EqualFold(oldToken, nextSub.Token) {
			shortLinkSync = rt.syncSinkOnUserTokenUpdated(ctx, memberID, oldToken, nextSub.Token)
		}
	}

	changedWorkers, _ := rt.SyncMasterProfileBindings(ctx)
	if hasPlanID && oldPlanID != "" && oldPlanID != targetPlanID && len(changedWorkers) > 0 {
		rt.master.KickMemberOnOnlineWorkers(memberID, changedWorkers)
	}

	rt.invalidateUserSubCaches(ctx, memberID)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	payload := rt.loadSingleUserOutletPayload(ctx, updated)
	rt.recordAudit(r, "members", "update", memberID, "success", map[string]any{
		"memberId": memberID,
		"enable":   updated.Enable,
	})
	resp := map[string]any{
		"success": true,
		"data":    payload,
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleGlobalMemberDelete(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	existing, exists := rt.master.GetUserSnapshot(memberID)
	if !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	_ = existing

	sub, _, _ := rt.data.GetUserSubscriptionByUserID(ctx, memberID)
	trackedLinks, _ := rt.data.ListUserShortLinksByUserIDs(ctx, []string{memberID})

	if _, delErr := rt.master.DeleteMemberUser(ctx, memberID); delErr != nil {
		rt.writeInternalFailMessage(w, r, "members.delete", delErr, "删除用户失败")
		return
	}
	rt.data.ClearPendingUserSubUses(memberID)
	_, _ = rt.SyncMasterProfileBindings(ctx)
	rt.invalidateUserSubCaches(ctx, memberID)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	shortLinkSync := rt.syncSinkOnUserDeleted(ctx, memberID, sub, trackedLinks)

	rt.recordAudit(r, "members", "delete", memberID, "success", map[string]any{
		"memberId": memberID,
	})
	resp := map[string]any{
		"success":   true,
		"deletedId": memberID,
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleGlobalMemberRotateToken(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	u, exists := rt.master.GetUserSnapshot(memberID)
	if !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	oldSub, _, _ := rt.data.GetUserSubscriptionByUserID(ctx, memberID)
	newToken, err := rt.generateUniqueUserSubToken(ctx)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.rotate_token_gen", err, "生成新订阅令牌失败")
		return
	}
	updatedSub, ok, err := rt.data.RotateUserSubscriptionToken(ctx, memberID, newToken, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.rotate_token", err, "轮换订阅令牌失败")
		return
	}
	if !ok {
		writeFailMessage(w, http.StatusNotFound, "用户订阅记录不存在")
		return
	}
	var shortLinkSync *shortLinkSyncSummary
	if oldSub != nil && oldSub.Token != "" {
		shortLinkSync = rt.syncSinkOnUserTokenUpdated(ctx, memberID, oldSub.Token, updatedSub.Token)
	}
	rt.invalidateUserSubCaches(ctx, memberID)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "members", "rotate_token", memberID, "success", map[string]any{
		"memberId": memberID,
	})
	resp := map[string]any{
		"success": true,
		"data":    rt.loadSingleUserOutletPayload(ctx, u),
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleGlobalMemberResetUsage(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	u, exists := rt.master.GetUserSnapshot(memberID)
	if !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	nowMs := time.Now().UnixMilli()
	updatedSub, ok, err := rt.data.ResetUserSubscriptionUsage(ctx, memberID, nowMs)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.reset_usage", err, "重置拉取次数失败")
		return
	}
	if !ok {
		writeFailMessage(w, http.StatusNotFound, "用户订阅记录不存在")
		return
	}
	if updatedSub != nil && updatedSub.ExpireMode == "after_first_use" {
		req, _ := parseMemberUpsertRequestFromMap(map[string]any{}, &u)
		req.ExpiryTime = 0
		en := true
		req.Enable = &en
		if updU, found, _ := rt.master.UpdateMemberUser(ctx, memberID, req); found {
			u = updU
			_, _ = rt.SyncMasterProfileBindings(ctx)
		}
	}
	rt.invalidateUserSubCaches(ctx, memberID)
	rt.recordAudit(r, "members", "reset_usage", memberID, "success", map[string]any{
		"memberId": memberID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    rt.loadSingleUserOutletPayload(ctx, u),
	})
}

func (rt *Router) handleGlobalMemberResetTraffic(w http.ResponseWriter, r *http.Request, memberID string) {
	body, _ := readJSONWithLimit(w, r, maxSmallBodyBytes)
	reEnable := true
	if body != nil {
		if b, ok := body["reEnable"].(bool); ok {
			reEnable = b
		}
	}
	updated, found, err := rt.master.ResetMemberTraffic(r.Context(), memberID, reEnable)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.reset_traffic", err, "重置成员流量失败")
		return
	}
	if !found {
		writeFailMessage(w, http.StatusNotFound, "成员不存在")
		return
	}
	_, _ = rt.SyncMasterProfileBindings(r.Context())
	rt.invalidateUserSubCaches(r.Context(), memberID)
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleGlobalMemberKick(w http.ResponseWriter, r *http.Request, memberID string) {
	body, _ := readJSONWithLimit(w, r, maxSmallBodyBytes)
	disable := false
	if body != nil {
		if b, ok := body["disable"].(bool); ok {
			disable = b
		}
	}
	if _, exists := rt.master.GetUserSnapshot(memberID); !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	kicked := rt.master.KickMemberOnOnlineWorkers(memberID, nil)
	if disable {
		_, _, err := rt.master.SetMemberEnabled(r.Context(), memberID, false)
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = rt.SyncMasterProfileBindings(r.Context())
		rt.invalidateUserSubCaches(r.Context(), memberID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"memberId":      memberID,
		"kickedWorkers": kicked,
		"disabled":      disable,
	})
}

func (rt *Router) handleGlobalMemberTrafficHistory(w http.ResponseWriter, r *http.Request, memberID string) {
	if _, exists := rt.master.GetUserSnapshot(memberID); !exists {
		writeFailMessage(w, http.StatusNotFound, "成员不存在")
		return
	}
	sinceHour := strings.TrimSpace(r.URL.Query().Get("since"))
	if sinceHour == "" {
		hours := 24
		if rawH := strings.TrimSpace(r.URL.Query().Get("hours")); rawH != "" {
			if n, err := strconv.Atoi(rawH); err == nil && n > 0 && n <= 24*90 {
				hours = n
			}
		}
		sinceHour = time.Now().Add(-time.Duration(hours) * time.Hour).Format("2006-01-02 15:00")
	}

	records, err := rt.data.QueryMemberTrafficHistory(r.Context(), memberID, sinceHour)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.traffic_history", err, "读取成员流量历史失败")
		return
	}

	type aggCounter struct {
		ID   string `json:"id"`
		Up   int64  `json:"up"`
		Down int64  `json:"down"`
	}
	byWorkerMap := make(map[string]*aggCounter)
	byInboundMap := make(map[string]*aggCounter)
	var totalUp, totalDown int64
	for _, rec := range records {
		totalUp += rec.Up
		totalDown += rec.Down
		wkAgg := byWorkerMap[rec.WorkerID]
		if wkAgg == nil {
			wkAgg = &aggCounter{ID: rec.WorkerID}
			byWorkerMap[rec.WorkerID] = wkAgg
		}
		wkAgg.Up += rec.Up
		wkAgg.Down += rec.Down
		if rec.InboundID != "" {
			ibAgg := byInboundMap[rec.InboundID]
			if ibAgg == nil {
				ibAgg = &aggCounter{ID: rec.InboundID}
				byInboundMap[rec.InboundID] = ibAgg
			}
			ibAgg.Up += rec.Up
			ibAgg.Down += rec.Down
		}
	}
	byWorker := make([]aggCounter, 0, len(byWorkerMap))
	for _, v := range byWorkerMap {
		byWorker = append(byWorker, *v)
	}
	slices.SortFunc(byWorker, func(a, b aggCounter) int { return strings.Compare(a.ID, b.ID) })
	byInbound := make([]aggCounter, 0, len(byInboundMap))
	for _, v := range byInboundMap {
		byInbound = append(byInbound, *v)
	}
	slices.SortFunc(byInbound, func(a, b aggCounter) int { return strings.Compare(a.ID, b.ID) })

	writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"memberId":  memberID,
		"sinceHour": sinceHour,
		"totalUp":   totalUp,
		"totalDown": totalDown,
		"buckets":   records,
		"byWorker":  byWorker,
		"byInbound": byInbound,
	})
}

func (rt *Router) handleGlobalMemberSubIPsList(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	if _, exists := rt.master.GetUserSnapshot(memberID); !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	sub, found, err := rt.data.GetUserSubscriptionByUserID(ctx, memberID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.sub_ips", err, "读取拉取 IP 记录失败")
		return
	}
	winHours := int64(24)
	if found && sub != nil && sub.IPWindowHours > 0 {
		winHours = sub.IPWindowHours
	}
	ips, err := rt.data.ListUserSubIPs(ctx, memberID, winHours, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.sub_ips", err, "读取拉取 IP 记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    ips,
	})
}

func (rt *Router) handleGlobalMemberSubIPKick(w http.ResponseWriter, r *http.Request, memberID string) {
	ctx := r.Context()
	if _, exists := rt.master.GetUserSnapshot(memberID); !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	ipKey := trimmedStr(body, "ipKey")
	if ipKey == "" {
		ipKey = trimmedStr(body, "ip")
	}
	if ipKey == "" {
		writeFailMessage(w, http.StatusBadRequest, "请指定要踢除的 IP")
		return
	}
	deleted, err := rt.data.DeleteUserSubIP(ctx, memberID, ipKey)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.sub_ip_kick", err, "移除 IP 记录失败")
		return
	}
	if !deleted {
		writeFailMessage(w, http.StatusNotFound, "未找到该 IP 记录")
		return
	}
	rt.invalidateUserSubCaches(ctx, memberID)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"removed": deleted,
	})
}
