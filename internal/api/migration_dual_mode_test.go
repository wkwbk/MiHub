package api_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestMigrateDualModeV2ComprehensiveAndIdempotent(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(tmpDir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	dataRepo := repo.NewDataRepo(database)
	settingsRepo := repo.NewSettingsRepo(database)
	master, err := agent.NewMasterServerWithDB(database, "test-worker-token", "", tmpDir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	defer master.Close()

	// Seed legacy Agent state: 1 worker, 2 inbounds, 3 legacy users (no TelemetryKey/AuthMode).
	if _, err := master.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-jp": map[string]any{"id": "wk-jp", "name": "Tokyo", "region": "JP", "publicHost": "jp.example.com"},
			},
			"inbounds": map[string]any{
				"ib-vless": map[string]any{
					"id": "ib-vless", "workerId": "wk-jp", "core": "xray", "protocol": "vless",
					"tag": "vless-443", "remark": "JP VLESS", "port": 443, "enabled": true,
					"streamSettings": map[string]any{"network": "tcp", "security": "none"},
				},
				"ib-wg": map[string]any{
					"id": "ib-wg", "workerId": "wk-jp", "core": "xray", "protocol": "wireguard",
					"tag": "wg-51820", "remark": "JP WG", "port": 51820, "enabled": true,
				},
			},
			"users": map[string]any{
				"usr-alice": map[string]any{
					"id": "usr-alice", "email": "alice@example.com", "uuid": "11111111-1111-1111-1111-111111111111",
					"password": "p1", "enable": true, "subSync": true, "inboundScope": "all",
				},
				"usr-bob": map[string]any{
					"id": "usr-bob", "email": "bob@example.com", "uuid": "22222222-2222-2222-2222-222222222222",
					"password": "p2", "enable": true, "subSync": true, "inboundScope": "manual", "inboundIds": []string{"ib-vless"},
				},
				"usr-orphan": map[string]any{
					"id": "usr-orphan", "email": "orphan@example.com", "uuid": "33333333-3333-3333-3333-333333333333",
					"password": "p3", "enable": true, "subSync": true, "inboundScope": "all",
				},
			},
		},
	}); err != nil {
		t.Fatalf("ImportStateSnapshot: %v", err)
	}

	// Seed pure manual node + legacy agent:* rows in nodes table.
	for _, n := range []map[string]any{
		{"id": "manual-1", "name": "External Node", "url": "vless://aaaa@1.1.1.1:443#ext", "isManualNode": true, "enabled": true},
		{"id": "agent:ib-vless:usr-alice", "name": "JP VLESS · alice", "url": "vless://1111@jp.example.com:443#a", "isManualNode": true, "source": "agent", "enabled": true},
		{"id": "agent:ib-vless:usr-bob:h:h1:0", "name": "CF · bob", "url": "vless://2222@cf.example.com:443#b", "isManualNode": true, "source": "agent", "enabled": true},
		{"id": "agent:ib-wg", "name": "JP WG", "url": "wireguard://k@jp.example.com:51820#wg", "isManualNode": true, "source": "agent", "enabled": true},
	} {
		if err := dataRepo.PutResource(ctx, n); err != nil {
			t.Fatalf("PutResource %v: %v", n["id"], err)
		}
	}

	// Seed 3 legacy profiles covering all scenarios:
	// 1) prof-bound: legacy dedicated profile for usr-alice
	// 2) prof-single-ref: ordinary profile manually selecting only usr-bob's agent:* node + manual-1
	// 3) prof-mixed-ref: ordinary profile mixing alice + bob agent:* nodes + standalone WireGuard
	for _, p := range []map[string]any{
		{
			"id": "prof-bound", "linkId": "p_alice_old", "name": "Alice Sub", "enabled": true,
			"agentUserId": "usr-alice", "agentAutoSync": true,
		},
		{
			"id": "prof-single-ref", "linkId": "p_bob_manual", "name": "Bob Manual", "enabled": true,
			"manualNodes": []any{"manual-1", "agent:ib-vless:usr-bob:h:h1:0"},
		},
		{
			"id": "prof-mixed-ref", "linkId": "p_mixed", "name": "Mixed", "enabled": true,
			"manualNodes": []any{"manual-1", "agent:ib-vless:usr-alice", "agent:ib-vless:usr-bob:h:h1:0", "agent:ib-wg"},
		},
	} {
		if err := dataRepo.PutProfile(ctx, p); err != nil {
			t.Fatalf("PutProfile %v: %v", p["id"], err)
		}
	}

	// Execute MigrateDualModeV2 with PruneAgentNodes=true.
	report, err := api.MigrateDualModeV2(ctx, database, dataRepo, settingsRepo, master, api.DualModeMigrationOptions{
		PruneAgentNodes: true,
	})
	if err != nil {
		t.Fatalf("MigrateDualModeV2 failed: %v", err)
	}
	if report.AlreadyApplied || report.LegacyOwnerCleaned || report.LegacyOwnerDemoted {
		t.Fatalf("expected fresh migration without legacy usr_owner activity, got %+v", report)
	}
	if report.MigratedBoundProfiles != 1 || report.MigratedManualRefProfiles != 2 {
		t.Fatalf("unexpected profile migration counts: %+v", report)
	}
	if report.DirectUsersPreserved != 1 {
		t.Fatalf("expected 1 unbound direct user preserved (usr-orphan), got %+v", report)
	}
	if report.PrunedAgentNodes != 3 {
		t.Fatalf("expected 3 legacy agent:* nodes pruned, got %+v", report)
	}
	if len(report.Warnings) != 1 {
		t.Fatalf("expected 1 warning for prof-mixed-ref multi-user nodes, got %+v", report.Warnings)
	}

	// Verify no usr_owner was created, TelemetryKey backfilled, and AuthMode separated.
	if _, ok := master.GetUserSnapshot("usr_owner"); ok {
		t.Fatalf("expected fresh migration NOT to create usr_owner")
	}
	alice, _ := master.GetUserSnapshot("usr-alice")
	if alice.TelemetryKey != "alice@example.com" || alice.AuthMode != protocol.UserAuthModeProfile {
		t.Fatalf("alice migration state unexpected: %+v", alice)
	}
	bob, _ := master.GetUserSnapshot("usr-bob")
	if bob.TelemetryKey != "bob@example.com" || bob.AuthMode != protocol.UserAuthModeProfile {
		t.Fatalf("bob migration state unexpected: %+v", bob)
	}
	orphan, _ := master.GetUserSnapshot("usr-orphan")
	if orphan.TelemetryKey != "orphan@example.com" || orphan.AuthMode != protocol.UserAuthModeDirect {
		t.Fatalf("orphan direct preservation unexpected: %+v", orphan)
	}

	// Verify prof-bound retained old linkId, got selfHostedSource(mode=all), legacyBoundMemberId, and profile_members row.
	pBound, _, _ := dataRepo.GetProfileByID(ctx, "prof-bound")
	if pBound["linkId"] != "p_alice_old" || pBound["legacyBoundMemberId"] != "usr-alice" {
		t.Fatalf("prof-bound continuity broken: %+v", pBound)
	}
	shBound, okSH, errSH := protocol.ParseProfileSelfHostedSource(pBound["selfHostedSource"])
	if errSH != nil || !okSH || !shBound.Enabled || shBound.Mode != protocol.SelfHostedModeAll {
		t.Fatalf("prof-bound selfHostedSource unexpected: %+v err=%v", shBound, errSH)
	}

	// Verify prof-single-ref pruned agent:* from manualNodes, converted to manual selfHostedSource, and preserved usr-bob identity.
	pSingle, _, _ := dataRepo.GetProfileByID(ctx, "prof-single-ref")
	if pSingle["legacyBoundMemberId"] != "usr-bob" {
		t.Fatalf("prof-single-ref expected legacyBoundMemberId=usr-bob, got %+v", pSingle["legacyBoundMemberId"])
	}
	if refs, _ := pSingle["manualNodes"].([]any); len(refs) != 1 || refs[0] != "manual-1" {
		t.Fatalf("prof-single-ref manualNodes should keep only manual-1, got %+v", pSingle["manualNodes"])
	}
	shSingle, _, _ := protocol.ParseProfileSelfHostedSource(pSingle["selfHostedSource"])
	if !shSingle.Enabled || shSingle.Mode != protocol.SelfHostedModeManual || !slices.Equal(shSingle.InboundIDs, []string{"ib-vless"}) {
		t.Fatalf("prof-single-ref selfHostedSource unexpected: %+v", shSingle)
	}

	// Verify prof-mixed-ref included both ib-vless and ib-wg, did NOT force-bind a single legacy user.
	pMixed, _, _ := dataRepo.GetProfileByID(ctx, "prof-mixed-ref")
	if _, hasLegacy := pMixed["legacyBoundMemberId"]; hasLegacy {
		t.Fatalf("prof-mixed-ref should stay unbound instead of picking a single legacy user, got %+v", pMixed["legacyBoundMemberId"])
	}
	shMixed, _, _ := protocol.ParseProfileSelfHostedSource(pMixed["selfHostedSource"])
	if !shMixed.Enabled || !shMixed.EffectiveIncludeClientless() || !slices.Equal(shMixed.InboundIDs, []string{"ib-vless", "ib-wg"}) {
		t.Fatalf("prof-mixed-ref selfHostedSource unexpected: %+v", shMixed)
	}

	// Verify nodes table now has ONLY manual-1.
	remNodes, err := dataRepo.ListRemoteManualNodes(ctx)
	if err != nil || len(remNodes) != 1 || remNodes[0]["id"] != "manual-1" {
		t.Fatalf("expected only manual-1 remaining in nodes table, got %+v err=%v", remNodes, err)
	}

	// Verify profile_members rows exist for alice and bob.
	if _, ok, _ := dataRepo.GetProfileMember(ctx, "prof-bound", "usr-alice"); !ok {
		t.Fatalf("expected profile_members row for prof-bound/usr-alice")
	}
	if _, ok, _ := dataRepo.GetProfileMember(ctx, "prof-single-ref", "usr-bob"); !ok {
		t.Fatalf("expected profile_members row for prof-single-ref/usr-bob")
	}

	// Second run without Force must be a fast idempotent no-op.
	report2, err := api.MigrateDualModeV2(ctx, database, dataRepo, settingsRepo, master, api.DualModeMigrationOptions{
		PruneAgentNodes: true,
	})
	if err != nil || !report2.AlreadyApplied {
		t.Fatalf("expected second run to return AlreadyApplied=true, got %+v err=%v", report2, err)
	}

	// Verify RunStartupDualModeMigration deletes residual unused usr_owner on an already-migrated DB.
	_ = database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM settings WHERE key = ?`, api.LegacyOwnerCleanupSettingKey)
		return err
	})
	snap, err := master.ExportStateSnapshot()
	if err != nil {
		t.Fatalf("ExportStateSnapshot: %v", err)
	}
	stateMap := snap["state"].(map[string]any)
	usersMap, _ := stateMap["users"].(map[string]any)
	if usersMap == nil {
		usersMap = map[string]any{}
		stateMap["users"] = usersMap
	}
	usersMap["usr_owner"] = map[string]any{
		"id": "usr_owner", "email": "owner@local", "enable": true,
	}
	if _, err := master.ImportStateSnapshot(snap); err != nil {
		t.Fatalf("ImportStateSnapshot with usr_owner: %v", err)
	}
	report3, err := api.RunStartupDualModeMigration(ctx, tmpDir, database, dataRepo, settingsRepo, master)
	if err != nil || !report3.AlreadyApplied || !report3.LegacyOwnerCleaned || report3.LegacyOwnerDemoted {
		t.Fatalf("expected RunStartupDualModeMigration to clean unused usr_owner, got %+v err=%v", report3, err)
	}
	if _, ok := master.GetUserSnapshot("usr_owner"); ok {
		t.Fatalf("expected unused residual usr_owner deleted after startup cleanup")
	}

	// Verify RunStartupDualModeMigration demotes residual usr_owner when it has traffic history.
	_ = database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(txCtx, `DELETE FROM settings WHERE key = ?`, api.LegacyOwnerCleanupSettingKey)
		return err
	})
	usersMap["usr_owner"] = map[string]any{
		"id": "usr_owner", "email": "owner@local", "enable": true, "up": int64(2048),
	}
	if _, err := master.ImportStateSnapshot(snap); err != nil {
		t.Fatalf("ImportStateSnapshot with used usr_owner: %v", err)
	}
	report4, err := api.RunStartupDualModeMigration(ctx, tmpDir, database, dataRepo, settingsRepo, master)
	if err != nil || !report4.AlreadyApplied || report4.LegacyOwnerCleaned || !report4.LegacyOwnerDemoted {
		t.Fatalf("expected RunStartupDualModeMigration to demote used usr_owner, got %+v err=%v", report4, err)
	}
	if demoted, ok := master.GetUserSnapshot("usr_owner"); !ok || demoted.Up != 2048 {
		t.Fatalf("expected used usr_owner demoted & retained with traffic, got ok=%v %+v", ok, demoted)
	}
}
