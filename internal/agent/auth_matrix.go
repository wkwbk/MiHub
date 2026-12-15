package agent

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

const maxProfileBindingDepth = 4

// memberTrafficBucketKey identifies one hourly traffic bucket in agent_member_traffic_history.
type memberTrafficBucketKey struct {
	MemberID  string
	WorkerID  string
	InboundID string
	Hour      string
}

func (s *MasterServer) expandProfileSourcesLocked(rootID string, nowMs int64) []protocol.ProfileSelfHostedSource {
	if len(s.profileBindings) == 0 || strings.TrimSpace(rootID) == "" {
		return nil
	}
	visited := make(map[string]bool)
	var out []protocol.ProfileSelfHostedSource

	var walk func(pid string, depth int)
	walk = func(pid string, depth int) {
		if depth > maxProfileBindingDepth || pid == "" || visited[pid] {
			return
		}
		visited[pid] = true
		b, ok := s.profileBindings[pid]
		if !ok || !b.Enabled {
			return
		}
		if b.ExpiresAtMs > 0 && b.ExpiresAtMs <= nowMs {
			return
		}
		if b.SelfHostedSource.Enabled {
			out = append(out, b.SelfHostedSource)
		}
		for _, childID := range b.SubProfileIDs {
			walk(strings.TrimSpace(childID), depth+1)
		}
	}
	walk(strings.TrimSpace(rootID), 0)
	return out
}

func (s *MasterServer) profileBindingMatchesInboundLocked(rootB protocol.ProfileAuthBinding, wk *protocol.WorkerInfo, ib *protocol.InboundSpec, nowMs int64) bool {
	if !rootB.Enabled || (rootB.ExpiresAtMs > 0 && rootB.ExpiresAtMs <= nowMs) {
		return false
	}
	sources := s.expandProfileSourcesLocked(rootB.ProfileID, nowMs)
	for _, src := range sources {
		// Auth mode ALWAYS ignores SkipOfflineWorkers / worker online status (Constraint #4).
		if MatchInboundBySource(wk, ib, src, InboundMatchAuth, false, nowMs) {
			return true
		}
	}
	return false
}

// authorizedUserIDsForInboundLocked computes the deduplicated set of authorized user IDs for ib
// from active ProfileAuthBindings (with recursive SubProfileIDs expansion) plus legacy AuthMode=="direct" users.
func (s *MasterServer) authorizedUserIDsForInboundLocked(ib *protocol.InboundSpec, nowMs int64) map[string]struct{} {
	if ib == nil || isInternalRelayInbound(ib) || xraycfg.IsClientlessProtocol(ib.Protocol) {
		return nil
	}
	wk := s.state.Workers[ib.WorkerID]
	result := make(map[string]struct{})

	// Profile-driven authorization matrix (supports N:M users and recursive subProfiles).
	if wk != nil && len(s.profileBindings) > 0 {
		for _, rootB := range s.profileBindings {
			if !s.profileBindingMatchesInboundLocked(rootB, wk, ib, nowMs) {
				continue
			}
			for _, mid := range rootB.MemberIDs {
				mid = strings.TrimSpace(mid)
				if mid == "" {
					continue
				}
				if u, ok := s.state.Users[mid]; ok && u != nil {
					result[u.ID] = struct{}{}
				}
			}
		}
	}

	// 2. Direct/legacy authorization fallback (preserves unbound legacy users without disruption).
	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		if u.EffectiveAuthMode() != protocol.UserAuthModeDirect {
			continue
		}
		if userMatchesInbound(u, ib) {
			result[u.ID] = struct{}{}
		}
	}

	return result
}

func (s *MasterServer) userAuthorizedForInboundLocked(u *protocol.UserSpec, ib *protocol.InboundSpec, nowMs int64) bool {
	if u == nil || ib == nil || isInternalRelayInbound(ib) || xraycfg.IsClientlessProtocol(ib.Protocol) {
		return false
	}
	if u.EffectiveAuthMode() == protocol.UserAuthModeDirect && userMatchesInbound(u, ib) {
		return true
	}
	wk := s.state.Workers[ib.WorkerID]
	if wk == nil || len(s.profileBindings) == 0 {
		return false
	}
	for _, rootB := range s.profileBindings {
		if !rootB.Enabled || (rootB.ExpiresAtMs > 0 && rootB.ExpiresAtMs <= nowMs) {
			continue
		}
		if !containsStringExact(rootB.MemberIDs, u.ID) {
			continue
		}
		if s.profileBindingMatchesInboundLocked(rootB, wk, ib, nowMs) {
			return true
		}
	}
	return false
}

// SyncProfileBindings replaces the MasterServer's in-memory ProfileAuthBinding projection,
// computes before/after per-worker active authorization signatures, and bumps + pushes config
// ONLY for workers whose effective authorized user set actually changed.
//
// Locking invariant: MUST be called outside any DataRepo SQLite transaction.
func (s *MasterServer) SyncProfileBindings(ctx context.Context, bindings []protocol.ProfileAuthBinding) ([]string, error) {
	nowMs := time.Now().UnixMilli()

	s.mu.Lock()
	beforeSigs := make(map[string]string, len(s.state.Workers))
	for wkID := range s.state.Workers {
		beforeSigs[wkID] = s.workerActiveSignatureLocked(wkID, nowMs)
	}

	nextMap := make(map[string]protocol.ProfileAuthBinding, len(bindings))
	for _, b := range bindings {
		pid := strings.TrimSpace(b.ProfileID)
		if pid == "" {
			continue
		}
		cp := b
		cp.ProfileID = pid
		if cp.SelfHostedSource.Enabled {
			if norm, err := cp.SelfHostedSource.Normalized(); err == nil {
				cp.SelfHostedSource = norm
			}
		}
		cp.MemberIDs = protocol.NormalizeTags(cp.MemberIDs)
		cp.SubProfileIDs = protocol.NormalizeTags(cp.SubProfileIDs)
		nextMap[pid] = cp
	}
	s.profileBindings = nextMap

	bumpedWorkers := make(map[string]struct{})
	changedList := make([]string, 0)
	for wkID := range s.state.Workers {
		afterSig := s.workerActiveSignatureLocked(wkID, nowMs)
		if beforeSigs[wkID] != afterSig {
			bumpedWorkers[wkID] = struct{}{}
			changedList = append(changedList, wkID)
		}
		s.activeSnapshot[wkID] = afterSig
	}
	slices.Sort(changedList)

	if len(bumpedWorkers) > 0 {
		s.bumpWorkersLocked(bumpedWorkers, nowMs)
		if err := s.saveStateWithContextLocked(ctx); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		logging.Module("worker").Info(
			"profile auth bindings synced",
			"op", "auth_matrix.sync",
			"bindings", len(nextMap),
			"bumped_workers", len(changedList),
		)
	}
	s.mu.Unlock()
	return changedList, nil
}

// inboundReferencingProfilesLocked returns sorted {id, name} refs of active Profiles referencing ib (directly or via subProfiles).
func (s *MasterServer) inboundReferencingProfilesLocked(wk *protocol.WorkerInfo, ib *protocol.InboundSpec, nowMs int64) []protocol.InboundProfileRef {
	if wk == nil || ib == nil || len(s.profileBindings) == 0 {
		return nil
	}
	out := make([]protocol.InboundProfileRef, 0)
	for _, rootB := range s.profileBindings {
		if s.profileBindingMatchesInboundLocked(rootB, wk, ib, nowMs) {
			name := strings.TrimSpace(rootB.ProfileName)
			if name == "" {
				name = rootB.ProfileID
			}
			out = append(out, protocol.InboundProfileRef{
				ID:   rootB.ProfileID,
				Name: name,
			})
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b protocol.InboundProfileRef) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// InboundReferencingProfiles returns the list of active Profile IDs whose selfHostedSource (directly or via subProfiles)
// matches the given inboundID under InboundMatchAuth. Useful for UI reverse-reference inspection.
func (s *MasterServer) InboundReferencingProfiles(inboundID string) []string {
	inboundID = strings.TrimSpace(inboundID)
	if inboundID == "" {
		return nil
	}
	nowMs := time.Now().UnixMilli()
	s.mu.RLock()
	ib := s.state.Inbounds[inboundID]
	if ib == nil {
		s.mu.RUnlock()
		return nil
	}
	wk := s.state.Workers[ib.WorkerID]
	refs := s.inboundReferencingProfilesLocked(wk, ib, nowMs)
	s.mu.RUnlock()
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ref.ID)
	}
	slices.Sort(out)
	return out
}

// buildMemberKeyIndexLocked maps immutable TelemetryKey (primary) and non-conflicting legacy Email -> *UserSpec.
func (s *MasterServer) buildMemberKeyIndexLocked() map[string]*protocol.UserSpec {
	idx := make(map[string]*protocol.UserSpec, len(s.state.Users)*2)
	// Pass 1: primary immutable TelemetryKey
	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		if k := u.EffectiveTelemetryKey(); k != "" {
			idx[k] = u
		}
	}
	// Pass 2: fallback legacy Email (only when it does not collide with another user's TelemetryKey)
	for _, u := range s.state.Users {
		if u == nil {
			continue
		}
		if e := strings.TrimSpace(u.Email); e != "" {
			if _, exists := idx[e]; !exists {
				idx[e] = u
			}
		}
	}
	return idx
}

func lookupOnlineCountByUser(m map[string]int, u *protocol.UserSpec) int {
	if len(m) == 0 || u == nil {
		return 0
	}
	key := u.EffectiveTelemetryKey()
	if cnt, ok := m[key]; ok {
		return cnt
	}
	if email := strings.TrimSpace(u.Email); email != "" && email != key {
		if cnt, ok := m[email]; ok {
			return cnt
		}
	}
	return 0
}

func lookupOnlineIPsByUser(m map[string][]string, u *protocol.UserSpec) []string {
	if len(m) == 0 || u == nil {
		return nil
	}
	key := u.EffectiveTelemetryKey()
	ipsKey := m[key]
	email := strings.TrimSpace(u.Email)
	if email == "" || email == key {
		return ipsKey
	}
	ipsEmail := m[email]
	if len(ipsKey) == 0 {
		return ipsEmail
	}
	if len(ipsEmail) == 0 {
		return ipsKey
	}
	merged := make([]string, 0, len(ipsKey)+len(ipsEmail))
	merged = append(merged, ipsKey...)
	merged = append(merged, ipsEmail...)
	return merged
}

func (s *MasterServer) clearOnlineUserKeysLocked(workerID string, u *protocol.UserSpec) {
	if u == nil {
		return
	}
	key := u.EffectiveTelemetryKey()
	email := strings.TrimSpace(u.Email)
	if s.workerOnlineUsers[workerID] != nil {
		delete(s.workerOnlineUsers[workerID], key)
		if email != "" {
			delete(s.workerOnlineUsers[workerID], email)
		}
	}
	if s.workerOnlineUserIPs[workerID] != nil {
		delete(s.workerOnlineUserIPs[workerID], key)
		if email != "" {
			delete(s.workerOnlineUserIPs[workerID], email)
		}
	}
}

// ListHydratedMemberSnapshots returns sorted hydrated UserSpecs (with live online/IP state) for API responses.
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
	kicked := 0
	for wkID := range targets {
		s.clearOnlineUserKeysLocked(wkID, u)
		wk := s.state.Workers[wkID]
		if !s.isWorkerOnlineLocked(wkID, wk, now) {
			continue
		}
		s.enqueuePendingCommandLocked(wkID, protocol.WorkerCommand{
			ID:        "kick-member-" + strings.ReplaceAll(now.UTC().Format("20060102150405.000000"), ".", "") + "-" + wkID,
			Action:    "kick_user",
			Email:     targetKey,
			Payload:   targetKey,
			CreatedAt: now.UTC(),
		})
		s.signalWorkerSessionLocked(wkID)
		kicked++
	}
	s.mu.Unlock()
	return kicked
}

// CreateMemberUser creates a new proxy member (AuthMode="profile", immutable TelemetryKey=ID) and persists it.
func (s *MasterServer) CreateMemberUser(ctx context.Context, req protocol.UpsertUserRequest) (protocol.UserSpec, error) {
	req.AuthMode = protocol.UserAuthModeProfile

	s.mu.Lock()
	if s.state.Users == nil {
		s.state.Users = make(map[string]*protocol.UserSpec)
	}
	u, err := normalizeUserSpec(req, nil, s.state.Inbounds, s.state.Users)
	if err != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, err
	}
	now := time.Now()
	s.state.Users[u.ID] = u
	hydrated := s.hydrateUserLocked(u, now)
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, saveErr
	}
	s.mu.Unlock()
	return hydrated, nil
}

// UpdateMemberUser updates mutable fields of an existing member while preserving immutable TelemetryKey and owner safety.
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

	// Preserve existing fields when omitted in partial patch calls.
	if strings.TrimSpace(req.Email) == "" {
		req.Email = existing.Email
	}
	if strings.TrimSpace(req.InboundScope) == "" {
		req.InboundScope = existing.InboundScope
		req.AllowedWorkerIDs = existing.AllowedWorkerIDs
		req.AllowedProtocols = existing.AllowedProtocols
		req.InboundIDs = existing.InboundIDs
	}
	updated, err := normalizeUserSpec(req, existing, s.state.Inbounds, s.state.Users)
	if err != nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, true, err
	}
	wasEnabled := existing.Enable
	s.state.Users[memberID] = updated
	newWorkers := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(updated))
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
		targetKey := updated.EffectiveTelemetryKey()
		for wid := range affected {
			s.clearOnlineUserKeysLocked(wid, updated)
			if wk := s.state.Workers[wid]; s.isWorkerOnlineLocked(wid, wk, now) {
				s.enqueuePendingCommandLocked(wid, protocol.WorkerCommand{
					ID:        "kick-disable-" + strings.ReplaceAll(now.UTC().Format("20060102150405.000000"), ".", "") + "-" + wid,
					Action:    "kick_user",
					Email:     targetKey,
					Payload:   targetKey,
					CreatedAt: now.UTC(),
				})
				s.signalWorkerSessionLocked(wid)
			}
		}
	}
	hydrated := s.hydrateUserLocked(updated, now)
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

// SetMemberEnabled atomically updates only a member's enabled flag while preserving all quota, expiry, note, and scope fields.
func (s *MasterServer) SetMemberEnabled(ctx context.Context, memberID string, enabled bool) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	existing, ok := s.state.Users[memberID]
	if !ok || existing == nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(existing))

	wasEnabled := existing.Enable
	updated := *existing
	updated.Enable = enabled
	updated.UpdatedAt = now.UTC().Format(time.RFC3339)
	s.state.Users[memberID] = &updated

	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}
	if wasEnabled && !updated.Enable {
		targetKey := updated.EffectiveTelemetryKey()
		for wid := range affected {
			s.clearOnlineUserKeysLocked(wid, &updated)
			if wk := s.state.Workers[wid]; s.isWorkerOnlineLocked(wid, wk, now) {
				s.enqueuePendingCommandLocked(wid, protocol.WorkerCommand{
					ID:        "kick-disable-" + strings.ReplaceAll(now.UTC().Format("20060102150405.000000"), ".", "") + "-" + wid,
					Action:    "kick_user",
					Email:     targetKey,
					Payload:   targetKey,
					CreatedAt: now.UTC(),
				})
				s.signalWorkerSessionLocked(wid)
			}
		}
	}
	hydrated := s.hydrateUserLocked(&updated, now)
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

// DeleteMemberUser deletes a user, bumps all affected workers, kicks active sessions, and persists state.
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
	targetKey := u.EffectiveTelemetryKey()
	delete(s.state.Users, memberID)
	delete(s.ipLimitStrikes, memberID)
	for wid := range affected {
		s.clearOnlineUserKeysLocked(wid, u)
		if wk := s.state.Workers[wid]; s.isWorkerOnlineLocked(wid, wk, now) {
			s.enqueuePendingCommandLocked(wid, protocol.WorkerCommand{
				ID:        "kick-del-" + strings.ReplaceAll(now.UTC().Format("20060102150405.000000"), ".", "") + "-" + wid,
				Action:    "kick_user",
				Email:     targetKey,
				Payload:   targetKey,
				CreatedAt: now.UTC(),
			})
			s.signalWorkerSessionLocked(wid)
		}
	}
	if len(affected) > 0 {
		s.bumpWorkersLocked(affected, nowMs)
	}
	s.markDirtyTablesLocked(tableUsers)
	if saveErr := s.saveStateWithContextLocked(ctx); saveErr != nil {
		s.mu.Unlock()
		return true, saveErr
	}
	s.mu.Unlock()
	return true, nil
}

// ResetMemberTraffic resets a member's Up/Down counters, clears QuotaDisabled, and re-enables if eligible.
func (s *MasterServer) ResetMemberTraffic(ctx context.Context, memberID string, reEnable bool) (protocol.UserSpec, bool, error) {
	s.mu.Lock()
	u, exists := s.state.Users[memberID]
	if !exists || u == nil {
		s.mu.Unlock()
		return protocol.UserSpec{}, false, nil
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	u.Up = 0
	u.Down = 0
	wasDisabled := !u.Enable
	u.QuotaDisabled = false
	if u.ResetDay > 0 {
		u.LastResetAt = nowMs
	}
	if reEnable && wasDisabled && (u.ExpiryTime == 0 || u.ExpiryTime > nowMs) {
		u.Enable = true
		affected := s.affectedWorkersForInboundsLocked(s.userAuthorizedInboundIDsLocked(u))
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
	s.mu.Unlock()
	return hydrated, true, nil
}
