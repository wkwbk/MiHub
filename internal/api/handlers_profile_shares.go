package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/repo"
)

var (
	shareTokenPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	reservedShareToken = map[string]struct{}{
		"profiles": {}, "profile": {}, "all": {}, "auto": {}, "default": {},
		"admin": {}, "login": {}, "api": {}, "sub": {}, "s": {},
		"share": {}, "shares": {}, "panel": {}, "cron": {}, "token": {},
	}
	validLockedTargets = map[string]struct{}{
		"clash": {}, "singbox": {}, "surge": {}, "loon": {}, "quanx": {},
		"egern": {}, "shadowrocket": {}, "base64": {}, "nodes": {},
	}
	validShareClients = map[string]string{
		"clash":        "clash",
		"singbox":      "singbox",
		"sing-box":     "singbox",
		"shadowrocket": "shadowrocket",
		"surge":        "surge",
		"loon":         "loon",
		"quanx":        "quanx",
		"quantumult":   "quanx",
		"egern":        "egern",
		"v2ray":        "v2ray",
		"v2rayn":       "v2ray",
	}
)

func (rt *Router) handleProfileSharesRouter(w http.ResponseWriter, r *http.Request, profileID, sharesSubPath string) {
	profile, found, err := rt.data.GetProfileByID(r.Context(), profileID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.get_profile", err, "读取订阅组失败")
		return
	}
	if !found || profile == nil {
		writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	realProfileID := trimmedStr(profile, "id")
	tail := strings.Trim(strings.TrimSpace(sharesSubPath), "/")

	if tail == "" {
		switch r.Method {
		case http.MethodGet:
			rt.handleProfileSharesList(w, r, realProfileID)
		case http.MethodPost:
			rt.handleProfileShareCreate(w, r, realProfileID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}

	parts := strings.Split(tail, "/")
	shareID := strings.TrimSpace(parts[0])
	if shareID == "" {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}

	if len(parts) == 1 {
		if shareID == "batch" && r.Method == http.MethodPost {
			rt.handleProfileSharesBatch(w, r, realProfileID)
			return
		}
		switch r.Method {
		case http.MethodPatch:
			rt.handleProfileSharePatch(w, r, realProfileID, shareID)
		case http.MethodDelete:
			rt.handleProfileShareDelete(w, r, realProfileID, shareID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}

	if len(parts) == 2 && parts[1] == "ips" {
		switch r.Method {
		case http.MethodGet:
			rt.handleProfileShareIPsList(w, r, realProfileID, shareID)
		case http.MethodDelete:
			rt.handleProfileShareIPKick(w, r, realProfileID, shareID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}

	if len(parts) == 3 && parts[1] == "ips" && parts[2] == "kick" && r.Method == http.MethodPost {
		rt.handleProfileShareIPKick(w, r, realProfileID, shareID)
		return
	}

	if len(parts) == 2 && r.Method == http.MethodPost {
		switch parts[1] {
		case "rotate-token":
			rt.handleProfileShareRotateToken(w, r, realProfileID, shareID)
			return
		case "reset-usage":
			rt.handleProfileShareResetUsage(w, r, realProfileID, shareID)
			return
		}
	}

	writeFailMessage(w, http.StatusNotFound, "分享接口路由不存在")
}

func (rt *Router) handleProfileSharesList(w http.ResponseWriter, r *http.Request, profileID string) {
	shares, err := rt.data.ListProfileSharesByProfileID(r.Context(), profileID, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.list", err, "获取分享链接列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    shares,
	})
}

func (rt *Router) handleProfileShareCreate(w http.ResponseWriter, r *http.Request, profileID string) {
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	nowMs := time.Now().UnixMilli()
	share := repo.ProfileShare{
		ID:             repo.GenerateProfileShareID(),
		ProfileID:      profileID,
		Enabled:        true,
		GraceSeconds:   60,
		ExpireMode:     "never",
		ClientPolicy:   "inherit",
		IPWindowHours:  24,
		FailAction:     "disguise",
		AllowedClients: []string{},
		CreatedAt:      nowMs,
		UpdatedAt:      nowMs,
	}

	if err := rt.applyAndValidateSharePayload(r.Context(), &share, body, true, nowMs); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	if strings.TrimSpace(share.Token) == "" {
		tok, genErr := rt.generateUniqueShareToken(r.Context())
		if genErr != nil {
			rt.writeInternalFailMessage(w, r, "shares.generate_token", genErr, "生成分享令牌失败")
			return
		}
		share.Token = tok
	} else {
		if err := rt.validateShareTokenAvailable(r.Context(), share.Token, ""); err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	created, err := rt.data.CreateProfileShare(r.Context(), share)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.create", err, "创建分享链接失败")
		return
	}

	rt.recordAudit(r, "profile_shares", "create", profileID+"/"+created.ID, "success", map[string]any{
		"profileId":     profileID,
		"shareId":       created.ID,
		"burnAfterRead": created.BurnAfterRead,
		"maxUses":       created.MaxUses,
		"expireMode":    created.ExpireMode,
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data":    created,
	})
}

func (rt *Router) handleProfileSharePatch(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	existing, found, err := rt.data.GetProfileShareByID(r.Context(), shareID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.get", err, "读取分享链接失败")
		return
	}
	if !found || existing == nil || existing.ProfileID != profileID {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}

	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	nowMs := time.Now().UnixMilli()
	next := *existing
	next.AllowedClients = append([]string(nil), existing.AllowedClients...)
	next.UpdatedAt = nowMs

	if err := rt.applyAndValidateSharePayload(r.Context(), &next, body, false, nowMs); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := rt.validateShareTokenAvailable(r.Context(), next.Token, existing.ID); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := rt.data.UpdateProfileShare(r.Context(), next)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.update", err, "更新分享链接失败")
		return
	}
	rt.invalidateShareCaches(r.Context(), shareID)

	rt.recordAudit(r, "profile_shares", "update", profileID+"/"+updated.ID, "success", map[string]any{
		"profileId":  profileID,
		"shareId":    updated.ID,
		"enabled":    updated.Enabled,
		"expireMode": updated.ExpireMode,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleProfileShareRotateToken(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	existing, found, err := rt.data.GetProfileShareByID(r.Context(), shareID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.get", err, "读取分享链接失败")
		return
	}
	if !found || existing == nil || existing.ProfileID != profileID {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}

	newToken, err := rt.generateUniqueShareToken(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.rotate_token_gen", err, "生成新分享令牌失败")
		return
	}

	updated, ok, err := rt.data.RotateProfileShareToken(r.Context(), profileID, shareID, newToken, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.rotate_token", err, "刷新分享令牌失败")
		return
	}
	if !ok {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}
	rt.invalidateShareCaches(r.Context(), shareID)

	rt.recordAudit(r, "profile_shares", "rotate_token", profileID+"/"+shareID, "success", map[string]any{
		"profileId": profileID,
		"shareId":   shareID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleProfileShareResetUsage(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	updated, ok, err := rt.data.ResetProfileShareUsage(r.Context(), profileID, shareID, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.reset_usage", err, "重置使用次数失败")
		return
	}
	if !ok {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}
	rt.invalidateShareCaches(r.Context(), shareID)

	rt.recordAudit(r, "profile_shares", "reset_usage", profileID+"/"+shareID, "success", map[string]any{
		"profileId": profileID,
		"shareId":   shareID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleProfileShareDelete(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	deleted, err := rt.data.DeleteProfileShare(r.Context(), profileID, shareID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.delete", err, "删除分享链接失败")
		return
	}
	if !deleted {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}
	rt.invalidateShareCaches(r.Context(), shareID)

	rt.recordAudit(r, "profile_shares", "delete", profileID+"/"+shareID, "success", map[string]any{
		"profileId": profileID,
		"shareId":   shareID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    map[string]any{"id": shareID},
	})
}

func (rt *Router) handleProfileShareIPsList(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	share, found, err := rt.data.GetProfileShareByID(r.Context(), shareID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.ips_list_get", err, "读取分享链接失败")
		return
	}
	if !found || share == nil || share.ProfileID != profileID {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}
	ips, err := rt.data.ListProfileShareIPs(r.Context(), shareID, share.IPWindowHours, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.ips_list", err, "获取分享 IP 列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    ips,
	})
}

func (rt *Router) handleProfileShareIPKick(w http.ResponseWriter, r *http.Request, profileID, shareID string) {
	share, found, err := rt.data.GetProfileShareByID(r.Context(), shareID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.ip_kick_get", err, "读取分享链接失败")
		return
	}
	if !found || share == nil || share.ProfileID != profileID {
		writeFailMessage(w, http.StatusNotFound, "分享链接不存在")
		return
	}
	ipKey := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ipKey == "" {
		if body, bErr := readJSONWithLimit(w, r, maxSmallBodyBytes); bErr == nil && body != nil {
			ipKey = trimmedStr(body, "ipKey")
			if ipKey == "" {
				ipKey = trimmedStr(body, "ip")
			}
		}
	}
	if ipKey == "" {
		writeFailMessage(w, http.StatusBadRequest, "请指定要踢出的 IP 地址")
		return
	}
	removed, err := rt.data.DeleteProfileShareIP(r.Context(), shareID, ipKey)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.ip_kick", err, "踢出分享 IP 失败")
		return
	}
	rt.invalidateShareCaches(r.Context(), shareID)
	rt.recordAudit(r, "profile_shares", "kick_ip", profileID+"/"+shareID, "success", map[string]any{
		"profileId": profileID,
		"shareId":   shareID,
		"ipKey":     ipKey,
		"removed":   removed,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"removed": removed,
		"ipKey":   ipKey,
	})
}

func (rt *Router) handleProfileSharesBatch(w http.ResponseWriter, r *http.Request, profileID string) {
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}
	action := strings.ToLower(strings.TrimSpace(strVal(body, "action")))
	switch action {
	case "disable", "delete", "clean_expired":
	default:
		writeFailMessage(w, http.StatusBadRequest, "不支持的批量操作类型")
		return
	}
	var ids []string
	if rawIDs, ok := body["ids"].([]any); ok {
		for _, v := range rawIDs {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				ids = append(ids, strings.TrimSpace(s))
			}
		}
	}
	if action != "clean_expired" && len(ids) == 0 {
		writeFailMessage(w, http.StatusBadRequest, "请选择至少一条分享链接")
		return
	}
	count, affectedIDs, err := rt.data.BatchProfileSharesAction(r.Context(), profileID, action, ids, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "shares.batch", err, "批量操作分享链接失败")
		return
	}
	rt.invalidateShareCachesBatch(r.Context(), affectedIDs)
	rt.recordAudit(r, "profile_shares", "batch_"+action, profileID, "success", map[string]any{
		"profileId":   profileID,
		"count":       count,
		"affectedIds": affectedIDs,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"action":      action,
		"count":       count,
		"affectedIds": affectedIDs,
	})
}

func (rt *Router) invalidateShareCaches(ctx context.Context, shareID string) {
	rt.invalidateShareCachesBatch(ctx, []string{shareID})
}

func (rt *Router) invalidateShareCachesBatch(ctx context.Context, shareIDs []string) {
	if rt.cache == nil || len(shareIDs) == 0 {
		return
	}
	prefixes := make([]string, 0, len(shareIDs)*3)
	for _, rawID := range shareIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		prefixes = append(prefixes,
			shareGracePrefix(id),
			repo.CachePrefixSubResp+"share:"+id+":",
			repo.CachePrefixSubFetchGuard+"share:"+id+":",
		)
	}
	if len(prefixes) > 0 {
		_, _ = rt.cache.DeleteByPrefixes(ctx, prefixes)
	}
}

func (rt *Router) generateUniqueShareToken(ctx context.Context) (string, error) {
	for i := 0; i < 12; i++ {
		cand := repo.GenerateProfileShareToken()
		if err := rt.validateShareTokenAvailable(ctx, cand, ""); err == nil {
			return cand, nil
		}
	}
	return "", fmt.Errorf("unable to allocate unique share token")
}

func (rt *Router) validateShareTokenAvailable(ctx context.Context, token, excludeShareID string) error {
	trimmed := strings.TrimSpace(token)
	if !shareTokenPattern.MatchString(trimmed) {
		return fmt.Errorf("分享令牌仅支持 4-64 位字母、数字、连字符(-)和下划线(_)")
	}
	lower := strings.ToLower(trimmed)
	if _, reserved := reservedShareToken[lower]; reserved || repo.IsReservedPathRoot(trimmed) {
		return fmt.Errorf("%q 是系统保留路径，不能用作分享令牌", trimmed)
	}

	if rt.settings != nil {
		settingsMain, _, err := rt.settings.GetMap(ctx, repo.SettingsKeyMain)
		if err == nil && settingsMain != nil {
			if myTok := trimmedStr(settingsMain, "myToken"); myTok != "" && strings.EqualFold(myTok, trimmed) {
				return fmt.Errorf("分享令牌不能与全局订阅 Token 冲突")
			}
		}
	}

	profiles, err := rt.data.ListProfiles(ctx)
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if val := trimmedStr(p, "linkId"); val != "" && strings.EqualFold(val, trimmed) {
			return fmt.Errorf("分享令牌与现有订阅组标识 %q 冲突", val)
		}
	}

	exists, err := rt.data.ShareTokenExists(ctx, trimmed, excludeShareID)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("分享令牌 %q 已被其他分享链接占用", trimmed)
	}
	return nil
}

func clampShareString(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if maxRunes <= 0 || utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return string(runes[:maxRunes])
}

func parseShareExpiresAtMs(raw any) (*int64, error) {
	if raw == nil {
		return nil, nil
	}
	if n, ok := repo.ToInt64(raw); ok {
		if n <= 0 {
			return nil, nil
		}
		if n < 1e12 {
			n *= 1000
		}
		return &n, nil
	}
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("到期时间格式无效")
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	cst := time.FixedZone("UTC+8", 8*3600)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			ms := t.UnixMilli()
			return &ms, nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, cst); err == nil {
			ms := t.UnixMilli()
			return &ms, nil
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, cst); err == nil {
		endOfDay := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999*1e6, cst)
		ms := endOfDay.UnixMilli()
		return &ms, nil
	}
	return nil, fmt.Errorf("到期时间格式无效")
}

func (rt *Router) applyAndValidateSharePayload(ctx context.Context, share *repo.ProfileShare, body map[string]any, isCreate bool, nowMs int64) error {
	_ = ctx
	if raw, has := body["token"]; has {
		tok := strings.TrimSpace(fmt.Sprint(raw))
		if raw == nil || tok == "" {
			if !isCreate {
				return fmt.Errorf("分享令牌不能为空")
			}
			share.Token = ""
		} else {
			share.Token = tok
		}
	}
	if raw, has := body["remark"]; has {
		if raw == nil {
			share.Remark = ""
		} else {
			share.Remark = clampShareString(fmt.Sprint(raw), 120)
		}
	}
	if raw, has := body["displayName"]; has {
		if raw == nil {
			share.DisplayName = ""
		} else {
			share.DisplayName = clampShareString(fmt.Sprint(raw), 120)
		}
	}
	if raw, has := body["enabled"]; has {
		b, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("enabled 必须为布尔值")
		}
		share.Enabled = b
	}
	if raw, has := body["burnAfterRead"]; has {
		b, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("burnAfterRead 必须为布尔值")
		}
		share.BurnAfterRead = b
	}
	if raw, has := body["maxUses"]; has {
		if raw == nil || raw == "" {
			share.MaxUses = 0
		} else if n, ok := repo.ToInt64(raw); !ok || n < 0 || n > 1000000 {
			return fmt.Errorf("maxUses 必须为 0 到 1000000 之间的整数")
		} else {
			share.MaxUses = n
		}
	}
	if share.BurnAfterRead {
		share.MaxUses = 1
	}

	if raw, has := body["graceSeconds"]; has {
		if raw == nil || raw == "" {
			share.GraceSeconds = 0
		} else if n, ok := repo.ToInt64(raw); !ok || n < 0 || n > 600 {
			return fmt.Errorf("graceSeconds 必须为 0 到 600 之间的整数")
		} else {
			share.GraceSeconds = n
		}
	}

	_, hasExpireMode := body["expireMode"]
	_, hasDurationSec := body["expireDurationSec"]
	_, hasExpiresAt := body["expiresAt"]
	if hasExpireMode {
		mode := strings.ToLower(strings.TrimSpace(fmt.Sprint(body["expireMode"])))
		switch mode {
		case "never", "duration", "after_first_use", "fixed":
			share.ExpireMode = mode
		default:
			return fmt.Errorf("expireMode 仅支持 never、duration、after_first_use 或 fixed")
		}
	}
	if hasDurationSec {
		if body["expireDurationSec"] == nil || body["expireDurationSec"] == "" {
			share.ExpireDurationSec = 0
		} else if n, ok := repo.ToInt64(body["expireDurationSec"]); !ok || n < 0 || n > 315360000 {
			return fmt.Errorf("expireDurationSec 超出有效范围")
		} else {
			share.ExpireDurationSec = n
		}
	}

	switch share.ExpireMode {
	case "never":
		share.ExpireDurationSec = 0
		share.ExpiresAt = nil
	case "duration":
		if share.ExpireDurationSec < 60 {
			return fmt.Errorf("按时长过期时，有效时长不能少于 60 秒")
		}
		if isCreate || hasExpireMode || hasDurationSec {
			exp := nowMs + share.ExpireDurationSec*1000
			share.ExpiresAt = &exp
		}
	case "after_first_use":
		if share.ExpireDurationSec < 60 {
			return fmt.Errorf("首次拉取后过期模式，有效时长不能少于 60 秒")
		}
		if share.FirstUsedAt == nil {
			share.ExpiresAt = nil
		} else if hasExpireMode || hasDurationSec {
			exp := *share.FirstUsedAt + share.ExpireDurationSec*1000
			share.ExpiresAt = &exp
		}
	case "fixed":
		share.ExpireDurationSec = 0
		if hasExpiresAt {
			parsedExp, expErr := parseShareExpiresAtMs(body["expiresAt"])
			if expErr != nil {
				return expErr
			}
			if parsedExp == nil {
				return fmt.Errorf("指定到期时间模式必须填写 expiresAt")
			}
			share.ExpiresAt = parsedExp
		} else if share.ExpiresAt == nil {
			return fmt.Errorf("指定到期时间模式必须填写 expiresAt")
		}
	}

	if raw, has := body["passcode"]; has {
		if raw == nil {
			share.Passcode = ""
		} else {
			pc := strings.TrimSpace(fmt.Sprint(raw))
			if utf8.RuneCountInString(pc) > 64 {
				return fmt.Errorf("提取码长度不能超过 64 个字符")
			}
			share.Passcode = pc
		}
	}

	if raw, has := body["lockedTarget"]; has {
		if raw == nil || strings.TrimSpace(fmt.Sprint(raw)) == "" {
			share.LockedTarget = ""
		} else {
			lt := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
			if lt == "sing-box" {
				lt = "singbox"
			}
			if _, ok := validLockedTargets[lt]; !ok {
				return fmt.Errorf("不支持的锁定客户端格式: %s", lt)
			}
			share.LockedTarget = lt
		}
	}

	if raw, has := body["hideTrafficInfo"]; has {
		b, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("hideTrafficInfo 必须为布尔值")
		}
		share.HideTrafficInfo = b
	}

	if raw, has := body["clientPolicy"]; has {
		cp := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		if cp == "" {
			cp = "inherit"
		}
		if cp != "inherit" && cp != "proxy_only" {
			return fmt.Errorf("clientPolicy 仅支持 inherit 或 proxy_only")
		}
		share.ClientPolicy = cp
	}

	if raw, has := body["allowedClients"]; has {
		if raw == nil {
			share.AllowedClients = []string{}
		} else {
			rawSlice := toStringSlice(raw)
			normalized := make([]string, 0, len(rawSlice))
			seen := make(map[string]struct{}, len(rawSlice))
			for _, item := range rawSlice {
				canon, ok := validShareClients[strings.ToLower(strings.TrimSpace(item))]
				if !ok {
					return fmt.Errorf("不支持的客户端白名单类型: %s", item)
				}
				if _, dup := seen[canon]; dup {
					continue
				}
				seen[canon] = struct{}{}
				normalized = append(normalized, canon)
			}
			share.AllowedClients = normalized
		}
	}

	if raw, has := body["maxUniqueIps"]; has {
		if raw == nil || raw == "" {
			share.MaxUniqueIPs = 0
		} else if n, ok := repo.ToInt64(raw); !ok || n < 0 || n > 10000 {
			return fmt.Errorf("maxUniqueIps 必须为 0 到 10000 之间的整数")
		} else {
			share.MaxUniqueIPs = n
		}
	}

	if raw, has := body["ipWindowHours"]; has {
		if raw == nil || raw == "" {
			share.IPWindowHours = 24
		} else if n, ok := repo.ToInt64(raw); !ok || n < 1 || n > 720 {
			return fmt.Errorf("ipWindowHours 必须为 1 到 720 之间的整数")
		} else {
			share.IPWindowHours = n
		}
	}

	if raw, has := body["failAction"]; has {
		fa := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		if fa == "" {
			fa = "disguise"
		}
		if fa != "disguise" && fa != "notice_node" {
			return fmt.Errorf("failAction 仅支持 disguise 或 notice_node")
		}
		share.FailAction = fa
	}

	return nil
}
