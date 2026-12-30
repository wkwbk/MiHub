package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

// BuildProfileAuthBindings constructs MasterServer's authorization matrix from persisted route plans and user_subscriptions.plan_id.
// Must be called outside MasterServer.mu to preserve strict lock ordering.
func BuildProfileAuthBindings(ctx context.Context, dataRepo *repo.DataRepo) ([]protocol.ProfileAuthBinding, error) {
	if dataRepo == nil {
		return nil, nil
	}
	profiles, err := dataRepo.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	userSubs, err := dataRepo.ListAllUserSubscriptions(ctx, 0)
	if err != nil {
		return nil, err
	}
	membersByProfile := make(map[string][]string)
	for _, sub := range userSubs {
		if sub.PlanID == "" || sub.UserID == "" {
			continue
		}
		membersByProfile[sub.PlanID] = append(membersByProfile[sub.PlanID], sub.UserID)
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
			SelfHostedSource: shSrc,
			MemberIDs:        mids,
			SubProfileIDs:    protocol.NormalizeTags(subIDs),
		})
	}
	return out, nil
}

// SyncMasterProfileBindings reloads plan authorization bindings from SQLite and pushes any per-worker diffs to MasterServer.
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

func (rt *Router) invalidateUserSubCaches(ctx context.Context, userIDs ...string) {
	if rt == nil || rt.cache == nil {
		return
	}
	prefixes := []string{
		repo.RuntimePrefixSubResp,
		repo.RuntimePrefixSubGuard,
	}
	for _, uid := range userIDs {
		if clean := strings.TrimSpace(uid); clean != "" {
			prefixes = append(prefixes, shareGracePrefix(clean))
		}
	}
	rt.cache.RuntimeDeleteByPrefix(prefixes...)
	rt.cache.BumpRuntimeEpoch()
}
