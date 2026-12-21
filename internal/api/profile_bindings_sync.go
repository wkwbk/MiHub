package api

import (
	"context"
	"fmt"
	"strings"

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

		mids := protocol.NormalizeTags(membersByProfile[pid])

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
	// Also clear all L1 subscription response & cooldown caches so clients pull fresh credentials immediately.
	rt.cache.RuntimeDeleteByPrefix(repo.RuntimePrefixSubResp, repo.RuntimePrefixSubGuard)
	rt.cache.BumpRuntimeEpoch()
}
