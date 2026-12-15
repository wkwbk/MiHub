package repo_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestProfileSharesMemberExtensionAndProfileMembersRepo(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)

	// Seed two profiles so N:M bindings and cascade deletes can be verified.
	if err := data.PutProfile(ctx, map[string]any{"id": "prof-a", "linkId": "p_a", "name": "Profile A", "enabled": true}); err != nil {
		t.Fatalf("PutProfile A: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{"id": "prof-b", "linkId": "p_b", "name": "Profile B", "enabled": true}); err != nil {
		t.Fatalf("PutProfile B: %v", err)
	}

	// 1. Create a temporary share and a member-bound share on prof-a.
	tempShare, err := data.CreateProfileShare(ctx, repo.ProfileShare{
		ProfileID: "prof-a",
		Token:     "sh_temp_1",
		Remark:    "Temp Link",
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare temp: %v", err)
	}
	if tempShare.ShareKind != repo.ShareKindTemporary || tempShare.MemberID != "" {
		t.Fatalf("expected temporary share defaults, got kind=%q member=%q", tempShare.ShareKind, tempShare.MemberID)
	}

	memberShareA, err := data.CreateProfileShare(ctx, repo.ProfileShare{
		ProfileID: "prof-a",
		Token:     "sh_mem_alice_a",
		ShareKind: repo.ShareKindMember,
		MemberID:  "usr-alice",
		Remark:    "Alice",
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare member A: %v", err)
	}
	if memberShareA.ShareKind != repo.ShareKindMember || memberShareA.MemberID != "usr-alice" {
		t.Fatalf("unexpected member share fields: %+v", memberShareA)
	}

	// 2. Attach usr-alice to both prof-a and prof-b (N:M), plus usr_owner on prof-a to verify owner exclusion.
	if err := data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{
		ProfileID:      "prof-a",
		MemberID:       "usr-alice",
		PrimaryShareID: memberShareA.ID,
	}); err != nil {
		t.Fatalf("UpsertProfileMember a/alice: %v", err)
	}
	if err := data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{
		ProfileID: "prof-b",
		MemberID:  "usr-alice",
	}); err != nil {
		t.Fatalf("UpsertProfileMember b/alice: %v", err)
	}
	if err := data.UpsertProfileMember(ctx, repo.ProfileMemberRecord{
		ProfileID: "prof-a",
		MemberID:  repo.OwnerMemberID,
	}); err != nil {
		t.Fatalf("UpsertProfileMember a/owner: %v", err)
	}

	// CountProfileMembersByProfile MUST strictly exclude usr_owner.
	counts, err := data.CountProfileMembersByProfile(ctx)
	if err != nil {
		t.Fatalf("CountProfileMembersByProfile: %v", err)
	}
	if counts["prof-a"] != 1 || counts["prof-b"] != 1 {
		t.Fatalf("expected member counts {prof-a:1, prof-b:1} excluding usr_owner, got %+v", counts)
	}

	// Query by memberID returns both profiles (N:M).
	aliceProfiles, err := data.ListProfileMembersByMemberID(ctx, "usr-alice")
	if err != nil || len(aliceProfiles) != 2 {
		t.Fatalf("expected 2 profile bindings for usr-alice, got %+v err=%v", aliceProfiles, err)
	}

	// Query shares filtered by kind & member.
	memberShares, err := data.ListProfileSharesByProfileAndKind(ctx, "prof-a", repo.ShareKindMember)
	if err != nil || len(memberShares) != 1 || memberShares[0].ID != memberShareA.ID {
		t.Fatalf("expected 1 member share on prof-a, got %+v err=%v", memberShares, err)
	}
	byMember, err := data.ListProfileSharesByMemberID(ctx, "usr-alice")
	if err != nil || len(byMember) != 1 {
		t.Fatalf("expected 1 share for usr-alice, got %+v err=%v", byMember, err)
	}

	// 3. Verify member x worker x inbound hourly traffic attribution.
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := data.UpsertMemberTrafficDeltaInTx(txCtx, tx, repo.MemberTrafficRecord{
			MemberID: "usr-alice", WorkerID: "wk-jp", InboundID: "ib-hy2", Hour: "2026-12-15 09:00", Up: 100, Down: 200,
		}); err != nil {
			return err
		}
		return data.UpsertMemberTrafficDeltaInTx(txCtx, tx, repo.MemberTrafficRecord{
			MemberID: "usr-alice", WorkerID: "wk-jp", InboundID: "ib-hy2", Hour: "2026-12-15 09:00", Up: 50, Down: 300,
		})
	}); err != nil {
		t.Fatalf("UpsertMemberTrafficDeltaInTx: %v", err)
	}
	hist, err := data.QueryMemberTrafficHistory(ctx, "usr-alice", "2026-12-15 00:00")
	if err != nil || len(hist) != 1 || hist[0].Up != 150 || hist[0].Down != 500 {
		t.Fatalf("expected accumulated traffic (150/500), got %+v err=%v", hist, err)
	}

	// 4. Deleting prof-a cascades profile_members and profile_shares cleanly without affecting prof-b.
	if err := data.DeleteProfilesByIDs(ctx, []map[string]any{{"id": "prof-a", "linkId": "p_a"}}); err != nil {
		t.Fatalf("DeleteProfilesByIDs: %v", err)
	}
	remAlice, err := data.ListProfileMembersByMemberID(ctx, "usr-alice")
	if err != nil || len(remAlice) != 1 || remAlice[0].ProfileID != "prof-b" {
		t.Fatalf("expected only prof-b binding remaining after prof-a delete, got %+v err=%v", remAlice, err)
	}
	remShares, err := data.ListProfileSharesByProfileID(ctx, "prof-a", 0)
	if err != nil || len(remShares) != 0 {
		t.Fatalf("expected prof-a shares deleted, got %+v err=%v", remShares, err)
	}
}
