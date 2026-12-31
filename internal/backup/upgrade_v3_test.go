package backup_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestUpgradeV3ToV4DecouplesUsersClonesSharedSelfHostedPlanAndDropsPublicPseudoUser(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, data, _, master := setupBackupService(t)

	v3Backup := map[string]any{
		"version": 3,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "full",
		"data": map[string]any{
			"subscriptions": []any{
				map[string]any{"id": "sub-ext-1", "name": "Airport1", "url": "https://airport.example/sub", "enabled": true},
			},
			"profiles": []any{
				map[string]any{
					"id":            "prof-shared-sh",
					"name":          "VIP Mixed",
					"enabled":       true,
					"subscriptions": []any{"sub-ext-1"},
					"selfHostedSource": map[string]any{
						"enabled":          true,
						"mode":             "selector",
						"workerTags":       []any{"JP"},
						"hostOverrideMode": "direct_only",
					},
				},
				map[string]any{
					"id":            "prof-pub",
					"name":          "Public External",
					"enabled":       true,
					"subscriptions": []any{"sub-ext-1"},
				},
			},
			"userSubscriptions": []any{
				map[string]any{
					"userId":      "usr-alice",
					"planId":      "prof-shared-sh",
					"token":       "tok-alice",
					"displayName": "Alice VIP",
					"description": "Alice sub",
					"createdAt":   1700000000000,
					"updatedAt":   1700000000000,
				},
				map[string]any{
					"userId":      "usr-bob",
					"planId":      "prof-shared-sh",
					"token":       "tok-bob",
					"displayName": "Bob VIP",
					"createdAt":   1700000001000,
					"updatedAt":   1700000001000,
				},
				map[string]any{
					"userId":      "pub-1",
					"planId":      "prof-pub",
					"token":       "tok-public",
					"displayName": "Public Feed",
					"createdAt":   1700000002000,
					"updatedAt":   1700000002000,
				},
			},
			"userSubIps": []any{
				map[string]any{"userId": "usr-alice", "ipKey": "1.2.3.4", "firstSeenAt": 1000, "lastSeenAt": 2000, "hitCount": 3},
			},
			"userShortLinks": []any{
				map[string]any{"userId": "usr-alice", "slug": "alice-s", "shortUrl": "https://s.example/alice-s", "targetUrl": "https://p.example/sub/tok-alice", "apiUrl": "https://s.example"},
			},
			"ruleTemplates": []any{},
			"agentMasterState": map[string]any{
				"state": map[string]any{
					"workers": map[string]any{
						"wk-jp": map[string]any{"id": "wk-jp", "name": "Tokyo", "region": "JP", "tags": []any{"JP"}, "publicHost": "jp.example.com"},
					},
					"inbounds": map[string]any{
						"ib-jp": map[string]any{"id": "ib-jp", "workerId": "wk-jp", "protocol": "vless", "port": 443, "enabled": true, "tag": "vless-443", "remark": "JP VLESS"},
					},
					"users": map[string]any{
						"usr-alice": map[string]any{"id": "usr-alice", "kind": "standard", "email": "alice@example.com", "uuid": "11111111-1111-4111-8111-111111111111", "password": "pw1", "enable": true},
						"usr-bob":   map[string]any{"id": "usr-bob", "kind": "temporary", "email": "bob@example.com", "uuid": "22222222-2222-4222-8222-222222222222", "password": "pw2", "enable": false},
						"usr-idle":  map[string]any{"id": "usr-idle", "kind": "standard", "email": "idle@example.com", "uuid": "33333333-3333-4333-8333-333333333333", "password": "pw3", "enable": true},
						"pub-1":     map[string]any{"id": "pub-1", "kind": "public", "email": "public-1", "enable": true},
					},
				},
			},
		},
	}

	if _, err := svc.Restore(ctx, v3Backup, backup.RestoreOptions{Scope: "full"}); err != nil {
		t.Fatalf("Restore v3->v4 failed: %v", err)
	}

	// 1. SubUsers: 3 independent sub_users restored with preserved kinds, enabled flags, names, IPs, and short links.
	subUsers, err := data.ListAllSubUsers(ctx, 0)
	if err != nil || len(subUsers) != 3 {
		t.Fatalf("expected 3 sub_users, got len=%d err=%v", len(subUsers), err)
	}
	suByID := map[string]repo.SubUser{}
	for _, u := range subUsers {
		suByID[u.ID] = u
	}
	if suByID["usr-alice"].Name != "Alice VIP" || !suByID["usr-alice"].Enabled || suByID["usr-alice"].Kind != repo.SubUserKindStandard {
		t.Fatalf("unexpected alice sub_user: %+v", suByID["usr-alice"])
	}
	if suByID["usr-bob"].Enabled || suByID["usr-bob"].Kind != repo.SubUserKindTemporary {
		t.Fatalf("expected bob sub_user disabled temporary, got %+v", suByID["usr-bob"])
	}
	if suByID["pub-1"].Kind != repo.SubUserKindPublic || suByID["pub-1"].PlanID != "prof-pub" {
		t.Fatalf("expected pub-1 sub_user public bound to prof-pub, got %+v", suByID["pub-1"])
	}
	// Shared self-hosted profile must be cloned for Bob to guarantee zero cross-user credential leakage!
	if suByID["usr-alice"].PlanID != "prof-shared-sh" {
		t.Fatalf("expected alice on original prof-shared-sh, got %q", suByID["usr-alice"].PlanID)
	}
	wantBobPlan := "prof-shared-sh__u_usr-bob"
	if suByID["usr-bob"].PlanID != wantBobPlan {
		t.Fatalf("expected bob rebound to cloned plan %q, got %q", wantBobPlan, suByID["usr-bob"].PlanID)
	}

	// 2. Profiles: selfHostedSource removed, selfHostedUsers isolated per plan.
	profs, err := data.ListProfiles(ctx)
	if err != nil || len(profs) != 3 {
		t.Fatalf("expected 3 profiles (orig + bob clone + pub), got %d err=%v", len(profs), err)
	}
	profByID := map[string]map[string]any{}
	for _, p := range profs {
		id, _ := p["id"].(string)
		if _, hasOld := p["selfHostedSource"]; hasOld {
			t.Fatalf("profile %q still contains legacy selfHostedSource", id)
		}
		profByID[id] = p
	}
	rawAliceSH, _ := json.Marshal(profByID["prof-shared-sh"]["selfHostedUsers"])
	rawBobSH, _ := json.Marshal(profByID[wantBobPlan]["selfHostedUsers"])
	if string(rawAliceSH) != `["usr-alice"]` || string(rawBobSH) != `["usr-bob"]` {
		t.Fatalf("expected isolated selfHostedUsers: alice=%s bob=%s", rawAliceSH, rawBobSH)
	}

	// 3. Agent users: public pseudo-user removed; alice & bob got converted InboundScope; idle stays unscoped.
	if _, ok := master.GetUserSnapshot("pub-1"); ok {
		t.Fatalf("expected public pseudo-user pub-1 removed from agent_users")
	}
	aliceAU, okA := master.GetUserSnapshot("usr-alice")
	if !okA || !aliceAU.Scope.Enabled || aliceAU.Scope.Mode != "selector" || len(aliceAU.Scope.WorkerTags) != 1 || aliceAU.Scope.WorkerTags[0] != "JP" || aliceAU.Scope.HostOverrideMode != "direct_only" {
		t.Fatalf("unexpected migrated alice agent_user scope: ok=%v %+v", okA, aliceAU)
	}
	idleAU, okI := master.GetUserSnapshot("usr-idle")
	if !okI || idleAU.Scope.Enabled {
		t.Fatalf("expected idle agent_user to remain unscoped (enabled=false), got ok=%v %+v", okI, idleAU)
	}

	// 4. SubUser IPs & ShortLinks migrated cleanly.
	ips, err := data.ListAllSubUserIPs(ctx)
	if err != nil || len(ips) != 1 || ips[0].UserID != "usr-alice" || ips[0].IPKey != "1.2.3.4" {
		t.Fatalf("unexpected migrated sub_user_ips: %+v err=%v", ips, err)
	}
	links, err := data.ListAllSubUserShortLinks(ctx)
	if err != nil || len(links) != 1 || links[0].Slug != "alice-s" {
		t.Fatalf("unexpected migrated sub_user_short_links: %+v err=%v", links, err)
	}
}
