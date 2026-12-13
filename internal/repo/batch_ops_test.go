package repo

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/wkwbk/MiHub/internal/db"
)

func TestBatchOpsChunkingJSON1AndAuditNormalization(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, db.ResolvePath(t.TempDir()))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	dataRepo := NewDataRepo(database)

	// 1. Seed 450 manual nodes (> defaultSQLInChunkSize=200) with custom fields to preserve.
	const nodeCount = 450
	nodes := make([]map[string]any, 0, nodeCount)
	ids := make([]string, 0, nodeCount)
	for i := 0; i < nodeCount; i++ {
		id := fmt.Sprintf("node-%03d", i)
		ids = append(ids, id)
		nodes = append(nodes, map[string]any{
			"id":            id,
			"name":          fmt.Sprintf("Node %03d", i),
			"url":           fmt.Sprintf("vless://node-%03d.example:443", i),
			"tags":          []string{"vip", "hk"},
			"configVersion": 3,
		})
	}
	if err := dataRepo.PutManyResources(ctx, nodes); err != nil {
		t.Fatalf("PutManyResources: %v", err)
	}

	// Verify chunked GetNodesByIDs handles >200 IDs plus duplicates and missing entries.
	queryIDs := append(append([]string(nil), ids...), "node-000", "node-missing")
	gotNodes, err := dataRepo.GetNodesByIDs(ctx, queryIDs)
	if err != nil {
		t.Fatalf("GetNodesByIDs: %v", err)
	}
	if len(gotNodes) != nodeCount {
		t.Fatalf("expected %d nodes returned from GetNodesByIDs, got %d", nodeCount, len(gotNodes))
	}

	// Verify JSON1 BatchUpdateNodeRuntime updates probe/network across >200 nodes while preserving unrelated fields.
	patches := make([]NodeRuntimePatch, 0, nodeCount)
	for i, id := range ids {
		patches = append(patches, NodeRuntimePatch{
			ID:      id,
			Probe:   map[string]any{"status": "ok", "latency": i + 10},
			Network: map[string]any{"country": "HK", "ip": fmt.Sprintf("203.0.113.%d", i%200+1)},
		})
	}
	if err := dataRepo.BatchUpdateNodeRuntime(ctx, patches); err != nil {
		t.Fatalf("BatchUpdateNodeRuntime: %v", err)
	}
	afterNodes, err := dataRepo.GetNodesByIDs(ctx, []string{"node-000", "node-250", "node-449"})
	if err != nil {
		t.Fatalf("GetNodesByIDs after batch update: %v", err)
	}
	for _, sampleID := range []string{"node-000", "node-250", "node-449"} {
		n := afterNodes[sampleID]
		if n == nil {
			t.Fatalf("missing updated node %s", sampleID)
		}
		if n["name"] == "" || n["url"] == "" {
			t.Fatalf("expected name/url preserved on %s: %+v", sampleID, n)
		}
		tags, _ := n["tags"].([]any)
		if len(tags) != 2 {
			t.Fatalf("expected tags preserved on %s: %+v", sampleID, n)
		}
		probe, _ := n["probe"].(map[string]any)
		network, _ := n["network"].(map[string]any)
		if probe == nil || probe["status"] != "ok" || network == nil || network["country"] != "HK" {
			t.Fatalf("expected probe & network patched on %s: probe=%+v network=%+v", sampleID, probe, network)
		}
	}

	// 2. Verify chunked DeleteProfilesByIDsInTx across >200 profiles + short links + shares + node cache.
	const profCount = 250
	profiles := make([]map[string]any, 0, profCount)
	for i := 0; i < profCount; i++ {
		id := fmt.Sprintf("prof-%03d", i)
		linkID := fmt.Sprintf("link-%03d", i)
		profiles = append(profiles, map[string]any{
			"id":            id,
			"linkId":        linkID,
			"name":          fmt.Sprintf("Profile %03d", i),
			"enabled":       true,
			"configVersion": 1,
		})
	}
	if err := dataRepo.PutManyProfiles(ctx, profiles); err != nil {
		t.Fatalf("PutManyProfiles: %v", err)
	}
	cacheRepo := NewCacheRepo(database)
	for _, p := range profiles {
		if err := cacheRepo.PutJSON(ctx, "node_cache_profile_"+p["id"].(string), map[string]any{"ok": true}, nil); err != nil {
			t.Fatalf("PutJSON cache: %v", err)
		}
	}
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return dataRepo.DeleteProfilesByIDsInTx(txCtx, tx, profiles, true)
	}); err != nil {
		t.Fatalf("DeleteProfilesByIDsInTx: %v", err)
	}
	var remainingProfiles, remainingCache int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM profiles`).Scan(&remainingProfiles); err != nil {
		t.Fatalf("count remaining profiles: %v", err)
	}
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM cache WHERE key LIKE 'node_cache_profile_%'`).Scan(&remainingCache); err != nil {
		t.Fatalf("count remaining caches: %v", err)
	}
	if remainingProfiles != 0 || remainingCache != 0 {
		t.Fatalf("expected all profiles and caches deleted, got profiles=%d caches=%d", remainingProfiles, remainingCache)
	}

	// 3. Verify AuditLogRepo.Append normalizes to lowercase and List exact filters match case-insensitively.
	auditRepo := NewAuditLogRepo(database)
	if err := auditRepo.Append(ctx, AuditLogEntry{
		ID:       "audit-norm-1",
		Action:   "SUB.FETCH",
		Category: "SUBSCRIPTION",
		Actor:    "system",
		Status:   "SUCCESS",
	}); err != nil {
		t.Fatalf("AuditLogRepo.Append: %v", err)
	}
	entries, total, err := auditRepo.List(ctx, AuditLogQueryOptions{
		Category: "Subscription",
		Action:   "Sub.Fetch",
		Status:   "Success",
	})
	if err != nil {
		t.Fatalf("AuditLogRepo.List: %v", err)
	}
	if total != 1 || len(entries) != 1 {
		t.Fatalf("expected 1 normalized audit log entry, got total=%d len=%d", total, len(entries))
	}
	if entries[0].Category != "subscription" || entries[0].Action != "sub.fetch" || entries[0].Status != "success" {
		t.Fatalf("expected lowercased stored fields, got %+v", entries[0])
	}
}
