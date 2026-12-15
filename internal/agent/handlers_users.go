package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func normalizeUserSpec(
	req protocol.UpsertUserRequest,
	existing *protocol.UserSpec,
	validInbounds map[string]*protocol.InboundSpec,
	allUsers map[string]*protocol.UserSpec,
) (*protocol.UserSpec, error) {
	email := strings.TrimSpace(req.Email)
	if email == "" && existing != nil {
		email = existing.Email
	}
	if email == "" {
		return nil, fmt.Errorf("用户 Email / 名称不能为空")
	}
	for _, other := range allUsers {
		if other == nil {
			continue
		}
		if existing != nil && other.ID == existing.ID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(other.Email), email) {
			return nil, fmt.Errorf("用户 Email %q 已存在", email)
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

	seen := make(map[string]bool)
	inboundIDs := make([]string, 0, len(req.InboundIDs))
	for _, rawID := range req.InboundIDs {
		ibID := strings.TrimSpace(rawID)
		if ibID == "" || seen[ibID] {
			continue
		}
		ib := validInbounds[ibID]
		if ib == nil || isInternalRelayInbound(ib) {
			continue
		}
		seen[ibID] = true
		inboundIDs = append(inboundIDs, ibID)
	}

	inboundScope := strings.ToLower(strings.TrimSpace(req.InboundScope))
	switch inboundScope {
	case "", "manual":
		inboundScope = "manual"
	case "all", "workers", "protocols":
	default:
		return nil, fmt.Errorf("invalid inboundScope %q (use manual, all, workers, protocols)", req.InboundScope)
	}

	seenW := make(map[string]bool)
	allowedWorkers := make([]string, 0, len(req.AllowedWorkerIDs))
	for _, raw := range req.AllowedWorkerIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !seenW[id] {
			seenW[id] = true
			allowedWorkers = append(allowedWorkers, id)
		}
	}

	seenP := make(map[string]bool)
	allowedProtos := make([]string, 0, len(req.AllowedProtocols))
	for _, raw := range req.AllowedProtocols {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p != "" && !seenP[p] {
			seenP[p] = true
			allowedProtos = append(allowedProtos, p)
		}
	}

	var up, down, lastResetAt int64
	var quotaDisabled, isOwner bool
	var telemetryKey, authMode string
	if existing != nil {
		up = existing.Up
		down = existing.Down
		lastResetAt = existing.LastResetAt
		isOwner = existing.IsSystemOwner()
		telemetryKey = strings.TrimSpace(existing.TelemetryKey)
		if telemetryKey == "" {
			// Preserve original email as immutable telemetry key for legacy users to prevent in-flight traffic drift.
			telemetryKey = strings.TrimSpace(existing.Email)
		}
		authMode = strings.TrimSpace(existing.AuthMode)
		if !enable {
			quotaDisabled = existing.QuotaDisabled
		}
	} else {
		telemetryKey = id
	}
	if reqAuth := strings.ToLower(strings.TrimSpace(req.AuthMode)); reqAuth != "" {
		switch reqAuth {
		case protocol.UserAuthModeProfile, protocol.UserAuthModeDirect:
			authMode = reqAuth
		default:
			return nil, fmt.Errorf("invalid authMode %q (use profile or direct)", req.AuthMode)
		}
	}
	if isOwner {
		if req.Enable != nil && !*req.Enable {
			return nil, fmt.Errorf("cannot disable built-in owner identity")
		}
		enable = true
		quotaDisabled = false
		authMode = protocol.UserAuthModeProfile
		if telemetryKey == "" {
			telemetryKey = protocol.OwnerUserID
		}
	}
	if req.ResetDay > 0 && lastResetAt == 0 {
		lastResetAt = time.Now().UnixMilli()
	}

	return &protocol.UserSpec{
		ID:               id,
		IsOwner:          isOwner,
		TelemetryKey:     telemetryKey,
		Email:            email,
		Note:             strings.TrimSpace(req.Note),
		UUID:             uuidVal,
		Password:         passVal,
		Flow:             strings.TrimSpace(req.Flow),
		Enable:           enable,
		ExpiryTime:       req.ExpiryTime,
		TotalGB:          req.TotalGB,
		ResetDay:         req.ResetDay,
		LastResetAt:      lastResetAt,
		QuotaDisabled:    quotaDisabled,
		MaxOnlineIPs:     maxOnlineIPs,
		MaxIPAction:      maxIPAction,
		Up:               up,
		Down:             down,
		AuthMode:         authMode,
		InboundScope:     inboundScope,
		AllowedWorkerIDs: allowedWorkers,
		AllowedProtocols: allowedProtos,
		InboundIDs:       inboundIDs,
		CreatedAt:        createdAt,
		UpdatedAt:        time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *MasterServer) pruneInboundsFromUsersLocked(deletedIDs []string) {
	if len(deletedIDs) == 0 || len(s.state.Users) == 0 {
		return
	}
	delSet := make(map[string]bool, len(deletedIDs))
	for _, id := range deletedIDs {
		delSet[id] = true
	}
	for _, u := range s.state.Users {
		if u == nil || len(u.InboundIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(u.InboundIDs))
		for _, id := range u.InboundIDs {
			if !delSet[id] {
				filtered = append(filtered, id)
			}
		}
		u.InboundIDs = filtered
	}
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
		s.state.Versions[wkID]++
		s.activeSnapshot[wkID] = s.workerActiveSignatureLocked(wkID, nowMs)
	}
	if len(workerIDs) > 0 {
		s.markDirtyTablesLocked(tableWorkerState)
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
		now := time.Now()
		s.mu.RLock()
		list := make([]protocol.UserSpec, 0, len(s.state.Users))
		for _, u := range s.state.Users {
			if u != nil {
				list = append(list, s.hydrateUserLocked(u, now))
			}
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.UserSpec) int {
			if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email))
		})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "users": list})

	case http.MethodPost:
		var req protocol.UpsertUserRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		if s.state.Users == nil {
			s.state.Users = make(map[string]*protocol.UserSpec)
		}
		u, err := normalizeUserSpec(req, nil, s.state.Inbounds, s.state.Users)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		s.state.Users[u.ID] = u
		effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
		affectedWorkers := s.affectedWorkersForInboundsLocked(effectiveIDs)
		s.bumpWorkersLocked(affectedWorkers, now.UnixMilli())
		hydrated := s.hydrateUserLocked(u, now)
		affectedInbounds := s.materializedInboundsListLocked(now, effectiveIDs)
		s.markDirtyTablesLocked(tableUsers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "user created", "op", "user.create", "user_id", hydrated.ID, "email", hydrated.Email, "scope", hydrated.InboundScope, "inbound_count", len(effectiveIDs))
		writeJSON(w, http.StatusCreated, map[string]any{
			"success":          true,
			"user":             hydrated,
			"affectedInbounds": affectedInbounds,
		})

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
	userID := parts[0]

	if len(parts) == 1 && userID == "batch" {
		s.handleUsersBatch(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "toggle" {
		s.handleToggleUser(w, r, userID)
		return
	}
	if len(parts) == 2 && parts[1] == "reset-traffic" {
		s.handleResetUserTraffic(w, r, userID)
		return
	}
	if len(parts) == 2 && parts[1] == "kick" {
		s.handleKickUser(w, r, userID)
		return
	}

	switch r.Method {
	case http.MethodGet:
		now := time.Now()
		s.mu.RLock()
		u, exists := s.state.Users[userID]
		if !exists {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		hydrated := s.hydrateUserLocked(u, now)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "user": hydrated})

	case http.MethodPut:
		var req protocol.UpsertUserRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.Users[userID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		oldInbounds := s.userAuthorizedInboundIDsLocked(existing)
		updated, err := normalizeUserSpec(req, existing, s.state.Inbounds, s.state.Users)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		s.state.Users[userID] = updated
		newInbounds := s.userAuthorizedInboundIDsLocked(updated)
		affectedWorkers := s.affectedWorkersForInboundsLocked(oldInbounds, newInbounds)
		s.bumpWorkersLocked(affectedWorkers, now.UnixMilli())
		hydrated := s.hydrateUserLocked(updated, now)
		affectedInbounds := s.materializedInboundsListLocked(now, oldInbounds, newInbounds)
		s.markDirtyTablesLocked(tableUsers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "user updated", "op", "user.update", "user_id", hydrated.ID, "email", hydrated.Email, "scope", hydrated.InboundScope, "inbound_count", len(newInbounds))
		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"user":             hydrated,
			"affectedInbounds": affectedInbounds,
		})

	case http.MethodDelete:
		s.mu.Lock()
		u, exists := s.state.Users[userID]
		if !exists {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		if u.IsSystemOwner() {
			s.mu.Unlock()
			writeError(w, http.StatusForbidden, "cannot delete built-in owner identity")
			return
		}
		oldInbounds := s.userAuthorizedInboundIDsLocked(u)
		email := u.Email
		delete(s.state.Users, userID)
		delete(s.ipLimitStrikes, userID)
		now := time.Now()
		affectedWorkers := s.affectedWorkersForInboundsLocked(oldInbounds)
		s.bumpWorkersLocked(affectedWorkers, now.UnixMilli())
		affectedInbounds := s.materializedInboundsListLocked(now, oldInbounds)
		s.markDirtyTablesLocked(tableUsers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "user deleted", "op", "user.delete", "user_id", userID, "email", email)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"deletedId":        userID,
			"affectedInbounds": affectedInbounds,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleToggleUser(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	_ = decodeOptionalJSON(r, &req)

	s.mu.Lock()
	u, exists := s.state.Users[userID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	nextEnabled := !u.Enable
	if req.Enabled != nil {
		nextEnabled = *req.Enabled
	}
	if u.IsSystemOwner() && !nextEnabled {
		s.mu.Unlock()
		writeError(w, http.StatusForbidden, "cannot disable built-in owner identity")
		return
	}
	now := time.Now()
	u.Enable = nextEnabled
	if u.Enable {
		u.QuotaDisabled = false
	}
	u.UpdatedAt = now.UTC().Format(time.RFC3339)
	effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
	affectedWorkers := s.affectedWorkersForInboundsLocked(effectiveIDs)
	s.bumpWorkersLocked(affectedWorkers, now.UnixMilli())
	hydrated := s.hydrateUserLocked(u, now)
	affectedInbounds := s.materializedInboundsListLocked(now, effectiveIDs)
	s.markDirtyTablesLocked(tableUsers)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(r.Context(), "user toggled", "op", "user.toggle", "user_id", hydrated.ID, "email", hydrated.Email, "enabled", hydrated.Enable)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"user":             hydrated,
		"affectedInbounds": affectedInbounds,
	})
}

func (s *MasterServer) handleResetUserTraffic(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ReEnable bool `json:"reEnable"`
	}
	_ = decodeOptionalJSON(r, &body)

	s.mu.Lock()
	u, exists := s.state.Users[userID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	u.Up = 0
	u.Down = 0
	u.QuotaDisabled = false
	if u.ResetDay > 0 {
		u.LastResetAt = nowMs
	}
	reEnabled := false
	effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
	if body.ReEnable && !u.Enable && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
		u.Enable = true
		reEnabled = true
		affectedWorkers := s.affectedWorkersForInboundsLocked(effectiveIDs)
		s.bumpWorkersLocked(affectedWorkers, nowMs)
	}
	u.UpdatedAt = now.UTC().Format(time.RFC3339)
	hydrated := s.hydrateUserLocked(u, now)
	var affectedInbounds []protocol.InboundSpec
	if reEnabled {
		affectedInbounds = s.materializedInboundsListLocked(now, effectiveIDs)
	}
	s.markDirtyTablesLocked(tableUsers)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	logging.L(r.Context(), "api").InfoContext(r.Context(), "user traffic reset", "op", "user.reset_traffic", "user_id", hydrated.ID, "email", hydrated.Email, "re_enabled", reEnabled)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"user":             hydrated,
		"affectedInbounds": affectedInbounds,
	})
}

func (s *MasterServer) handleKickUser(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Disable bool `json:"disable"`
	}
	_ = decodeOptionalJSON(r, &body)

	s.mu.Lock()
	u, exists := s.state.Users[userID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	email := strings.TrimSpace(u.Email)
	telemetryKey := u.EffectiveTelemetryKey()
	effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
	affectedWorkers := s.affectedWorkersForInboundsLocked(effectiveIDs)

	targetWorkers := make(map[string]struct{}, len(affectedWorkers))
	for wkID := range affectedWorkers {
		targetWorkers[wkID] = struct{}{}
	}
	for wkID := range s.state.Workers {
		s.clearOnlineUserKeysLocked(wkID, u)
		if len(targetWorkers) == 0 && s.isWorkerOnlineLocked(wkID, s.state.Workers[wkID], now) {
			targetWorkers[wkID] = struct{}{}
		}
	}
	delete(s.ipLimitStrikes, u.ID)

	kickedWorkers := 0
	for wkID := range targetWorkers {
		wk := s.state.Workers[wkID]
		if !s.isWorkerOnlineLocked(wkID, wk, now) {
			continue
		}
		s.enqueuePendingCommandLocked(wkID, protocol.WorkerCommand{
			ID:        fmt.Sprintf("kick-%d-%s", now.UnixNano(), wkID),
			Action:    "kick_user",
			Email:     telemetryKey,
			Payload:   telemetryKey,
			CreatedAt: now.UTC(),
		})
		s.signalWorkerSessionLocked(wkID)
		kickedWorkers++
	}

	disabledNow := false
	var affectedInbounds []protocol.InboundSpec
	if body.Disable {
		if u.IsSystemOwner() {
			s.mu.Unlock()
			writeError(w, http.StatusForbidden, "cannot disable built-in owner identity")
			return
		}
		if u.Enable {
			u.Enable = false
			disabledNow = true
			s.bumpWorkersLocked(affectedWorkers, nowMs)
			affectedInbounds = s.materializedInboundsListLocked(now, effectiveIDs)
		}
		u.UpdatedAt = now.UTC().Format(time.RFC3339)
		s.markDirtyTablesLocked(tableUsers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
	}

	hydrated := s.hydrateUserLocked(u, now)
	s.mu.Unlock()

	if disabledNow {
		s.publishPanelEvent(panelTopicAll)
	} else {
		s.publishPanelEvent(panelTopicWorkers)
	}
	logging.L(r.Context(), "api").InfoContext(r.Context(), "user kicked", "op", "user.kick", "user_id", hydrated.ID, "email", email, "kicked_workers", kickedWorkers, "disabled", body.Disable)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"user":             hydrated,
		"kickedWorkers":    kickedWorkers,
		"disabled":         body.Disable,
		"affectedInbounds": affectedInbounds,
	})
}

func (s *MasterServer) handleUsersBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Action string   `json:"action"` // enable | disable | delete | reset-traffic
		IDs    []string `json:"ids"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "enable", "disable", "delete", "reset-traffic":
	default:
		writeError(w, http.StatusBadRequest, "invalid batch action (use enable, disable, delete, reset-traffic)")
		return
	}

	seen := make(map[string]bool)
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

	s.mu.Lock()
	now := time.Now()
	nowMs := now.UnixMilli()
	affectedWorkers := make(map[string]struct{})
	affectedInboundSet := make(map[string]bool)
	updatedUsers := make([]protocol.UserSpec, 0)
	deletedIDs := make([]string, 0)
	skippedOwnerCount := 0
	dirty := false

	collectAffected := func(ibIDs []string) {
		for _, ibID := range ibIDs {
			affectedInboundSet[ibID] = true
			if ib := s.state.Inbounds[ibID]; ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
				affectedWorkers[ib.WorkerID] = struct{}{}
			}
		}
	}

	for _, id := range ids {
		u, exists := s.state.Users[id]
		if !exists || u == nil {
			continue
		}
		effectiveIDs := s.userAuthorizedInboundIDsLocked(u)
		switch action {
		case "enable":
			if !u.Enable || u.QuotaDisabled {
				u.Enable = true
				u.QuotaDisabled = false
				u.UpdatedAt = now.UTC().Format(time.RFC3339)
				collectAffected(effectiveIDs)
				dirty = true
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(u, now))

		case "disable":
			if u.IsSystemOwner() {
				skippedOwnerCount++
				continue
			}
			if u.Enable {
				u.Enable = false
				u.UpdatedAt = now.UTC().Format(time.RFC3339)
				collectAffected(effectiveIDs)
				dirty = true
			}
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(u, now))

		case "reset-traffic":
			u.Up = 0
			u.Down = 0
			u.QuotaDisabled = false
			if u.ResetDay > 0 {
				u.LastResetAt = nowMs
			}
			if !u.Enable && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
				u.Enable = true
				collectAffected(effectiveIDs)
			}
			u.UpdatedAt = now.UTC().Format(time.RFC3339)
			dirty = true
			updatedUsers = append(updatedUsers, s.hydrateUserLocked(u, now))

		case "delete":
			if u.IsSystemOwner() {
				skippedOwnerCount++
				continue
			}
			collectAffected(effectiveIDs)
			delete(s.state.Users, id)
			delete(s.ipLimitStrikes, id)
			deletedIDs = append(deletedIDs, id)
			dirty = true
		}
	}

	if action == "delete" && len(deletedIDs) == 0 && skippedOwnerCount > 0 {
		s.mu.Unlock()
		writeError(w, http.StatusForbidden, "cannot delete built-in owner identity")
		return
	}
	if action == "disable" && len(updatedUsers) == 0 && skippedOwnerCount > 0 {
		s.mu.Unlock()
		writeError(w, http.StatusForbidden, "cannot disable built-in owner identity")
		return
	}

	if len(affectedWorkers) > 0 {
		s.bumpWorkersLocked(affectedWorkers, nowMs)
	}
	if dirty {
		s.markDirtyTablesLocked(tableUsers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
	}

	affectedInboundIDs := make([]string, 0, len(affectedInboundSet))
	for ibID := range affectedInboundSet {
		affectedInboundIDs = append(affectedInboundIDs, ibID)
	}
	affectedInbounds := s.materializedInboundsListLocked(now, affectedInboundIDs)
	s.mu.Unlock()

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
		"success":          true,
		"action":           action,
		"updatedUsers":     updatedUsers,
		"deletedIds":       deletedIDs,
		"affectedInbounds": affectedInbounds,
	})
}
