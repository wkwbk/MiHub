package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func normalizeUserSpec(
	req protocol.UpsertUserRequest,
	existing *protocol.UserSpec,
	allUsers map[string]*protocol.UserSpec,
) (*protocol.UserSpec, error) {
	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		id = "usr-" + rawID[:8]
		createdAt = time.Now().UTC().Format(time.RFC3339)
	}

	email := strings.TrimSpace(req.Email)
	if email == "" && existing != nil {
		email = existing.Email
	}
	if email == "" {
		return nil, fmt.Errorf("用户名称 / Email 不能为空")
	}
	for _, other := range allUsers {
		if other == nil {
			continue
		}
		if existing != nil && other.ID == existing.ID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(other.Email), email) {
			return nil, fmt.Errorf("用户名称 %q 已存在", email)
		}
	}

	if req.ResetDay < 0 || req.ResetDay > 28 {
		return nil, fmt.Errorf("resetDay must be between 0 and 28")
	}
	maxOnlineIPs := req.MaxOnlineIPs
	if maxOnlineIPs < 0 {
		maxOnlineIPs = 0
	}
	maxIPAction := strings.ToLower(strings.TrimSpace(req.MaxIPAction))
	if maxIPAction == "" && existing != nil {
		maxIPAction = strings.ToLower(strings.TrimSpace(existing.MaxIPAction))
	}
	switch maxIPAction {
	case "", "alert":
		maxIPAction = "alert"
	case "disable":
	default:
		return nil, fmt.Errorf("invalid maxIpAction %q (use alert or disable)", req.MaxIPAction)
	}

	uuidVal := strings.TrimSpace(req.UUID)
	if uuidVal == "" && existing != nil {
		uuidVal = existing.UUID
	}
	if uuidVal == "" {
		u, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		uuidVal = u
	}

	passVal := strings.TrimSpace(req.Password)
	if passVal == "" && existing != nil {
		passVal = existing.Password
	}
	if passVal == "" {
		p, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		passVal = p
	}

	enable := true
	if req.Enable != nil {
		enable = *req.Enable
	} else if existing != nil {
		enable = existing.Enable
	}

	var scope protocol.InboundScope
	if req.Scope != nil {
		normScope, err := req.Scope.Normalized()
		if err != nil {
			return nil, err
		}
		scope = normScope
	} else if existing != nil {
		scope = protocol.NormalizeInboundScope(existing.Scope)
	} else {
		scope = protocol.DefaultInboundScope()
	}

	var tags []string
	if req.Tags != nil {
		tags = protocol.NormalizeTags(req.Tags)
	} else if existing != nil {
		tags = protocol.NormalizeTags(existing.Tags)
	}

	var up, down, lastResetAt int64
	var quotaDisabled bool
	var telemetryKey string
	if existing != nil {
		up = existing.Up
		down = existing.Down
		lastResetAt = existing.LastResetAt
		telemetryKey = strings.TrimSpace(existing.TelemetryKey)
		if telemetryKey == "" {
			telemetryKey = existing.ID
		}
		if !enable {
			quotaDisabled = existing.QuotaDisabled
		}
	} else {
		telemetryKey = id
	}
	if req.ResetDay > 0 && lastResetAt == 0 {
		lastResetAt = time.Now().UnixMilli()
	}

	return &protocol.UserSpec{
		ID:            id,
		TelemetryKey:  telemetryKey,
		Email:         email,
		Note:          strings.TrimSpace(req.Note),
		Tags:          tags,
		UUID:          uuidVal,
		Password:      passVal,
		Flow:          strings.TrimSpace(req.Flow),
		Enable:        enable,
		ExpiryTime:    req.ExpiryTime,
		TotalGB:       req.TotalGB,
		ResetDay:      req.ResetDay,
		LastResetAt:   lastResetAt,
		QuotaDisabled: quotaDisabled,
		MaxOnlineIPs:  maxOnlineIPs,
		MaxIPAction:   maxIPAction,
		Scope:         scope,
		Up:            up,
		Down:          down,
		CreatedAt:     createdAt,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *MasterServer) affectedWorkersForInboundsLocked(lists ...[]string) map[string]struct{} {
	workers := make(map[string]struct{})
	for _, list := range lists {
		for _, ibID := range list {
			if ib := s.state.Inbounds[ibID]; ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
				workers[ib.WorkerID] = struct{}{}
			}
		}
	}
	return workers
}

func (s *MasterServer) bumpWorkersLocked(workerIDs map[string]struct{}, nowMs int64) {
	for wkID := range workerIDs {
		s.invalidateWorkerConfigLocked(wkID)
		s.activeSnapshot[wkID] = s.workerActiveSignatureLocked(wkID, nowMs)
	}
}

func (s *MasterServer) materializedInboundsListLocked(now time.Time, lists ...[]string) []protocol.InboundSpec {
	seen := make(map[string]bool)
	out := make([]protocol.InboundSpec, 0)
	for _, list := range lists {
		for _, ibID := range list {
			if ibID == "" || seen[ibID] {
				continue
			}
			seen[ibID] = true
			if ib := s.state.Inbounds[ibID]; ib != nil && !isInternalRelayInbound(ib) {
				out = append(out, s.materializeInboundLocked(ib, now))
			}
		}
	}
	return out
}

func (s *MasterServer) handleUsers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list := s.ListHydratedMemberSnapshots()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "users": list})

	case http.MethodPost:
		var req protocol.UpsertUserRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		user, err := s.CreateMemberUser(r.Context(), req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"success": true, "user": user})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleUserSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/users/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing user id")
		return
	}

	if len(parts) == 1 && parts[0] == "batch" {
		s.handleBatchUsers(w, r)
		return
	}

	if len(parts) == 1 && parts[0] == "preview-scope" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var scope protocol.InboundScope
		if !decodeJSON(w, r, &scope) {
			return
		}
		preview, err := s.PreviewInboundScope(scope)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "preview": preview})
		return
	}

	userID := parts[0]
	if len(parts) == 2 {
		switch parts[1] {
		case "toggle":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			var body struct {
				Enable *bool `json:"enable"`
			}
			_ = decodeOptionalJSON(r, &body)
			targetEnable := false
			if body.Enable != nil {
				targetEnable = *body.Enable
			} else {
				cur, ok := s.GetUserSnapshot(userID)
				if !ok {
					writeError(w, http.StatusNotFound, "user not found")
					return
				}
				targetEnable = !cur.Enable
			}
			updated, found, err := s.SetMemberEnabled(r.Context(), userID, targetEnable)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !found {
				writeError(w, http.StatusNotFound, "user not found")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": updated})
			return

		case "reset-traffic":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			updated, found, err := s.ResetMemberTraffic(r.Context(), userID, true)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !found {
				writeError(w, http.StatusNotFound, "user not found")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": updated})
			return

		case "kick":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			if _, ok := s.GetUserSnapshot(userID); !ok {
				writeError(w, http.StatusNotFound, "user not found")
				return
			}
			var body struct {
				WorkerIDs []string `json:"workerIds"`
			}
			_ = decodeOptionalJSON(r, &body)
			kicked := s.KickMemberOnOnlineWorkers(userID, body.WorkerIDs)
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "kickedWorkers": kicked})
			return

		case "traffic-history":
			if r.Method != http.MethodGet {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			s.handleUserTrafficHistory(w, r, userID)
			return
		}
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	switch r.Method {
	case http.MethodGet:
		user, found := s.GetHydratedUserSnapshot(userID)
		if !found {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": user})

	case http.MethodPut, http.MethodPatch:
		var req protocol.UpsertUserRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		updated, found, err := s.UpdateMemberUser(r.Context(), userID, req)
		if !found {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": updated})

	case http.MethodDelete:
		found, err := s.DeleteMemberUser(r.Context(), userID)
		if !found {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "id": userID})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleBatchUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Action string                 `json:"action"` // enable | disable | reset_traffic | set_scope | delete
		IDs    []string               `json:"ids"`
		Scope  *protocol.InboundScope `json:"scope,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "enable", "disable", "reset_traffic", "set_scope", "delete":
	default:
		writeError(w, http.StatusBadRequest, "invalid batch action (use enable, disable, reset_traffic, set_scope, delete)")
		return
	}

	seen := make(map[string]bool, len(req.IDs))
	ids := make([]string, 0, len(req.IDs))
	for _, raw := range req.IDs {
		id := strings.TrimSpace(raw)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "ids cannot be empty")
		return
	}

	var normScope protocol.InboundScope
	if action == "set_scope" {
		if req.Scope == nil {
			writeError(w, http.StatusBadRequest, "scope is required for set_scope action")
			return
		}
		var err error
		normScope, err = req.Scope.Normalized()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	s.mu.Lock()
	now := time.Now()
	nowMs := now.UnixMilli()
	nowISO := now.UTC().Format(time.RFC3339)

	prevUsers := make(map[string]*protocol.UserSpec, len(ids))
	affectedWorkers := make(map[string]struct{})
	updatedUsers := make([]protocol.UserSpec, 0, len(ids))
	deletedIDs := make([]string, 0, len(ids))
	mutated := false

	for _, id := range ids {
		existing, ok := s.state.Users[id]
		if !ok || existing == nil {
			continue
		}
		prevUsers[id] = existing
		oldWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(existing))
		wasActive := !isUserInactiveAt(*existing, nowMs)

		switch action {
		case "enable":
			cp := *existing
			if !cp.Enable {
				cp.Enable = true
				cp.UpdatedAt = nowISO
				s.state.Users[id] = &cp
				mutated = true
				for wid := range oldWorkers {
					affectedWorkers[wid] = struct{}{}
				}
				for wid := range s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(&cp)) {
					affectedWorkers[wid] = struct{}{}
				}
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(&cp, now))

		case "disable":
			cp := *existing
			if cp.Enable {
				cp.Enable = false
				cp.UpdatedAt = nowISO
				s.state.Users[id] = &cp
				mutated = true
				for wid := range oldWorkers {
					affectedWorkers[wid] = struct{}{}
				}
				s.kickUserOnWorkersLocked(&cp, oldWorkers, "kick-batch-disable", now)
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(&cp, now))

		case "reset_traffic":
			cp := *existing
			cp.Up = 0
			cp.Down = 0
			cp.QuotaDisabled = false
			if cp.ResetDay > 0 {
				cp.LastResetAt = nowMs
			}
			if !cp.Enable && (cp.ExpiryTime == 0 || cp.ExpiryTime > nowMs) {
				cp.Enable = true
			}
			cp.UpdatedAt = nowISO
			s.state.Users[id] = &cp
			mutated = true
			if !wasActive && !isUserInactiveAt(cp, nowMs) {
				for wid := range s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(&cp)) {
					affectedWorkers[wid] = struct{}{}
				}
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(&cp, now))

		case "set_scope":
			cp := *existing
			cp.Scope = normScope
			cp.UpdatedAt = nowISO
			s.state.Users[id] = &cp
			mutated = true
			newWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(&cp))
			for wid := range oldWorkers {
				affectedWorkers[wid] = struct{}{}
			}
			for wid := range newWorkers {
				affectedWorkers[wid] = struct{}{}
			}
			kickTargets := make(map[string]struct{})
			if wasActive && isUserInactiveAt(cp, nowMs) {
				for wid := range oldWorkers {
					kickTargets[wid] = struct{}{}
				}
			} else {
				for wid := range oldWorkers {
					if _, still := newWorkers[wid]; !still {
						kickTargets[wid] = struct{}{}
					}
				}
			}
			if len(kickTargets) > 0 {
				s.kickUserOnWorkersLocked(&cp, kickTargets, "kick-batch-scope", now)
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(&cp, now))

		case "delete":
			delete(s.state.Users, id)
			delete(s.ipLimitStrikes, id)
			for bk := range s.dirtyMemberTraffic {
				if bk.MemberID == id {
					delete(s.dirtyMemberTraffic, bk)
				}
			}
			s.kickUserOnWorkersLocked(existing, oldWorkers, "kick-batch-del", now)
			for wid := range oldWorkers {
				affectedWorkers[wid] = struct{}{}
			}
			deletedIDs = append(deletedIDs, id)
			mutated = true
		}
	}

	if len(affectedWorkers) > 0 {
		s.bumpWorkersLocked(affectedWorkers, nowMs)
	}
	if mutated {
		s.markDirtyTablesLocked(tableUsers)
		if saveErr := s.saveStateWithContextLocked(r.Context()); saveErr != nil {
			for uid, prev := range prevUsers {
				s.state.Users[uid] = prev
			}
			s.mu.Unlock()
			writeInternalError(w, r, http.StatusInternalServerError, "api", "users.batch", saveErr, "failed to persist batch user update")
			return
		}
	}
	for wid := range affectedWorkers {
		s.signalWorkerSessionLocked(wid)
	}
	store := s.store
	s.mu.Unlock()

	if len(deletedIDs) > 0 && store != nil && store.Writer != nil {
		for _, deletedID := range deletedIDs {
			_, _ = store.Writer.ExecContext(r.Context(), `DELETE FROM agent_member_traffic_history WHERE member_id = ?`, deletedID)
		}
	}

	logging.L(r.Context(), "api").InfoContext(
		r.Context(),
		"users batch completed",
		"op", "user.batch",
		"action", action,
		"worker_count", len(affectedWorkers),
		"updated", len(updatedUsers),
		"deleted", len(deletedIDs),
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"action":       action,
		"updatedUsers": updatedUsers,
		"deletedIds":   deletedIDs,
	})
}

type userTrafficHistoryPoint struct {
	Hour string `json:"hour"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

func (s *MasterServer) handleUserTrafficHistory(w http.ResponseWriter, r *http.Request, userID string) {
	if _, ok := s.GetUserSnapshot(userID); !ok {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	hours := 24
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		if d, err := strconv.Atoi(rawDays); err == nil && d > 0 {
			hours = d * 24
		}
	} else if rawHours := strings.TrimSpace(r.URL.Query().Get("hours")); rawHours != "" {
		if h, err := strconv.Atoi(rawHours); err == nil && h > 0 {
			hours = h
		}
	}
	if hours > 24*90 {
		hours = 24 * 90
	}
	sinceHour := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format("2006-01-02 15:00")

	_ = s.FlushDirtyTelemetry()

	byHour := make(map[string]*userTrafficHistoryPoint)
	if s.store != nil && s.store.Reader != nil {
		rows, err := s.store.Reader.QueryContext(
			r.Context(),
			`SELECT hour, SUM(up), SUM(down)
			 FROM agent_member_traffic_history
			 WHERE member_id = ? AND hour >= ?
			 GROUP BY hour
			 ORDER BY hour ASC`,
			userID, sinceHour,
		)
		if err != nil {
			writeInternalError(w, r, http.StatusInternalServerError, "api", "users.traffic_history", err, "failed to load traffic history")
			return
		}
		for rows.Next() {
			var pt userTrafficHistoryPoint
			if scanErr := rows.Scan(&pt.Hour, &pt.Up, &pt.Down); scanErr == nil {
				cp := pt
				byHour[pt.Hour] = &cp
			}
		}
		rows.Close()
	}

	items := make([]userTrafficHistoryPoint, 0, len(byHour))
	for _, pt := range byHour {
		items = append(items, *pt)
	}
	slices.SortFunc(items, func(a, b userTrafficHistoryPoint) int {
		return cmp.Compare(a.Hour, b.Hour)
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success":  true,
		"memberId": userID,
		"hours":    hours,
		"items":    items,
	})
}
