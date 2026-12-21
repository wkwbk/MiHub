package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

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
		out = append(out, map[string]any{
			"member":   u,
			"profiles": boundProfiles,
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

	removedShareIDs, txErr := rt.data.SyncMemberProfileBindings(ctx, member.ID, pendingShares, toRemove, nowMs)
	if txErr != nil {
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
			"member":   created,
			"profiles": boundProfiles,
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

	deletedShareIDs, err := rt.data.DeleteMemberBindingsAndShares(r.Context(), memberID)
	if err != nil {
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
		_, _, err := rt.master.SetMemberEnabled(r.Context(), memberID, false)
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
