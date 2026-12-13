package repo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestResolveAccessLogRetention(t *testing.T) {
	maxRows, maxAge := repo.ResolveAccessLogRetention(nil)
	if maxRows != repo.DefaultMaxAccessLogs || maxAge != repo.DefaultAccessLogMaxAge {
		t.Fatalf("expected defaults (%d, %v), got (%d, %v)", repo.DefaultMaxAccessLogs, repo.DefaultAccessLogMaxAge, maxRows, maxAge)
	}

	maxRows, maxAge = repo.ResolveAccessLogRetention(map[string]any{
		"accessLogMaxEntries":    500,
		"accessLogRetentionDays": 90,
	})
	if maxRows != 500 || maxAge != 90*24*time.Hour {
		t.Fatalf("expected (500, 90d), got (%d, %v)", maxRows, maxAge)
	}

	// Clamp below minimum
	maxRows, maxAge = repo.ResolveAccessLogRetention(map[string]any{
		"accessLogMaxEntries":    10,
		"accessLogRetentionDays": 0,
	})
	if maxRows != repo.MinMaxAccessLogs || maxAge != time.Duration(repo.MinAccessLogRetentionDays)*24*time.Hour {
		t.Fatalf("expected clamped min (%d, %dd), got (%d, %v)", repo.MinMaxAccessLogs, repo.MinAccessLogRetentionDays, maxRows, maxAge)
	}

	// Clamp above maximum
	maxRows, maxAge = repo.ResolveAccessLogRetention(map[string]any{
		"accessLogMaxEntries":    999999,
		"accessLogRetentionDays": 1000,
	})
	if maxRows != repo.MaxMaxAccessLogs || maxAge != time.Duration(repo.MaxAccessLogRetentionDays)*24*time.Hour {
		t.Fatalf("expected clamped max (%d, %dd), got (%d, %v)", repo.MaxMaxAccessLogs, repo.MaxAccessLogRetentionDays, maxRows, maxAge)
	}
}

func TestAccessLogAppendWithRetention(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	logsRepo := repo.NewAccessLogRepo(database)

	now := time.Now()
	// Insert an expired entry older than 5 days and 6 recent entries with maxRows=5
	oldTs := now.Add(-10 * 24 * time.Hour).UnixMilli()
	if err := logsRepo.AppendWithRetention(ctx, map[string]any{
		"id":        "old_1",
		"timestamp": oldTs,
		"status":    "success",
	}, 5, 5*24*time.Hour); err != nil {
		t.Fatalf("append old entry: %v", err)
	}

	for i := 0; i < 6; i++ {
		if err := logsRepo.AppendWithRetention(ctx, map[string]any{
			"id":        fmt.Sprintf("recent_%d", i),
			"timestamp": now.Add(time.Duration(i) * time.Second).UnixMilli(),
			"status":    "success",
		}, 5, 5*24*time.Hour); err != nil {
			t.Fatalf("append recent %d: %v", i, err)
		}
	}

	listed, err := logsRepo.ListRecent(ctx, 50, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if len(listed) != 5 {
		t.Fatalf("expected 5 retained entries, got %d", len(listed))
	}
	for _, item := range listed {
		if item["id"] == "old_1" || item["id"] == "recent_0" {
			t.Fatalf("expected old_1 and recent_0 pruned, still found %v", item["id"])
		}
	}

	// Verify > DefaultMaxAccessLogs (200) retention works when maxRows=250
	for i := 0; i < 240; i++ {
		if err := logsRepo.AppendWithRetention(ctx, map[string]any{
			"id":        fmt.Sprintf("bulk_%d", i),
			"timestamp": now.Add(time.Duration(i+100) * time.Millisecond).UnixMilli(),
			"status":    "success",
		}, 250, 30*24*time.Hour); err != nil {
			t.Fatalf("append bulk %d: %v", i, err)
		}
	}
	listedBulk, err := logsRepo.ListRecent(ctx, 250, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("ListRecent bulk: %v", err)
	}
	if len(listedBulk) != 245 {
		t.Fatalf("expected 245 retained entries (>200), got %d", len(listedBulk))
	}
}
