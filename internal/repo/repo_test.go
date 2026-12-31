package repo_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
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
	if err := data.PutSubscription(ctx, sub); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	// Valid CAS v1 -> v2
	sub["name"] = "Airport A v2"
	ok, cur, err := data.CompareAndSwapSubscription(ctx, "sub-1", 1, sub)
	if err != nil || !ok || cur == nil {
		t.Fatalf("expected CAS v1->v2 success, got ok=%v err=%v cur=%+v", ok, err, cur)
	}
	if ver, _ := repo.ToInt64(cur["configVersion"]); ver != 2 {
		t.Fatalf("expected configVersion=2, got %v", cur["configVersion"])
	}

	// Stale CAS with v1 -> conflict, returns latest v2
	sub["name"] = "Stale overwrite"
	ok, latest, err := data.CompareAndSwapSubscription(ctx, "sub-1", 1, sub)
	if err != nil || ok || latest == nil {
		t.Fatalf("expected stale CAS conflict, got ok=%v err=%v latest=%+v", ok, err, latest)
	}
	if latest["name"] != "Airport A v2" {
		t.Fatalf("expected current record name intact, got %v", latest["name"])
	}

	// Runtime-only update must NOT bump configVersion
	if err := data.UpdateSubscriptionRuntimeFields(ctx, "sub-1", map[string]any{
		"nodeCount":  42,
		"lastUpdate": "2026-12-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("UpdateSubscriptionRuntimeFields: %v", err)
	}
	afterRT, foundRT, err := data.GetSubscriptionByID(ctx, "sub-1")
	if err != nil || !foundRT || afterRT == nil {
		t.Fatalf("GetSubscriptionByID after runtime update: found=%v err=%v", foundRT, err)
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
	if err := data.PutManualNode(ctx, node); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	if err := data.BatchUpdateNodeRuntime(ctx, []repo.NodeRuntimePatch{{
		ID: "node-1",
		Probe: map[string]any{
			"latency":  55,
			"status":   "ok",
			"mode":     "tcping",
			"testedAt": "2026-12-04T14:00:00Z",
		},
		Network: map[string]any{
			"ip":          "1.2.3.4",
			"countryCode": "HK",
			"networkType": "direct",
			"isRelay":     false,
		},
	}}); err != nil {
		t.Fatalf("BatchUpdateNodeRuntime: %v", err)
	}
	nodeAfter, _, _ := data.GetManualNodeByID(ctx, "node-1")
	if ver, _ := repo.ToInt64(nodeAfter["configVersion"]); ver != 3 {
		t.Fatalf("expected node configVersion unchanged at 3, got %d", ver)
	}
	probeAfter, _ := nodeAfter["probe"].(map[string]any)
	netAfter, _ := nodeAfter["network"].(map[string]any)
	if probeAfter["status"] != "ok" || netAfter["ip"] != "1.2.3.4" {
		t.Fatalf("expected persisted probe & network objects, got probe=%+v network=%+v", probeAfter, netAfter)
	}

	// Profiles store plan node composition without outlet linkId/downloadCount/shortLink.
	prof := map[string]any{
		"id":            "prof-1",
		"name":          "Main Plan",
		"configVersion": 1,
	}
	if err := data.PutProfile(ctx, prof); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	profAfter, found, _ := data.GetProfileByID(ctx, "prof-1")
	if !found || profAfter["name"] != "Main Plan" {
		t.Fatalf("unexpected GetProfileByID result: found=%v item=%+v", found, profAfter)
	}
}

func TestCacheLockAndPruningRepos(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	cache := repo.NewCacheRepo(database)
	errs := repo.NewErrorReportRepo(database)
	gb := repo.NewGuestbookRepo(database)

	// Protective cache preservation vs normal cache clearing
	_ = cache.PutJSON(ctx, "node_cache_subscription_keep", map[string]any{"nodeCount": 5}, nil)
	_ = cache.PutJSON(ctx, "node_cache_subscription_drop", map[string]any{"nodeCount": 5}, nil)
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

	// ErrorReport 100 cap
	baseTS := time.Now().UnixMilli()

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

func explainQueryPlan(t *testing.T, ctx context.Context, database *db.DB, query string, args ...any) string {
	t.Helper()
	rows, err := database.Reader.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN (%s): %v", query, err)
	}
	defer rows.Close()

	var details []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan query plan (%s): %v", query, err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate query plan (%s): %v", query, err)
	}
	return strings.Join(details, "\n")
}

func TestExplainQueryPlanUsesIndexes(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)

	cases := []struct {
		name        string
		query       string
		args        []any
		mustContain []string
		mustNotHave []string
	}{
		{
			name:        "DeleteNodeCachesAll",
			query:       `DELETE FROM cache WHERE key GLOB 'node_cache_*'`,
			mustContain: []string{"SEARCH cache USING INDEX sqlite_autoindex_cache_1"},
			mustNotHave: []string{"SCAN cache"},
		},
		{
			name:        "DeleteNodeCachesFiltered",
			query:       `DELETE FROM cache WHERE key GLOB 'node_cache_*' AND key NOT IN (?)`,
			args:        []any{"node_cache_subscription_keep"},
			mustContain: []string{"SEARCH cache USING INDEX sqlite_autoindex_cache_1"},
			mustNotHave: []string{"SCAN cache"},
		},
		{
			name:        "GuestbookListOrderByCreatedAt",
			query:       `SELECT id, data FROM guestbook ORDER BY created_at DESC`,
			mustContain: []string{"idx_guestbook_created_at"},
			mustNotHave: []string{"USE TEMP B-TREE FOR ORDER BY"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := explainQueryPlan(t, ctx, database, tc.query, tc.args...)
			for _, sub := range tc.mustContain {
				if !strings.Contains(plan, sub) {
					t.Fatalf("expected query plan to contain %q, got:\n%s", sub, plan)
				}
			}
			for _, bad := range tc.mustNotHave {
				if strings.Contains(plan, bad) {
					t.Fatalf("expected query plan NOT to contain %q, got:\n%s", bad, plan)
				}
			}
		})
	}
}

func TestDeleteNodeCachesAndNodePrefixTxHelpers(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	// Verify GLOB 'node_cache_*' matches only exact prefix, leaving non-matching keys intact.
	_ = cache.PutJSON(ctx, "node_cache_sub_1", map[string]any{"n": 1}, nil)
	_ = cache.PutJSON(ctx, "node_cache_keep", map[string]any{"n": 2}, nil)
	_ = cache.PutJSON(ctx, "node_cacheX_other", map[string]any{"n": 3}, nil)
	_ = cache.PutJSON(ctx, "other_node_cache_1", map[string]any{"n": 4}, nil)

	deleted, err := cache.DeleteNodeCaches(ctx, map[string]struct{}{"node_cache_keep": {}})
	if err != nil || deleted != 1 {
		t.Fatalf("expected deleted=1, got %d err=%v", deleted, err)
	}
	if ok, _ := cache.GetJSON(ctx, "node_cache_sub_1", nil); ok {
		t.Fatal("expected node_cache_sub_1 deleted")
	}
	for _, keep := range []string{"node_cache_keep", "node_cacheX_other", "other_node_cache_1"} {
		if ok, _ := cache.GetJSON(ctx, keep, nil); !ok {
			t.Fatalf("expected %q preserved", keep)
		}
	}

	// Verify DeleteManualNodesByIDsInTx boundaries and strict table isolation.
	_ = data.PutManualNode(ctx, map[string]any{"id": "manual-del-1", "name": "Del1", "url": "vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443#Del1"})
	_ = data.PutManualNode(ctx, map[string]any{"id": "manual-keep-1", "name": "Keep1", "url": "vless://22222222-2222-2222-2222-222222222222@2.2.2.2:443#Keep1"})
	// Putting a subscription with the same ID as a manual node must NOT delete the row from nodes (no cross-table migration).
	if err := data.PutSubscription(ctx, map[string]any{"id": "manual-keep-1", "name": "SameIDSub", "url": "https://example.com/same-id"}); err != nil {
		t.Fatalf("PutSubscription same id: %v", err)
	}
	err = database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return data.DeleteManualNodesByIDsInTx(txCtx, tx, []string{"manual-del-1"})
	})
	if err != nil {
		t.Fatalf("DeleteManualNodesByIDsInTx failed: %v", err)
	}
	if _, found, _ := data.GetManualNodeByID(ctx, "manual-del-1"); found {
		t.Fatalf("expected manual-del-1 deleted from nodes")
	}
	if _, found, _ := data.GetManualNodeByID(ctx, "manual-keep-1"); !found {
		t.Fatalf("expected manual-keep-1 untouched in nodes even after PutSubscription with same ID")
	}
	if _, found, _ := data.GetSubscriptionByID(ctx, "manual-keep-1"); !found {
		t.Fatalf("expected subscription row present independently in subscriptions table")
	}
}

func TestListRemoteSubscriptionsAndManualNodesSingleTable(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)

	if err := data.PutManySubscriptions(ctx, []map[string]any{
		{"id": "sub-2", "name": "Sub Two", "url": "https://example.com/2", "sortIndex": 20},
		{"id": "sub-1", "name": "Sub One", "url": "https://example.com/1", "sortIndex": 5},
	}); err != nil {
		t.Fatalf("PutManySubscriptions: %v", err)
	}
	if err := data.PutManyManualNodes(ctx, []map[string]any{
		{"id": "node-2", "name": "Node Two", "url": "vless://uuid2@1.2.3.4:443#N2", "sortIndex": 15},
		{"id": "node-1", "name": "Node One", "url": "ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#N1", "sortIndex": 1},
	}); err != nil {
		t.Fatalf("PutManyManualNodes: %v", err)
	}

	// Plant a stray record in the opposite table to prove single-table isolation.
	err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `INSERT INTO nodes (id, data, config_version) VALUES (?, ?, 1)`,
			"stray-sub-in-nodes", `{"id":"stray-sub-in-nodes","name":"StraySub","url":"https://stray.example.com/sub","sortIndex":0}`); err != nil {
			return err
		}
		_, err := tx.ExecContext(txCtx, `INSERT INTO subscriptions (id, data, config_version) VALUES (?, ?, 1)`,
			"stray-node-in-subs", `{"id":"stray-node-in-subs","name":"StrayNode","url":"trojan://pass@1.2.3.4:443#S","sortIndex":0}`)
		return err
	})
	if err != nil {
		t.Fatalf("insert stray records: %v", err)
	}

	subs, err := data.ListRemoteSubscriptions(ctx)
	if err != nil {
		t.Fatalf("ListRemoteSubscriptions: %v", err)
	}
	if len(subs) != 2 || subs[0]["id"] != "sub-1" || subs[1]["id"] != "sub-2" {
		t.Fatalf("unexpected ListRemoteSubscriptions result: %+v", subs)
	}

	nodes, err := data.ListManualNodes(ctx)
	if err != nil {
		t.Fatalf("ListManualNodes: %v", err)
	}
	if len(nodes) != 2 || nodes[0]["id"] != "node-1" || nodes[1]["id"] != "node-2" {
		t.Fatalf("unexpected ListManualNodes result: %+v", nodes)
	}
}

func TestInvalidateNodeCachesAndMaxSortIndex(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	if err := data.PutManySubscriptions(ctx, []map[string]any{
		{"id": "sub-keep", "name": "Keep", "url": "https://example.com/keep", "enableNodeCache": true, "sortIndex": 3},
		{"id": "sub-excl", "name": "Excl", "url": "https://example.com/excl", "enableNodeCache": true, "sortIndex": "7.5"},
		{"id": "sub-plain", "name": "Plain", "url": "https://example.com/plain", "enableNodeCache": false, "sortIndex": 2},
	}); err != nil {
		t.Fatalf("PutManySubscriptions: %v", err)
	}

	subs, err := data.ListRemoteSubscriptions(ctx)
	if err != nil {
		t.Fatalf("ListRemoteSubscriptions: %v", err)
	}
	if maxSI := repo.MaxSortIndex(subs); maxSI != 7.5 {
		t.Fatalf("expected MaxSortIndex=7.5, got %v", maxSI)
	}
	if maxEmpty := repo.MaxSortIndex(nil); maxEmpty != 0 {
		t.Fatalf("expected MaxSortIndex(nil)=0, got %v", maxEmpty)
	}

	keepKey := repo.BuildSubscriptionNodeCacheKey("sub-keep")
	exclKey := repo.BuildSubscriptionNodeCacheKey("sub-excl")
	plainKey := repo.BuildSubscriptionNodeCacheKey("sub-plain")
	prevKey := repo.CachePrefixPublicPreview + "p1"

	for _, k := range []string{keepKey, exclKey, plainKey, prevKey} {
		if err := cache.PutJSON(ctx, k, map[string]any{"ok": true}, nil); err != nil {
			t.Fatalf("PutJSON(%s): %v", k, err)
		}
	}

	// L1 runtime entries: keep sub-keep parsed nodes; clear sub-excl, sub-plain, guard, and resp.
	memKeepKey := repo.RuntimePrefixSubNodes + "sub-keep"
	memExclKey := repo.RuntimePrefixSubNodes + "sub-excl"
	memPlainKey := repo.RuntimePrefixSubNodes + "sub-plain"
	guardKey := repo.RuntimePrefixSubGuard + "g1"
	respKey := repo.RuntimePrefixSubResp + "r1"
	for _, k := range []string{memKeepKey, memExclKey, memPlainKey, guardKey, respKey} {
		cache.RuntimeSet(k, true, 0)
	}
	epochBefore := cache.RuntimeEpoch()

	repo.InvalidateNodeCaches(ctx, cache, data, "sub-excl")

	if _, found, _ := cache.GetEntry(ctx, keepKey); !found {
		t.Fatalf("expected %s to be preserved", keepKey)
	}
	for _, cleared := range []string{exclKey, plainKey, prevKey} {
		if _, found, _ := cache.GetEntry(ctx, cleared); found {
			t.Fatalf("expected %s to be cleared", cleared)
		}
	}
	if _, found := cache.RuntimeGet(memKeepKey); !found {
		t.Fatalf("expected runtime %s to be preserved", memKeepKey)
	}
	for _, cleared := range []string{memExclKey, memPlainKey, guardKey, respKey} {
		if _, found := cache.RuntimeGet(cleared); found {
			t.Fatalf("expected runtime %s to be cleared", cleared)
		}
	}
	if cache.RuntimeEpoch() <= epochBefore {
		t.Fatalf("expected RuntimeEpoch to advance after InvalidateNodeCaches")
	}
}

func TestIsReservedPanelPath(t *testing.T) {
	cases := []struct {
		raw      string
		reserved bool
	}{
		{"", false},
		{"   ", false},
		{"panel", false},
		{"/panel", false},
		{"/panel/", false},
		{"PANEL", false},
		{"admin", false},
		{"/my-panel/v2", false},
		{"/", true},
		{" / ", true},
		{"///", true},
		{"api", true},
		{"/api/v1", true},
		{"sub", true},
		{"/sub", true},
		{"cron", true},
		{"assets", true},
		{"icons", true},
		{"_desktop", true},
		{"@vite", true},
		{"/panel/sub", true},
	}

	for _, tc := range cases {
		if got := repo.IsReservedPanelPath(tc.raw); got != tc.reserved {
			t.Fatalf("IsReservedPanelPath(%q) = %v, want %v", tc.raw, got, tc.reserved)
		}
	}
}

func TestCacheDeleteByPrefixRangeScanBoundaries(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	const prefix = "test_prefix:"
	cache := repo.NewCacheRepo(database)
	for _, k := range []string{prefix + "a", prefix + "b", "test_prefix_other:c", "unrelated:key"} {
		if err := cache.PutJSON(ctx, k, map[string]any{"k": k}, nil); err != nil {
			t.Fatalf("PutJSON %s: %v", k, err)
		}
	}
	deleted, err := cache.DeleteByPrefix(ctx, prefix)
	if err != nil || deleted != 2 {
		t.Fatalf("expected 2 deleted for %q, got deleted=%d err=%v", prefix, deleted, err)
	}
	if _, found, _ := cache.GetEntry(ctx, prefix+"a"); found {
		t.Fatalf("expected %sa deleted", prefix)
	}
	if _, found, _ := cache.GetEntry(ctx, "test_prefix_other:c"); !found {
		t.Fatal("expected test_prefix_other:c preserved (outside prefix range)")
	}
	if _, found, _ := cache.GetEntry(ctx, "unrelated:key"); !found {
		t.Fatal("expected unrelated:key preserved")
	}
}

func TestPutJSONBatchGuestbookListRecentAndProfileShareCounts(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)

	// 1. CacheRepo.PutJSONBatch
	cache := repo.NewCacheRepo(database)
	exp := time.Now().Add(time.Hour).UnixMilli()
	if err := cache.PutJSONBatch(ctx, map[string]any{
		"batch:k1": map[string]string{"v": "one"},
		"batch:k2": map[string]string{"v": "two"},
	}, &exp); err != nil {
		t.Fatalf("PutJSONBatch: %v", err)
	}
	var out map[string]string
	if found, err := cache.GetJSON(ctx, "batch:k2", &out); err != nil || !found || out["v"] != "two" {
		t.Fatalf("expected batch:k2={v:two}, found=%v err=%v out=%+v", found, err, out)
	}

	// 2. GuestbookRepo.ListRecent respects limit while List returns all
	gb := repo.NewGuestbookRepo(database)
	for i := 1; i <= 4; i++ {
		if err := gb.Upsert(ctx, map[string]any{
			"id":        fmt.Sprintf("gb-%d", i),
			"content":   fmt.Sprintf("msg-%d", i),
			"createdAt": fmt.Sprintf("2026-12-08T10:0%d:00Z", i),
		}); err != nil {
			t.Fatalf("Upsert guestbook %d: %v", i, err)
		}
	}
	recent, err := gb.ListRecent(ctx, 2)
	if err != nil || len(recent) != 2 {
		t.Fatalf("expected 2 recent guestbook messages, got len=%d err=%v", len(recent), err)
	}
	allGB, err := gb.List(ctx)
	if err != nil || len(allGB) != 4 {
		t.Fatalf("expected all 4 guestbook messages in List, got len=%d err=%v", len(allGB), err)
	}

	// 3. DataRepo.ListAllUserSubscriptions active IP count for both uniform and mixed windows
	dr := repo.NewDataRepo(database)
	nowMs := time.Now().UnixMilli()
	if _, err := database.Writer.ExecContext(ctx, `
		INSERT INTO agent_users (id, kind, enabled, email, data) VALUES
		('u-1', 'standard', 1, 'u1@example.com', '{"id":"u-1","email":"u1@example.com","kind":"standard","enable":true}'),
		('u-2', 'standard', 1, 'u2@example.com', '{"id":"u-2","email":"u2@example.com","kind":"standard","enable":true}')
	`); err != nil {
		t.Fatalf("seed agent_users: %v", err)
	}
	if _, err := dr.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:        "u-1",
		Token:         "tok-u-1",
		IPWindowHours: 24,
	}); err != nil {
		t.Fatalf("UpsertUserSubscription u-1: %v", err)
	}
	if _, err := dr.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:        "u-2",
		Token:         "tok-u-2",
		IPWindowHours: 24,
	}); err != nil {
		t.Fatalf("UpsertUserSubscription u-2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `
		INSERT INTO user_sub_ips (user_id, ip_key, first_seen_at, last_seen_at, hit_count) VALUES
		('u-1', '1.1.1.1', ?, ?, 1),
		('u-1', '1.1.1.2', ?, ?, 1),
		('u-2', '2.2.2.2', ?, ?, 1),
		('u-2', '2.2.2.3', ?, ?, 1)
	`,
		nowMs-1000, nowMs-1000,
		nowMs-2*3600*1000, nowMs-2*3600*1000,
		nowMs-3600*1000, nowMs-3600*1000,
		nowMs-48*3600*1000, nowMs-48*3600*1000,
	); err != nil {
		t.Fatalf("seed user_sub_ips: %v", err)
	}

	uniformSubs, err := dr.ListAllUserSubscriptions(ctx, nowMs)
	if err != nil || len(uniformSubs) != 2 {
		t.Fatalf("ListAllUserSubscriptions uniform: len=%d err=%v", len(uniformSubs), err)
	}
	gotUniform := map[string]int{}
	for _, s := range uniformSubs {
		gotUniform[s.UserID] = s.ActiveIPCount
	}
	if gotUniform["u-1"] != 2 || gotUniform["u-2"] != 1 {
		t.Fatalf("unexpected uniform active IP counts: %+v", gotUniform)
	}

	// Switch u-1 to 1h window so mixed cutoff query path runs
	if _, err := database.Writer.ExecContext(ctx, `UPDATE user_subscriptions SET ip_window_hours = 1 WHERE user_id = 'u-1'`); err != nil {
		t.Fatalf("update u-1 window: %v", err)
	}
	mixedSubs, err := dr.ListAllUserSubscriptions(ctx, nowMs)
	if err != nil || len(mixedSubs) != 2 {
		t.Fatalf("ListAllUserSubscriptions mixed: len=%d err=%v", len(mixedSubs), err)
	}
	gotMixed := map[string]int{}
	for _, s := range mixedSubs {
		gotMixed[s.UserID] = s.ActiveIPCount
	}
	if gotMixed["u-1"] != 1 || gotMixed["u-2"] != 1 {
		t.Fatalf("unexpected mixed active IP counts (1h u-1=1, 24h u-2=1): %+v", gotMixed)
	}
}

func TestSettingsUpdateMapAtomicWithVersion(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	sr := repo.NewSettingsRepo(database)

	v1, err := sr.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		cur["fileName"] = "First"
		return true, nil
	})
	if err != nil || v1 != 1 {
		t.Fatalf("expected initial insert config_version=1, got v1=%d err=%v", v1, err)
	}

	v2, err := sr.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		cur["fileName"] = "Second"
		return true, nil
	})
	if err != nil || v2 != 2 {
		t.Fatalf("expected second update config_version=2, got v2=%d err=%v", v2, err)
	}

	vNoop, err := sr.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		return false, nil
	})
	if err != nil || vNoop != 2 {
		t.Fatalf("expected no-op UpdateMapAtomicWithVersion to preserve version=2, got vNoop=%d err=%v", vNoop, err)
	}

	v3, err := sr.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		cur["fileName"] = "Third"
		return true, nil
	})
	if err != nil || v3 != 3 {
		t.Fatalf("expected third update config_version=3, got v3=%d err=%v", v3, err)
	}
}
