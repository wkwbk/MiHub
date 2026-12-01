package repo_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close()
	})
	return database
}

func TestIsManualNodeAndURLValidators(t *testing.T) {
	if !repo.IsValidRemoteSubscriptionURL("https://example.com/sub?token=abc") {
		t.Fatal("expected valid remote subscription URL")
	}
	if repo.IsValidRemoteSubscriptionURL("http://user:pass@1.2.3.4:8080#Proxy") {
		t.Fatal("http proxy auth URL must not validate as remote subscription")
	}
	if !repo.IsValidManualNodeURL("http://1.2.3.4:8080#HK") {
		t.Fatal("expected explicit manual HTTP proxy URL to validate")
	}
	if !repo.IsValidManualNodeURL("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#Node") {
		t.Fatal("expected vless URL to validate as manual node")
	}
	if !repo.IsManualNodeRecord(map[string]any{"url": "http://u:p@1.2.3.4:8080#Proxy"}) {
		t.Fatal("expected http proxy auth item to route to nodes table")
	}
	if repo.IsManualNodeRecord(map[string]any{"url": "https://sub.example.com/clash"}) {
		t.Fatal("expected normal https URL to route to subscriptions table")
	}
}

func TestOCCCompareAndSwapAndRuntimePreservation(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)

	sub := map[string]any{
		"id":            "sub-1",
		"name":          "Airport A",
		"url":           "https://example.com/sub1",
		"enabled":       true,
		"configVersion": 1,
		"sortIndex":     0,
	}
	if err := data.PutResource(ctx, sub); err != nil {
		t.Fatalf("PutResource: %v", err)
	}

	// Valid CAS v1 -> v2
	sub["name"] = "Airport A v2"
	ok, cur, err := data.CompareAndSwapResource(ctx, "sub-1", 1, sub)
	if err != nil || !ok || cur == nil {
		t.Fatalf("expected CAS v1->v2 success, got ok=%v err=%v cur=%+v", ok, err, cur)
	}
	if ver, _ := repo.ToInt64(cur["configVersion"]); ver != 2 {
		t.Fatalf("expected configVersion=2, got %v", cur["configVersion"])
	}

	// Stale CAS with v1 -> conflict, returns latest v2
	sub["name"] = "Stale overwrite"
	ok, latest, err := data.CompareAndSwapResource(ctx, "sub-1", 1, sub)
	if err != nil || ok || latest == nil {
		t.Fatalf("expected stale CAS conflict, got ok=%v err=%v latest=%+v", ok, err, latest)
	}
	if latest["name"] != "Airport A v2" {
		t.Fatalf("expected current record name intact, got %v", latest["name"])
	}

	// Runtime-only update must NOT bump configVersion
	if err := data.UpdateResourceRuntimeFields(ctx, "sub-1", map[string]any{
		"nodeCount":  42,
		"lastUpdate": "2026-12-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("UpdateResourceRuntimeFields: %v", err)
	}
	afterRT, _, err := data.GetResourceByID(ctx, "sub-1")
	if err != nil || afterRT == nil {
		t.Fatalf("GetResourceByID after runtime update: %v", err)
	}
	if ver, _ := repo.ToInt64(afterRT["configVersion"]); ver != 2 {
		t.Fatalf("runtime update must NOT bump configVersion; got %d", ver)
	}
	if nc, _ := repo.ToInt64(afterRT["nodeCount"]); nc != 42 {
		t.Fatalf("expected nodeCount=42, got %v", afterRT["nodeCount"])
	}

	// Node runtime latency update must NOT bump configVersion
	node := map[string]any{
		"id":            "node-1",
		"name":          "Manual Node",
		"url":           "trojan://pass@1.2.3.4:443#HK",
		"enabled":       true,
		"configVersion": 3,
	}
	if err := data.PutResource(ctx, node); err != nil {
		t.Fatalf("PutResource node: %v", err)
	}
	if err := data.BatchUpdateNodeLatency(ctx, []repo.NodeLatencyUpdate{{
		ID:          "node-1",
		Latency:     55,
		Status:      "online",
		LatencyMode: "tcping",
	}}); err != nil {
		t.Fatalf("BatchUpdateNodeLatency: %v", err)
	}
	nodeAfter, _, _ := data.GetResourceByID(ctx, "node-1")
	if ver, _ := repo.ToInt64(nodeAfter["configVersion"]); ver != 3 {
		t.Fatalf("expected node configVersion unchanged at 3, got %d", ver)
	}

	// Profile downloadCount & shortLink runtime updates must NOT bump configVersion
	prof := map[string]any{
		"id":            "prof-1",
		"name":          "Main Profile",
		"linkId":        "p_112233445566",
		"customId":      "main",
		"configVersion": 1,
	}
	if err := data.PutProfile(ctx, prof); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	cnt, err := data.IncrementProfileDownloadCount(ctx, "prof-1")
	if err != nil || cnt != 1 {
		t.Fatalf("IncrementProfileDownloadCount: cnt=%d err=%v", cnt, err)
	}
	if err := data.UpdateProfileShortLink(ctx, "prof-1", "https://s.example/abc"); err != nil {
		t.Fatalf("UpdateProfileShortLink: %v", err)
	}
	profAfter, found, _ := data.GetProfileByID(ctx, "prof-1")
	if !found || profAfter["shortLink"] != "https://s.example/abc" {
		t.Fatalf("expected shortLink persisted, got %+v", profAfter)
	}
	if ver, _ := repo.ToInt64(profAfter["configVersion"]); ver != 1 {
		t.Fatalf("expected profile configVersion=1 after runtime updates, got %d", ver)
	}

	// Strict public identifier isolation: customId > linkId > id
	if _, ok, _ := data.GetPublicProfileByIdentifier(ctx, "main"); !ok {
		t.Fatal("expected lookup by active customId to succeed")
	}
	if _, ok, _ := data.GetPublicProfileByIdentifier(ctx, "p_112233445566"); ok {
		t.Fatal("expected lookup by linkId to fail when customId is set")
	}
	if _, ok, _ := data.GetPublicProfileByIdentifier(ctx, "prof-1"); ok {
		t.Fatal("expected lookup by internal id to fail when customId is set")
	}
}

func TestCacheLockAndPruningRepos(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	cache := repo.NewCacheRepo(database)
	logs := repo.NewAccessLogRepo(database)
	errs := repo.NewErrorReportRepo(database)
	gb := repo.NewGuestbookRepo(database)

	// Protective cache preservation vs normal cache clearing
	_ = cache.PutJSON(ctx, "node_cache_subscription_keep", map[string]any{"nodeCount": 5}, nil)
	_ = cache.PutJSON(ctx, "node_cache_profile_drop", map[string]any{"nodeCount": 5}, nil)
	preserve := map[string]struct{}{"node_cache_subscription_keep": {}}
	deleted, err := cache.DeleteNodeCaches(ctx, preserve)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteNodeCaches: deleted=%d err=%v", deleted, err)
	}
	if ok, _ := cache.GetJSON(ctx, "node_cache_subscription_keep", nil); !ok {
		t.Fatal("expected preserved node cache to remain")
	}

	// Lock acquisition contention
	acq1, err := cache.AcquireLock(ctx, "mihub_test_lock", time.Minute)
	if err != nil || !acq1 {
		t.Fatalf("expected first lock acquire to succeed: %v %v", acq1, err)
	}
	acq2, err := cache.AcquireLock(ctx, "mihub_test_lock", time.Minute)
	if err != nil || acq2 {
		t.Fatalf("expected second lock acquire to be rejected: %v %v", acq2, err)
	}

	// AccessLog 200 cap + ErrorReport 100 cap
	baseTS := time.Now().UnixMilli()
	for i := 0; i < 205; i++ {
		if err := logs.Append(ctx, map[string]any{
			"id":        fmt.Sprintf("l-%03d", i),
			"timestamp": baseTS + int64(i),
			"profileId": "p1",
		}); err != nil {
			t.Fatalf("logs.Append: %v", err)
		}
	}
	recentLogs, err := logs.ListRecent(ctx, 300, 30*24*time.Hour)
	if err != nil || len(recentLogs) != 200 {
		t.Fatalf("expected 200 pruned access logs, got %d (err=%v)", len(recentLogs), err)
	}

	for i := 0; i < 105; i++ {
		if err := errs.Append(ctx, map[string]any{
			"id":        fmt.Sprintf("e-%03d", i),
			"timestamp": baseTS + int64(i),
			"message":   "boom",
		}); err != nil {
			t.Fatalf("errs.Append: %v", err)
		}
	}
	recentErrs, err := errs.ListRecent(ctx, 200)
	if err != nil || len(recentErrs) != 100 {
		t.Fatalf("expected 100 pruned error reports, got %d (err=%v)", len(recentErrs), err)
	}

	_ = gb.Upsert(ctx, map[string]any{"id": "gb-1", "content": "hello", "isVisible": true})
	msgs, err := gb.List(ctx)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("guestbook List: %d err=%v", len(msgs), err)
	}
}
