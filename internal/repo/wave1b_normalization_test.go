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
	if err := data.PutResource(ctx, map[string]any{
		"id":         "sub-w1b",
		"name":       "Sub Alpha",
		"url":        "https://alpha.example/sub",
		"enabled":    true,
		"sourceType": "remote",
		"sortIndex":  1.5,
		"nodeCount":  10,
	}); err != nil {
		t.Fatalf("PutResource sub: %v", err)
	}
	if err := data.UpdateResourceRuntimeFields(ctx, "sub-w1b", map[string]any{
		"nodeCount": 25,
		"lastError": "dial timeout",
	}); err != nil {
		t.Fatalf("UpdateResourceRuntimeFields: %v", err)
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

	if err := data.PutResource(ctx, map[string]any{
		"id":           "node-w1b",
		"name":         "Tokyo Trojan",
		"url":          "trojan://pass@tokyo.example:443#Tokyo",
		"isManualNode": true,
		"enabled":      false,
		"sortIndex":    4,
	}); err != nil {
		t.Fatalf("PutResource node: %v", err)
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

	// 2. Profiles structured columns + zero-JSON-rewrite hot paths.
	if err := data.PutManyProfiles(ctx, []map[string]any{
		{
			"id":            "prof-child",
			"linkId":        "p_child",
			"name":          "ChildProfile",
			"enabled":       true,
			"sortIndex":     1,
			"subscriptions": []any{},
		},
		{
			"id":            "prof-main",
			"linkId":        "p_main",
			"name":          "MainProfile",
			"enabled":       true,
			"isPublic":      true,
			"sortIndex":     2,
			"downloadCount": 5,
			"shortLink":     "https://s.example/init",
			"subscriptions": []any{"sub-w1b", map[string]any{"id": "sub-other"}},
			"manualNodes":   []any{"node-w1b"},
			"subProfiles":   []any{"p_child"},
		},
	}); err != nil {
		t.Fatalf("PutManyProfiles: %v", err)
	}

	var beforeDataJSON string
	if err := database.Reader.QueryRowContext(ctx, `SELECT data FROM profiles WHERE id = 'prof-main'`).Scan(&beforeDataJSON); err != nil {
		t.Fatalf("query initial profiles.data: %v", err)
	}

	// Hot paths must mutate download_count / short_link columns WITHOUT rewriting profiles.data JSON.
	data.RecordProfileDownloadPending("prof-main")
	if err := data.FlushTelemetry(ctx); err != nil {
		t.Fatalf("FlushTelemetry: %v", err)
	}
	if cnt, err := data.IncrementProfileDownloadCount(ctx, "p_main"); err != nil || cnt != 7 {
		t.Fatalf("IncrementProfileDownloadCount = %d, err=%v (want 7)", cnt, err)
	}
	if ok, err := data.UpdateProfileShortLink(ctx, "prof-main", "https://s.example/updated"); err != nil || !ok {
		t.Fatalf("UpdateProfileShortLink = %v, err=%v", ok, err)
	}

	var afterHotDataJSON, colSL string
	var colDC int64
	if err := database.Reader.QueryRowContext(ctx,
		`SELECT data, download_count, short_link FROM profiles WHERE id = 'prof-main'`,
	).Scan(&afterHotDataJSON, &colDC, &colSL); err != nil {
		t.Fatalf("query after hot paths: %v", err)
	}
	if afterHotDataJSON != beforeDataJSON {
		t.Fatalf("expected hot-path updates NOT to rewrite profiles.data JSON\nbefore: %s\nafter:  %s", beforeDataJSON, afterHotDataJSON)
	}
	if colDC != 7 || colSL != "https://s.example/updated" {
		t.Fatalf("unexpected hot-path columns: dc=%d sl=%q", colDC, colSL)
	}

	// GetProfileByID / GetProfileByLinkID / ListProfiles must hydrate from SSOT columns.
	profGot, found, err := data.GetProfileByLinkID(ctx, "p_main")
	if err != nil || !found {
		t.Fatalf("GetProfileByLinkID: found=%v err=%v", found, err)
	}
	if dc, _ := repo.ToInt64(profGot["downloadCount"]); dc != 7 || profGot["shortLink"] != "https://s.example/updated" {
		t.Fatalf("expected hydrated SSOT values, got dc=%v sl=%v", profGot["downloadCount"], profGot["shortLink"])
	}

	// CompareAndSwapProfile omitting downloadCount & shortLink must preserve structured SSOT columns.
	okCAS, afterCAS, err := data.CompareAndSwapProfile(ctx, "prof-main", 1, map[string]any{
		"id":            "prof-main",
		"linkId":        "p_main",
		"name":          "MainRenamed",
		"enabled":       true,
		"isPublic":      false,
		"sortIndex":     3,
		"subscriptions": []any{"sub-w1b"},
		"manualNodes":   []any{"node-w1b"},
		"subProfiles":   []any{"p_child"},
	})
	if err != nil || !okCAS || afterCAS == nil {
		t.Fatalf("CompareAndSwapProfile: ok=%v err=%v", okCAS, err)
	}
	if err := database.Reader.QueryRowContext(ctx,
		`SELECT download_count, short_link FROM profiles WHERE id = 'prof-main'`,
	).Scan(&colDC, &colSL); err != nil {
		t.Fatalf("query after CAS: %v", err)
	}
	if colDC != 7 || colSL != "https://s.example/updated" {
		t.Fatalf("expected CAS omitting fields to preserve dc=7 sl='https://s.example/updated', got dc=%d sl=%q", colDC, colSL)
	}

	// ResetProfileDownloadCounts must reset download_count to 0 even if raw JSON still had old value.
	if err := data.ResetProfileDownloadCounts(ctx, "prof-main"); err != nil {
		t.Fatalf("ResetProfileDownloadCounts: %v", err)
	}
	profReset, _, _ := data.GetProfileByID(ctx, "prof-main")
	if dc, _ := repo.ToInt64(profReset["downloadCount"]); dc != 0 {
		t.Fatalf("expected ResetProfileDownloadCounts hydrated as 0, got %v", profReset["downloadCount"])
	}

	// 3. Indexed profile_resource_refs queries & pruning.
	if cnt, err := data.CountProfilesByResourceRef(ctx, repo.ProfileRefKindSubscription, "sub-w1b"); err != nil || cnt != 1 {
		t.Fatalf("CountProfilesByResourceRef = %d, err=%v", cnt, err)
	}
	ids, err := data.ListProfileIDsByResourceRef(ctx, repo.ProfileRefKindManualNode, "node-w1b")
	if err != nil || len(ids) != 1 || ids[0] != "prof-main" {
		t.Fatalf("ListProfileIDsByResourceRef = %v, err=%v", ids, err)
	}

	if _, err := data.DeleteResourcesAndPruneProfiles(ctx, []string{"sub-w1b"}, true); err != nil {
		t.Fatalf("DeleteResourcesAndPruneProfiles: %v", err)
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
