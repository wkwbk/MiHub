package backup

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

var obsoleteMigrationSettingKeys = []string{
	"migration_dual_mode_v2",
	"migration_legacy_owner_v3",
}

type legacyUserScope struct {
	InboundScope     string
	AllowedWorkerIDs []string
	AllowedProtocols []string
	InboundIDs       []string
}

func isLegacyAgentNodeRecord(it map[string]any) bool {
	if it == nil {
		return false
	}
	if id, _ := it["id"].(string); strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "agent:") {
		return true
	}
	if src, _ := it["source"].(string); strings.EqualFold(strings.TrimSpace(src), "agent") {
		return true
	}
	return false
}

func filterPureResources(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		if isLegacyAgentNodeRecord(it) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func parseLegacyAgentNodeRef(nodeID string) (inboundID string, userID string, isStandalone bool, ok bool) {
	id := strings.TrimSpace(nodeID)
	if !strings.HasPrefix(strings.ToLower(id), "agent:") {
		return "", "", false, false
	}
	parts := strings.Split(id[len("agent:"):], ":")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return "", "", false, false
	}
	inboundID = strings.TrimSpace(parts[0])
	if len(parts) == 1 {
		return inboundID, "", true, true
	}
	userID = strings.TrimSpace(parts[1])
	return inboundID, userID, userID == "", true
}

func toStringSliceAny(raw any) []string {
	switch v := raw.(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if t := strings.TrimSpace(item); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if t := strings.TrimSpace(fmt.Sprint(item)); t != "" && t != "<nil>" {
				out = append(out, t)
			}
		}
		return out
	default:
		return nil
	}
}

func buildSelfHostedSourceFromLegacyScope(sc legacyUserScope) protocol.ProfileSelfHostedSource {
	includeClientless := true
	src := protocol.ProfileSelfHostedSource{
		Enabled:            true,
		TagMatchMode:       protocol.TagMatchModeAny,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
		IncludeClientless:  &includeClientless,
	}
	switch strings.ToLower(strings.TrimSpace(sc.InboundScope)) {
	case "all":
		src.Mode = protocol.SelfHostedModeAll
	case "workers":
		src.Mode = protocol.SelfHostedModeSelector
		src.WorkerIDs = append([]string(nil), sc.AllowedWorkerIDs...)
	case "protocols":
		src.Mode = protocol.SelfHostedModeSelector
		src.Protocols = append([]string(nil), sc.AllowedProtocols...)
	default:
		src.Mode = protocol.SelfHostedModeManual
		src.InboundIDs = append([]string(nil), sc.InboundIDs...)
	}
	norm, err := src.Normalized()
	if err != nil {
		return src
	}
	return norm
}

func mergeInboundIDsIntoSource(existing protocol.ProfileSelfHostedSource, inboundIDs []string, includeClientless bool) protocol.ProfileSelfHostedSource {
	out := existing
	out.Enabled = true
	if out.Mode == "" {
		out.Mode = protocol.SelfHostedModeManual
	}
	if out.Mode == protocol.SelfHostedModeManual {
		out.InboundIDs = append(out.InboundIDs, inboundIDs...)
	}
	if includeClientless {
		t := true
		out.IncludeClientless = &t
	}
	norm, err := out.Normalized()
	if err != nil {
		return out
	}
	return norm
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// normalizeLegacyPayloadToV3 is the sole entry point for upgrading legacy v1/v2 MiHub backups
// (including agent:* nodes, agentUserId/legacyBoundMemberId bindings, usr_owner, and direct/inboundScope users)
// into the pure native v3 backup model prior to database restore.
func normalizeLegacyPayloadToV3(raw map[string]any) (*BackupPayload, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	var parsed BackupPayload
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, fmt.Errorf("无效的备份文件格式")
	}
	if parsed.Version != 1 && parsed.Version != 2 {
		return nil, fmt.Errorf("不支持的备份版本: %d", parsed.Version)
	}

	if parsed.Data.Subscriptions == nil {
		parsed.Data.Subscriptions = []map[string]any{}
	} else {
		parsed.Data.Subscriptions = filterPureResources(parsed.Data.Subscriptions)
	}
	if parsed.Data.Profiles == nil {
		parsed.Data.Profiles = []map[string]any{}
	}
	if parsed.Data.RuleTemplates == nil {
		parsed.Data.RuleTemplates = []map[string]any{}
	}
	for _, obKey := range obsoleteMigrationSettingKeys {
		delete(parsed.Data.ExtraSettings, obKey)
		delete(parsed.Data.Settings, obKey)
	}

	// Collect legacy scopes and normalize legacy state maps.
	legacyScopes := make(map[string]legacyUserScope)
	var usersMap map[string]any
	if parsed.Data.AgentMasterState != nil {
		if stateMap, ok := parsed.Data.AgentMasterState["state"].(map[string]any); ok && stateMap != nil {
			if um, ok := stateMap["users"].(map[string]any); ok && um != nil {
				usersMap = um
			}
			if wm, ok := stateMap["workers"].(map[string]any); ok && wm != nil {
				for _, rawW := range wm {
					wMap, ok := rawW.(map[string]any)
					if !ok || wMap == nil {
						continue
					}
					if _, hasCores := wMap["cores"]; !hasCores {
						boolField := func(k string) bool {
							b, _ := wMap[k].(bool)
							return b
						}
						wMap["cores"] = map[string]any{
							"xray": map[string]any{
								"installed": boolField("xrayInstalled"),
								"running":   boolField("xrayRunning"),
								"version":   strField(wMap, "xrayVersion"),
							},
							"sing-box": map[string]any{
								"installed": boolField("singboxInstalled"),
								"running":   boolField("singboxRunning"),
								"version":   strField(wMap, "singboxVersion"),
							},
						}
					}
					for _, legacyKey := range []string{"xrayInstalled", "xrayRunning", "xrayVersion", "singboxInstalled", "singboxRunning", "singboxVersion"} {
						delete(wMap, legacyKey)
					}
					if strField(wMap, "connectionMode") == "" {
						wMap["connectionMode"] = "pull"
					}
				}
			}
			if cm, ok := stateMap["managedCerts"].(map[string]any); ok && cm != nil {
				for _, rawCert := range cm {
					cMap, ok := rawCert.(map[string]any)
					if !ok || cMap == nil {
						continue
					}
					if _, hasAutoRenew := cMap["autoRenew"]; !hasAutoRenew || cMap["autoRenew"] == nil {
						cMap["autoRenew"] = strField(cMap, "method") != "custom"
					}
				}
			}
		}
	}

	referencedUIDs := make(map[string]struct{})
	for _, pm := range parsed.Data.ProfileMembers {
		if mid := strings.TrimSpace(pm.MemberID); mid != "" {
			referencedUIDs[mid] = struct{}{}
		}
	}
	for _, sh := range parsed.Data.ProfileShares {
		if mid := strings.TrimSpace(sh.MemberID); mid != "" {
			referencedUIDs[mid] = struct{}{}
		}
	}
	for _, p := range parsed.Data.Profiles {
		if p == nil {
			continue
		}
		if uid := strField(p, "agentUserId"); uid != "" {
			referencedUIDs[uid] = struct{}{}
		}
		if uid := strField(p, "legacyBoundMemberId"); uid != "" {
			referencedUIDs[uid] = struct{}{}
		}
		if rawManual, ok := p["manualNodes"].([]any); ok {
			for _, item := range rawManual {
				if _, uid, standalone, isAgent := parseLegacyAgentNodeRef(fmt.Sprint(item)); isAgent && !standalone && uid != "" {
					referencedUIDs[uid] = struct{}{}
				}
			}
		}
	}

	// Normalize legacy AgentMasterState users (clean unused usr_owner, backfill telemetryKey, strip direct/scope fields).
	validUserIDs := make(map[string]string) // userID -> displayEmail
	for mapKey, rawUser := range usersMap {
		um, ok := rawUser.(map[string]any)
		if !ok || um == nil {
			continue
		}
		uid := strField(um, "id")
		if uid == "" {
			uid = strings.TrimSpace(mapKey)
			um["id"] = uid
		}
		upVal, _ := repo.ToInt64(um["up"])
		downVal, _ := repo.ToInt64(um["down"])
		_, isReferenced := referencedUIDs[uid]
		if (strings.EqualFold(uid, "usr_owner") || strings.EqualFold(mapKey, "usr_owner")) && !isReferenced && upVal == 0 && downVal == 0 {
			delete(usersMap, mapKey)
			continue
		}

		legacyScopes[uid] = legacyUserScope{
			InboundScope:     strField(um, "inboundScope"),
			AllowedWorkerIDs: toStringSliceAny(um["allowedWorkerIds"]),
			AllowedProtocols: toStringSliceAny(um["allowedProtocols"]),
			InboundIDs:       toStringSliceAny(um["inboundIds"]),
		}
		if strField(um, "telemetryKey") == "" {
			um["telemetryKey"] = uid
		}
		for _, legacyField := range []string{"authMode", "inboundScope", "allowedWorkerIds", "allowedProtocols", "inboundIds", "subSync", "isOwner"} {
			delete(um, legacyField)
		}
		validUserIDs[uid] = strField(um, "email")
	}

	// Index existing profile_members and member shares to ensure idempotency.
	existingMemberSet := make(map[string]bool)
	for _, pm := range parsed.Data.ProfileMembers {
		existingMemberSet[strings.TrimSpace(pm.ProfileID)+"|"+strings.TrimSpace(pm.MemberID)] = true
	}
	existingMemberShare := make(map[string]string) // "profileId|memberId" -> shareId
	for _, sh := range parsed.Data.ProfileShares {
		if sh.ShareKind == repo.ShareKindMember && strings.TrimSpace(sh.MemberID) != "" {
			existingMemberShare[strings.TrimSpace(sh.ProfileID)+"|"+strings.TrimSpace(sh.MemberID)] = sh.ID
		}
	}

	nowMs := time.Now().UnixMilli()
	ensureMemberBinding := func(pid, uid string) {
		if pid == "" || uid == "" {
			return
		}
		if _, exists := validUserIDs[uid]; !exists && len(validUserIDs) > 0 {
			return
		}
		key := pid + "|" + uid
		shareID := existingMemberShare[key]
		if shareID == "" {
			shareID = repo.GenerateProfileShareID()
			existingMemberShare[key] = shareID
			remark := validUserIDs[uid]
			if remark == "" {
				remark = uid
			}
			parsed.Data.ProfileShares = append(parsed.Data.ProfileShares, repo.ProfileShare{
				ID:             shareID,
				ProfileID:      pid,
				Token:          repo.GenerateProfileShareToken(),
				ShareKind:      repo.ShareKindMember,
				MemberID:       uid,
				Remark:         remark,
				Enabled:        true,
				GraceSeconds:   60,
				ExpireMode:     "never",
				ClientPolicy:   "inherit",
				IPWindowHours:  24,
				FailAction:     "notice_node",
				AllowedClients: []string{},
				CreatedAt:      nowMs,
				UpdatedAt:      nowMs,
			})
		}
		if !existingMemberSet[key] {
			existingMemberSet[key] = true
			parsed.Data.ProfileMembers = append(parsed.Data.ProfileMembers, repo.ProfileMemberRecord{
				ProfileID:      pid,
				MemberID:       uid,
				PrimaryShareID: shareID,
				CreatedAt:      nowMs,
				UpdatedAt:      nowMs,
			})
		}
	}

	// Migrate profiles cleanly (convert agentUserId/legacyBoundMemberId/manualNodes agent:* -> selfHostedSource + profile_members).
	for i, p := range parsed.Data.Profiles {
		if p == nil {
			continue
		}
		pid := strField(p, "id")
		if pid == "" {
			continue
		}

		var shSource protocol.ProfileSelfHostedSource
		hasExistingSH := false
		if rawSH, ok := p["selfHostedSource"]; ok && rawSH != nil {
			if parsedSH, present, parseErr := protocol.ParseProfileSelfHostedSource(rawSH); parseErr == nil && present {
				shSource = parsedSH
				hasExistingSH = true
			}
		}

		boundUID := strField(p, "agentUserId")
		if boundUID == "" {
			boundUID = strField(p, "legacyBoundMemberId")
		}
		delete(p, "agentUserId")
		delete(p, "agentAutoSync")
		delete(p, "legacyBoundMemberId")

		if boundUID != "" {
			if !hasExistingSH || !shSource.Enabled {
				shSource = buildSelfHostedSourceFromLegacyScope(legacyScopes[boundUID])
				hasExistingSH = true
			}
			p["selfHostedSource"] = shSource.ToMap()
			ensureMemberBinding(pid, boundUID)
		}

		if rawManualRefs, ok := p["manualNodes"].([]any); ok && len(rawManualRefs) > 0 {
			remainingManual := make([]any, 0, len(rawManualRefs))
			extractedInbounds := make([]string, 0)
			refUsers := make(map[string]struct{})
			hasStandalone := false
			hadAgentRefs := false

			for _, item := range rawManualRefs {
				nid := strings.TrimSpace(fmt.Sprint(item))
				ibID, uid, standalone, isAgentRef := parseLegacyAgentNodeRef(nid)
				if !isAgentRef {
					remainingManual = append(remainingManual, item)
					continue
				}
				hadAgentRefs = true
				if ibID != "" {
					extractedInbounds = append(extractedInbounds, ibID)
				}
				if standalone {
					hasStandalone = true
				} else if uid != "" {
					refUsers[uid] = struct{}{}
				}
			}

			if hadAgentRefs {
				p["manualNodes"] = remainingManual
				if len(extractedInbounds) > 0 {
					if !hasExistingSH {
						includeCL := true
						shSource = protocol.ProfileSelfHostedSource{
							Enabled:            true,
							Mode:               protocol.SelfHostedModeManual,
							TagMatchMode:       protocol.TagMatchModeAny,
							SkipOfflineWorkers: true,
							HostOverrideMode:   protocol.HostOverrideModeBoth,
							IncludeClientless:  &includeCL,
						}
						hasExistingSH = true
					}
					shSource = mergeInboundIDsIntoSource(shSource, extractedInbounds, hasStandalone)
					p["selfHostedSource"] = shSource.ToMap()
				}
				if boundUID == "" && len(refUsers) > 0 {
					sortedUIDs := make([]string, 0, len(refUsers))
					for uid := range refUsers {
						sortedUIDs = append(sortedUIDs, uid)
					}
					slices.Sort(sortedUIDs)
					for _, uid := range sortedUIDs {
						ensureMemberBinding(pid, uid)
					}
				}
			}
		}

		parsed.Data.Profiles[i] = p
	}

	parsed.Version = CurrentVersion
	if parsed.Scope != "dataOnly" {
		if parsed.Scope != "dataAndSettings" {
			parsed.Scope = "full"
		}
	}
	return &parsed, nil
}
