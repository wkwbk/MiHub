package repo_test

import (
	"context"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestWave1BStructuredColumnsZeroJSONRewriteAndRefs(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	data := repo.NewDataRepo(database)

	// 1. Subscriptions & Nodes structured column writes + runtime sync + CAS.
	if err := data.PutSubscription(ctx, map[string]any{
		"id":         "sub-w1b",
		"name":       "Sub Alpha",
		"url":        "https://alpha.example/sub",
		"enabled":    true,
		"sourceType": "remote",
		"sortIndex":  1.5,
		"nodeCount":  10,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	if err := data.UpdateSubscriptionRuntimeFields(ctx, "sub-w1b", map[string]any{
		"nodeCount": 25,
		"lastError": "dial timeout",
	}); err != nil {
		t.Fatalf("UpdateSubscriptionRuntimeFields: %v", err)
	}
	var sName, sURL, sSrc, sErr string
	var sEn int
	var sSort float64
	var sNC int64
	if err := database.Reader.QueryRowContext(ctx,
		`SELECT name, url, enabled, source_type, sort_index, node_count, last_error FROM subscriptions WHERE id = 'sub-w1b'`,
	).Scan(&sName, &sURL, &sEn, &sSrc, &sSort, &sNC, &sErr); err != nil {
		t.Fatalf("query subscription cols: %v", err)
	}
	if sName != "Sub Alpha" || sURL != "https://alpha.example/sub" || sEn != 1 || sSrc != "remote" || sSort != 1.5 || sNC != 25 || sErr != "dial timeout" {
		t.Fatalf("unexpected subscription columns: %q %q %d %q %v %d %q", sName, sURL, sEn, sSrc, sSort, sNC, sErr)
	}

	if err := data.PutManualNode(ctx, map[string]any{
		"id":           "node-w1b",
		"name":         "Tokyo Trojan",
		"url":          "trojan://pass@tokyo.example:443#Tokyo",
		"isManualNode": true,
		"enabled":      false,
		"sortIndex":    4,
	}); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	var nName, nProto string
	var nEn int
	var nSort float64
	if err := database.Reader.QueryRowContext(ctx,
		`SELECT name, protocol, enabled, sort_index FROM nodes WHERE id = 'node-w1b'`,
	).Scan(&nName, &nProto, &nEn, &nSort); err != nil {
		t.Fatalf("query node cols: %v", err)
	}
	if nName != "Tokyo Trojan" || nProto != "trojan" || nEn != 0 || nSort != 4 {
		t.Fatalf("unexpected node columns: %q %q %d %v", nName, nProto, nEn, nSort)
	}

	// 2. Plans structured columns + indexed profile_resource_refs.
	if err := data.PutManyProfiles(ctx, []map[string]any{
		{
			"id":            "prof-child",
			"name":          "ChildProfile",
			"enabled":       true,
			"sortIndex":     1,
			"subscriptions": []any{},
		},
		{
			"id":            "prof-main",
			"name":          "MainProfile",
			"enabled":       true,
			"sortIndex":     2,
			"subscriptions": []any{"sub-w1b", map[string]any{"id": "sub-other"}},
			"manualNodes":   []any{"node-w1b"},
			"subProfiles":   []any{"p_child"},
		},
	}); err != nil {
		t.Fatalf("PutManyProfiles: %v", err)
	}

	okCAS, afterCAS, err := data.CompareAndSwapProfile(ctx, "prof-main", 1, map[string]any{
		"id":            "prof-main",
		"name":          "MainRenamed",
		"enabled":       true,
		"sortIndex":     3,
		"subscriptions": []any{"sub-w1b"},
		"manualNodes":   []any{"node-w1b"},
		"subProfiles":   []any{"p_child"},
	})
	if err != nil || !okCAS || afterCAS == nil {
		t.Fatalf("CompareAndSwapProfile: ok=%v err=%v", okCAS, err)
	}
	if ver, _ := repo.ToInt64(afterCAS["configVersion"]); ver != 2 {
		t.Fatalf("expected configVersion=2 after CAS, got %d", ver)
	}

	// 3. Indexed profile_resource_refs queries & pruning.
	if cnt, err := data.CountProfilesByResourceRef(ctx, repo.ProfileRefKindSubscription, "sub-w1b"); err != nil || cnt != 1 {
		t.Fatalf("CountProfilesByResourceRef = %d, err=%v", cnt, err)
	}
	ids, err := data.ListProfileIDsByResourceRef(ctx, repo.ProfileRefKindManualNode, "node-w1b")
	if err != nil || len(ids) != 1 || ids[0] != "prof-main" {
		t.Fatalf("ListProfileIDsByResourceRef = %v, err=%v", ids, err)
	}

	if _, err := data.DeleteSubscriptionsAndPruneProfiles(ctx, []string{"sub-w1b"}); err != nil {
		t.Fatalf("DeleteSubscriptionsAndPruneProfiles: %v", err)
	}
	if cnt, _ := data.CountProfilesByResourceRef(ctx, repo.ProfileRefKindSubscription, "sub-w1b"); cnt != 0 {
		t.Fatalf("expected 0 refs for deleted subscription sub-w1b, got %d", cnt)
	}

	childProf, _, _ := data.GetProfileByID(ctx, "prof-child")
	if _, err := data.DeleteProfilesAndPruneSubRefs(ctx, []map[string]any{childProf}, []string{"prof-child", "p_child"}); err != nil {
		t.Fatalf("DeleteProfilesAndPruneSubRefs: %v", err)
	}
	if cnt, _ := data.CountProfilesByResourceRef(ctx, repo.ProfileRefKindSubProfile, "p_child"); cnt != 0 {
		t.Fatalf("expected 0 sub_profile refs after DeleteProfilesAndPruneSubRefs, got %d", cnt)
	}
}
