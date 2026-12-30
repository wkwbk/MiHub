package repo_test

import (
	"context"
	"database/sql"
	"regexp"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestUserSubscriptionsAndPlansRepo(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)

	if err := data.PutProfile(ctx, map[string]any{"id": "plan-a", "name": "Plan A", "enabled": true}); err != nil {
		t.Fatalf("PutProfile A: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{"id": "plan-b", "name": "Plan B", "enabled": true}); err != nil {
		t.Fatalf("PutProfile B: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `
		INSERT INTO agent_users (id, kind, enabled, email, data) VALUES
		('usr-alice', 'standard', 1, 'alice@example.com', '{"id":"usr-alice","email":"alice@example.com","kind":"standard","enable":true}'),
		('tmp-guest', 'temporary', 1, 'guest', '{"id":"tmp-guest","email":"guest","kind":"temporary","enable":true}')
	`); err != nil {
		t.Fatalf("seed agent_users: %v", err)
	}

	// 1. 1:N user_subscriptions.plan_id & CountUsersByPlan
	baseTime := int64(1_700_000_000_000)
	if _, err := data.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:    "usr-alice",
		PlanID:    "plan-b",
		Token:     "u_alice_init",
		CreatedAt: baseTime,
		UpdatedAt: baseTime,
	}); err != nil {
		t.Fatalf("UpsertUserSubscription alice: %v", err)
	}
	sub, err := data.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:            "tmp-guest",
		PlanID:            "plan-a",
		Token:             "u_guest_tok",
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
		t.Fatalf("UpsertUserSubscription guest: %v", err)
	}
	counts, err := data.CountUsersByPlan(ctx)
	if err != nil || counts["plan-a"] != 1 || counts["plan-b"] != 1 {
		t.Fatalf("expected counts {plan-a:1, plan-b:1}, got %+v err=%v", counts, err)
	}
	uidsB, err := data.ListUserIDsByPlanID(ctx, "plan-b")
	if err != nil || len(uidsB) != 1 || uidsB[0] != "usr-alice" {
		t.Fatalf("expected [usr-alice] for plan-b, got %+v err=%v", uidsB, err)
	}

	// 2. after_first_use, IP window, expiry, and reset
	if sub.Status != "pending" || sub.ExpiresAt != nil || sub.FirstUsedAt != nil {
		t.Fatalf("expected pending unactivated subscription, got status=%s", sub.Status)
	}

	t1 := baseTime + 100_000
	res1, err := data.ConsumeUserSubscriptionUse(ctx, repo.ConsumeUserSubInput{
		UserID:    "tmp-guest",
		ClientIP:  "1.1.1.1",
		UserAgent: "Clash/1.0",
		NowMs:     t1,
	})
	if err != nil || !res1.Allowed || !res1.FirstUsedNow || res1.Subscription == nil {
		t.Fatalf("expected first consume allowed + FirstUsedNow, got res=%+v err=%v", res1, err)
	}
	if res1.Subscription.ExpiresAt == nil || *res1.Subscription.ExpiresAt != t1+3600*1000 {
		t.Fatalf("expected expiresAt=%d, got %v", t1+3600*1000, res1.Subscription.ExpiresAt)
	}

	res2, err := data.ConsumeUserSubscriptionUse(ctx, repo.ConsumeUserSubInput{
		UserID: "tmp-guest", ClientIP: "2.2.2.2", UserAgent: "Clash/1.0", NowMs: t1 + 1000,
	})
	if err != nil || !res2.Allowed || res2.FirstUsedNow {
		t.Fatalf("expected second consume allowed & FirstUsedNow=false, got res=%+v err=%v", res2, err)
	}

	res3, err := data.ConsumeUserSubscriptionUse(ctx, repo.ConsumeUserSubInput{
		UserID: "tmp-guest", ClientIP: "3.3.3.3", UserAgent: "Clash/1.0", NowMs: t1 + 2000,
	})
	if err != nil || res3.Allowed || res3.Reason != "ip_limit" {
		t.Fatalf("expected ip_limit denial for 3rd IP, got res=%+v err=%v", res3, err)
	}

	resExp, err := data.ConsumeUserSubscriptionUse(ctx, repo.ConsumeUserSubInput{
		UserID: "tmp-guest", ClientIP: "1.1.1.1", UserAgent: "Clash/1.0", NowMs: t1 + 3600*1000,
	})
	if err != nil || resExp.Allowed || resExp.Reason != "expired" {
		t.Fatalf("expected expired denial, got res=%+v err=%v", resExp, err)
	}

	reset, ok, err := data.ResetUserSubscriptionUsage(ctx, "tmp-guest", t1+4000*1000)
	if err != nil || !ok || reset == nil || reset.UsedCount != 0 || reset.FirstUsedAt != nil || reset.Status != "pending" {
		t.Fatalf("expected reset back to pending, got ok=%v reset=%+v err=%v", ok, reset, err)
	}

	// 3. Outlet delivery fields + member hourly traffic
	var intervalTen int64 = 10
	subUpdated, err := data.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:            "usr-alice",
		Token:             "u_alice_tok",
		NotifyOnAccess:    false,
		FetchMinInterval:  &intervalTen,
		FetchLimitMode:    "strict",
		PortalMode:        "redirect",
		PortalRedirectURL: "https://example.com/portal",
		PortalNotice:      "Notice for Alice",
		CreatedAt:         baseTime,
		UpdatedAt:         baseTime,
	})
	if err != nil {
		t.Fatalf("UpsertUserSubscription alice: %v", err)
	}
	if subUpdated.NotifyOnAccess || subUpdated.FetchMinInterval == nil || *subUpdated.FetchMinInterval != 10 ||
		subUpdated.FetchLimitMode != "strict" || subUpdated.PortalMode != "redirect" ||
		subUpdated.PortalRedirectURL != "https://example.com/portal" || subUpdated.PortalNotice != "Notice for Alice" {
		t.Fatalf("unexpected persisted delivery fields: %+v", subUpdated)
	}

	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return data.UpsertMemberTrafficDeltaInTx(txCtx, tx, repo.MemberTrafficRecord{
			MemberID: "usr-alice", WorkerID: "wk-jp", InboundID: "ib-1", Hour: "2026-12-15 09:00", Up: 100, Down: 200,
		})
	}); err != nil {
		t.Fatalf("UpsertMemberTrafficDeltaInTx: %v", err)
	}
	hist, err := data.QueryMemberTrafficHistory(ctx, "usr-alice", "2026-12-15 00:00")
	if err != nil || len(hist) != 1 || hist[0].Up != 100 || hist[0].Down != 200 {
		t.Fatalf("unexpected traffic history: %+v err=%v", hist, err)
	}

	// 4. GenerateUserSubToken produces standard lowercase UUID v4 without any prefix
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	tok1 := repo.GenerateUserSubToken()
	tok2 := repo.GenerateUserSubToken()
	if !uuidRe.MatchString(tok1) || !uuidRe.MatchString(tok2) || tok1 == tok2 {
		t.Fatalf("expected distinct lowercase UUIDv4 tokens, got %q and %q", tok1, tok2)
	}
}
