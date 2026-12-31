package backup

import (
	"encoding/json"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

func toAnyMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func toTrimmedString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func toBoolDefault(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func scopeToMap(scope protocol.InboundScope) map[string]any {
	raw, err := json.Marshal(scope)
	if err != nil {
		return map[string]any{"enabled": scope.Enabled, "mode": scope.Mode}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{"enabled": scope.Enabled, "mode": scope.Mode}
	}
	return out
}

// upgradeV3PayloadMap transforms a v3 (single-outlet) MiHub backup JSON map into a clean v4 (Mode 2 decoupled) map.
// The caller's original map is never mutated.
func upgradeV3PayloadMap(rawMap map[string]any) (map[string]any, error) {
	cloned := cloneMapJSON(rawMap)
	if cloned == nil {
		cloned = map[string]any{}
	}
	dataMap := toAnyMap(cloned["data"])
	if dataMap == nil {
		dataMap = map[string]any{}
		cloned["data"] = dataMap
	}

	// 1. Locate optional agentMasterState.state.users map.
	var agentUsersMap map[string]any
	if ams := toAnyMap(dataMap["agentMasterState"]); ams != nil {
		if st := toAnyMap(ams["state"]); st != nil {
			if uMap := toAnyMap(st["users"]); uMap != nil {
				agentUsersMap = uMap
			}
		}
	}

	// 2. Extract v3 profiles and record each profile's selfHostedSource before stripping it.
	rawProfiles, _ := dataMap["profiles"].([]any)
	profilesList := make([]any, 0, len(rawProfiles))
	profileByID := make(map[string]map[string]any, len(rawProfiles))
	v3ProfileSources := make(map[string]map[string]any)
	for _, item := range rawProfiles {
		pm := toAnyMap(item)
		if pm == nil {
			continue
		}
		pid := toTrimmedString(pm["id"])
		if sh := toAnyMap(pm["selfHostedSource"]); sh != nil && pid != "" {
			v3ProfileSources[pid] = cloneMapJSON(sh)
		}
		delete(pm, "selfHostedSource")
		if _, hasSHUsers := pm["selfHostedUsers"]; !hasSHUsers {
			pm["selfHostedUsers"] = []string{}
		}
		profilesList = append(profilesList, pm)
		if pid != "" {
			profileByID[pid] = pm
		}
	}

	// 3. Convert v3 userSubscriptions -> v4 subUsers (independent of agent_users), and rename IP/shortlink collections.
	rawUserSubs, _ := dataMap["userSubscriptions"].([]any)
	subUsersList := make([]any, 0, len(rawUserSubs))
	subUserMapByID := make(map[string]map[string]any, len(rawUserSubs))
	planConcreteUsers := make(map[string][]string)
	planConcreteSeen := make(map[string]map[string]struct{})

	for _, item := range rawUserSubs {
		us := toAnyMap(item)
		if us == nil {
			continue
		}
		uid := toTrimmedString(us["userId"])
		if uid == "" {
			continue
		}
		au := toAnyMap(agentUsersMap[uid])

		kind := repo.SubUserKindStandard
		enabled := true
		var agentEmail, agentNote string
		if au != nil {
			kind = repo.NormalizeSubUserKind(toTrimmedString(au["kind"]))
			enabled = toBoolDefault(au["enable"], true)
			agentEmail = toTrimmedString(au["email"])
			agentNote = toTrimmedString(au["note"])
		}

		name := toTrimmedString(us["displayName"])
		if name == "" {
			name = agentEmail
		}
		if name == "" {
			name = uid
		}
		desc := toTrimmedString(us["description"])
		if desc == "" {
			desc = agentNote
		}

		su := cloneMapJSON(us)
		delete(su, "userId")
		delete(su, "displayName")
		su["id"] = uid
		su["name"] = name
		su["description"] = desc
		su["kind"] = kind
		su["enabled"] = enabled

		subUsersList = append(subUsersList, su)
		subUserMapByID[uid] = su

		planID := toTrimmedString(su["planId"])
		if kind != repo.SubUserKindPublic && planID != "" && au != nil {
			if planConcreteSeen[planID] == nil {
				planConcreteSeen[planID] = make(map[string]struct{})
			}
			if _, dup := planConcreteSeen[planID][uid]; !dup {
				planConcreteSeen[planID][uid] = struct{}{}
				planConcreteUsers[planID] = append(planConcreteUsers[planID], uid)
			}
		}
	}

	dataMap["subUsers"] = subUsersList
	delete(dataMap, "userSubscriptions")
	if rawIPs, ok := dataMap["userSubIps"]; ok {
		dataMap["subUserIps"] = rawIPs
		delete(dataMap, "userSubIps")
	}
	if rawLinks, ok := dataMap["userShortLinks"]; ok {
		dataMap["subUserShortLinks"] = rawLinks
		delete(dataMap, "userShortLinks")
	}

	// 4. Clean agent_users: drop public pseudo-users, strip `kind`, and migrate v3 selfHostedSource -> agent_user.scope + profile.selfHostedUsers.
	if agentUsersMap != nil {
		for uid, rawAU := range agentUsersMap {
			au := toAnyMap(rawAU)
			if au == nil {
				delete(agentUsersMap, uid)
				continue
			}
			if strings.EqualFold(toTrimmedString(au["kind"]), repo.SubUserKindPublic) {
				delete(agentUsersMap, uid)
				continue
			}
			delete(au, "kind")
		}

		scopeAssigned := make(map[string]bool)
		// Iterate original profiles deterministically in slice order.
		origCount := len(profilesList)
		for i := 0; i < origCount; i++ {
			pm := toAnyMap(profilesList[i])
			if pm == nil {
				continue
			}
			pid := toTrimmedString(pm["id"])
			shRaw := v3ProfileSources[pid]
			if shRaw == nil || !toBoolDefault(shRaw["enabled"], false) {
				continue
			}
			parsedScope, _, scopeErr := protocol.ParseInboundScope(shRaw)
			if scopeErr != nil {
				parsedScope = protocol.DefaultInboundScope()
				parsedScope.Enabled = true
				parsedScope.Mode = protocol.ScopeModeAll
			}
			scopeMap := scopeToMap(parsedScope)

			var activeUsers []string
			for _, uid := range planConcreteUsers[pid] {
				if toAnyMap(agentUsersMap[uid]) != nil {
					activeUsers = append(activeUsers, uid)
				}
			}
			if len(activeUsers) == 0 {
				continue
			}

			// First user owns the original profile's selfHostedUsers binding.
			u0 := activeUsers[0]
			if au0 := toAnyMap(agentUsersMap[u0]); au0 != nil {
				au0["scope"] = cloneMapJSON(scopeMap)
				scopeAssigned[u0] = true
			}
			pm["selfHostedUsers"] = []string{u0}

			// Additional users sharing the same v3 self-hosted plan get isolated per-user cloned plans
			// so User A never receives User B's proxy credentials.
			origName := toTrimmedString(pm["name"])
			if origName == "" {
				origName = pid
			}
			for _, uK := range activeUsers[1:] {
				if auK := toAnyMap(agentUsersMap[uK]); auK != nil {
					auK["scope"] = cloneMapJSON(scopeMap)
					scopeAssigned[uK] = true
				}
				clonedPlan := cloneMapJSON(pm)
				clonedPlanID := pid + "__u_" + uK
				userLabel := uK
				if suK := subUserMapByID[uK]; suK != nil {
					if n := toTrimmedString(suK["name"]); n != "" {
						userLabel = n
					}
					suK["planId"] = clonedPlanID
				}
				clonedPlan["id"] = clonedPlanID
				clonedPlan["name"] = origName + " (" + userLabel + ")"
				clonedPlan["selfHostedUsers"] = []string{uK}
				profilesList = append(profilesList, clonedPlan)
			}
		}

		// Any remaining agent users not matched to an enabled v3 selfHostedSource stay disabled-scope (zero implicit push).
		defScopeMap := scopeToMap(protocol.DefaultInboundScope())
		for uid, rawAU := range agentUsersMap {
			au := toAnyMap(rawAU)
			if au == nil {
				continue
			}
			if !scopeAssigned[uid] {
				if existingScope := toAnyMap(au["scope"]); existingScope == nil {
					au["scope"] = cloneMapJSON(defScopeMap)
				}
			}
		}
	}

	dataMap["profiles"] = profilesList
	cloned["version"] = CurrentVersion
	return cloned, nil
}
