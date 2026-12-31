package agent

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

// memberTrafficBucketKey identifies one hourly traffic bucket in agent_member_traffic_history.
type memberTrafficBucketKey struct {
	MemberID  string
	WorkerID  string
	InboundID string
	Hour      string
}

// authorizedUserIDsForInboundLocked computes the deduplicated set of authorized Agent User IDs for ib
// directly from each user's own InboundScope (zero Profile coupling).
func (s *MasterServer) authorizedUserIDsForInboundLocked(ib *protocol.InboundSpec, nowMs int64) map[string]struct{} {
	if ib == nil || isInternalRelayInbound(ib) || xraycfg.IsClientlessProtocol(ib.Protocol) {
		return nil
	}
	wk := s.state.Workers[ib.WorkerID]
	if wk == nil {
		return nil
	}
	result := make(map[string]struct{})
	for _, u := range s.state.Users {
		if s.userAuthorizedForInboundLocked(u, ib, nowMs) {
			result[u.ID] = struct{}{}
		}
	}
	return result
}

func (s *MasterServer) userAuthorizedForInboundLocked(u *protocol.UserSpec, ib *protocol.InboundSpec, nowMs int64) bool {
	if u == nil || ib == nil || isInternalRelayInbound(ib) || xraycfg.IsClientlessProtocol(ib.Protocol) {
		return false
	}
	wk := s.state.Workers[ib.WorkerID]
	if wk == nil {
		return false
	}
	return MatchInboundByScope(wk, ib, u.Scope, InboundMatchAuth, false, nowMs)
}

// buildMemberKeyIndexLocked maps immutable TelemetryKey -> *UserSpec.
func (s *MasterServer) buildMemberKeyIndexLocked() map[string]*protocol.UserSpec {
	idx := make(map[string]*protocol.UserSpec, len(s.state.Users))
	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		if k := u.EffectiveTelemetryKey(); k != "" {
			idx[k] = u
		}
	}
	return idx
}

func lookupOnlineCountByUser(m map[string]int, u *protocol.UserSpec) int {
	if len(m) == 0 || u == nil {
		return 0
	}
	return m[u.EffectiveTelemetryKey()]
}

func lookupOnlineIPsByUser(m map[string][]string, u *protocol.UserSpec) []string {
	if len(m) == 0 || u == nil {
		return nil
	}
	return m[u.EffectiveTelemetryKey()]
}

func (s *MasterServer) clearOnlineUserKeysLocked(workerID string, u *protocol.UserSpec) {
	if u == nil {
		return
	}
	key := u.EffectiveTelemetryKey()
	if s.workerOnlineUsers[workerID] != nil {
		delete(s.workerOnlineUsers[workerID], key)
	}
	if s.workerOnlineUserIPs[workerID] != nil {
		delete(s.workerOnlineUserIPs[workerID], key)
	}
}

// ListHydratedMemberSnapshots returns sorted hydrated UserSpecs (with live online/IP state and links) for API responses.
func (s *MasterServer) ListHydratedMemberSnapshots() []protocol.UserSpec {
	now := time.Now()
	s.mu.RLock()
	out := make([]protocol.UserSpec, 0, len(s.state.Users))
	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		out = append(out, s.hydrateUserLocked(u, now))
	}
	s.mu.RUnlock()
	slices.SortFunc(out, func(a, b protocol.UserSpec) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email))
	})
	return out
}

// KickMemberOnOnlineWorkers enqueues kick_user commands using u.EffectiveTelemetryKey() across online workers.
// If workerIDs is nil/empty, kicks across all online workers where the user is authorized or currently online.
func (s *MasterServer) KickMemberOnOnlineWorkers(memberID string, workerIDs []string) int {
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return 0
	}
	now := time.Now()
	s.mu.Lock()
	u, exists := s.state.Users[memberID]
	if !exists || u == nil {
		s.mu.Unlock()
		return 0
	}
	targetKey := u.EffectiveTelemetryKey()
	if targetKey == "" {
		s.mu.Unlock()
		return 0
	}
	targets := make(map[string]struct{})
	if len(workerIDs) > 0 {
		for _, wid := range workerIDs {
			if wid = strings.TrimSpace(wid); wid != "" {
				targets[wid] = struct{}{}
			}
		}
	} else {
		for _, ibID := range s.userAuthorizedInboundIDsLocked(u) {
			if ib := s.state.Inbounds[ibID]; ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
				targets[ib.WorkerID] = struct{}{}
			}
		}
		for wkID := range s.workerOnlineUsers {
			if lookupOnlineCountByUser(s.workerOnlineUsers[wkID], u) > 0 {
				targets[wkID] = struct{}{}
			}
		}
	}
	kicked := s.kickUserOnWorkersLocked(u, targets, "kick-member", now)
	s.mu.Unlock()
	return kicked
}

func (s *MasterServer) kickUserOnWorkersLocked(u *protocol.UserSpec, workerIDs map[string]struct{}, idPrefix string, now time.Time) int {
	if u == nil || len(workerIDs) == 0 {
		return 0
	}
	targetKey := u.EffectiveTelemetryKey()
	if targetKey == "" {
		return 0
	}
	ts := strings.ReplaceAll(now.UTC().Format("20060102150405.000000"), ".", "")
	kicked := 0
	for wid := range workerIDs {
		s.clearOnlineUserKeysLocked(wid, u)
		if !s.isWorkerOnlineLocked(wid) {
			continue
		}
		s.enqueuePendingCommandLocked(wid, protocol.WorkerCommand{
			ID:        idPrefix + "-" + ts + "-" + wid,
			Action:    "kick_user",
			Payload:   targetKey,
			CreatedAt: now.UTC(),
		})
		s.signalWorkerSessionLocked(wid)
		kicked++
	}
	return kicked
}

// CreateMemberUser creates a new self-hosted proxy user (immutable TelemetryKey=ID), pushes config to matched workers, and persists it.
func (s *MasterServer) CreateMemberUser(ctx context.Context, req protocol.UpsertUserRequest) (protocol.UserSpec, error) {
	s.mu.Lock()
	if s.state.Users == nil {
		s.state.Users = make(map[string]*protocol.UserSpec)
	}
	u, err := normalizeUserSpec(req, nil, s.state.Users)
	if err != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, err
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	s.state.Users[u.ID] = u
	affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}
	hydrated := s.hydrateUserLocked(u, now)
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		delete(s.state.Users, u.ID)
		s.mu.Unlock()
		return protocol.UserSpec{}, saveErr
	}
	for wid := range affected {
		s.signalWorkerSessionLocked(wid)
	}
	s.mu.Unlock()
	return hydrated, nil
}

// UpdateMemberUser updates mutable fields of an existing self-hosted user while preserving immutable TelemetryKey.
func (s *MasterServer) UpdateMemberUser(ctx context.Context, memberID string, req protocol.UpsertUserRequest) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	existing, ok := s.state.Users[memberID]
	if !ok || existing == nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	oldWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(existing))
	wasActive := !isUserInactiveAt(*existing, nowMs)

	if strings.TrimSpace(req.Email) == "" {
		req.Email = existing.Email
	}
	updated, err := normalizeUserSpec(req, existing, s.state.Users)
	if err != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, true, err
	}
	s.state.Users[memberID] = updated
	newWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(updated))
	isNowActive := !isUserInactiveAt(*updated, nowMs)

	affected := make(map[string]struct{}, len(oldWorkers)+len(newWorkers))
	for wid := range oldWorkers {
		affected[wid] = struct{}{}
	}
	for wid := range newWorkers {
		affected[wid] = struct{}{}
	}
	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}

	// Kick active connections on workers removed from scope, or all previously authorized workers if user became inactive.
	kickTargets := make(map[string]struct{})
	if wasActive && !isNowActive {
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
		s.kickUserOnWorkersLocked(updated, kickTargets, "kick-update", now)
	}

	hydrated := s.hydrateUserLocked(updated, now)
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.state.Users[memberID] = existing
		s.mu.Unlock()
		return protocol.UserSpec{}, true, saveErr
	}
	for wid := range affected {
		s.signalWorkerSessionLocked(wid)
	}
	s.mu.Unlock()
	return hydrated, true, nil
}

// SetMemberEnabled atomically updates only a user's enabled flag while preserving all quota, expiry, note, and scope fields.
func (s *MasterServer) SetMemberEnabled(ctx context.Context, memberID string, enabled bool) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	existing, ok := s.state.Users[memberID]
	if !ok || existing == nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	oldWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(existing))

	wasEnabled := existing.Enable
	updated := *existing
	updated.Enable = enabled
	updated.UpdatedAt = now.UTC().Format(time.RFC3339)
	s.state.Users[memberID] = &updated
	newWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(&updated))

	affected := make(map[string]struct{}, len(oldWorkers)+len(newWorkers))
	for wid := range oldWorkers {
		affected[wid] = struct{}{}
	}
	for wid := range newWorkers {
		affected[wid] = struct{}{}
	}
	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}
	if wasEnabled && !updated.Enable {
		s.kickUserOnWorkersLocked(&updated, oldWorkers, "kick-disable", now)
	}
	hydrated := s.hydrateUserLocked(&updated, now)
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.state.Users[memberID] = existing
		s.mu.Unlock()
		return protocol.UserSpec{}, true, saveErr
	}
	for wid := range affected {
		s.signalWorkerSessionLocked(wid)
	}
	s.mu.Unlock()
	return hydrated, true, nil
}

// DeleteMemberUser deletes a self-hosted user, bumps all affected workers, kicks active sessions, purges traffic history, and persists state.
func (s *MasterServer) DeleteMemberUser(ctx context.Context, memberID string) (found bool, err error) {
	s.mu.Lock()
	u, exists := s.state.Users[memberID]
	if !exists || u == nil {
		s.mu.Unlock()
		return false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
	delete(s.state.Users, memberID)
	delete(s.ipLimitStrikes, memberID)
	for bk := range s.dirtyMemberTraffic {
		if bk.MemberID == memberID {
			delete(s.dirtyMemberTraffic, bk)
		}
	}
	s.kickUserOnWorkersLocked(u, affected, "kick-del", now)
	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.state.Users[memberID] = u
		s.mu.Unlock()
		return true, saveErr
	}
	store := s.store
	s.mu.Unlock()

	if store != nil && store.Writer != nil {
		_, _ = store.Writer.ExecContext(ctx, `DELETE FROM agent_member_traffic_history WHERE member_id = ?`, memberID)
	}
	return true, nil
}

// ResetMemberTraffic resets a user's Up/Down counters, clears QuotaDisabled, and re-enables if eligible.
func (s *MasterServer) ResetMemberTraffic(ctx context.Context, memberID string, reEnable bool) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	u, exists := s.state.Users[memberID]
	if !exists || u == nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	wasInactive := isUserInactiveAt(*u, nowMs)
	u.Up = 0
	u.Down = 0
	u.QuotaDisabled = false
	if u.ResetDay > 0 {
		u.LastResetAt = nowMs
	}
	if reEnable && !u.Enable && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
		u.Enable = true
	}
	isNowActive := !isUserInactiveAt(*u, nowMs)
	var affected map[string]struct{}
	if wasInactive && isNowActive {
		affected = s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
		if len(affected) > 0 {
			s.bumpWorkersLocked(affected, nowMs)
		}
	}
	u.UpdatedAt = now.UTC().Format(time.RFC3339)
	hydrated := s.hydrateUserLocked(u, now)
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, true, saveErr
	}
	for wid := range affected {
		s.signalWorkerSessionLocked(wid)
	}
	s.mu.Unlock()
	return hydrated, true, nil
}
