package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

func parseProfileIDList(raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	var out []string
	switch v := raw.(type) {
	case []string:
		out = append(out, v...)
	case []any:
		for _, item := range v {
			if item == nil {
				continue
			}
			s := strings.TrimSpace(fmt.Sprint(item))
			if s != "" {
				out = append(out, s)
			}
		}
	default:
		return nil, fmt.Errorf("profileIds 必须为字符串数组")
	}
	return protocol.NormalizeTags(out), nil
}

func parseMemberUpsertRequestFromMap(body map[string]any, existing *protocol.UserSpec) (protocol.UpsertUserRequest, error) {
	var req protocol.UpsertUserRequest
	if existing != nil {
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

// =========================================================================
// Profile-Scoped Member APIs: /api/profiles/{profileId}/members[/{memberId}]
// =========================================================================

func (rt *Router) handleProfileMembersRouter(w http.ResponseWriter, r *http.Request, rawProfileID, rest string) {
	if rt.master == nil {
		writeFailMessage(w, http.StatusServiceUnavailable, "Agent Hub 服务未初始化")
		return
	}
	profile, found, err := rt.data.GetProfileByID(r.Context(), rawProfileID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.lookup_profile", err, "读取订阅组失败")
		return
	}
	if !found || profile == nil {
		writeFailMessage(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	profileID := trimmedStr(profile, "id")
	rest = strings.Trim(rest, "/")

	if rest == "" {
		switch r.Method {
		case http.MethodGet:
			rt.handleProfileMembersList(w, r, profileID)
		case http.MethodPost:
			rt.handleProfileMemberAdd(w, r, profileID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}

	if strings.Contains(rest, "/") {
		writeFailMessage(w, http.StatusNotFound, "接口不存在")
		return
	}
	memberID := strings.TrimSpace(rest)
	switch r.Method {
	case http.MethodPatch:
		rt.handleProfileMemberPatch(w, r, profileID, memberID)
	case http.MethodDelete:
		rt.handleProfileMemberRemove(w, r, profileID, memberID)
	default:
		writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (rt *Router) handleProfileMembersList(w http.ResponseWriter, r *http.Request, profileID string) {
	bindings, err := rt.data.ListProfileMembersByProfileID(r.Context(), profileID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.list", err, "读取成员列表失败")
		return
	}
	shares, err := rt.data.ListProfileSharesByProfileID(r.Context(), profileID, time.Now().UnixMilli())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.list_shares", err, "读取成员分享链接失败")
		return
	}
	shareByID := make(map[string]repo.ProfileShare, len(shares))
	shareByMember := make(map[string]repo.ProfileShare)
	for _, sh := range shares {
		shareByID[sh.ID] = sh
		if sh.MemberID != "" && sh.ShareKind == repo.ShareKindMember {
			if _, exists := shareByMember[sh.MemberID]; !exists {
				shareByMember[sh.MemberID] = sh
			}
		}
	}

	users := rt.master.ListHydratedMemberSnapshots()
	userByID := make(map[string]protocol.UserSpec, len(users))
	for _, u := range users {
		userByID[u.ID] = u
	}

	items := make([]map[string]any, 0, len(bindings))
	for _, b := range bindings {
		u, exists := userByID[b.MemberID]
		if !exists {
			continue
		}
		var primaryShare *repo.ProfileShare
		if b.PrimaryShareID != "" {
			if sh, ok := shareByID[b.PrimaryShareID]; ok {
				cp := sh
				primaryShare = &cp
			}
		}
		if primaryShare == nil {
			if sh, ok := shareByMember[b.MemberID]; ok {
				cp := sh
				primaryShare = &cp
			}
		}
		items = append(items, map[string]any{
			"profileId":      profileID,
			"memberId":       u.ID,
			"primaryShareId": b.PrimaryShareID,
			"boundAt":        b.CreatedAt,
			"member":         u,
			"primaryShare":   primaryShare,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    items,
	})
}

func (rt *Router) handleProfileMemberAdd(w http.ResponseWriter, r *http.Request, profileID string) {
	body, err := readJSONWithLimit(w, r, maxSmallBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求数据格式错误")
		return
	}

	var member protocol.UserSpec
	createdNewUser := false
	requestedMemberID := trimmedStr(body, "memberId")
	if requestedMemberID != "" {
		snap, exists := rt.master.GetHydratedUserSnapshot(requestedMemberID)
		if !exists {
			writeFailMessage(w, http.StatusNotFound, "用户不存在")
			return
		}
		member = snap
	} else {
		upsertReq, parseErr := parseMemberUpsertRequestFromMap(body, nil)
		if parseErr != nil {
			writeFailMessage(w, http.StatusBadRequest, parseErr.Error())
			return
		}
		created, createErr := rt.master.CreateMemberUser(r.Context(), upsertReq)
		if createErr != nil {
			writeFailMessage(w, http.StatusBadRequest, createErr.Error())
			return
		}
		member = created
		createdNewUser = true
	}

	// Idempotent check: if already bound to this profile, return existing record cleanly.
	if existingBinding, exists, _ := rt.data.GetProfileMember(r.Context(), profileID, member.ID); exists && existingBinding != nil {
		var primaryShare *repo.ProfileShare
		if existingBinding.PrimaryShareID != "" {
			if sh, ok, _ := rt.data.GetProfileShareByID(r.Context(), existingBinding.PrimaryShareID); ok {
				primaryShare = sh
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"created": false,
			"data": map[string]any{
				"profileId":      profileID,
				"memberId":       member.ID,
				"primaryShareId": existingBinding.PrimaryShareID,
				"member":         member,
				"primaryShare":   primaryShare,
			},
		})
		return
	}

	nowMs := time.Now().UnixMilli()
	share := repo.ProfileShare{
		ID:             repo.GenerateProfileShareID(),
		ProfileID:      profileID,
		ShareKind:      repo.ShareKindMember,
		MemberID:       member.ID,
		Remark:         member.Email,
		DisplayName:    trimmedStr(body, "displayName"),
		Enabled:        true,
		GraceSeconds:   60,
		ExpireMode:     "never",
		ClientPolicy:   "inherit",
		IPWindowHours:  24,
		FailAction:     "notice_node",
		AllowedClients: []string{},
		CreatedAt:      nowMs,
		UpdatedAt:      nowMs,
	}
	if rawShare, ok := body["share"].(map[string]any); ok && rawShare != nil {
		if valErr := rt.applyAndValidateSharePayload(r.Context(), &share, rawShare, true, nowMs); valErr != nil {
			if createdNewUser {
				_, _ = rt.master.DeleteMemberUser(r.Context(), member.ID)
			}
			writeFailMessage(w, http.StatusBadRequest, valErr.Error())
			return
		}
	} else {
		if tok := trimmedStr(body, "token"); tok != "" {
			share.Token = tok
		}
		if pass := trimmedStr(body, "passcode"); pass != "" {
			share.Passcode = pass
		}
		if lt := trimmedStr(body, "lockedTarget"); lt != "" {
			share.LockedTarget = lt
		}
	}
	share.ShareKind = repo.ShareKindMember
	share.MemberID = member.ID

	if strings.TrimSpace(share.Token) == "" {
		tok, genErr := rt.generateUniqueShareToken(r.Context())
		if genErr != nil {
			if createdNewUser {
				_, _ = rt.master.DeleteMemberUser(r.Context(), member.ID)
			}
			rt.writeInternalFailMessage(w, r, "members.generate_token", genErr, "生成用户订阅令牌失败")
			return
		}
		share.Token = tok
	} else if valErr := rt.validateShareTokenAvailable(r.Context(), share.Token, ""); valErr != nil {
		if createdNewUser {
			_, _ = rt.master.DeleteMemberUser(r.Context(), member.ID)
		}
		writeFailMessage(w, http.StatusBadRequest, valErr.Error())
		return
	}

	createdShare, txErr := rt.data.AttachProfileMemberWithShare(r.Context(), share, repo.ProfileMemberRecord{
		ProfileID: profileID,
		MemberID:  member.ID,
		CreatedAt: nowMs,
		UpdatedAt: nowMs,
	})
	if txErr != nil {
		if createdNewUser {
			_, _ = rt.master.DeleteMemberUser(r.Context(), member.ID)
		}
		rt.writeInternalFailMessage(w, r, "members.bind", txErr, "关联用户失败")
		return
	}

	// Lock-order invariant: refresh MasterServer bindings strictly AFTER SQLite tx commit.
	_, _ = rt.SyncMasterProfileBindings(r.Context())
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	rt.recordAudit(r, "profile_members", "add", profileID+"/"+member.ID, "success", map[string]any{
		"profileId": profileID,
		"memberId":  member.ID,
		"shareId":   createdShare.ID,
		"reused":    !createdNewUser,
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"created": true,
		"data": map[string]any{
			"profileId":      profileID,
			"memberId":       member.ID,
			"primaryShareId": createdShare.ID,
			"member":         member,
			"primaryShare":   createdShare,
		},
	})
}

func (rt *Router) handleProfileMemberPatch(w http.ResponseWriter, r *http.Request, profileID, memberID string) {
	if _, found, _ := rt.data.GetProfileMember(r.Context(), profileID, memberID); !found {
		writeFailMessage(w, http.StatusNotFound, "该订阅组下未找到此成员")
		return
	}
	rt.handleGlobalMemberPatch(w, r, memberID)
}

func (rt *Router) handleProfileMemberRemove(w http.ResponseWriter, r *http.Request, profileID, memberID string) {
	deleteUser := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("deleteUser")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("deleteUser")) == "1"

	removedBinding, removedShareIDs, err := rt.data.DetachProfileMemberAndShares(r.Context(), profileID, memberID)
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.remove", err, "移除成员失败")
		return
	}
	if !removedBinding && len(removedShareIDs) == 0 {
		writeFailMessage(w, http.StatusNotFound, "该订阅组下未找到此成员")
		return
	}

	for _, sid := range removedShareIDs {
		rt.invalidateShareCaches(r.Context(), sid)
	}

	userDeleted := false
	if deleteUser {
		remaining, _ := rt.data.ListProfileMembersByMemberID(r.Context(), memberID)
		if len(remaining) == 0 {
			if found, delErr := rt.master.DeleteMemberUser(r.Context(), memberID); delErr == nil && found {
				userDeleted = true
			}
		}
	}

	changedWorkers, _ := rt.SyncMasterProfileBindings(r.Context())
	if !userDeleted && len(changedWorkers) > 0 {
		rt.master.KickMemberOnOnlineWorkers(memberID, changedWorkers)
	}
	rt.invalidateMemberShareCaches(r.Context(), memberID)
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)

	rt.recordAudit(r, "profile_members", "remove", profileID+"/"+memberID, "success", map[string]any{
		"profileId":       profileID,
		"memberId":        memberID,
		"removedShareIds": removedShareIDs,
		"userDeleted":     userDeleted,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"profileId":       profileID,
		"memberId":        memberID,
		"removedShareIds": removedShareIDs,
		"userDeleted":     userDeleted,
	})
}
