package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/repo"
)

var (
	userSubTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	reservedUserTokens  = map[string]struct{}{
		"profiles": {}, "profile": {}, "all": {}, "auto": {}, "default": {},
		"admin": {}, "login": {}, "api": {}, "sub": {}, "s": {},
		"share": {}, "shares": {}, "panel": {}, "cron": {}, "token": {},
		"users": {}, "members": {}, "sub-users": {},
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

func (rt *Router) generateUniqueSubUserToken(ctx context.Context) (string, error) {
	for range 12 {
		cand := repo.GenerateSubUserToken()
		exists, err := rt.data.SubUserTokenExists(ctx, cand, "")
		if err != nil {
			return "", err
		}
		if !exists {
			return cand, nil
		}
	}
	return repo.GenerateSubUserToken(), nil
}

func (rt *Router) validateSubUserTokenAvailable(ctx context.Context, token, excludeID string) error {
	tok := strings.TrimSpace(token)
	if !userSubTokenPattern.MatchString(tok) {
		return fmt.Errorf("订阅令牌仅支持 4-64 位字母、数字、下划线或连字符")
	}
	if _, reserved := reservedUserTokens[strings.ToLower(tok)]; reserved {
		return fmt.Errorf("令牌 %q 为系统保留关键字，请更换", tok)
	}
	exists, err := rt.data.SubUserTokenExists(ctx, tok, excludeID)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("订阅令牌 %q 已被其他用户占用", tok)
	}
	return nil
}

func applyAndValidateSubUserPayload(u *repo.SubUser, body map[string]any, isCreate bool, nowMs int64) error {
	if body == nil {
		return nil
	}
	if v, ok := body["name"]; ok && v != nil {
		nm := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(nm) > 120 {
			return fmt.Errorf("用户名称最多 120 个字符")
		}
		u.Name = nm
	}
	if v, ok := body["description"]; ok && v != nil {
		desc := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(desc) > 500 {
			return fmt.Errorf("描述最多 500 个字符")
		}
		u.Description = desc
	}
	if v, ok := body["kind"]; ok && v != nil {
		u.Kind = repo.NormalizeSubUserKind(fmt.Sprint(v))
	}
	if v, ok := body["enabled"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("enabled 必须为布尔值")
		}
		u.Enabled = b
	}
	if v, ok := body["planId"]; ok {
		if v == nil {
			u.PlanID = ""
		} else if s, isStr := v.(string); isStr {
			u.PlanID = strings.TrimSpace(s)
		} else {
			return fmt.Errorf("planId 必须为字符串")
		}
	}
	if v, ok := body["token"]; ok && v != nil {
		u.Token = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["tags"]; ok {
		u.Tags = repo.NormalizeTagArray(v)
	}
	if v, ok := body["burnAfterRead"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("burnAfterRead 必须为布尔值")
		}
		u.BurnAfterRead = b
	}
	if v, ok := body["maxUses"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return fmt.Errorf("maxUses 必须为非负整数")
		}
		u.MaxUses = n
	}
	if v, ok := body["graceSeconds"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 || n > 86400 {
			return fmt.Errorf("graceSeconds 必须为 0 到 86400 之间的整数")
		}
		u.GraceSeconds = n
	}
	if v, ok := body["passcode"]; ok && v != nil {
		pc := strings.TrimSpace(fmt.Sprint(v))
		if utf8.RuneCountInString(pc) > 64 {
			return fmt.Errorf("访问口令最多 64 个字符")
		}
		u.Passcode = pc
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
		u.LockedTarget = lt
	}
	if v, ok := body["hideTrafficInfo"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("hideTrafficInfo 必须为布尔值")
		}
		u.HideTrafficInfo = b
	}
	if v, ok := body["clientPolicy"]; ok && v != nil {
		cp := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if cp != "inherit" && cp != "proxy_only" {
			return fmt.Errorf("clientPolicy 仅支持 inherit 或 proxy_only")
		}
		u.ClientPolicy = cp
	}
	if v, ok := body["allowedClients"]; ok {
		if v == nil {
			u.AllowedClients = []string{}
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
			u.AllowedClients = norm
		}
	}
	if v, ok := body["maxUniqueIps"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 0 {
			return fmt.Errorf("maxUniqueIps 必须为非负整数")
		}
		u.MaxUniqueIPs = n
	}
	if v, ok := body["ipWindowHours"]; ok && v != nil {
		n, okNum := repo.ToInt64(v)
		if !okNum || n < 1 || n > 720 {
			return fmt.Errorf("ipWindowHours 必须为 1 到 720 之间的整数")
		}
		u.IPWindowHours = n
	}
	if v, ok := body["failAction"]; ok && v != nil {
		fa := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if fa != "disguise" && fa != "notice_node" {
			return fmt.Errorf("failAction 仅支持 disguise 或 notice_node")
		}
		u.FailAction = fa
	}
	if v, ok := body["notifyOnAccess"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return fmt.Errorf("notifyOnAccess 必须为布尔值")
		}
		u.NotifyOnAccess = b
	}
	if v, exists := body["fetchMinInterval"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			u.FetchMinInterval = nil
		} else if n, okNum := repo.ToInt64(v); !okNum || n < 0 || n > 1440 {
			return fmt.Errorf("fetchMinInterval 必须为 0 到 1440 之间的整数")
		} else {
			u.FetchMinInterval = &n
		}
	}
	if v, exists := body["fetchLimitMode"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			u.FetchLimitMode = ""
		} else {
			mode := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if mode != "cache" && mode != "strict" {
				return fmt.Errorf("fetchLimitMode 仅支持 cache、strict 或留空继承全局")
			}
			u.FetchLimitMode = mode
		}
	}
	if v, exists := body["portalMode"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			u.PortalMode = "inherit"
		} else {
			pm := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if pm != "inherit" && pm != "portal" && pm != "redirect" && pm != "raw" {
				return fmt.Errorf("portalMode 仅支持 inherit、portal、redirect 或 raw")
			}
			u.PortalMode = pm
		}
	}
	if v, exists := body["portalRedirectUrl"]; exists {
		if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			u.PortalRedirectURL = ""
		} else {
			rawURL := strings.TrimSpace(fmt.Sprint(v))
			if !repo.IsValidHTTPURL(rawURL) {
				return fmt.Errorf("门户跳转链接必须是有效的 http:// 或 https:// 地址")
			}
			u.PortalRedirectURL = rawURL
		}
	}
	if v, exists := body["portalNotice"]; exists {
		if v == nil {
			u.PortalNotice = ""
		} else {
			notice := strings.TrimSpace(fmt.Sprint(v))
			if utf8.RuneCountInString(notice) > 2000 {
				return fmt.Errorf("门户公告最多 2000 个字符")
			}
			u.PortalNotice = notice
		}
	}

	_, hasExpireMode := body["expireMode"]
	_, hasDurationSec := body["expireDurationSec"]
	_, hasExpiresAt := body["expiresAt"]
	if hasExpireMode {
		mode := strings.ToLower(strings.TrimSpace(fmt.Sprint(body["expireMode"])))
		switch mode {
		case "never", "duration", "after_first_use", "fixed":
			u.ExpireMode = mode
		default:
			return fmt.Errorf("expireMode 仅支持 never、duration、after_first_use 或 fixed")
		}
	}
	if hasDurationSec {
		if body["expireDurationSec"] == nil || body["expireDurationSec"] == "" {
			u.ExpireDurationSec = 0
		} else {
			n, okNum := repo.ToInt64(body["expireDurationSec"])
			if !okNum || n < 0 {
				return fmt.Errorf("expireDurationSec 必须为非负整数")
			}
			u.ExpireDurationSec = n
		}
	}

	if !hasExpireMode && hasExpiresAt && body["expiresAt"] != nil && body["expiresAt"] != "" {
		u.ExpireMode = "fixed"
	}

	switch u.ExpireMode {
	case "never":
		u.ExpireDurationSec = 0
		u.ExpiresAt = nil
	case "duration":
		if u.ExpireDurationSec <= 0 {
			return fmt.Errorf("固定时长模式需要大于 0 的 expireDurationSec")
		}
		if isCreate || hasExpireMode || hasDurationSec {
			exp := nowMs + u.ExpireDurationSec*1000
			u.ExpiresAt = &exp
		}
	case "after_first_use":
		if u.ExpireDurationSec <= 0 {
			return fmt.Errorf("首次拉取后过期模式需要大于 0 的 expireDurationSec")
		}
		if u.FirstUsedAt == nil {
			u.ExpiresAt = nil
		} else if hasExpireMode || hasDurationSec {
			exp := *u.FirstUsedAt + u.ExpireDurationSec*1000
			u.ExpiresAt = &exp
		}
	case "fixed":
		if hasExpiresAt {
			rawExp := body["expiresAt"]
			if rawExp == nil || rawExp == "" {
				u.ExpiresAt = nil
			} else if n, okNum := repo.ToInt64(rawExp); okNum && n > 0 {
				if n < 1e12 {
					n *= 1000
				}
				u.ExpiresAt = &n
			} else {
				return fmt.Errorf("expiresAt 必须为合法毫秒时间戳")
			}
		}
		if u.ExpiresAt == nil || *u.ExpiresAt <= 0 {
			return fmt.Errorf("固定截止时间模式需要有效的 expiresAt")
		}
	}

	if u.BurnAfterRead && u.MaxUses == 0 {
		u.MaxUses = 1
	}
	return nil
}

// =========================================================================
// Decoupled Subscription User APIs: /api/sub-users[/{id}[/{action}]]
// =========================================================================

func (rt *Router) buildSubUserOutletPayload(
	u repo.SubUser,
	planByID map[string]map[string]any,
	shortLinks []repo.SubUserShortLinkRecord,
	nowMs int64,
) map[string]any {
	var boundPlan map[string]any
	if pid := strings.TrimSpace(u.PlanID); pid != "" {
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
	cp := u
	cp.Status = repo.ComputeSubUserStatus(&cp, nowMs)
	if shortLinks == nil {
		shortLinks = []repo.SubUserShortLinkRecord{}
	}
	return map[string]any{
		"user":       cp,
		"plan":       boundPlan,
		"shortLinks": shortLinks,
	}
}

func (rt *Router) loadSingleSubUserOutletPayload(ctx context.Context, u repo.SubUser) map[string]any {
	nowMs := time.Now().UnixMilli()
	profiles, _ := rt.data.ListProfiles(ctx)
	planByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			planByID[pid] = p
		}
	}
	shortLinks, _ := rt.data.ListSubUserShortLinksByUserIDs(ctx, []string{u.ID})
	return rt.buildSubUserOutletPayload(u, planByID, shortLinks, nowMs)
}

func (rt *Router) handleSubUsersList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nowMs := time.Now().UnixMilli()
	kindFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	planFilter := strings.TrimSpace(r.URL.Query().Get("planId"))

	allUsers, err := rt.data.ListAllSubUsers(ctx, nowMs)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.list", err, "读取订阅用户列表失败")
		return
	}
	profiles, _ := rt.data.ListProfiles(ctx)
	planByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			planByID[pid] = p
		}
	}
	allShortLinks, _ := rt.data.ListAllSubUserShortLinks(ctx)
	linksByUser := make(map[string][]repo.SubUserShortLinkRecord)
	for _, sl := range allShortLinks {
		linksByUser[sl.UserID] = append(linksByUser[sl.UserID], sl)
	}

	slices.SortStableFunc(allUsers, func(a, b repo.SubUser) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	out := make([]map[string]any, 0, len(allUsers))
	for _, u := range allUsers {
		if kindFilter != "" && kindFilter != "all" && repo.NormalizeSubUserKind(u.Kind) != kindFilter {
			continue
		}
		if planFilter != "" && u.PlanID != planFilter {
			continue
		}
		out = append(out, rt.buildSubUserOutletPayload(u, planByID, linksByUser[u.ID], nowMs))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    out,
	})
}

func (rt *Router) handleSubUserGet(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	u, found, err := rt.data.GetSubUserByID(ctx, id)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.get", err, "读取订阅用户失败")
		return
	}
	if !found || u == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    rt.loadSingleSubUserOutletPayload(ctx, *u),
	})
}

func (rt *Router) handleSubUserCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	nowMs := time.Now().UnixMilli()
	kind := repo.NormalizeSubUserKind(trimmedStr(body, "kind"))
	u := repo.SubUser{
		ID:             repo.GenerateSubUserID(),
		Kind:           kind,
		Enabled:        true,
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
	switch kind {
	case repo.SubUserKindPublic:
		u.HideTrafficInfo = true
		u.FailAction = "disguise"
	case repo.SubUserKindTemporary:
		u.GraceSeconds = 60
		u.FailAction = "disguise"
	}

	if valErr := applyAndValidateSubUserPayload(&u, body, true, nowMs); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}
	if strings.TrimSpace(u.Name) == "" {
		switch u.Kind {
		case repo.SubUserKindTemporary:
			u.Name = "临时分享-" + strings.TrimPrefix(u.ID, "su_")[:6]
		case repo.SubUserKindPublic:
			u.Name = "公开订阅-" + strings.TrimPrefix(u.ID, "su_")[:6]
		default:
			writeFailMessage(w, http.StatusBadRequest, "用户名称不能为空")
			return
		}
	}
	if u.PlanID != "" {
		prof, ok, profErr := rt.data.GetProfileByID(ctx, u.PlanID)
		if profErr != nil {
			rt.writeInternalFailMessage(w, r, "sub_users.get_plan", profErr, "读取方案失败")
			return
		}
		if !ok || prof == nil {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选方案 %s 不存在", u.PlanID))
			return
		}
	}
	if strings.TrimSpace(u.Token) == "" {
		tok, genErr := rt.generateUniqueSubUserToken(ctx)
		if genErr != nil {
			rt.writeInternalFailMessage(w, r, "sub_users.generate_token", genErr, "生成订阅令牌失败")
			return
		}
		u.Token = tok
	} else if valErr := rt.validateSubUserTokenAvailable(ctx, u.Token, ""); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}

	saved, saveErr := rt.data.UpsertSubUser(ctx, u)
	if saveErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.create", saveErr, "创建订阅用户失败")
		return
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "sub_users", "create", saved.ID, "success", map[string]any{
		"userId": saved.ID,
		"kind":   saved.Kind,
		"planId": saved.PlanID,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    rt.loadSingleSubUserOutletPayload(ctx, *saved),
	})
}

func (rt *Router) handleSubUserPatch(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	existing, found, getErr := rt.data.GetSubUserByID(ctx, id)
	if getErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.get", getErr, "读取订阅用户失败")
		return
	}
	if !found || existing == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}

	nowMs := time.Now().UnixMilli()
	oldToken := existing.Token
	next := *existing
	next.AllowedClients = append([]string(nil), existing.AllowedClients...)
	next.Tags = append([]string(nil), existing.Tags...)
	next.UpdatedAt = nowMs

	if valErr := applyAndValidateSubUserPayload(&next, body, false, nowMs); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}
	if strings.TrimSpace(next.Name) == "" {
		writeFailMessage(w, http.StatusBadRequest, "用户名称不能为空")
		return
	}
	if strings.TrimSpace(next.Token) == "" {
		writeFailMessage(w, http.StatusBadRequest, "订阅令牌不能为空")
		return
	}
	if next.PlanID != "" {
		prof, ok, profErr := rt.data.GetProfileByID(ctx, next.PlanID)
		if profErr != nil {
			rt.writeInternalFailMessage(w, r, "sub_users.get_plan", profErr, "读取方案失败")
			return
		}
		if !ok || prof == nil {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选方案 %s 不存在", next.PlanID))
			return
		}
	}
	if valErr := rt.validateSubUserTokenAvailable(ctx, next.Token, id); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}

	saved, saveErr := rt.data.UpsertSubUser(ctx, next)
	if saveErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.update", saveErr, "更新订阅用户失败")
		return
	}
	if rt.cache != nil {
		rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
	}
	var shortLinkSync *shortLinkSyncSummary
	if oldToken != "" && !strings.EqualFold(oldToken, saved.Token) {
		shortLinkSync = rt.syncSinkOnUserTokenUpdated(ctx, id, oldToken, saved.Token)
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "sub_users", "update", id, "success", map[string]any{
		"userId":  id,
		"kind":    saved.Kind,
		"enabled": saved.Enabled,
		"planId":  saved.PlanID,
	})
	resp := map[string]any{
		"success": true,
		"data":    rt.loadSingleSubUserOutletPayload(ctx, *saved),
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleSubUserDelete(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	existing, found, err := rt.data.GetSubUserByID(ctx, id)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.get", err, "读取订阅用户失败")
		return
	}
	if !found || existing == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	trackedLinks, _ := rt.data.ListSubUserShortLinksByUserIDs(ctx, []string{id})
	deleted, delErr := rt.data.DeleteSubUser(ctx, id)
	if delErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.delete", delErr, "删除订阅用户失败")
		return
	}
	if !deleted {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	if rt.cache != nil {
		rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
	}
	shortLinkSync := rt.syncSinkOnUserDeleted(ctx, id, existing, trackedLinks)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "sub_users", "delete", id, "success", map[string]any{"userId": id})
	resp := map[string]any{
		"success": true,
		"id":      id,
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleSubUserRotateToken(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	existing, found, err := rt.data.GetSubUserByID(ctx, id)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.get", err, "读取订阅用户失败")
		return
	}
	if !found || existing == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	body, _ := readJSONWithLimit(w, r, maxSmallBodyBytes)
	newToken := trimmedStr(body, "token")
	if newToken == "" {
		gen, genErr := rt.generateUniqueSubUserToken(ctx)
		if genErr != nil {
			rt.writeInternalFailMessage(w, r, "sub_users.rotate_token", genErr, "生成订阅令牌失败")
			return
		}
		newToken = gen
	} else if valErr := rt.validateSubUserTokenAvailable(ctx, newToken, id); valErr != nil {
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}

	oldToken := existing.Token
	updated, ok, rotErr := rt.data.RotateSubUserToken(ctx, id, newToken, time.Now().UnixMilli())
	if rotErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.rotate_token", rotErr, "轮换订阅令牌失败")
		return
	}
	if !ok || updated == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	if rt.cache != nil {
		rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
	}
	shortLinkSync := rt.syncSinkOnUserTokenUpdated(ctx, id, oldToken, updated.Token)
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "sub_users", "rotate_token", id, "success", map[string]any{"userId": id})
	resp := map[string]any{
		"success": true,
		"data":    rt.loadSingleSubUserOutletPayload(ctx, *updated),
	}
	if shortLinkSync != nil {
		resp["shortLinkSync"] = shortLinkSync
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) handleSubUserResetUsage(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	updated, found, err := rt.data.ResetSubUserUsage(ctx, id, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.reset_usage", err, "重置订阅使用统计失败")
		return
	}
	if !found || updated == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	if rt.cache != nil {
		rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
	}
	invalidateNodeCaches(ctx, rt.cache, rt.data)
	rt.recordAudit(r, "sub_users", "reset_usage", id, "success", map[string]any{"userId": id})
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    rt.loadSingleSubUserOutletPayload(ctx, *updated),
	})
}

func (rt *Router) handleSubUserIPsList(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	u, found, err := rt.data.GetSubUserByID(ctx, id)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.sub_ips", err, "读取订阅用户失败")
		return
	}
	if !found || u == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	winHours := u.IPWindowHours
	if winHours <= 0 {
		winHours = 24
	}
	ips, ipErr := rt.data.ListSubUserIPs(ctx, id, winHours, time.Now().UnixMilli())
	if ipErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.sub_ips", ipErr, "读取活跃 IP 列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"userId":        id,
			"maxUniqueIps":  u.MaxUniqueIPs,
			"ipWindowHours": winHours,
			"items":         ips,
		},
	})
}

func (rt *Router) handleSubUserIPKick(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	u, found, err := rt.data.GetSubUserByID(ctx, id)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.sub_ips.kick", err, "读取订阅用户失败")
		return
	}
	if !found || u == nil {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	if toBoolFlag(body["all"]) {
		cleared, clearErr := rt.data.ClearSubUserIPs(ctx, id)
		if clearErr != nil {
			rt.writeInternalFailMessage(w, r, "sub_users.sub_ips.clear", clearErr, "清空活跃 IP 失败")
			return
		}
		if rt.cache != nil {
			rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
		}
		rt.recordAudit(r, "sub_users", "clear_sub_ips", id, "success", map[string]any{"userId": id, "cleared": cleared})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "cleared": cleared})
		return
	}

	ipKey := trimmedStr(body, "ipKey")
	if ipKey == "" {
		ipKey = trimmedStr(body, "ip")
	}
	if ipKey == "" {
		writeFailMessage(w, http.StatusBadRequest, "请提供要踢出的 ipKey 或传入 all: true")
		return
	}
	deleted, delErr := rt.data.KickSubUserIP(ctx, id, ipKey)
	if delErr != nil {
		rt.writeInternalFailMessage(w, r, "sub_users.sub_ips.kick", delErr, "踢出订阅 IP 失败")
		return
	}
	if rt.cache != nil {
		rt.cache.RuntimeDeleteByPrefix(shareGracePrefix(id))
	}
	rt.recordAudit(r, "sub_users", "kick_sub_ip", id, "success", map[string]any{"userId": id, "ipKey": ipKey, "removed": deleted})
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "removed": deleted, "ipKey": ipKey})
}
