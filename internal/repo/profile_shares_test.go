package repo_test

import (
	"context"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestProfileShareAfterFirstUseAndIPWindowRepo(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)
	if err := data.PutProfile(ctx, map[string]any{"id": "prof-1", "name": "Test Profile"}); err != nil {
		t.Fatalf("PutProfile prof-1: %v", err)
	}

	baseTime := int64(1_700_000_000_000)
	created, err := data.CreateProfileShare(ctx, repo.ProfileShare{
		ProfileID:         "prof-1",
		Token:             "sh_firstuse",
		Enabled:           true,
		MaxUses:           5,
		GraceSeconds:      60,
		ExpireMode:        "after_first_use",
		ExpireDurationSec: 3600,
		MaxUniqueIPs:      2,
		IPWindowHours:     1,
		CreatedAt:         baseTime,
		UpdatedAt:         baseTime,
	})
	if err != nil {
		t.Fatalf("CreateProfileShare: %v", err)
	}
	if created.Status != "pending" || created.ExpiresAt != nil || created.FirstUsedAt != nil {
		t.Fatalf("expected pending unactivated share, got status=%s expiresAt=%v firstUsedAt=%v", created.Status, created.ExpiresAt, created.FirstUsedAt)
	}

	// First pull activates the 3600s timer from baseTime + 100s.
	t1 := baseTime + 100_000
	res1, err := data.ConsumeProfileShareUse(ctx, repo.ConsumeShareInput{
		ShareID:   created.ID,
		ClientIP:  "1.1.1.1",
		UserAgent: "Clash/1.0",
		NowMs:     t1,
	})
	if err != nil || !res1.Allowed || res1.Share == nil {
		t.Fatalf("expected first consume allowed, got res=%+v err=%v", res1, err)
	}
	if res1.Share.FirstUsedAt == nil || *res1.Share.FirstUsedAt != t1 {
		t.Fatalf("expected firstUsedAt=%d, got %v", t1, res1.Share.FirstUsedAt)
	}
	if res1.Share.ExpiresAt == nil || *res1.Share.ExpiresAt != t1+3600*1000 {
		t.Fatalf("expected expiresAt=%d, got %v", t1+3600*1000, res1.Share.ExpiresAt)
	}

	// Second distinct IP within window succeeds.
	t2 := t1 + 1000
	res2, err := data.ConsumeProfileShareUse(ctx, repo.ConsumeShareInput{
		ShareID:   created.ID,
		ClientIP:  "2.2.2.2",
		UserAgent: "Clash/1.0",
		NowMs:     t2,
	})
	if err != nil || !res2.Allowed {
		t.Fatalf("expected second IP allowed, got res=%+v err=%v", res2, err)
	}

	// Third distinct IP within same 1h window is rejected with ip_limit.
	res3, err := data.ConsumeProfileShareUse(ctx, repo.ConsumeShareInput{
		ShareID:   created.ID,
		ClientIP:  "3.3.3.3",
		UserAgent: "Clash/1.0",
		NowMs:     t2 + 1000,
	})
	if err != nil || res3.Allowed || res3.Reason != "ip_limit" {
		t.Fatalf("expected ip_limit denial for 3rd IP, got res=%+v err=%v", res3, err)
	}

	// After 3600s has elapsed since first pull, share expires cleanly.
	tExpired := t1 + 3600*1000
	resExp, err := data.ConsumeProfileShareUse(ctx, repo.ConsumeShareInput{
		ShareID:   created.ID,
		ClientIP:  "1.1.1.1",
		UserAgent: "Clash/1.0",
		NowMs:     tExpired,
	})
	if err != nil || resExp.Allowed || resExp.Reason != "expired" {
		t.Fatalf("expected expired denial at %d, got res=%+v err=%v", tExpired, resExp, err)
	}

	// Reset usage clears counter, firstUsedAt, expiresAt, and IP table.
	reset, ok, err := data.ResetProfileShareUsage(ctx, "prof-1", created.ID, tExpired+5000)
	if err != nil || !ok || reset == nil {
		t.Fatalf("ResetProfileShareUsage failed: ok=%v err=%v", ok, err)
	}
	if reset.UsedCount != 0 || reset.FirstUsedAt != nil || reset.ExpiresAt != nil || reset.Status != "pending" {
		t.Fatalf("expected reset share back to pending state, got %+v", reset)
	}
}
