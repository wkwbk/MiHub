package backup

import (
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestLegacyCompatNormalizesV1AndV2BackupsToV3(t *testing.T) {
	rawLegacy := map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{"id": "sub_1", "name": "Airport 1", "url": "https://sub1.example"},
				map[string]any{"id": "agent:inb_1:usr_bound", "name": "Legacy Agent Sub", "source": "agent"},
			},
			"profiles": []any{
				map[string]any{
					"id":                  "prof_bound",
					"name":                "Bound VIP",
					"agentUserId":         "usr_bound",
					"legacyBoundMemberId": "usr_bound",
					"agentAutoSync":       true,
					"manualNodes":         []any{"mn_keep_1", "agent:inb_extra:usr_bound"},
				},
				map[string]any{
					"id":          "prof_manual_refs",
					"name":        "Manual Agent Refs",
					"manualNodes": []any{"agent:inb_manual_1:usr_scoped", "agent:inb_standalone", "mn_keep_2"},
				},
			},
			"ruleTemplates": []any{},
			"settings": map[string]any{
				"myToken":                "tok_123",
				"migration_dual_mode_v2": "done",
			},
			"extraSettings": map[string]any{
				"migration_dual_mode_v2":    `"v2"`,
				"migration_legacy_owner_v3": `"v3"`,
				"customKeep":                `"ok"`,
			},
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk_1": map[string]any{
							"id":            "wk_1",
							"name":          "Worker 1",
							"xrayInstalled": true,
							"xrayRunning":   true,
							"xrayVersion":   "1.8.24",
						},
					},
					"users": map[string]any{
						"usr_owner": map[string]any{
							"id":           "usr_owner",
							"email":        "owner@local",
							"isOwner":      true,
							"inboundScope": "all",
							"up":           0,
							"down":         0,
						},
						"usr_bound": map[string]any{
							"id":               "usr_bound",
							"email":            "alice@example.com",
							"authMode":         "direct",
							"inboundScope":     "workers",
							"allowedWorkerIds": []any{"wk_1", "wk_2"},
							"subSync":          true,
						},
						"usr_scoped": map[string]any{
							"id":               "usr_scoped",
							"email":            "bob@example.com",
							"authMode":         "direct",
							"inboundScope":     "protocols",
							"allowedProtocols": []any{"vless", "trojan"},
							"inboundIds":       []any{"inb_manual_1"},
						},
					},
				},
			},
		},
	}

	normalized, err := NormalizePayload(rawLegacy)
	if err != nil {
		t.Fatalf("NormalizePayload: %v", err)
	}
	if normalized.Version != CurrentVersion {
		t.Fatalf("expected version=%d, got %d", CurrentVersion, normalized.Version)
	}
	if normalized.Scope != "dataAndSettings" {
		t.Fatalf("expected scope preserved as dataAndSettings, got %q", normalized.Scope)
	}

	// 1. agent:* subscription stripped.
	if len(normalized.Data.Subscriptions) != 1 || normalized.Data.Subscriptions[0]["id"] != "sub_1" {
		t.Fatalf("expected only pure sub_1 preserved, got %+v", normalized.Data.Subscriptions)
	}

	// 2. Obsolete migration markers stripped while preserving real settings.
	if _, exists := normalized.Data.Settings["migration_dual_mode_v2"]; exists {
		t.Fatalf("expected obsolete migration marker removed from settings")
	}
	if _, exists := normalized.Data.ExtraSettings["migration_dual_mode_v2"]; exists {
		t.Fatalf("expected obsolete migration marker removed from extraSettings")
	}
	if _, exists := normalized.Data.ExtraSettings["migration_legacy_owner_v3"]; exists {
		t.Fatalf("expected obsolete v3 owner marker removed from extraSettings")
	}
	if normalized.Data.ExtraSettings["customKeep"] == nil {
		t.Fatalf("expected customKeep preserved in extraSettings")
	}

	// 3. Unused usr_owner deleted; legacy user fields stripped; telemetryKey backfilled.
	stateMap := normalized.Data.AgentMasterState["state"].(map[string]any)
	usersMap := stateMap["users"].(map[string]any)
	if _, exists := usersMap["usr_owner"]; exists {
		t.Fatalf("expected unused usr_owner removed")
	}
	boundUser := usersMap["usr_bound"].(map[string]any)
	for _, forbidden := range []string{"authMode", "inboundScope", "allowedWorkerIds", "allowedProtocols", "inboundIds", "subSync", "isOwner"} {
		if _, exists := boundUser[forbidden]; exists {
			t.Fatalf("expected legacy field %q stripped from user", forbidden)
		}
	}
	if boundUser["telemetryKey"] != "usr_bound" {
		t.Fatalf("expected telemetryKey backfilled from id, got %#v", boundUser["telemetryKey"])
	}
	workersMap := stateMap["workers"].(map[string]any)
	wk1 := workersMap["wk_1"].(map[string]any)
	coresMap, _ := wk1["cores"].(map[string]any)
	if xrayMap, _ := coresMap["xray"].(map[string]any); xrayMap["installed"] != true || xrayMap["running"] != true || xrayMap["version"] != "1.8.24" {
		t.Fatalf("expected legacy worker flat core fields upgraded into cores map, got %#v", wk1)
	}
	if _, exists := wk1["xrayInstalled"]; exists {
		t.Fatalf("expected legacy flat core fields stripped from worker")
	}

	// 4. Profiles cleaned of agentUserId/legacyBoundMemberId/agentAutoSync & agent:* manualNodes.
	profByID := map[string]map[string]any{}
	for _, p := range normalized.Data.Profiles {
		profByID[p["id"].(string)] = p
	}
	profBound := profByID["prof_bound"]
	for _, k := range []string{"agentUserId", "legacyBoundMemberId", "agentAutoSync"} {
		if _, exists := profBound[k]; exists {
			t.Fatalf("expected %q stripped from prof_bound", k)
		}
	}
	manualBound, _ := profBound["manualNodes"].([]any)
	if len(manualBound) != 1 || manualBound[0] != "mn_keep_1" {
		t.Fatalf("expected only mn_keep_1 in prof_bound.manualNodes, got %#v", profBound["manualNodes"])
	}
	shBound, ok, err := protocol.ParseProfileSelfHostedSource(profBound["selfHostedSource"])
	if err != nil || !ok || !shBound.Enabled || shBound.Mode != protocol.SelfHostedModeSelector || len(shBound.WorkerIDs) != 2 {
		t.Fatalf("unexpected prof_bound selfHostedSource: ok=%v err=%v %+v", ok, err, shBound)
	}

	profManual := profByID["prof_manual_refs"]
	manualRefs, _ := profManual["manualNodes"].([]any)
	if len(manualRefs) != 1 || manualRefs[0] != "mn_keep_2" {
		t.Fatalf("expected only mn_keep_2 in prof_manual_refs.manualNodes, got %#v", profManual["manualNodes"])
	}
	shManual, ok, err := protocol.ParseProfileSelfHostedSource(profManual["selfHostedSource"])
	if err != nil || !ok || !shManual.Enabled || shManual.Mode != protocol.SelfHostedModeManual || len(shManual.InboundIDs) != 2 {
		t.Fatalf("unexpected prof_manual_refs selfHostedSource: ok=%v err=%v %+v", ok, err, shManual)
	}

	// 5. ProfileMembers and Member ProfileShares generated cleanly for usr_bound & usr_scoped.
	memberProfiles := map[string]string{}
	for _, pm := range normalized.Data.ProfileMembers {
		memberProfiles[pm.MemberID] = pm.ProfileID
	}
	if memberProfiles["usr_bound"] != "prof_bound" {
		t.Fatalf("expected usr_bound bound to prof_bound, got %#v", memberProfiles)
	}
	if memberProfiles["usr_scoped"] != "prof_manual_refs" {
		t.Fatalf("expected usr_scoped bound to prof_manual_refs, got %#v", memberProfiles)
	}

	shareKinds := map[string]string{}
	for _, sh := range normalized.Data.ProfileShares {
		shareKinds[sh.MemberID] = sh.ShareKind
	}
	if shareKinds["usr_bound"] != "member" || shareKinds["usr_scoped"] != "member" {
		t.Fatalf("expected member shares created for legacy users, got %#v", shareKinds)
	}
}

func TestLegacyCompatRetainsUsrOwnerWithTrafficAsNormalMember(t *testing.T) {
	raw := map[string]any{
		"version": 1,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"data": map[string]any{
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk_1": map[string]any{
							"id":            "wk_1",
							"name":          "Worker 1",
							"xrayInstalled": true,
							"xrayRunning":   true,
							"xrayVersion":   "1.8.24",
						},
					},
					"users": map[string]any{
						"usr_owner": map[string]any{
							"id":           "usr_owner",
							"email":        "owner@example.com",
							"isOwner":      true,
							"inboundScope": "all",
							"up":           1024,
							"down":         2048,
						},
					},
				},
			},
		},
	}

	normalized, err := NormalizePayload(raw)
	if err != nil {
		t.Fatalf("NormalizePayload: %v", err)
	}
	stateMap := normalized.Data.AgentMasterState["state"].(map[string]any)
	usersMap := stateMap["users"].(map[string]any)
	owner, exists := usersMap["usr_owner"].(map[string]any)
	if !exists {
		t.Fatalf("expected usr_owner with recorded traffic to be retained as normal member")
	}
	if _, hasIsOwner := owner["isOwner"]; hasIsOwner {
		t.Fatalf("expected isOwner stripped when demoting usr_owner to normal member")
	}
}

func TestLegacyCompatVersionAcceptanceAndTypeRejection(t *testing.T) {
	for _, validVer := range []int{1, 2} {
		got, err := NormalizePayload(map[string]any{
			"version": validVer,
			"app":     "MiHub",
			"type":    "mihub-backup",
			"scope":   "dataOnly",
			"data":    map[string]any{},
		})
		if err != nil || got == nil || got.Version != CurrentVersion {
			t.Fatalf("expected NormalizePayload to accept legacy version=%d -> v%d, got got=%+v err=%v", validVer, CurrentVersion, got, err)
		}
	}
	for _, badType := range []string{"legacy-backup", "misub-backup"} {
		if _, err := NormalizePayload(map[string]any{
			"version": 2,
			"app":     "MiHub",
			"type":    badType,
			"scope":   "dataOnly",
			"data":    map[string]any{},
		}); err == nil {
			t.Fatalf("expected NormalizePayload to reject unrecognized backup type %q", badType)
		}
	}

	// Verify missing connectionMode / autoRenew in legacy agent state are normalized on v1/v2 upgrade.
	raw := map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"data": map[string]any{
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk_legacy": map[string]any{"id": "wk_legacy", "name": "Legacy Worker"},
					},
					"managedCerts": map[string]any{
						"dns.example.com":    map[string]any{"domain": "dns.example.com", "method": "dns-01"},
						"custom.example.com": map[string]any{"domain": "custom.example.com", "method": "custom"},
					},
				},
			},
		},
	}
	upgraded, err := NormalizePayload(raw)
	if err != nil {
		t.Fatalf("NormalizePayload: %v", err)
	}
	stateMap := upgraded.Data.AgentMasterState["state"].(map[string]any)
	wkMap := stateMap["workers"].(map[string]any)["wk_legacy"].(map[string]any)
	if wkMap["connectionMode"] != "pull" {
		t.Fatalf("expected legacy worker connectionMode defaulted to pull, got %#v", wkMap["connectionMode"])
	}
	certsMap := stateMap["managedCerts"].(map[string]any)
	if certsMap["dns.example.com"].(map[string]any)["autoRenew"] != true {
		t.Fatalf("expected dns-01 cert autoRenew defaulted to true, got %#v", certsMap["dns.example.com"])
	}
	if certsMap["custom.example.com"].(map[string]any)["autoRenew"] != false {
		t.Fatalf("expected custom cert autoRenew defaulted to false, got %#v", certsMap["custom.example.com"])
	}
}
