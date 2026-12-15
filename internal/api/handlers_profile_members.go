package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

// BuildProfileAuthBindings constructs MasterServer's authorization matrix from persisted profiles and profile_members.
// Must be called outside MasterServer.mu to preserve strict lock ordering.
func BuildProfileAuthBindings(ctx context.Context, dataRepo *repo.DataRepo) ([]protocol.ProfileAuthBinding, error) {
	if dataRepo == nil {
		return nil, nil
	}
	profiles, err := dataRepo.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	members, err := dataRepo.ListAllProfileMembers(ctx)
	if err != nil {
		return nil, err
	}
	membersByProfile := make(map[string][]string)
	for _, rec := range members {
		if rec.ProfileID == "" || rec.MemberID == "" {
			continue
		}
		membersByProfile[rec.ProfileID] = append(membersByProfile[rec.ProfileID], rec.MemberID)
	}

	out := make([]protocol.ProfileAuthBinding, 0, len(profiles))
	for _, p := range profiles {
		if p == nil {
			continue
		}
		pid := strings.TrimSpace(strVal(p, "id"))
		if pid == "" {
			continue
		}
		enabled := true
		if b, ok := p["enabled"].(bool); ok {
			enabled = b
		}
		var expiresAtMs int64
		if expTime, ok := parseProfileExpiresAt(p); ok {
			expiresAtMs = expTime.UnixMilli()
		}
		shSrc, _ := profileUsesSelfHostedSource(p)

		mids := append([]string(nil), membersByProfile[pid]...)
		if legacyMid := strings.TrimSpace(strVal(p, "legacyBoundMemberId")); legacyMid != "" {
			mids = append(mids, legacyMid)
		}
		mids = protocol.NormalizeTags(mids)

		var subIDs []string
		if rawSubs, ok := p["subProfiles"].([]any); ok {
			for _, raw := range rawSubs {
				if sid := strings.TrimSpace(fmt.Sprint(raw)); sid != "" {
					subIDs = append(subIDs, sid)
				}
			}
		} else if rawStrSubs, ok := p["subProfiles"].([]string); ok {
			subIDs = append(subIDs, rawStrSubs...)
		}

		out = append(out, protocol.ProfileAuthBinding{
			ProfileID:        pid,
			ProfileName:      strings.TrimSpace(strVal(p, "name")),
			Enabled:          enabled,
			ExpiresAtMs:      expiresAtMs,
			SelfHostedSource: shSrc,
			MemberIDs:        mids,
			SubProfileIDs:    protocol.NormalizeTags(subIDs),
		})
	}
	return out, nil
}

// SyncMasterProfileBindings reloads profile authorization bindings from SQLite and pushes any per-worker diffs to MasterServer.
func (rt *Router) SyncMasterProfileBindings(ctx context.Context) ([]string, error) {
	if rt == nil || rt.data == nil || rt.master == nil {
		return nil, nil
	}
	bindings, err := BuildProfileAuthBindings(ctx, rt.data)
	if err != nil {
		return nil, err
	}
	return rt.master.SyncProfileBindings(ctx, bindings)
}

func (rt *Router) invalidateMemberShareCaches(ctx context.Context, memberID string) {
	if rt == nil || rt.data == nil || rt.cache == nil {
		return
	}
	shares, err := rt.data.ListProfileSharesByMemberID(ctx, memberID)
	if err == nil {
		for _, sh := range shares {
			rt.invalidateShareCaches(ctx, sh.ID)
		}
	}
	// Also clear all subscription response & cooldown caches so clients pull fresh credentials immediately.
	_, _ = rt.cache.DeleteByPrefix(ctx, repo.CachePrefixSubResp)
	_, _ = rt.cache.DeleteByPrefix(ctx, repo.CachePrefixSubFetchGuard)
}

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
		req.AuthMode = existing.AuthMode
	}
	if v, ok := body["email"]; ok && v != nil {
		req.Email = strings.TrimSpace(fmt.Sprint(v))
	} else if v, ok := body["name"]; ok && v != nil && strings.TrimSpace(req.Email) == "" {
		req.Email = strings.TrimSpace(fmt.Sprint(v))
	}
	if v, ok := body["note"]; ok && v != nil {
		req.Note = strings.TrimSpace(fmt.Sprint(v))
	} else if v, ok := body["remark"]; ok && v != nil && existing == nil {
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
	} else if v, ok := body["enabled"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return req, fmt.Errorf("enabled 必须为布尔值")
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
	if v, ok := body["authMode"]; ok && v != nil {
		req.AuthMode = strings.TrimSpace(fmt.Sprint(v))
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
		// Ensure user is switched to profile-driven authMode when attached to a Profile.
		if snap.AuthMode != protocol.UserAuthModeProfile {
			updated, _, updErr := rt.master.UpdateMemberUser(r.Context(), snap.ID, protocol.UpsertUserRequest{
				Email:        snap.Email,
				Note:         snap.Note,
				UUID:         snap.UUID,
				Password:     snap.Password,
				Flow:         snap.Flow,
				Enable:       &snap.Enable,
				ExpiryTime:   snap.ExpiryTime,
				TotalGB:      snap.TotalGB,
				ResetDay:     snap.ResetDay,
				MaxOnlineIPs: snap.MaxOnlineIPs,
				MaxIPAction:  snap.MaxIPAction,
				AuthMode:     protocol.UserAuthModeProfile,
			})
			if updErr == nil {
				snap = updated
			}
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

	var createdShare repo.ProfileShare
	if txErr := rt.data.WithTx(r.Context(), func(txCtx context.Context, tx *sql.Tx) error {
		var sErr error
		createdShare, sErr = rt.data.CreateProfileShareInTx(txCtx, tx, share)
		if sErr != nil {
			return sErr
		}
		return rt.data.UpsertProfileMemberInTx(txCtx, tx, repo.ProfileMemberRecord{
			ProfileID:      profileID,
			MemberID:       member.ID,
			PrimaryShareID: createdShare.ID,
			CreatedAt:      nowMs,
			UpdatedAt:      nowMs,
		})
	}); txErr != nil {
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
	if _, exists, err := rt.data.GetProfileMember(r.Context(), profileID, memberID); err != nil {
		rt.writeInternalFailMessage(w, r, "members.lookup", err, "读取成员绑定失败")
		return
	} else if !exists {
		writeFailMessage(w, http.StatusNotFound, "该订阅组下未找到此成员")
		return
	}
	rt.handleGlobalMemberPatch(w, r, memberID)
}

func (rt *Router) handleProfileMemberRemove(w http.ResponseWriter, r *http.Request, profileID, memberID string) {
	deleteUser := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("deleteUser")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("deleteUser")) == "1"

	var removedShareIDs []string
	var removedBinding bool
	if err := rt.data.WithTx(r.Context(), func(txCtx context.Context, tx *sql.Tx) error {
		var dErr error
		removedBinding, dErr = rt.data.DeleteProfileMemberInTx(txCtx, tx, profileID, memberID)
		if dErr != nil {
			return dErr
		}
		rows, qErr := tx.QueryContext(
			txCtx,
			`SELECT id FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?`,
			profileID, memberID, repo.ShareKindMember,
		)
		if qErr != nil {
			return qErr
		}
		for rows.Next() {
			var sid string
			if scanErr := rows.Scan(&sid); scanErr != nil {
				rows.Close()
				return scanErr
			}
			removedShareIDs = append(removedShareIDs, sid)
		}
		rows.Close()
		if len(removedShareIDs) > 0 {
			if _, eErr := tx.ExecContext(
				txCtx,
				`DELETE FROM profile_share_ips WHERE share_id IN (SELECT id FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?)`,
				profileID, memberID, repo.ShareKindMember,
			); eErr != nil {
				return eErr
			}
			if _, eErr := tx.ExecContext(
				txCtx,
				`DELETE FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?`,
				profileID, memberID, repo.ShareKindMember,
			); eErr != nil {
				return eErr
			}
		}
		return nil
	}); err != nil {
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

// =========================================================================
// Global Member APIs: /api/members[/{id}[/{action}]]
// =========================================================================

func (rt *Router) handleMembersRouter(w http.ResponseWriter, r *http.Request) {
	if rt.master == nil {
		writeFailMessage(w, http.StatusServiceUnavailable, "Agent Hub 服务未初始化")
		return
	}
	subPath := strings.TrimPrefix(r.URL.Path, "/api/members")
	subPath = strings.Trim(subPath, "/")
	if subPath == "" {
		switch r.Method {
		case http.MethodGet:
			rt.handleGlobalMembersList(w, r)
		case http.MethodPost:
			rt.handleGlobalMemberCreate(w, r)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}

	parts := strings.Split(subPath, "/")
	memberID := strings.TrimSpace(parts[0])
	if memberID == "" {
		writeFailMessage(w, http.StatusNotFound, "成员不存在")
		return
	}

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodPatch:
			rt.handleGlobalMemberPatch(w, r, memberID)
		case http.MethodDelete:
			rt.handleGlobalMemberDelete(w, r, memberID)
		default:
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		}
		return
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "reset-traffic":
			if r.Method == http.MethodPost {
				rt.handleGlobalMemberResetTraffic(w, r, memberID)
				return
			}
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		case "kick":
			if r.Method == http.MethodPost {
				rt.handleGlobalMemberKick(w, r, memberID)
				return
			}
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		case "traffic-history":
			if r.Method == http.MethodGet {
				rt.handleGlobalMemberTrafficHistory(w, r, memberID)
				return
			}
			writeFailMessage(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		default:
			writeFailMessage(w, http.StatusNotFound, "接口不存在")
		}
		return
	}
	writeFailMessage(w, http.StatusNotFound, "接口不存在")
}

func (rt *Router) handleGlobalMembersList(w http.ResponseWriter, r *http.Request) {
	users := rt.master.ListHydratedMemberSnapshots()

	profiles, _ := rt.data.ListProfiles(r.Context())
	profileByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			profileByID[pid] = p
		}
	}
	allBindings, _ := rt.data.ListAllProfileMembers(r.Context())
	allShares, _ := rt.data.ListAllProfileShares(r.Context())
	shareByID := make(map[string]repo.ProfileShare, len(allShares))
	for _, sh := range allShares {
		shareByID[sh.ID] = sh
	}

	bindingsByMember := make(map[string][]map[string]any)
	for _, b := range allBindings {
		p := profileByID[b.ProfileID]
		pName := ""
		if p != nil {
			pName = trimmedStr(p, "name")
		}
		entry := map[string]any{
			"profileId":      b.ProfileID,
			"profileName":    pName,
			"primaryShareId": b.PrimaryShareID,
			"boundAt":        b.CreatedAt,
		}
		if sh, ok := shareByID[b.PrimaryShareID]; ok {
			entry["shareToken"] = sh.Token
			entry["shareStatus"] = sh.Status
		}
		bindingsByMember[b.MemberID] = append(bindingsByMember[b.MemberID], entry)
	}

	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		boundProfiles := bindingsByMember[u.ID]
		if boundProfiles == nil {
			boundProfiles = []map[string]any{}
		}
		needsProfile := u.EffectiveAuthMode() == protocol.UserAuthModeDirect && len(boundProfiles) == 0
		out = append(out, map[string]any{
			"member":                 u,
			"profiles":               boundProfiles,
			"needsProfileAssignment": needsProfile,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    out,
	})
}

func (rt *Router) buildMemberShareForProfile(ctx context.Context, profileID string, member protocol.UserSpec, nowMs int64) (repo.ProfileShare, error) {
	tok, err := rt.generateUniqueShareToken(ctx)
	if err != nil {
		return repo.ProfileShare{}, err
	}
	return repo.ProfileShare{
		ID:             repo.GenerateProfileShareID(),
		ProfileID:      profileID,
		ShareKind:      repo.ShareKindMember,
		MemberID:       member.ID,
		Token:          tok,
		Remark:         member.Email,
		Enabled:        true,
		GraceSeconds:   60,
		ExpireMode:     "never",
		ClientPolicy:   "inherit",
		IPWindowHours:  24,
		FailAction:     "notice_node",
		AllowedClients: []string{},
		CreatedAt:      nowMs,
		UpdatedAt:      nowMs,
	}, nil
}

func (rt *Router) syncMemberProfilesInTx(
	ctx context.Context,
	member protocol.UserSpec,
	desiredProfileIDs []string,
	profilesByID map[string]map[string]any,
) (removedShareIDs []string, addedCount int, removedCount int, err error) {
	nowMs := time.Now().UnixMilli()
	existingBindings, err := rt.data.ListProfileMembersByMemberID(ctx, member.ID)
	if err != nil {
		return nil, 0, 0, err
	}
	existingSet := make(map[string]struct{}, len(existingBindings))
	for _, b := range existingBindings {
		existingSet[b.ProfileID] = struct{}{}
	}
	desiredSet := make(map[string]struct{}, len(desiredProfileIDs))
	for _, pid := range desiredProfileIDs {
		desiredSet[pid] = struct{}{}
	}

	toAdd := make([]string, 0)
	for _, pid := range desiredProfileIDs {
		if _, exists := existingSet[pid]; !exists {
			toAdd = append(toAdd, pid)
		}
	}
	toRemove := make([]string, 0)
	for _, b := range existingBindings {
		if _, keep := desiredSet[b.ProfileID]; !keep {
			toRemove = append(toRemove, b.ProfileID)
		}
	}

	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil, 0, 0, nil
	}

	// Pre-generate shares outside the SQLite tx to avoid nested reader lookups during write tx.
	pendingShares := make([]repo.ProfileShare, 0, len(toAdd))
	for _, pid := range toAdd {
		if p := profilesByID[pid]; p == nil {
			return nil, 0, 0, fmt.Errorf("订阅组 %s 不存在", pid)
		}
		sh, shErr := rt.buildMemberShareForProfile(ctx, pid, member, nowMs)
		if shErr != nil {
			return nil, 0, 0, shErr
		}
		pendingShares = append(pendingShares, sh)
	}

	if txErr := rt.data.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, sh := range pendingShares {
			createdShare, sErr := rt.data.CreateProfileShareInTx(txCtx, tx, sh)
			if sErr != nil {
				return sErr
			}
			if uErr := rt.data.UpsertProfileMemberInTx(txCtx, tx, repo.ProfileMemberRecord{
				ProfileID:      createdShare.ProfileID,
				MemberID:       member.ID,
				PrimaryShareID: createdShare.ID,
				CreatedAt:      nowMs,
				UpdatedAt:      nowMs,
			}); uErr != nil {
				return uErr
			}
		}
		for _, pid := range toRemove {
			if _, dErr := rt.data.DeleteProfileMemberInTx(txCtx, tx, pid, member.ID); dErr != nil {
				return dErr
			}
			rows, qErr := tx.QueryContext(
				txCtx,
				`SELECT id FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?`,
				pid, member.ID, repo.ShareKindMember,
			)
			if qErr != nil {
				return qErr
			}
			var pidShares []string
			for rows.Next() {
				var sid string
				if scanErr := rows.Scan(&sid); scanErr != nil {
					rows.Close()
					return scanErr
				}
				pidShares = append(pidShares, sid)
			}
			rows.Close()
			if len(pidShares) > 0 {
				if _, eErr := tx.ExecContext(
					txCtx,
					`DELETE FROM profile_share_ips WHERE share_id IN (SELECT id FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?)`,
					pid, member.ID, repo.ShareKindMember,
				); eErr != nil {
					return eErr
				}
				if _, eErr := tx.ExecContext(
					txCtx,
					`DELETE FROM profile_shares WHERE profile_id = ? AND member_id = ? AND share_kind = ?`,
					pid, member.ID, repo.ShareKindMember,
				); eErr != nil {
					return eErr
				}
				removedShareIDs = append(removedShareIDs, pidShares...)
			}
		}
		return nil
	}); txErr != nil {
		return nil, 0, 0, txErr
	}
	return removedShareIDs, len(toAdd), len(toRemove), nil
}

func (rt *Router) buildBoundProfilesPayloadForMember(ctx context.Context, memberID string, profilesByID map[string]map[string]any) []map[string]any {
	bindings, err := rt.data.ListProfileMembersByMemberID(ctx, memberID)
	if err != nil {
		return []map[string]any{}
	}
	shares, _ := rt.data.ListProfileSharesByMemberID(ctx, memberID)
	shareByID := make(map[string]repo.ProfileShare, len(shares))
	for _, sh := range shares {
		shareByID[sh.ID] = sh
	}
	out := make([]map[string]any, 0, len(bindings))
	for _, b := range bindings {
		p := profilesByID[b.ProfileID]
		pName := ""
		if p != nil {
			pName = trimmedStr(p, "name")
		}
		entry := map[string]any{
			"profileId":      b.ProfileID,
			"profileName":    pName,
			"primaryShareId": b.PrimaryShareID,
			"boundAt":        b.CreatedAt,
		}
		if sh, ok := shareByID[b.PrimaryShareID]; ok {
			entry["shareToken"] = sh.Token
			entry["shareStatus"] = sh.Status
		}
		out = append(out, entry)
	}
	return out
}

func (rt *Router) handleGlobalMemberCreate(w http.ResponseWriter, r *http.Request) {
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
	profileIDs, pErr := parseProfileIDList(body["profileIds"])
	if pErr != nil {
		writeFailMessage(w, http.StatusBadRequest, pErr.Error())
		return
	}

	profiles, err := rt.data.ListProfiles(r.Context())
	if err != nil {
		rt.writeInternalFailMessage(w, r, "members.list_profiles", err, "读取订阅组失败")
		return
	}
	profilesByID := make(map[string]map[string]any, len(profiles))
	for _, p := range profiles {
		if pid := trimmedStr(p, "id"); pid != "" {
			profilesByID[pid] = p
		}
	}
	for _, pid := range profileIDs {
		if profilesByID[pid] == nil {
			writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选订阅组 %s 不存在", pid))
			return
		}
	}

	created, createErr := rt.master.CreateMemberUser(r.Context(), upsertReq)
	if createErr != nil {
		writeFailMessage(w, http.StatusBadRequest, createErr.Error())
		return
	}

	if len(profileIDs) > 0 {
		if _, _, _, syncErr := rt.syncMemberProfilesInTx(r.Context(), created, profileIDs, profilesByID); syncErr != nil {
			_, _ = rt.master.DeleteMemberUser(r.Context(), created.ID)
			rt.writeInternalFailMessage(w, r, "members.create_bindings", syncErr, "关联订阅组失败")
			return
		}
		_, _ = rt.SyncMasterProfileBindings(r.Context())
	}
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	boundProfiles := rt.buildBoundProfilesPayloadForMember(r.Context(), created.ID, profilesByID)
	rt.recordAudit(r, "members", "create", created.ID, "success", map[string]any{
		"memberId":   created.ID,
		"profileIds": profileIDs,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"data": map[string]any{
			"member":                 created,
			"profiles":               boundProfiles,
			"needsProfileAssignment": false,
		},
	})
}

func (rt *Router) handleGlobalMemberPatch(w http.ResponseWriter, r *http.Request, memberID string) {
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

	rawProfileIDs, hasProfileIDs := body["profileIds"]
	var targetProfileIDs []string
	var profilesByID map[string]map[string]any
	if hasProfileIDs {
		var pErr error
		targetProfileIDs, pErr = parseProfileIDList(rawProfileIDs)
		if pErr != nil {
			writeFailMessage(w, http.StatusBadRequest, pErr.Error())
			return
		}
		profiles, err := rt.data.ListProfiles(r.Context())
		if err != nil {
			rt.writeInternalFailMessage(w, r, "members.list_profiles", err, "读取订阅组失败")
			return
		}
		profilesByID = make(map[string]map[string]any, len(profiles))
		for _, p := range profiles {
			if pid := trimmedStr(p, "id"); pid != "" {
				profilesByID[pid] = p
			}
		}
		for _, pid := range targetProfileIDs {
			if profilesByID[pid] == nil {
				writeFailMessage(w, http.StatusBadRequest, fmt.Sprintf("所选订阅组 %s 不存在", pid))
				return
			}
		}
		if len(targetProfileIDs) > 0 && strings.TrimSpace(upsertReq.AuthMode) != protocol.UserAuthModeProfile {
			upsertReq.AuthMode = protocol.UserAuthModeProfile
		}
	}

	updated, found, updErr := rt.master.UpdateMemberUser(r.Context(), memberID, upsertReq)
	if !found {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}
	if updErr != nil {
		writeFailMessage(w, http.StatusBadRequest, updErr.Error())
		return
	}

	if hasProfileIDs {
		removedShares, addedCnt, removedCnt, syncErr := rt.syncMemberProfilesInTx(r.Context(), updated, targetProfileIDs, profilesByID)
		if syncErr != nil {
			rt.writeInternalFailMessage(w, r, "members.sync_profiles", syncErr, "更新用户关联订阅组失败")
			return
		}
		for _, sid := range removedShares {
			rt.invalidateShareCaches(r.Context(), sid)
		}
		changedWorkers, _ := rt.SyncMasterProfileBindings(r.Context())
		if removedCnt > 0 && len(changedWorkers) > 0 {
			rt.master.KickMemberOnOnlineWorkers(memberID, changedWorkers)
		}
		_ = addedCnt
	} else {
		_, _ = rt.SyncMasterProfileBindings(r.Context())
	}

	rt.invalidateMemberShareCaches(r.Context(), memberID)
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	rt.recordAudit(r, "members", "update", memberID, "success", map[string]any{
		"memberId": memberID,
		"enable":   updated.Enable,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    updated,
	})
}

func (rt *Router) handleGlobalMemberDelete(w http.ResponseWriter, r *http.Request, memberID string) {
	if _, exists := rt.master.GetUserSnapshot(memberID); !exists {
		writeFailMessage(w, http.StatusNotFound, "用户不存在")
		return
	}

	var deletedShareIDs []string
	if err := rt.data.WithTx(r.Context(), func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := rt.data.DeleteProfileMembersByMemberIDInTx(txCtx, tx, memberID); err != nil {
			return err
		}
		var sErr error
		deletedShareIDs, sErr = rt.data.DeleteProfileSharesByMemberIDInTx(txCtx, tx, memberID)
		return sErr
	}); err != nil {
		rt.writeInternalFailMessage(w, r, "members.delete_bindings", err, "清理用户关联数据失败")
		return
	}

	for _, sid := range deletedShareIDs {
		rt.invalidateShareCaches(r.Context(), sid)
	}
	if _, delErr := rt.master.DeleteMemberUser(r.Context(), memberID); delErr != nil {
		rt.writeInternalFailMessage(w, r, "members.delete", delErr, "删除用户失败")
		return
	}

	_, _ = rt.SyncMasterProfileBindings(r.Context())
	rt.invalidateMemberShareCaches(r.Context(), memberID)
	invalidateNodeCaches(r.Context(), rt.cache, rt.data)
	rt.recordAudit(r, "members", "delete", memberID, "success", map[string]any{
		"memberId":        memberID,
		"deletedShareIds": deletedShareIDs,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"deletedId":       memberID,
		"deletedShareIds": deletedShareIDs,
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
	rt.invalidateMemberShareCaches(r.Context(), memberID)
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
		f := false
		_, _, err := rt.master.UpdateMemberUser(r.Context(), memberID, protocol.UpsertUserRequest{
			Enable: &f,
		})
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = rt.SyncMasterProfileBindings(r.Context())
		rt.invalidateMemberShareCaches(r.Context(), memberID)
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
